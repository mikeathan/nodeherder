package domain

import (
	"context"
	"errors"
	"fmt"
	"node-herder/utils"
	"time"
)

// ScanGuard lets bounded consumers stop a repository scan without changing legacy collectors.
type ScanGuard interface{ CheckScan() error }

// HistoryBudget is owned by one synchronous query, shared by its collectors.
type HistoryBudget struct {
	Context   context.Context
	Remaining int
}

// ErrHistoryScanBudget marks a bounded scan that stopped because it ran out of rows, not
// because storage failed. Callers may return the collected partial series instead of an error.
var ErrHistoryScanBudget = errors.New("history scan budget exceeded")

func (b *HistoryBudget) CheckScan() error {
	if err := b.Context.Err(); err != nil {
		return err
	}
	b.Remaining--
	if b.Remaining < 0 {
		return fmt.Errorf("%w; narrow the range", ErrHistoryScanBudget)
	}
	return nil
}

type HistoryPoint struct {
	Timestamp int64 `json:"timestamp"`
	Value     any   `json:"value"`
	// Min, Max, Last and Count are present only for aggregated (rollup) points. Raw
	// samples keep the historical {timestamp, value} shape. Last is the newest sample in
	// the bucket, needed for cumulative counters whose mean is meaningless.
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
	Last  *float64 `json:"last,omitempty"`
	Count uint64   `json:"count,omitempty"`
}

// HistoryResult retains repeated reports; it does not merge event values.
type HistoryResult struct {
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	From       int64          `json:"from"`
	To         int64          `json:"to"`
	Data       []HistoryPoint `json:"data"`
	Partial    bool           `json:"partial"`
	Resolution string         `json:"resolution,omitempty"`
	Limit      int            `json:"-"`
	Budget     *HistoryBudget `json:"-"`
}

func (h *HistoryResult) GetType() string { return h.Type }
func (h *HistoryResult) Size() int       { return len(h.Data) }
func (h *HistoryResult) Flush()          {}
func (h *HistoryResult) CheckScan() error {
	if h.Budget == nil {
		return nil
	}
	return h.Budget.CheckScan()
}

// RollupResult collects persisted numeric buckets for one expose. Each point carries the
// bucket mean as Value plus the bucket's true Min/Max, newest Last and contributing sample
// Count, so charts and exports never treat the mean as a single measured sample.
type RollupResult struct {
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	From       int64          `json:"from"`
	To         int64          `json:"to"`
	Data       []HistoryPoint `json:"data"`
	Partial    bool           `json:"partial"`
	Resolution string         `json:"resolution"`
	Limit      int            `json:"-"`
	Budget     *HistoryBudget `json:"-"`
}

// GetType reports the aggregate's numeric series type.
func (r *RollupResult) GetType() string { return r.Type }

// Size reports the number of buckets collected so far.
func (r *RollupResult) Size() int { return len(r.Data) }

// Flush is a no-op; rollup buckets are complete when decoded.
func (r *RollupResult) Flush() {}

// CheckScan shares the query's scan budget.
func (r *RollupResult) CheckScan() error {
	if r.Budget == nil {
		return nil
	}
	return r.Budget.CheckScan()
}

// Collect decodes one stored bucket. Empty or corrupt buckets return an error so a
// missing reading cannot silently become a zero.
func (r *RollupResult) Collect(at time.Time, raw []byte) error {
	if r.Limit > 0 && len(r.Data) >= r.Limit {
		r.Partial = true
		return nil
	}
	value, err := DecodeRollupValue(r.Resolution, raw)
	if err != nil {
		return err
	}
	mean := float32(value.Mean())
	min, max, last := value.Min, value.Max, value.Last
	r.Data = append(r.Data, HistoryPoint{
		Timestamp: at.UnixMilli(),
		Value:     mean,
		Min:       &min,
		Max:       &max,
		Last:      &last,
		Count:     value.Count,
	})
	return nil
}

func (h *HistoryResult) Collect(at time.Time, raw []byte) error {
	if len(h.Data) >= h.Limit {
		h.Partial = true
		return nil
	}
	value, err := decodeHistoryValue(h.Type, raw)
	if err != nil {
		return err
	}
	h.Data = append(h.Data, HistoryPoint{Timestamp: at.UnixMilli(), Value: value})
	return nil
}

func decodeHistoryValue(kind string, raw []byte) (any, error) {
	decoded, err := DecodeMetricValue(kind, raw)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "numeric":
		value, ok := utils.ConvertToFloat64(decoded)
		if !ok {
			return nil, fmt.Errorf("numeric history value decoded as %T", decoded)
		}
		return float32(value), nil
	case "binary":
		value, ok := utils.ConvertToBool(decoded)
		if !ok {
			return nil, fmt.Errorf("binary history value decoded as %T", decoded)
		}
		return value, nil
	case "enum":
		value, ok := decoded.(string)
		if !ok {
			return nil, fmt.Errorf("enum history value decoded as %T", decoded)
		}
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported history type %q", kind)
	}
}
