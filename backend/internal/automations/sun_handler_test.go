package automations

import (
	"context"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/utils"
	"sort"
	"sync"
	"testing"
	"time"
)

// sunFakeClock is a deterministic utils.Clock: Advance moves time forward,
// firing due timers synchronously in time order (timers armed by callbacks
// with deadlines inside the window fire too).
type sunFakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*sunFakeTimer
}

type sunFakeTimer struct {
	clock   *sunFakeClock
	at      time.Time
	f       func()
	stopped bool
	fired   bool
}

func (t *sunFakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

func (t *sunFakeTimer) Reset(d time.Duration) bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.at = t.clock.now.Add(d)
	t.stopped = false
	t.fired = false
	return true
}

func newSunFakeClock(start time.Time) *sunFakeClock { return &sunFakeClock{now: start} }

func (c *sunFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *sunFakeClock) Sleep(d time.Duration) { c.Advance(d) }

func (c *sunFakeClock) CompareWithNow(t time.Time, operator utils.EqualityOperator) bool {
	fn, ok := utils.EqualityOperators[operator]
	if !ok {
		return false
	}
	return fn(c.Now(), t)
}

func (c *sunFakeClock) IsInRange(start, end time.Time) bool {
	now := c.Now()
	return (now.Equal(start) || now.After(start)) && (now.Equal(end) || now.Before(end))
}

func (c *sunFakeClock) AfterFunc(d time.Duration, f func()) utils.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &sunFakeTimer{clock: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *sunFakeClock) Advance(d time.Duration) {
	target := c.Now().Add(d)
	for {
		c.mu.Lock()
		var due []*sunFakeTimer
		for _, timer := range c.timers {
			if !timer.stopped && !timer.fired && !timer.at.After(target) {
				due = append(due, timer)
			}
		}
		if len(due) == 0 {
			c.now = target
			c.mu.Unlock()
			return
		}
		sort.Slice(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })
		next := due[0]
		next.fired = true
		c.now = next.at
		f := next.f
		c.mu.Unlock()
		f()
	}
}

var _ utils.Clock = (*sunFakeClock)(nil)

func sunTestAutomation(t *testing.T, event string, offset int, action MqttAction) *Device {
	t.Helper()
	device := NewDevice("host-device-1")
	device.SetEnabled(true)
	trigger := NewSunTrigger(event, offset)
	trigger.Actions = []MqttAction{action}
	if err := device.AddTrigger(trigger); err != nil {
		t.Fatal(err)
	}
	return device
}

func londonPlace() *settings.HubLocationConfig {
	return &settings.HubLocationConfig{Label: "London, England", Latitude: 51.5074, Longitude: -0.1278}
}

func TestSunHandlerFiresAndReArmsDaily(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	SetScheduleTimezone("Europe/London")
	defer SetScheduleTimezone("")

	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, zone))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 0, action)
	handler := NewSunTriggerHandler(
		WithSunClock(clock),
		WithSunLocationProvider(londonPlace),
		WithSunDeviceLookup(func(id string) (*devices.Device, error) { return nil, nil }),
	)
	if err := handler.Process(automation); err != nil {
		t.Fatal(err)
	}
	if !handler.IsRunning(automation) {
		t.Fatal("handler should report a published sun registration")
	}

	clock.Advance(10 * time.Hour) // past Jun 21 sunset (~21:21 BST)
	if action.executions != 1 {
		t.Fatalf("executions after first sunset = %d, want 1", action.executions)
	}
	clock.Advance(24 * time.Hour) // Jun 22 sunset: re-armed chain fires again
	if action.executions != 2 {
		t.Fatalf("executions after second sunset = %d, want 2 (self re-arm)", action.executions)
	}
}

func TestSunHandlerSkipsDisabledAutomation(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	SetScheduleTimezone("Europe/London")
	defer SetScheduleTimezone("")

	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, zone))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 0, action)
	automation.SetEnabled(false)
	handler := NewSunTriggerHandler(WithSunClock(clock), WithSunLocationProvider(londonPlace))
	if err := handler.Process(automation); err != nil {
		t.Fatal(err)
	}
	clock.Advance(48 * time.Hour)
	if action.executions != 0 {
		t.Fatalf("disabled automation ran %d times, want 0", action.executions)
	}
}

func TestSunHandlerWithoutLocationArmsNothing(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	SetScheduleTimezone("Europe/London")
	defer SetScheduleTimezone("")

	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, zone))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunrise", 0, action)
	handler := NewSunTriggerHandler(WithSunClock(clock)) // no location provider value
	if err := handler.Process(automation); err != nil {
		t.Fatal(err)
	}
	clock.Advance(72 * time.Hour)
	if action.executions != 0 {
		t.Fatalf("executions without a place = %d, want 0", action.executions)
	}
}

func TestSunHandlerRejectsInvalidTriggerAtPrepare(t *testing.T) {
	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 9999, action)
	handler := NewSunTriggerHandler(WithSunClock(clock), WithSunLocationProvider(londonPlace))
	if err := handler.Process(automation); err == nil {
		t.Fatal("Prepare accepted an out-of-range sun offset")
	}
	if handler.IsRunning(automation) {
		t.Fatal("failed prepare must not publish a registration")
	}
}

func TestSunHandlerRollbackStopsTimers(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	SetScheduleTimezone("Europe/London")
	defer SetScheduleTimezone("")

	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, zone))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 0, action)
	handler := NewSunTriggerHandler(WithSunClock(clock), WithSunLocationProvider(londonPlace))

	change, err := handler.Prepare(automation)
	if err != nil {
		t.Fatal(err)
	}
	if err := change.Activate(); err != nil {
		t.Fatal(err)
	}
	change.Rollback()

	clock.Advance(72 * time.Hour)
	if action.executions != 0 {
		t.Fatalf("rolled-back registration fired %d times, want 0", action.executions)
	}
	if handler.IsRunning(automation) {
		t.Fatal("rolled-back registration is still published")
	}
}

func TestSunHandlerContextCancellationStopsTimers(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/London")
	SetScheduleTimezone("Europe/London")
	defer SetScheduleTimezone("")

	clock := newSunFakeClock(time.Date(2026, 6, 21, 12, 0, 0, 0, zone))
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 0, action)
	ctx, cancel := context.WithCancel(context.Background())
	handler := NewSunTriggerHandler(WithSunContext(ctx), WithSunClock(clock), WithSunLocationProvider(londonPlace))
	if err := handler.Process(automation); err != nil {
		t.Fatal(err)
	}
	if !handler.IsRunning(automation) {
		t.Fatal("registration should be published before cancellation")
	}

	cancel()
	// Cancellation stops registrations from the context goroutine; wait on
	// the handler's own stop signal (synchronization, not sleep-polling).
	select {
	case <-handler.stoppedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("registrations not stopped after context cancellation")
	}
	if handler.IsRunning(automation) {
		t.Fatal("registrations still published after context cancellation")
	}

	clock.Advance(72 * time.Hour)
	if action.executions != 0 {
		t.Fatalf("cancelled handler fired %d times, want 0", action.executions)
	}
	if err := handler.Process(automation); err == nil {
		t.Fatal("Process on a cancelled handler must fail, not arm timers")
	}
}

func TestSunAutomationDevicePayloadNeverRunsSunActions(t *testing.T) {
	action := &recordingAction{}
	automation := sunTestAutomation(t, "sunset", 0, action)
	host := &devices.Device{Id: "host-device-1"}
	if !automation.Evaluate(NewDeviceEvent(host, map[string]interface{}{"sunset": true, "state": "ON"})) {
		t.Fatal("Evaluate reported failure")
	}
	if action.executions != 0 {
		t.Fatalf("device payload executed sun actions %d times, want 0", action.executions)
	}
}

func TestTriggerDependenciesExcludeSunPrimaryName(t *testing.T) {
	sun := NewSunTrigger("sunset", 0)
	condition := &ExposeCondition{Name: "illuminance", Value: 10}
	sun.Conditions = []Condition{condition}
	index := newTriggerDependencies(TriggerList{sun})
	if index.accepts(map[string]interface{}{"sunset": true}) {
		t.Fatal("dependency index accepts the sun event name as a device property")
	}
	// Sun conditions never select actions from device payloads, so they are
	// excluded from the device index too (avoids needless run contexts).
	if index.accepts(map[string]interface{}{"illuminance": 3}) {
		t.Fatal("dependency index must not route device updates for sun-only conditions")
	}

	// A mixed recipe still routes its device trigger's inputs.
	deviceTrigger := NewDeviceTrigger("occupancy")
	mixed := newTriggerDependencies(TriggerList{deviceTrigger, sun})
	if !mixed.accepts(map[string]interface{}{"occupancy": true}) {
		t.Fatal("device trigger input must stay indexed in a mixed recipe")
	}
	if mixed.accepts(map[string]interface{}{"illuminance": 3}) {
		t.Fatal("sun condition must stay out of the index in a mixed recipe")
	}
}
