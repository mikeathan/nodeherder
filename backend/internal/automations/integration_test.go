package automations

import (
	"math"
	"testing"

	model "node-herder/models/integrations"
	"node-herder/utils"
)

type integrationTestSignals struct {
	descriptors map[string][]model.SignalDescriptor
	values      map[string]map[string]model.SignalValue
	resources   map[string]map[string]model.SignalValue
}

func (s *integrationTestSignals) SignalDescriptors(instanceID string) ([]model.SignalDescriptor, error) {
	descriptors, ok := s.descriptors[instanceID]
	if !ok {
		return nil, model.Fail("not_found", "Integration not found.")
	}
	return descriptors, nil
}

func (s *integrationTestSignals) ReadSignal(instanceID, signal string) (model.SignalValue, bool, error) {
	values, ok := s.values[instanceID]
	if !ok {
		return model.SignalValue{}, false, model.Fail("not_found", "Integration not found.")
	}
	value, present := values[signal]
	if !present {
		return model.SignalValue{}, false, nil
	}
	return cloneSignalValue(value), true, nil
}

func (s *integrationTestSignals) ReadResourceSignal(instanceID string, resource model.Resource, signal string) (model.SignalValue, bool, error) {
	if _, known := s.descriptors[instanceID]; !known {
		return model.SignalValue{}, false, model.Fail("not_found", "Integration not found.")
	}
	values, ok := s.resources[resource.ResourceID]
	if !ok {
		return model.SignalValue{}, false, model.Fail("stale", "The integration data is not fresh.")
	}
	value, present := values[signal]
	if !present {
		return model.SignalValue{}, false, nil
	}
	return cloneSignalValue(value), true, nil
}

func integrationNumber(value float64) model.SignalValue {
	return model.SignalValue{Kind: model.SignalKindNumber, Number: &value}
}

func integrationEnum(value string) model.SignalValue {
	return model.SignalValue{Kind: model.SignalKindEnum, Text: value}
}

func integrationTestDescriptors() map[string][]model.SignalDescriptor {
	rank := func(value int) *int { return &value }
	return map[string][]model.SignalDescriptor{
		"inst-air": {{
			ID: "category", Label: "Air quality category", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{
				{Value: "good", Label: "Good"},
				{Value: "poor", Label: "Poor"},
			},
		}, {
			ID: "index", Label: "Air quality index", Kind: model.SignalKindNumber, Unit: "AQI",
		}, {
			ID: "warning", Label: "Alert severity", Kind: model.SignalKindEnum, Ordered: true,
			Options: []model.SignalOption{
				{Value: "none", Label: "None", Rank: rank(0)},
				{Value: "minor", Label: "Minor", Rank: rank(1)},
				{Value: "severe", Label: "Severe", Rank: rank(3)},
				{Value: "unknown", Label: "Unknown"},
			},
		}},
		"inst-temp": {{
			ID: "temperature", Label: "Current temperature", Kind: model.SignalKindNumber, Unit: "°C",
		}},
	}
}

func integrationTestResource(id string) model.Resource {
	resource, err := model.NewResource(map[string]any{
		"contract_version": "test_signals/v1", "resource_id": id, "revision": 1,
	})
	if err != nil {
		panic(err)
	}
	return resource
}

func TestIntegrationTriggerFieldAndAffectedByValidation(t *testing.T) {
	trigger := NewIntegrationTrigger("inst-air", "category")
	bad := *trigger
	bad.Name = "wrong"
	if err := validateIntegrationTriggerFields(&bad); err == nil {
		t.Fatal("mismatched composite name accepted")
	}
	for _, pair := range [][2]string{{"", "category"}, {"inst air", "category"}, {"inst/air", "category"}, {"inst", "bad:signal"}} {
		if err := validateIntegrationTriggerFields(NewIntegrationTrigger(pair[0], pair[1])); err == nil {
			t.Fatalf("invalid token pair %q accepted", pair)
		}
	}
	if trigger.AffectedBy(NewRunContext(NewDeviceContext(), nil, false), map[string]interface{}{"category": "poor"}) {
		t.Fatal("integration trigger selected by device payload")
	}
}

func TestIntegrationSignalComparisonAndFormatting(t *testing.T) {
	descriptors := integrationTestDescriptors()["inst-air"]
	var category, index, warning model.SignalDescriptor
	for _, descriptor := range descriptors {
		switch descriptor.ID {
		case "category":
			category = descriptor
		case "index":
			index = descriptor
		case "warning":
			warning = descriptor
		}
	}
	if err := validateIntegrationConditionDefinition(index, utils.GreaterThanEqual, 80.0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		value   model.SignalValue
		target  any
		op      utils.EqualityOperator
		desc    model.SignalDescriptor
		want    bool
		wantErr bool
	}{
		{"numeric equal", integrationNumber(80), 80.0, utils.Equals, index, true, false},
		{"numeric less", integrationNumber(79.5), 80.0, utils.LessThan, index, true, false},
		{"numeric at least false", integrationNumber(79.5), 80.0, utils.GreaterThanEqual, index, false, false},
		{"enum equality", integrationEnum("poor"), "poor", utils.Equals, category, true, false},
		{"enum equality false", integrationEnum("good"), "poor", utils.Equals, category, false, false},
		{"unordered enum ordered rejected", integrationEnum("poor"), "good", utils.GreaterThan, category, false, true},
		{"ordered enum greater", integrationEnum("severe"), "minor", utils.GreaterThan, warning, true, false},
		{"ordered enum at least equal", integrationEnum("minor"), "minor", utils.GreaterThanEqual, warning, true, false},
		{"ordered enum below", integrationEnum("minor"), "severe", utils.GreaterThanEqual, warning, false, false},
		{"unranked enum ordered rejected", integrationEnum("unknown"), "minor", utils.GreaterThanEqual, warning, false, true},
		{"wrong kind", integrationNumber(1), 1.0, utils.Equals, category, false, true},
		{"non-finite target", integrationNumber(1), math.NaN(), utils.Equals, index, false, true},
		{"unsupported operator", integrationNumber(1), 1.0, "!=", index, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compareIntegrationSignal(tc.desc, tc.value, tc.op, tc.target)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("compare = %v, %v; want %v, err=%v", got, err, tc.want, tc.wantErr)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		value   model.SignalValue
		desc    model.SignalDescriptor
		want    string
		wantErr bool
	}{
		{"number with unit", integrationNumber(12.5), model.SignalDescriptor{Kind: model.SignalKindNumber, Unit: "°C"}, "12.5°C", false},
		{"number with spaced unit", integrationNumber(72), model.SignalDescriptor{Kind: model.SignalKindNumber, Unit: "km/h"}, "72 km/h", false},
		{"enum label", integrationEnum("poor"), category, "Poor", false},
		{"wrong kind", integrationEnum("poor"), index, "", true},
		{"unknown option", integrationEnum("missing"), category, "", true},
	} {
		got, err := formatIntegrationSignal(tc.desc, tc.value)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("%s: format = %q, %v; want %q err=%v", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestNotifyTemplateParsingRenderingAndLimits(t *testing.T) {
	for _, template := range []string{
		"plain text", "Air is poor", "100% {ok}", "Use {{name}} literally", "before {{oops}} after",
	} {
		placeholders, err := parseNotifyTemplate(template)
		if err != nil || len(placeholders) != 0 {
			t.Fatalf("plain template %q = %+v, %v", template, placeholders, err)
		}
	}
	valid := "Air {{integration:inst-air:category}} ({{integration:inst-air:index}})"
	placeholders, err := parseNotifyTemplate("prefix " + valid)
	if err != nil || len(placeholders) != 2 || placeholders[0].instanceID != "inst-air" || placeholders[0].signal != "category" {
		t.Fatalf("valid template = %+v, %v", placeholders, err)
	}
	for _, template := range []string{
		"{{integration:inst-air:category",
		"{{integration::category}}",
		"{{integration:inst-air:}}",
		"{{integration:inst-air:category:extra}}",
		"{{integration:bad/id:category}}",
	} {
		if _, err := parseNotifyTemplate(template); err == nil {
			t.Fatalf("malformed template %q accepted", template)
		}
	}
	source := &integrationTestSignals{
		descriptors: integrationTestDescriptors(),
		values: map[string]map[string]model.SignalValue{
			"inst-air": {"category": integrationEnum("poor"), "index": integrationNumber(72)},
		},
		resources: map[string]map[string]model.SignalValue{
			"r1": {"category": integrationEnum("poor"), "index": integrationNumber(72)},
		},
	}
	ctx := newRunContext(NewDeviceContext(), nil, false, source, nil)
	rendered, err := renderNotifyTemplate("Air is {{integration:inst-air:category}} with AQI {{integration:inst-air:index}}", ctx)
	if err != nil || rendered != "Air is Poor with AQI 72 AQI" {
		t.Fatalf("rendered = %q, %v", rendered, err)
	}
	// The triggering publication overlay wins over a changed live value.
	source.resources["r1"]["category"] = integrationEnum("good")
	overlayCtx := newRunContext(NewDeviceContext(), nil, false, source, map[string]model.Resource{"inst-air": integrationTestResource("r1")})
	rendered, err = renderNotifyTemplate("Air is {{integration:inst-air:category}}", overlayCtx)
	if err != nil || rendered != "Air is Good" {
		t.Fatalf("overlay render = %q, %v", rendered, err)
	}
	delete(source.values["inst-air"], "category")
	if _, err = renderNotifyTemplate("Air is {{integration:inst-air:category}}", ctx); err == nil {
		t.Fatal("unavailable value rendered")
	}
	if _, err = renderNotifyTemplate("Air is {{integration:inst-air:category}}", NewRunContext(NewDeviceContext(), nil, false)); err == nil {
		t.Fatal("context without integration source rendered")
	}

}

func TestValidateAutomationIntegrations(t *testing.T) {
	source := &integrationTestSignals{descriptors: integrationTestDescriptors()}
	device := NewDevice("host-1")
	device.Enabled = true
	trigger := NewIntegrationTrigger("inst-air", "category")
	trigger.Conditions = []Condition{&IntegrationCondition{
		BaseCondition: *NewBaseCondition(IntegrationConditionType, utils.Equals), InstanceID: "inst-air", Signal: "category", Value: "poor",
	}}
	notify := NewNotifyAction()
	notify.Message = "Air is {{integration:inst-air:category}}"
	trigger.Actions = []MqttAction{notify}
	if err := device.AddTrigger(trigger); err != nil {
		t.Fatal(err)
	}
	if err := validateAutomationIntegrations(device, source); err != nil {
		t.Fatal(err)
	}
	var nilSource IntegrationSignalSource
	if err := validateAutomationIntegrations(device, nilSource); err == nil {
		t.Fatal("integration recipe accepted without signal source")
	}
	plain := NewDevice("host-2")
	plain.Enabled = true
	plainNotify := NewNotifyAction()
	plainNotify.Message = "plain"
	plainTrigger := NewDeviceTrigger("state")
	plainTrigger.Actions = []MqttAction{plainNotify}
	_ = plain.AddTrigger(plainTrigger)
	if err := validateAutomationIntegrations(plain, nilSource); err != nil {
		t.Fatalf("existing plain recipe rejected without source: %v", err)
	}
	unknown := NewDevice("host-3")
	unknownTrigger := NewIntegrationTrigger("inst-air", "missing")
	_ = unknown.AddTrigger(unknownTrigger)
	if err := validateAutomationIntegrations(unknown, source); err == nil {
		t.Fatal("unknown signal accepted")
	}
	badCondition := NewIntegrationTrigger("inst-air", "category")
	badCondition.Conditions = []Condition{&IntegrationCondition{
		BaseCondition: *NewBaseCondition(IntegrationConditionType, utils.GreaterThan), InstanceID: "inst-air", Signal: "category", Value: "poor",
	}}
	badCondDevice := NewDevice("host-4")
	_ = badCondDevice.AddTrigger(badCondition)
	if err := validateAutomationIntegrations(badCondDevice, source); err == nil {
		t.Fatal("unordered enum ordered operator accepted")
	}
	badRef := NewIntegrationTrigger("inst-air", "category")
	badNotify := NewNotifyAction()
	badNotify.Message = "{{integration:inst-missing:temperature}}"
	badRef.Actions = []MqttAction{badNotify}
	badRefDevice := NewDevice("host-5")
	_ = badRefDevice.AddTrigger(badRef)
	if err := validateAutomationIntegrations(badRefDevice, source); err == nil {
		t.Fatal("unknown placeholder reference accepted")
	}
}
