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
