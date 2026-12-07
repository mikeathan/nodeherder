package query

import (
	"node-herder/internal/metrics/domain"
	"node-herder/utils"
)

func MatchesFilters(raw []byte, filters []domain.MetricFilter, exposeType string) bool {
	if len(filters) == 0 {
		return true
	}
	decoded, err := domain.DecodeMetricValue(exposeType, raw)
	if err != nil {
		return false
	}
	switch exposeType {
	case "numeric":
		value, ok := utils.ConvertToFloat64(decoded)
		if !ok {
			return false
		}
		return matchNumericFilters(value, filters)

	case "binary":
		value, ok := utils.ConvertToBool(decoded)
		if !ok {
			return false
		}
		return matchBoolFilters(value, filters)

	case "enum":
		value, ok := decoded.(string)
		if !ok {
			return false
		}
		return matchStringFilters(value, filters)

	default:
		// Unknown expose type
		return false
	}
}

func matchNumericFilters(v float64, filters []domain.MetricFilter) bool {
	for _, f := range filters {
		fv, ok := f.Value.(float64)
		if !ok {
			return false
		}

		switch f.Op {
		case domain.OpGreaterThan:
			if v <= fv {
				return false
			}
		case domain.OpLessThan:
			if v >= fv {
				return false
			}
		case domain.OpEquals:
			if v != fv {
				return false
			}
		case domain.OpNotEquals:
			if v == fv {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func matchStringFilters(v string, filters []domain.MetricFilter) bool {
	for _, f := range filters {
		fv, ok := f.Value.(string)
		if !ok {
			return false
		}

		switch f.Op {
		case domain.OpEquals:
			if v != fv {
				return false
			}
		case domain.OpNotEquals:
			if v == fv {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func matchBoolFilters(v bool, filters []domain.MetricFilter) bool {
	for _, f := range filters {
		fv, ok := f.Value.(bool)
		if !ok {
			return false
		}

		switch f.Op {
		case domain.OpEquals:
			if v != fv {
				return false
			}
		case domain.OpNotEquals:
			if v == fv {
				return false
			}
		default:
			return false
		}
	}
	return true
}
