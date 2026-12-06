package intent

import (
	"fmt"
	"node-herder/internal/mcp/timescope"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	"strings"
	"time"
)

// maxExplicitRange mirrors the metrics query service's accepted range. Rejecting it
// in the tool gives the caller a validation error instead of a query_error.
const maxExplicitRange = 366 * 24 * time.Hour

// rangeLayouts are accepted when the value has no offset. Date-only values are
// interpreted as the start (from) or end (to) of that hub day.
var rangeLayouts = []string{
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02",
}

// TranslateOptions configures intent translation.
type TranslateOptions struct {
	Timezone *time.Location
	Clock    func() time.Time
}

// DefaultTranslateOptions provides sensible defaults.
var DefaultTranslateOptions = TranslateOptions{
	Timezone: time.UTC,
	Clock:    time.Now,
}

// Translate converts an Intent to a MetricsQueryRequest. An explicit from/to pair
// overrides TimeScope and is parsed in opts.Timezone when it has no offset.
func Translate(intent *Intent, deviceID string, opts TranslateOptions) (*query.MetricsQueryRequest, error) {
	if intent == nil {
		return nil, fmt.Errorf("intent is required")
	}
	loc := opts.Timezone
	if loc == nil {
		loc = time.UTC
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}

	var timeRange *timescope.TimeRange
	if strings.TrimSpace(intent.From) != "" || strings.TrimSpace(intent.To) != "" {
		from, to, err := ParseRange(intent.From, intent.To, loc)
		if err != nil {
			return nil, err
		}
		timeRange = &timescope.TimeRange{From: from, To: to}
	} else {
		ts := timescope.New(
			timescope.WithTimezone(loc),
			timescope.WithClock(clock),
		)
		timeRange = ts.Parse(intent.TimeScope)
	}

	req := &query.MetricsQueryRequest{
		DeviceIds: []string{deviceID},
		Exposes:   intent.Metrics, // All requested metrics
		Time: domain.TimeQuery{
			From: timeRange.From,
			To:   timeRange.To,
		},
		Aggregation:      mapAggregation(intent.Aggregation),
		AggregationValue: intent.AggregationValue,
		Filters:          translateFilters(intent.Filters),
	}

	return req, nil
}

// ParseRange parses an explicit MCP range. RFC3339 values with an offset keep that
// offset; values without one, and date-only values, are read in loc. A date-only
// "to" covers the whole hub day. The returned instants are UTC.
func ParseRange(from, to string, loc *time.Location) (time.Time, time.Time, error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" || to == "" {
		return time.Time{}, time.Time{}, fmt.Errorf("from and to must be provided together")
	}
	if loc == nil {
		loc = time.UTC
	}

	fromTime, err := parseRangeValue(from, loc, false)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("from: %w", err)
	}
	toTime, err := parseRangeValue(to, loc, true)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("to: %w", err)
	}
	if !toTime.After(fromTime) {
		return time.Time{}, time.Time{}, fmt.Errorf("to must be after from")
	}
	if toTime.Sub(fromTime) > maxExplicitRange {
		return time.Time{}, time.Time{}, fmt.Errorf("range must be at most 366 days")
	}
	return fromTime.UTC(), toTime.UTC(), nil
}

func parseRangeValue(value string, loc *time.Location, endOfDay bool) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, nil
	}
	// Go resolves an ambiguous or nonexistent wall time in loc with its standard
	// rules; clients that need an exact instant must send an RFC3339 offset.
	for _, layout := range rangeLayouts {
		parsed, err := time.ParseInLocation(layout, value, loc)
		if err != nil {
			continue
		}
		if layout == "2006-01-02" && endOfDay {
			parsed = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 999999999, loc)
		}
		return parsed, nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339 or YYYY-MM-DD[THH:MM[:SS]]")
}

// AggregationMap maps intent aggregation strings to domain aggregation types.
// AggregationMap maps intent aggregation strings to domain aggregation types.
var AggregationMap = map[string]domain.AggregationType{
	"count_events": domain.AggCount,
	"count":        domain.AggCount,
	"latest_value": domain.AggLast,
	"last":         domain.AggLast,
	"last_event":   domain.LastEvent,
	"min_value":    domain.AggMin,
	"min":          domain.AggMin,
	"max_value":    domain.AggMax,
	"max":          domain.AggMax,
	"avg_value":    domain.AggAvg,
	"avg":          domain.AggAvg,
}

func mapAggregation(agg string) domain.AggregationType {
	if mapped, ok := AggregationMap[agg]; ok {
		return mapped
	}
	// Default to "last" when no aggregation specified - gives single value with timestamp
	return domain.AggLast
}

func translateFilters(filters []Filter) []domain.MetricFilter {
	result := make([]domain.MetricFilter, len(filters))
	for i, f := range filters {
		result[i] = domain.MetricFilter{
			Field: mapField(f.Field),
			Op:    mapOp(f.Op),
			Value: f.Value,
		}
	}
	return result
}

func mapField(field string) domain.MetricField {
	switch field {
	case "value":
		return domain.FieldValue
	case "state":
		return domain.FieldState
	case "timestamp":
		return domain.FieldTimestamp
	default:
		return domain.FieldValue
	}
}

func mapOp(op string) domain.OperationType {
	switch op {
	case "=", "==":
		return domain.OpEquals
	case "!=":
		return domain.OpNotEquals
	case ">":
		return domain.OpGreaterThan
	case "<":
		return domain.OpLessThan
	default:
		return domain.OpEquals
	}
}
