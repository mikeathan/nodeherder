package hub

import (
	"testing"

	"node-herder/models/settings"
)

func stringPtr(value string) *string { return &value }

func TestParseObservationIdentityRequestLabelPresence(t *testing.T) {
	absent, err := parseObservationIdentityRequest(map[string]interface{}{
		"key": "addr:aa", "decision": "known",
	})
	if err != nil || absent.label != nil {
		t.Fatalf("absent label = %v, err=%v; want nil label", absent.label, err)
	}
	present, err := parseObservationIdentityRequest(map[string]interface{}{
		"key": "addr:aa", "decision": "known", "label": "  Front door  ",
	})
	if err != nil || present.label == nil || *present.label != "Front door" {
		t.Fatalf("present label = %v, err=%v; want trimmed Front door", present.label, err)
	}
	explicitEmpty, err := parseObservationIdentityRequest(map[string]interface{}{
		"key": "addr:aa", "decision": "known", "label": "",
	})
	if err != nil || explicitEmpty.label == nil || *explicitEmpty.label != "" {
		t.Fatalf("explicit empty label = %v, err=%v; want empty non-nil", explicitEmpty.label, err)
	}
	if _, err := parseObservationIdentityRequest(map[string]interface{}{
		"key": "addr:aa", "decision": "known", "label": 42,
	}); err == nil {
		t.Fatal("non-string label was accepted")
	}
}

func TestParseObservationCalibrationValidatesPayload(t *testing.T) {
	valid, err := parseObservationCalibration(map[string]interface{}{
		"txPowerAt1m":      -62.0,
		"pathLossExponent": 2.7,
		"receiverOffsets":  map[string]interface{}{"hall": 2.5},
	})
	if err != nil {
		t.Fatalf("valid payload rejected: %v", err)
	}
	if valid.TxPowerAt1m != -62 || valid.PathLossExponent != 2.7 || valid.ReceiverOffsets["hall"] != 2.5 {
		t.Fatalf("parsed = %+v", valid)
	}

	for _, payload := range []interface{}{
		nil,
		"text",
		map[string]interface{}{"txPowerAt1m": "-62", "pathLossExponent": 2.5},
		map[string]interface{}{"txPowerAt1m": -62},
		map[string]interface{}{"txPowerAt1m": 0.0, "pathLossExponent": 2.5},
		map[string]interface{}{"txPowerAt1m": -62.0, "pathLossExponent": 2.5, "receiverOffsets": []interface{}{}},
		map[string]interface{}{"txPowerAt1m": -62.0, "pathLossExponent": 2.5, "receiverOffsets": map[string]interface{}{"hall": "weak"}},
		map[string]interface{}{"txPowerAt1m": -62.0, "pathLossExponent": 2.5, "receiverOffsets": map[string]interface{}{"hall": 99.0}},
	} {
		if _, err := parseObservationCalibration(payload); err == nil {
			t.Fatalf("payload %#v was accepted", payload)
		}
	}
}

func TestResolveObservationLabelPreservesExistingLabel(t *testing.T) {
	existing := &settings.ObservationIdentity{Decision: settings.DecisionKnown, Label: "Saved name"}
	if got := resolveObservationLabel(nil, existing); got != "Saved name" {
		t.Fatalf("triage-only update label = %q, want Saved name", got)
	}
	if got := resolveObservationLabel(stringPtr("New name"), existing); got != "New name" {
		t.Fatalf("explicit rename = %q, want New name", got)
	}
	if got := resolveObservationLabel(stringPtr(""), existing); got != "" {
		t.Fatalf("explicit empty label = %q, want cleared", got)
	}
	if got := resolveObservationLabel(nil, nil); got != "" {
		t.Fatalf("new identity without label = %q, want empty", got)
	}
}
