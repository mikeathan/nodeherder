package alerts

import model "node-herder/models/integrations"

// Signals describes the severe-weather-alert status and ranked severity/level signals exposed
// to automations.
func (Adapter) Signals() []model.SignalDescriptor {
	rank := func(value int) *int { return &value }
	return []model.SignalDescriptor{
		{
			ID: "status", Label: "Alert status", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{
				{Value: string(model.AlertStatusActive), Label: "Active"},
				{Value: string(model.AlertStatusNone), Label: "None"},
			},
		},
		{ID: "warning_count", Label: "Active warning count", Kind: model.SignalKindNumber},
		{
			ID: "highest_severity", Label: "Highest alert severity", Kind: model.SignalKindEnum, Ordered: true,
			Options: []model.SignalOption{
				{Value: "none", Label: "None", Rank: rank(0)},
				{Value: string(model.AlertSeverityMinor), Label: "Minor", Rank: rank(1)},
				{Value: string(model.AlertSeverityModerate), Label: "Moderate", Rank: rank(2)},
				{Value: string(model.AlertSeveritySevere), Label: "Severe", Rank: rank(3)},
				{Value: string(model.AlertSeverityExtreme), Label: "Extreme", Rank: rank(4)},
				{Value: string(model.AlertSeverityUnknown), Label: "Unknown"},
			},
		},
		{
			ID: "highest_level", Label: "Highest alert level", Kind: model.SignalKindEnum, Ordered: true,
			Options: []model.SignalOption{
				{Value: "none", Label: "None", Rank: rank(0)},
				{Value: string(model.AlertLevelYellow), Label: "Yellow", Rank: rank(1)},
				{Value: string(model.AlertLevelAmber), Label: "Amber", Rank: rank(2)},
				{Value: string(model.AlertLevelRed), Label: "Red", Rank: rank(3)},
				{Value: string(model.AlertLevelUnknown), Label: "Unknown"},
			},
		},
	}
}

// ReadSignal extracts one declared scalar from a validated projected alert snapshot. When no
// warnings are active the highest severity/level is explicitly "none"; unknown warning values
// remain "unknown" and never rank as a lower severity.
func (Adapter) ReadSignal(resource model.Resource, signal string) (model.SignalValue, bool, error) {
	alerts, err := decodeAlerts(resource)
	if err != nil {
		return model.SignalValue{}, false, err
	}
	switch signal {
	case "status":
		value, ok := model.EnumSignal(string(alerts.Status))
		return value, ok, nil
	case "warning_count":
		count := float64(len(alerts.Warnings))
		value, ok := model.NumberSignal(&count)
		return value, ok, nil
	case "highest_severity":
		value := "none"
		if len(alerts.Warnings) > 0 {
			value = highestSeverity(alerts.Warnings)
		}
		typed, ok := model.EnumSignal(value)
		return typed, ok, nil
	case "highest_level":
		value := "none"
		if len(alerts.Warnings) > 0 {
			value = highestLevel(alerts.Warnings)
		}
		typed, ok := model.EnumSignal(value)
		return typed, ok, nil
	default:
		return model.SignalValue{}, false, model.Fail("unknown_signal", "This integration signal is not supported.")
	}
}

func highestSeverity(warnings []model.WeatherWarning) string {
	bestRank := 0
	best := ""
	sawUnknown := false
	for _, warning := range warnings {
		rank := severityRank(warning.Severity)
		if rank == 0 {
			sawUnknown = true
			continue
		}
		if rank > bestRank {
			bestRank = rank
			best = string(warning.Severity)
		}
	}
	if best != "" {
		return best
	}
	if sawUnknown {
		return string(model.AlertSeverityUnknown)
	}
	return "none"
}

func severityRank(value model.AlertSeverity) int {
	switch value {
	case model.AlertSeverityMinor:
		return 1
	case model.AlertSeverityModerate:
		return 2
	case model.AlertSeveritySevere:
		return 3
	case model.AlertSeverityExtreme:
		return 4
	default:
		return 0
	}
}

func highestLevel(warnings []model.WeatherWarning) string {
	bestRank := 0
	best := ""
	sawUnknown := false
	for _, warning := range warnings {
		rank := levelRank(warning.Level)
		if rank == 0 {
			sawUnknown = true
			continue
		}
		if rank > bestRank {
			bestRank = rank
			best = string(warning.Level)
		}
	}
	if best != "" {
		return best
	}
	if sawUnknown {
		return string(model.AlertLevelUnknown)
	}
	return "none"
}

func levelRank(value model.AlertLevel) int {
	switch value {
	case model.AlertLevelYellow:
		return 1
	case model.AlertLevelAmber:
		return 2
	case model.AlertLevelRed:
		return 3
	default:
		return 0
	}
}
