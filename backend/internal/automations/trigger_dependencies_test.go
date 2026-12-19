package automations

import (
	"testing"

	"node-herder/utils"
)

func TestDeviceInputsIncludesConditionsAndConservativeFallback(t *testing.T) {
	trigger := NewDeviceTrigger("presence")
	trigger.Conditions = []Condition{&ExposeCondition{Name: "illuminance"}, &TimeCondition{}}
	inputs := newTriggerDependencies(TriggerList{trigger})
	for _, property := range []string{"presence", "illuminance"} {
		if !inputs.accepts(map[string]interface{}{property: 1}) {
			t.Fatalf("missing dependency %s", property)
		}
	}
	if inputs.accepts(map[string]interface{}{"linkquality": 134}) {
		t.Fatal("unrelated noise routed")
	}
	trigger.Conditions = append(trigger.Conditions, &BaseCondition{})
	if !newTriggerDependencies(TriggerList{trigger}).accepts(map[string]interface{}{"custom": 1}) {
		t.Fatal("unknown condition must fall back")
	}
	if !newTriggerDependencies(TriggerList{&BaseTrigger{Name: "custom"}}).accepts(map[string]interface{}{"other": 1}) {
		t.Fatal("custom trigger must fall back")
	}
	var unconfigured *triggerDependencies
	if !unconfigured.accepts(nil) {
		t.Fatal("unconfigured instance lost conservative behavior")
	}
}

func BenchmarkDeviceInputsUnrelated(b *testing.B) {
	triggers := make(TriggerList, 100)
	for i := range triggers {
		triggers[i] = NewDeviceTrigger("presence")
	}
	inputs := newTriggerDependencies(triggers)
	noise := map[string]interface{}{"linkquality": 138}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if inputs.accepts(noise) {
			b.Fatal("noise selected")
		}
	}
}

func TestIntegrationTriggerNotSelectedByDeviceDependencyIndex(t *testing.T) {
	trigger := NewIntegrationTrigger("inst-air", "category")
	trigger.Conditions = []Condition{&IntegrationCondition{
		BaseCondition: BaseCondition{EqualityOperator: utils.Equals}, InstanceID: "inst-air", Signal: "category", Value: "poor",
	}}
	dependencies := newTriggerDependencies(TriggerList{trigger})
	if dependencies.accepts(map[string]interface{}{"inst-air/category": "poor"}) {
		t.Fatal("integration trigger name entered device dependency index")
	}
	if trigger.AffectedBy(NewRunContext(NewDeviceContext(), nil, false), map[string]interface{}{"category": "poor"}) {
		t.Fatal("integration trigger AffectedBy returned true")
	}
	if trigger.GetType() != IntegrationTriggerType || (&IntegrationCondition{}).GetType() != IntegrationConditionType {
		t.Fatal("integration types not registered as expected")
	}
}

func TestDeviceTriggerWithIntegrationConditionKeepsDeviceIndexNarrow(t *testing.T) {
	trigger := NewDeviceTrigger("presence")
	trigger.Conditions = []Condition{&IntegrationCondition{InstanceID: "inst-air", Signal: "category"}}
	inputs := newTriggerDependencies(TriggerList{trigger})
	if inputs.fallback {
		t.Fatal("integration condition forced conservative fallback")
	}
	if !inputs.accepts(map[string]interface{}{"presence": true}) {
		t.Fatal("primary device property was not indexed")
	}
	if inputs.accepts(map[string]interface{}{"category": "poor", "inst-air/category": "poor"}) {
		t.Fatal("integration signal value selected a device trigger")
	}
}
