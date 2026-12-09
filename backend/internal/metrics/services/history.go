package services

import (
	"context"
	"errors"
	"fmt"
	berrors "go.etcd.io/bbolt/errors"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	"node-herder/models/devices"
	"time"
)

// History resolutions accepted by the request. "auto" and "" select one from the range.
const (
	historyResolutionAuto = "auto"
	historyResolutionRaw  = "raw"
)

// rollupHistorySource is implemented by metrics repositories that persist rollups.
// QueryService keeps working with plain QueryDevice fakes by falling back to raw data.
type rollupHistorySource interface {
	RollupThrough() (time.Time, bool)
	RollupFrom() (time.Time, bool)
	QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]domain.ExposeResult) error
}

// ValidateHistory bounds opt-in history requests without changing legacy query behavior.
func ValidateHistory(req query.MetricsQueryRequest) error {
	if len(req.DeviceIds) != 1 {
		return fmt.Errorf("history requires one device")
	}
	if len(req.Exposes) == 0 || len(req.Exposes) > 32 {
		return fmt.Errorf("history requires 1–32 exposes")
	}
	if req.Limit < 1 || req.Limit > maxQueryPoints {
		return fmt.Errorf("history limit must be 1–10001")
	}
	if req.Aggregation != domain.AggNone || len(req.Filters) != 0 || req.SortDesc {
		return fmt.Errorf("history requires ascending samples without filters, aggregation or descending sort")
	}
	if err := validateHistoryResolution(req.Resolution); err != nil {
		return err
	}
	return validateHistoryRange(req)
}

func validateHistoryResolution(resolution string) error {
	switch resolution {
	case "", historyResolutionAuto, historyResolutionRaw, domain.RollupResolutionMinute, domain.RollupResolutionHour:
		return nil
	default:
		return fmt.Errorf("history resolution must be auto, raw, 1m or 1h")
	}
}

func validateHistoryRange(req query.MetricsQueryRequest) error {
	if req.Time.Lookback != "" {
		return fmt.Errorf("history requires explicit dates")
	}
	from, to := req.Time.From, req.Time.To
	if from.IsZero() || to.IsZero() {
		return fmt.Errorf("history requires explicit dates")
	}
	if !to.After(from) || to.Sub(from) > 31*24*time.Hour {
		return fmt.Errorf("history range must be positive and at most 31 days")
	}
	return nil
}

// historyResolution returns the effective resolution. Rollup availability is checked by
// the caller, which downgrades to raw when the layer cannot cover the range.
func historyResolution(requested string, from, to time.Time) string {
	switch requested {
	case "":
		// Older clients omit the field and must keep receiving raw samples.
		return historyResolutionRaw
	case historyResolutionRaw, domain.RollupResolutionMinute, domain.RollupResolutionHour:
		return requested
	}
	switch span := to.Sub(from); {
	case span <= 6*time.Hour:
		return historyResolutionRaw
	case span <= 48*time.Hour:
		return domain.RollupResolutionMinute
	default:
		return domain.RollupResolutionHour
	}
}

// historySeries pairs one collector with the request metadata used to build its response.
type historySeries struct {
	collector domain.ExposeResult
	from, to  int64
}

// QueryHistory scans each device once, sharing scan/time limits across all selected exposes.
// Numeric ranges that the rollup layer can cover read persisted buckets; binary/enum
// exposes and unavailable rollups keep the raw path.
func (s *QueryService) QueryHistory(ctx context.Context, req query.MetricsQueryRequest) (*[]query.MetricsQueryResponse, error) {
	if err := ValidateHistory(req); err != nil {
		return nil, err
	}
	found, err := s.devices.FindDeviceByIds(req.DeviceIds)
	if err != nil {
		return nil, err
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("history device not found")
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	budget := &domain.HistoryBudget{Context: ctx, Remaining: maxScannedRows}
	resolution := historyResolution(req.Resolution, req.Time.From, req.Time.To)
	if resolution != historyResolutionRaw {
		// Rollups cover completed windows only. Allow the current bucket plus one minute of
		// ticker slack: the worker may not have processed the just-finished minute yet, and
		// the query omits that bucket rather than fabricating it. A larger lag means the
		// backfill has not reached this range, so use raw data.
		if through, ok := s.rollupThrough(); !ok ||
			req.Time.To.After(through.Add(domain.RollupPeriod(resolution)+time.Minute)) {
			resolution = historyResolutionRaw
		}
	}
	results, rollups, raw := historyCollectors(found[0], req, budget, resolution)
	if len(rollups) > 0 {
		if err := s.readRollupHistory(req, resolution, rollups); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// A rollup read failure must not hide raw data that is still readable.
			resolution = historyResolutionRaw
			results, _, raw = historyCollectors(found[0], req, budget, resolution)
		} else {
			raw = appendUnique(raw, s.rawFallbackForEmpty(req, results, rollups, budget))
			s.markCoveragePartial(req, results)
		}
	}
	if len(raw) > 0 {
		if err := s.readHistory(req, raw); err != nil {
			return nil, err
		}
	}
	responses := historyResponses(found[0], req, results)
	return &responses, nil
}

// rawFallbackForEmpty replaces a numeric rollup series with a raw collector when the
// rollup layer has no buckets for it. A device or expose added after the backfill would
// otherwise look empty even though raw readings exist. The extra raw scan is bounded by
// the same history budget.
func (s *QueryService) rawFallbackForEmpty(req query.MetricsQueryRequest, results map[string]historySeries,
	rollups map[string]domain.ExposeResult, budget *domain.HistoryBudget) map[string]domain.ExposeResult {
	fallbacks := make(map[string]domain.ExposeResult)
	for name, collector := range rollups {
		if collector.Size() != 0 {
			continue
		}
		raw := &domain.HistoryResult{
			Name: name, Type: "numeric", From: req.Time.From.UnixMilli(), To: req.Time.To.UnixMilli(),
			Data: []domain.HistoryPoint{}, Limit: req.Limit, Budget: budget, Resolution: historyResolutionRaw,
		}
		results[name] = historySeries{collector: raw, from: raw.From, to: raw.To}
		fallbacks[name] = raw
	}
	return fallbacks
}

func appendUnique(target, source map[string]domain.ExposeResult) map[string]domain.ExposeResult {
	if len(source) == 0 {
		return target
	}
	if target == nil {
		target = make(map[string]domain.ExposeResult, len(source))
	}
	for name, collector := range source {
		if _, exists := target[name]; !exists {
			target[name] = collector
		}
	}
	return target
}

// markCoveragePartial flags series when retention removed data before the requested
// range; the frontend then shows its partial/covered-window notice.
func (s *QueryService) markCoveragePartial(req query.MetricsQueryRequest, results map[string]historySeries) {
	source, ok := s.metrics.(rollupHistorySource)
	if !ok {
		return
	}
	from, ok := source.RollupFrom()
	if !ok || !req.Time.From.Before(from) {
		return
	}
	for _, series := range results {
		switch result := series.collector.(type) {
		case *domain.RollupResult:
			result.Partial = true
		case *domain.HistoryResult:
			result.Partial = true
		}
	}
}

func (s *QueryService) rollupThrough() (time.Time, bool) {
	source, ok := s.metrics.(rollupHistorySource)
	if !ok {
		return time.Time{}, false
	}
	return source.RollupThrough()
}

func (s *QueryService) readRollupHistory(req query.MetricsQueryRequest, resolution string, collectors map[string]domain.ExposeResult) error {
	source, ok := s.metrics.(rollupHistorySource)
	if !ok {
		return fmt.Errorf("history rollups are unavailable")
	}
	err := source.QueryRollups(req.DeviceIds[0], req.Time.From, req.Time.To, resolution, collectors)
	if errors.Is(err, berrors.ErrBucketNotFound) {
		return nil
	}
	return err
}

func historyCollectors(device *devices.Device, req query.MetricsQueryRequest, budget *domain.HistoryBudget, resolution string) (map[string]historySeries, map[string]domain.ExposeResult, map[string]domain.ExposeResult) {
	results := make(map[string]historySeries, len(req.Exposes))
	rollups := make(map[string]domain.ExposeResult, len(req.Exposes))
	raw := make(map[string]domain.ExposeResult, len(req.Exposes))
	for _, name := range req.Exposes {
		expose, ok := device.GetExpose(name)
		if !ok {
			continue
		}
		if expose.Type == "numeric" && resolution != historyResolutionRaw {
			result := &domain.RollupResult{
				Name: name, Type: "numeric", From: req.Time.From.UnixMilli(), To: req.Time.To.UnixMilli(),
				Data: []domain.HistoryPoint{}, Limit: req.Limit, Budget: budget, Resolution: resolution,
			}
			results[name] = historySeries{collector: result, from: result.From, to: result.To}
			rollups[name] = result
			continue
		}
		result := &domain.HistoryResult{
			Name: name, Type: expose.Type, From: req.Time.From.UnixMilli(), To: req.Time.To.UnixMilli(),
			Data: []domain.HistoryPoint{}, Limit: req.Limit, Budget: budget, Resolution: historyResolutionRaw,
		}
		results[name] = historySeries{collector: result, from: result.From, to: result.To}
		raw[name] = result
	}
	return results, rollups, raw
}

func (s *QueryService) readHistory(req query.MetricsQueryRequest, collectors map[string]domain.ExposeResult) error {
	_, err := s.metrics.QueryDevice(req.DeviceIds[0], req.Time.From, req.Time.To, nil, collectors)
	if errors.Is(err, berrors.ErrBucketNotFound) {
		return nil
	}
	return err
}

func historyResponses(device *devices.Device, req query.MetricsQueryRequest, results map[string]historySeries) []query.MetricsQueryResponse {
	responses := make([]query.MetricsQueryResponse, 0, len(results))
	for _, name := range req.Exposes {
		result, ok := results[name]
		if !ok {
			continue
		}
		unit := ""
		if expose, ok := device.GetExpose(name); ok && expose != nil {
			unit = expose.Unit
		}
		responses = append(responses, query.MetricsQueryResponse{
			Expose: name, From: result.from, To: result.to,
			Values: []query.MetricsQueryDeviceResponse{{DeviceId: device.Id, Unit: unit, Value: result.collector}},
		})
	}
	return responses
}
