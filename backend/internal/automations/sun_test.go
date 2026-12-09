package automations

import (
	"fmt"
	"node-herder/internal/mqtt"
	"node-herder/internal/services"
	"node-herder/models/devices"
	"node-herder/utils"
	"testing"
	"time"
)

// recordingAction is a MqttAction fake counting executions/stops, so sun
// trigger semantics can be asserted without MQTT or a registrar.
type recordingAction struct {
	executions int
	stops      int
	err        error
}

func (a *recordingAction) Execute(ctx AutomationContext) error {
	a.executions++
	return a.err
}

func (a *recordingAction) Stop()         { a.stops++ }
func (a *recordingAction) GetID() string { return "" }
func (a *recordingAction) GetType() ActionType {
	return TriggerAction
}
func (a *recordingAction) Configure(registrar services.DeviceRegistrar, client mqtt.MqttClient) error {
	return nil
}

var _ MqttAction = (*recordingAction)(nil)

// TestSolarEventAgainstKnownTimes pins the NOAA calculator to published
// almanac times (tolerance absorbs almanac rounding differences of a
// minute; implementation error beyond a few minutes would fail loudly).
func TestSolarEventAgainstKnownTimes(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	sydney, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		latitude  float64
		longitude float64
		zone      *time.Location
		date      time.Time
		kind      SunEventKind
		wantClock string // "15:04" local wall time
		tolerance time.Duration
	}{
		{"London summer sunrise", 51.5074, -0.1278, london, time.Date(2026, 6, 21, 12, 0, 0, 0, london), SunEventSunrise, "04:43", 3 * time.Minute},
		{"London summer sunset", 51.5074, -0.1278, london, time.Date(2026, 6, 21, 12, 0, 0, 0, london), SunEventSunset, "21:21", 3 * time.Minute},
		{"London winter sunrise", 51.5074, -0.1278, london, time.Date(2026, 12, 21, 12, 0, 0, 0, london), SunEventSunrise, "08:04", 3 * time.Minute},
		{"London winter sunset", 51.5074, -0.1278, london, time.Date(2026, 12, 21, 12, 0, 0, 0, london), SunEventSunset, "15:53", 3 * time.Minute},
		{"London civil dawn solstice", 51.5074, -0.1278, london, time.Date(2026, 6, 21, 12, 0, 0, 0, london), SunEventDawn, "03:58", 5 * time.Minute},
		{"London civil dusk solstice", 51.5074, -0.1278, london, time.Date(2026, 6, 21, 12, 0, 0, 0, london), SunEventDusk, "22:07", 5 * time.Minute},
		{"New York summer sunrise", 40.7128, -74.0060, newYork, time.Date(2026, 6, 21, 12, 0, 0, 0, newYork), SunEventSunrise, "05:25", 4 * time.Minute},
		{"New York summer sunset", 40.7128, -74.0060, newYork, time.Date(2026, 6, 21, 12, 0, 0, 0, newYork), SunEventSunset, "20:30", 4 * time.Minute},
		{"Sydney December sunrise", -33.8688, 151.2093, sydney, time.Date(2026, 12, 21, 12, 0, 0, 0, sydney), SunEventSunrise, "05:41", 5 * time.Minute},
		{"Sydney December sunset", -33.8688, 151.2093, sydney, time.Date(2026, 12, 21, 12, 0, 0, 0, sydney), SunEventSunset, "20:05", 5 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := solarEvent(tc.latitude, tc.longitude, tc.date, tc.zone, tc.kind)
			if !ok {
				t.Fatalf("solarEvent(%s) reported no occurrence, want ~%s", tc.kind, tc.wantClock)
			}
			want, err := time.ParseInLocation("15:04", tc.wantClock, tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			want = time.Date(tc.date.Year(), tc.date.Month(), tc.date.Day(), want.Hour(), want.Minute(), 0, 0, tc.zone)
			if delta := got.Sub(want); delta < -tc.tolerance || delta > tc.tolerance {
				t.Fatalf("%s at %.4f,%.4f = %s local, want %s ±%v", tc.kind, tc.latitude, tc.longitude, got.Format("15:04"), tc.wantClock, tc.tolerance)
			}
		})
	}
}

func TestSolarEventPolarAndTwilightlessDays(t *testing.T) {
	london, _ := time.LoadLocation("Europe/London")
	longyearbyen := 78.2232 // Svalbard: midnight sun / polar night by season.
	june := time.Date(2026, 6, 21, 12, 0, 0, 0, london)
	december := time.Date(2026, 12, 21, 12, 0, 0, 0, london)

	if _, ok := solarEvent(longyearbyen, 15.6267, june, london, SunEventSunset); ok {
		t.Fatal("expected no sunset under the midnight sun")
	}
	if _, ok := solarEvent(longyearbyen, 15.6267, december, london, SunEventSunrise); ok {
		t.Fatal("expected no sunrise during polar night")
	}

	fairbanks := 64.8378 // Summer solstice: sun never reaches −6°, no civil dusk.
	if _, ok := solarEvent(fairbanks, -147.7164, june, london, SunEventDusk); ok {
		t.Fatal("expected no civil dusk when the sun stays above −6°")
	}
	if _, ok := solarEvent(fairbanks, -147.7164, june, london, SunEventSunset); !ok {
		t.Fatal("expected a normal sunset at Fairbanks on the solstice")
	}
	if _, ok := solarEvent(51.5, -0.12, june, london, SunEventKind("bogus")); ok {
		t.Fatal("unknown sun event kind must not produce a time")
	}
}

func TestNextSolarFireSkipsPastAndNonexistentDays(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	from := time.Date(2026, 6, 21, 22, 0, 0, 0, zone) // after London sunset
	next, ok := nextSolarFire(51.5074, -0.1278, SunEventSunset, 0, from, zone)
	if !ok {
		t.Fatal("expected a sunset tomorrow")
	}
	if next.Day() != 22 || next.Hour() != 21 {
		t.Fatalf("next sunset after %v = %v, want Jun 22 ~21:21", from, next)
	}

	// Offset pushes today's event into the future, so today still fires.
	soon := time.Date(2026, 6, 21, 21, 25, 0, 0, zone) // ~4 min after sunset
	next, ok = nextSolarFire(51.5074, -0.1278, SunEventSunset, 15*time.Minute, soon, zone)
	if !ok || next.Day() != 21 || next.Hour() != 21 || next.Minute() < 30 {
		t.Fatalf("+15m sunset after %v = %v (ok=%v), want today ~21:36", soon, next, ok)
	}

	// Polar-night recovery: from the June solstice at Svalbard the scan
	// must skip the sunless weeks and find the first sunrise again
	// (late August), still inside the scan bound.
	recovered, ok := nextSolarFire(78.2232, 15.6267, SunEventSunrise, 0, time.Date(2026, 6, 21, 12, 0, 0, 0, zone), zone)
	if !ok {
		t.Fatal("expected sunrise to return within the scan bound at Svalbard")
	}
	if recovered.Before(time.Date(2026, 8, 1, 0, 0, 0, 0, zone)) {
		t.Fatalf("Svalbard sunrise recovery = %v, want August or later", recovered)
	}

	// DST spring-forward day (Europe/London 2026-03-29, 01:00→02:00):
	// sunrise is still a sane ~06:00 local wall time that day.
	dstDay := time.Date(2026, 3, 29, 12, 0, 0, 0, zone)
	at, ok := solarEvent(51.5074, -0.1278, dstDay, zone, SunEventSunrise)
	if !ok {
		t.Fatal("expected a sunrise on the DST transition day")
	}
	if at.Hour() != 6 {
		t.Fatalf("DST-day sunrise = %v, want 06:xx local", at)
	}
}

func TestSunTriggerNeverSelectsOnDevicePayloads(t *testing.T) {
	trigger := NewSunTrigger("sunset", 0)
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	for _, payload := range []map[string]interface{}{
		{"sunset": true},
		{"state": "ON"},
		{},
	} {
		if trigger.AffectedBy(ctx, payload) {
			t.Fatalf("sun trigger selected on device payload %v; spec 068 guard violated", payload)
		}
	}
}

func TestSunTriggerProcessRunsWithoutConditions(t *testing.T) {
	action := &recordingAction{}
	trigger := NewSunTrigger("sunset", 15)
	trigger.Actions = []MqttAction{action}
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	if err := trigger.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if action.executions != 1 {
		t.Fatalf("executions = %d, want 1", action.executions)
	}
}

func TestSunTriggerProcessHonoursFailingCondition(t *testing.T) {
	action := &recordingAction{}
	trigger := NewSunTrigger("dusk", 0)
	trigger.Actions = []MqttAction{action}
	// An expose condition against an absent payload cannot permit execution;
	// the pending action must be stopped, as for device triggers.
	condition := &ExposeCondition{Name: "illuminance", Value: 10}
	condition.EqualityOperator = "="
	if err := condition.InitHandlers(utils.NewRealClock()); err != nil {
		t.Fatal(err)
	}
	trigger.Conditions = []Condition{condition}
	ctx := NewRunContext(NewDeviceContext(), map[string]*devices.Entity{}, false)
	if err := trigger.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if action.executions != 0 {
		t.Fatalf("executions = %d, want 0 when condition fails", action.executions)
	}
	if action.stops != 1 {
		t.Fatalf("stops = %d, want 1 (pending action cancelled)", action.stops)
	}
}

// stateWritingAction mimics a trigger action that commands a device and so
// records the written value in the automation's persistent DeviceContext.
type stateWritingAction struct {
	recordingAction
	name  string
	value any
}

func (a *stateWritingAction) Execute(ctx AutomationContext) error {
	a.executions++
	ctx.SetCurrentState(a.name, a.value)
	return nil
}

// Review H1: device triggers require a value change to avoid replaying cached
// events, but that guard reads automation-written state. Applying it to a sun
// trigger whose condition matches a value the same action wrote would fire once
// and then silently never fire again on later days.
func TestSunTriggerConditionsDoNotUseAutomationWrittenState(t *testing.T) {
	action := &stateWritingAction{name: "state", value: "ON"}
	trigger := NewSunTrigger("sunset", 0)
	trigger.Actions = []MqttAction{action}
	condition := &ExposeCondition{Name: "state", Value: "ON"}
	condition.EqualityOperator = "="
	if err := condition.InitHandlers(utils.NewRealClock()); err != nil {
		t.Fatal(err)
	}
	trigger.Conditions = []Condition{condition}

	exposes := map[string]*devices.Entity{
		"state": {Name: "state", Data: devices.NewEntityData("ON", "state")},
	}
	ctx := NewRunContext(NewDeviceContext(), exposes, false)

	// Two separate runs (two days) must both fire even though the first run
	// wrote state=ON into the shared DeviceContext.
	for run := 1; run <= 2; run++ {
		if err := trigger.Process(ctx); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if action.executions != run {
			t.Fatalf("after run %d executions = %d, want %d", run, action.executions, run)
		}
	}
}

func TestSunTriggerValidation(t *testing.T) {
	for _, tc := range []struct {
		event  string
		offset int
		valid  bool
	}{
		{"sunrise", 0, true},
		{"dusk", -720, true},
		{"dawn", 720, true},
		{"noon", 0, false},
		{"sunset", 721, false},
		{"sunset", -721, false},
	} {
		err := ValidateSunTriggerFields(tc.event, tc.offset)
		if tc.valid && err != nil {
			t.Fatalf("ValidateSunTriggerFields(%q,%d) = %v, want valid", tc.event, tc.offset, err)
		}
		if !tc.valid && err == nil {
			t.Fatalf("ValidateSunTriggerFields(%q,%d) accepted, want error", tc.event, tc.offset)
		}
	}
	trigger := NewSunTrigger("bogus", 0)
	trigger.Actions = []MqttAction{&recordingAction{}}
	ctx := NewRunContext(NewDeviceContext(), nil, false)
	if err := trigger.Process(ctx); err == nil {
		t.Fatal("Process accepted an unknown sun event")
	}
}

func TestSunTriggerJSONRoundTrip(t *testing.T) {
	trigger := NewSunTrigger("sunset", -30)
	payload := fmt.Sprintf(`{"id":"dev1","type":"device","friendlyname":"Lamp","description":"","enabled":true,"triggers":[%s],"schedules":[]}`,
		`{"type":"sun","name":"sunset","event":"sunset","offsetMinutes":-30,"conditions":[],"actions":[]}`)
	device, err := CreateFromPayload([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	if len(device.Triggers) != 1 {
		t.Fatalf("triggers = %d, want 1", len(device.Triggers))
	}
	sun, ok := device.Triggers[0].(*SunTrigger)
	if !ok {
		t.Fatalf("trigger type = %T, want *SunTrigger", device.Triggers[0])
	}
	if sun.Event != "sunset" || sun.OffsetMinutes != -30 || sun.GetName() != "sunset" {
		t.Fatalf("decoded sun trigger = %+v name=%q", sun, sun.GetName())
	}
	_ = trigger
}
