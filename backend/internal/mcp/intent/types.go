package intent

import "time"

type Intent struct {
	TargetName string   `json:"target_name"`
	Metrics    []string `json:"metrics"`
	TimeScope  string   `json:"time_scope"`
	// From and To are an optional explicit range. When either is set both are
	// required and they override TimeScope. RFC3339 values keep their offset;
	// values without an offset and date-only values are read in the hub timezone.
	From             string   `json:"from,omitempty"`
	To               string   `json:"to,omitempty"`
	Aggregation      string   `json:"aggregation"`
	AggregationValue any      `json:"aggregation_value,omitempty"`
	Filters          []Filter `json:"filters,omitempty"`
}

type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type DeviceContext struct {
	ID      string
	Name    string
	Metrics map[string]MetricInfo
}

type MetricInfo struct {
	Name         string
	Type         string // numeric, binary, enum
	Aggregations []string
}

type TimeRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}
