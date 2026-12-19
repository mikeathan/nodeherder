package integrations

import "testing"

func TestSignalValueConstructorsPreserveAbsenceAndOwnership(t *testing.T) {
	if _, ok := NumberSignal(nil); ok {
		t.Fatal("nil number reported available")
	}
	if _, ok := EnumSignal(""); ok {
		t.Fatal("empty enum reported available")
	}
	value := 12.5
	number, ok := NumberSignal(&value)
	if !ok || number.Kind != SignalKindNumber || number.Number == nil || *number.Number != 12.5 {
		t.Fatalf("number signal = %+v, %v", number, ok)
	}
	value = 99
	if *number.Number != 12.5 {
		t.Fatal("number signal retained caller pointer")
	}
	enum, ok := EnumSignal("poor")
	if !ok || enum.Kind != SignalKindEnum || enum.Text != "poor" || enum.Number != nil {
		t.Fatalf("enum signal = %+v, %v", enum, ok)
	}
}

func TestCloneSignalDescriptorsCopiesOptions(t *testing.T) {
	rank := 1
	source := []SignalDescriptor{{
		ID: "status", Label: "Status", Kind: SignalKindEnum, Ordered: true,
		Options: []SignalOption{{Value: "none", Label: "None", Rank: &rank}},
	}}
	cloned := CloneSignalDescriptors(source)
	cloned[0].Label = "Changed"
	cloned[0].Options[0].Value = "changed"
	if source[0].Label != "Status" || source[0].Options[0].Value != "none" {
		t.Fatal("clone mutated source descriptors")
	}
	if len(CloneSignalDescriptors(nil)) != 0 {
		t.Fatal("nil descriptors did not clone to empty slice")
	}
}

func TestEqualSignalValuesRequiresMatchingKindAndPresentValue(t *testing.T) {
	one, _ := NumberSignal(floatPtr(1))
	sameOne, _ := NumberSignal(floatPtr(1))
	two, _ := NumberSignal(floatPtr(2))
	oneText, _ := EnumSignal("1")
	poor, _ := EnumSignal("poor")
	poorAgain, _ := EnumSignal("poor")
	if !EqualSignalValues(one, sameOne) || EqualSignalValues(one, two) || EqualSignalValues(one, oneText) {
		t.Fatal("numeric equality semantics changed")
	}
	if !EqualSignalValues(poor, poorAgain) || EqualSignalValues(poor, one) || EqualSignalValues(SignalValue{}, SignalValue{}) {
		t.Fatal("enum equality semantics changed")
	}
	if EqualSignalValues(SignalValue{Kind: SignalKindNumber}, SignalValue{Kind: SignalKindNumber}) {
		t.Fatal("absent numeric values compared equal")
	}
	if EqualSignalValues(SignalValue{Kind: SignalKindEnum}, SignalValue{Kind: SignalKindEnum}) {
		t.Fatal("absent enum values compared equal")
	}
}

func floatPtr(value float64) *float64 { return &value }
