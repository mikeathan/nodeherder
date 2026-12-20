package alerts

import (
	"testing"
	"time"

	model "node-herder/models/integrations"
)

func alertSignalResource(t *testing.T, warnings ...model.WeatherWarning) model.Resource {
	t.Helper()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	status := model.AlertStatusNone
	if len(warnings) > 0 {
		status = model.AlertStatusActive
	}
	alerts := model.WeatherAlerts{
		ContractVersion: model.WeatherAlertsCapability,
		InstanceID:      "instance",
		ResourceID:      "resource",
		Revision:        1,
		Status:          status,
		Warnings:        warnings,
		Attribution:     "Synthetic warnings",
		CapturedAt:      now,
		LastCheckedAt:   now,
		EvaluatedAt:     now,
		Freshness:       model.AlertFreshnessFresh,
	}
	resource, err := model.NewResource(alerts)
	if err != nil {
		t.Fatal(err)
	}
	return resource
}

func warning(id string, severity model.AlertSeverity, level model.AlertLevel) model.WeatherWarning {
	now := time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)
	return model.WeatherWarning{
		WarningID: id, Severity: severity, Level: level, Type: "Wind", Headline: "Synthetic warning",
		ValidFrom: now, ValidTo: now.Add(6 * time.Hour),
	}
}

func TestAlertSignalsReadStatusRankedSeverityAndUnknowns(t *testing.T) {
	descriptors := (Adapter{}).Signals()
	if len(descriptors) != 4 {
		t.Fatalf("descriptor count = %d", len(descriptors))
	}
	ranked := map[string]model.SignalDescriptor{}
	for _, descriptor := range descriptors {
		ranked[descriptor.ID] = descriptor
	}
	if !ranked["highest_severity"].Ordered || !ranked["highest_level"].Ordered {
		t.Fatal("ranked descriptors not marked ordered")
	}
	unknownOptionFound := false
	for _, option := range ranked["highest_severity"].Options {
		if option.Value == string(model.AlertSeverityUnknown) && option.Rank == nil {
			unknownOptionFound = true
		}
	}
	if !unknownOptionFound {
		t.Fatal("unknown severity must be unranked")
	}

	empty := alertSignalResource(t)
	status, ok, err := (Adapter{}).ReadSignal(empty, "status")
	if err != nil || !ok || status.Text != string(model.AlertStatusNone) {
		t.Fatal("empty status", status, err)
	}
	severity, ok, err := (Adapter{}).ReadSignal(empty, "highest_severity")
	if err != nil || !ok || severity.Text != "none" {
		t.Fatal("empty highest severity", severity, err)
	}
	count, ok, err := (Adapter{}).ReadSignal(empty, "warning_count")
	if err != nil || !ok || count.Number == nil || *count.Number != 0 {
		t.Fatal("empty warning count", count, err)
	}

	active := alertSignalResource(t,
		warning("w1", model.AlertSeveritySevere, model.AlertLevelAmber),
		warning("w2", model.AlertSeverityUnknown, model.AlertLevelUnknown),
	)
	severity, ok, err = (Adapter{}).ReadSignal(active, "highest_severity")
	if err != nil || !ok || severity.Text != string(model.AlertSeveritySevere) {
		t.Fatal("known warning lost to unknown", severity, err)
	}
	level, ok, err := (Adapter{}).ReadSignal(active, "highest_level")
	if err != nil || !ok || level.Text != string(model.AlertLevelAmber) {
		t.Fatal("known level lost to unknown", level, err)
	}
	count, ok, err = (Adapter{}).ReadSignal(active, "warning_count")
	if err != nil || !ok || count.Number == nil || *count.Number != 2 {
		t.Fatal("active warning count", count, err)
	}

	onlyUnknown := alertSignalResource(t, warning("w3", model.AlertSeverityUnknown, model.AlertLevelUnknown))
	severity, ok, err = (Adapter{}).ReadSignal(onlyUnknown, "highest_severity")
	if err != nil || !ok || severity.Text != string(model.AlertSeverityUnknown) {
		t.Fatal("unknown-only severity", severity, err)
	}
	level, ok, err = (Adapter{}).ReadSignal(onlyUnknown, "highest_level")
	if err != nil || !ok || level.Text != string(model.AlertLevelUnknown) {
		t.Fatal("unknown-only level", level, err)
	}
	if _, _, err := (Adapter{}).ReadSignal(empty, "other"); err == nil {
		t.Fatal("unknown signal accepted")
	}
}
