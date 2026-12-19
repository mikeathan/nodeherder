package automations

import (
	"context"
	"errors"
	"strings"
	"testing"

	model "node-herder/models/integrations"
)

func TestNotifyActionConfigureValidation(t *testing.T) {
	cases := []struct {
		name   string
		action *NotifyAction
		valid  bool
	}{
		{"valid", &NotifyAction{Title: "Lamp", Message: "on", Priority: 4}, true},
		{"empty title allowed", &NotifyAction{Message: "on"}, true},
		{"priority zero means default", &NotifyAction{Message: "on", Priority: 0}, true},
		{"empty message", &NotifyAction{Title: "x"}, false},
		{"blank message", &NotifyAction{Message: "   "}, false},
		{"message too long", &NotifyAction{Message: strings.Repeat("x", MaxNotifyMessageRunes+1)}, false},
		{"title too long", &NotifyAction{Title: strings.Repeat("x", MaxNotifyTitleRunes+1), Message: "on"}, false},
		{"priority too high", &NotifyAction{Message: "on", Priority: 6}, false},
		{"priority negative", &NotifyAction{Message: "on", Priority: -1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Configure must not need a registrar/MQTT client: nils prove
			// notifications are not device-bound.
			err := tc.action.Configure(nil, nil)
			if tc.valid && err != nil {
				t.Fatalf("Configure() = %v, want valid", err)
			}
			if !tc.valid && err == nil {
				t.Fatal("Configure() accepted invalid notify action")
			}
		})
	}
}

func TestNotifyActionExecuteUnboundFailsLoudly(t *testing.T) {
	action := NewNotifyAction()
	action.Message = "Dinner is ready"
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	err := action.Execute(ctx)
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("unbound Execute err = %v, want a loud not-configured failure", err)
	}
}

func TestNotifyActionExecuteBoundSendsDefaults(t *testing.T) {
	action := NewNotifyAction()
	action.Message = "Dinner is ready"
	var got Notification
	action.BindNotifier(func(ctx context.Context, n Notification) error {
		got = n
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			t.Error("sender context must carry the bounded deadline")
		}
		return nil
	})
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	if err := action.Execute(ctx); err != nil {
		t.Fatal(err)
	}
	if got.Title != defaultNotifyTitle || got.Body != "Dinner is ready" || got.Priority != defaultNotifyPriority {
		t.Fatalf("sent notification = %+v, want defaults applied", got)
	}
}

func TestNotifyActionSenderFailurePropagates(t *testing.T) {
	action := NewNotifyAction()
	action.Message = "body"
	sentinel := errors.New("provider down")
	action.BindNotifier(func(ctx context.Context, n Notification) error { return sentinel })
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	if err := action.Execute(ctx); !errors.Is(err, sentinel) {
		t.Fatalf("Execute err = %v, want wrapped sender failure", err)
	}
}

func TestBindNotifierReachesNotifyActionsInTriggers(t *testing.T) {
	calls := 0
	sender := func(ctx context.Context, n Notification) error { calls++; return nil }

	notify := NewNotifyAction()
	notify.Message = "hello"
	device := NewDevice("host-1")
	trigger := NewDeviceTrigger("state")
	trigger.Actions = []MqttAction{notify}
	if err := device.AddTrigger(trigger); err != nil {
		t.Fatal(err)
	}

	bindNotifier(device, sender)
	ctx := NewRunContext(NewDeviceContext(), nil, true)
	if err := notify.Execute(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("sender calls = %d, want 1 after bindNotifier", calls)
	}
}

func TestNotifyActionJSONRoundTrip(t *testing.T) {
	payload := `{"id":"dev1","type":"device","friendlyname":"Lamp","description":"","enabled":true,` +
		`"triggers":[{"type":"deviceTrigger","name":"state","conditions":[],"actions":[{"type":"notify","title":"Hi","message":"There","priority":4}]}],"schedules":[]}`
	device, err := CreateFromPayload([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	actions := device.Triggers[0].GetActions()
	if len(actions) != 1 {
		t.Fatalf("actions = %d, want 1", len(actions))
	}
	notify, ok := actions[0].(*NotifyAction)
	if !ok {
		t.Fatalf("action type = %T, want *NotifyAction", actions[0])
	}
	if notify.Title != "Hi" || notify.Message != "There" || notify.Priority != 4 {
		t.Fatalf("decoded notify action = %+v", notify)
	}
	if notify.GetType() != NotifyActionType {
		t.Fatalf("GetType() = %q, want %q", notify.GetType(), NotifyActionType)
	}
}

func TestNotifyActionIntegrationTemplateExecution(t *testing.T) {
	// The template parser/renderer lives in integration.go; this action test covers
	// Configure/Execute fail-closed behavior through the public notification sender boundary.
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

	got := Notification{}
	action := NewNotifyAction()
	action.Title = "Air check"
	action.Message = "Air is {{integration:inst-air:category}}"
	if err := action.Configure(nil, nil); err != nil {
		t.Fatalf("Configure valid template: %v", err)
	}
	action.BindNotifier(func(context.Context, Notification) error { return nil })
	action.BindNotifier(func(_ context.Context, notification Notification) error {
		got = notification
		return nil
	})
	delete(source.values["inst-air"], "category")
	if err := action.Execute(ctx); err == nil {
		t.Fatal("Execute rendered unavailable value")
	}
	source.values["inst-air"]["category"] = integrationEnum("poor")
	if err := action.Execute(ctx); err != nil {
		t.Fatal(err)
	}
	if got.Title != "Air check" || got.Body != "Air is Poor" {
		t.Fatalf("notification = %+v", got)
	}
	// Rendered length limits reject without calling the sender.
	sent := 0
	action.BindNotifier(func(context.Context, Notification) error { sent++; return nil })
	long := NewNotifyAction()
	long.Title = "x"
	long.Message = strings.Repeat("{{integration:inst-temp:temperature}} ", 80)
	source.values["inst-temp"] = map[string]model.SignalValue{"temperature": integrationNumber(123456789.123)}
	long.BindNotifier(func(context.Context, Notification) error { sent++; return nil })
	if err := long.Execute(ctx); err == nil {
		t.Fatal("overlong rendered message accepted")
	}
	if sent != 0 {
		t.Fatal("failed render still sent a notification")
	}
	bad := NewNotifyAction()
	bad.Message = "broken {{integration:inst-air:category"
	if err := bad.Configure(nil, nil); err == nil {
		t.Fatal("malformed placeholder accepted at Configure")
	}
	literal := NewNotifyAction()
	literal.Message = "Use {{name}} and {{other}} literally"
	if err := literal.Configure(nil, nil); err != nil {
		t.Fatalf("literal braces rejected at Configure: %v", err)
	}
}
