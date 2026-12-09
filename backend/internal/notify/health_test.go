package notify

import (
	"context"
	"net/http/httptest"
	"node-herder/internal/systemhealth"
	"node-herder/models/settings"
	"testing"
	"time"
)

func mqttSnapshot(status systemhealth.MQTTConnectionState) systemhealth.Snapshot {
	return systemhealth.Snapshot{
		Status: systemhealth.StateOK,
		MQTT:   systemhealth.MQTTStatus{Status: status},
	}
}

func TestWatcherTransitionAlerts(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)

	current := mqttSnapshot(systemhealth.MQTTConnected)
	watcher := NewWatcher(func() systemhealth.Snapshot { return current }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, 0)

	// Baseline ok: nothing.
	if watcher.Poll() {
		t.Fatal("poll on healthy snapshot attempted a send")
	}
	// Onset: one alert naming only the component.
	current = mqttSnapshot(systemhealth.MQTTDisconnected)
	if !watcher.Poll() {
		t.Fatal("onset poll should attempt a send")
	}
	requests := fake.captured()
	if len(requests) != 1 || requests[0].Body != "MQTT broker disconnected. Open System health for details." {
		t.Fatalf("onset requests = %+v", requests)
	}
	// Same state again: nothing (transition-only).
	if watcher.Poll() {
		t.Fatal("repeat poll in degraded state attempted a send")
	}
	// Recovery: one message.
	current = mqttSnapshot(systemhealth.MQTTConnected)
	if !watcher.Poll() {
		t.Fatal("recovery poll should attempt a send")
	}
	requests = fake.captured()
	if len(requests) != 2 || requests[1].Body != "MQTT broker recovered." {
		t.Fatalf("recovery requests = %+v", requests)
	}
	// Flap back inside the repeat window: onset suppressed, and the paired
	// recovery stays silent too (no onset was attempted — spec 105 AC-08).
	clock.Advance(time.Minute)
	current = mqttSnapshot(systemhealth.MQTTDisconnected)
	watcher.Poll()
	if got := len(fake.captured()); got != 2 {
		t.Fatalf("flap inside repeat window sent %d requests total, want 2", got)
	}
	current = mqttSnapshot(systemhealth.MQTTConnected)
	if watcher.Poll() {
		t.Fatal("recovery after a suppressed onset must not send")
	}
	if got := len(fake.captured()); got != 2 {
		t.Fatalf("suppressed-episode recovery sent requests: total %d, want 2", got)
	}
	// Wait out the window: the next onset alerts again.
	clock.Advance(HealthRepeatWindow + time.Minute)
	current = mqttSnapshot(systemhealth.MQTTDisconnected)
	watcher.Poll()
	if got := len(fake.captured()); got != 3 {
		t.Fatalf("requests after window = %d, want 3 (onset, recovery, onset)", got)
	}
}

func TestWatcherSuppressedOnsetRearmsAfterWindow(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)
	current := mqttSnapshot(systemhealth.MQTTConnected)
	watcher := NewWatcher(func() systemhealth.Snapshot { return current }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, 0)

	// Onset, recovery, then a flap onset inside the window: suppressed.
	current = mqttSnapshot(systemhealth.MQTTDisconnected)
	watcher.Poll()
	current = mqttSnapshot(systemhealth.MQTTConnected)
	watcher.Poll()
	clock.Advance(time.Minute)
	current = mqttSnapshot(systemhealth.MQTTDisconnected)
	watcher.Poll()
	if got := len(fake.captured()); got != 2 {
		t.Fatalf("requests before window expiry = %d, want 2", got)
	}

	// The component STAYS degraded past the window: the pending onset must
	// be delivered rather than hiding the ongoing outage (review M1).
	clock.Advance(HealthRepeatWindow)
	watcher.Poll()
	requests := fake.captured()
	if len(requests) != 3 || requests[2].Body != "MQTT broker disconnected. Open System health for details." {
		t.Fatalf("requests after window = %+v, want a third onset alert", requests)
	}
}

func TestWatcherStartWaitLifecycle(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)
	current := mqttSnapshot(systemhealth.MQTTConnected)
	watcher := NewWatcher(func() systemhealth.Snapshot { return current }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	watcher.Start(ctx)
	// Second Start is a no-op (must not spawn a second loop).
	watcher.Start(ctx)
	cancel()

	done := make(chan struct{})
	go func() {
		watcher.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not stop after context cancellation")
	}
}

func TestWatcherOneAlertPerIncident(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)

	// An MQTT disconnect degrades the aggregate status too; the watcher must
	// not send both a broker alert and an aggregate "hub" alert for it.
	degradedAggregate := systemhealth.Snapshot{
		Status: systemhealth.StateDegraded,
		MQTT:   systemhealth.MQTTStatus{Status: systemhealth.MQTTDisconnected},
	}
	watcher := NewWatcher(func() systemhealth.Snapshot { return degradedAggregate }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, 0)
	watcher.Poll()
	if got := len(fake.captured()); got != 1 {
		t.Fatalf("alerts for one MQTT incident = %d, want exactly 1", got)
	}

	// Bridge offline is its own cause and alerts on its own transition.
	bridgeDown := systemhealth.Snapshot{
		Status:      systemhealth.StateDegraded,
		MQTT:        systemhealth.MQTTStatus{Status: systemhealth.MQTTConnected},
		Zigbee2MQTT: systemhealth.ZigbeeStatus{Status: systemhealth.StateDegraded},
	}
	fake.mu.Lock()
	fake.requests = nil
	fake.mu.Unlock()
	clock.Advance(DedupeWindow + time.Second)
	watcher = NewWatcher(func() systemhealth.Snapshot { return bridgeDown }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, 0)
	watcher.Poll()
	requests := fake.captured()
	if len(requests) != 1 || requests[0].Body != "Zigbee2MQTT is offline. Open System health for details." {
		t.Fatalf("bridge transition alerts = %+v, want one bridge message", requests)
	}
}

func TestWatcherDisabledAndHealthAlertsOff(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)
	current := mqttSnapshot(systemhealth.MQTTDisconnected)
	watcher := NewWatcher(func() systemhealth.Snapshot { return current }, dispatcher,
		func() *settings.NotifyConfig { return cfg }, clock, 0)

	cfg.HealthAlerts = false
	if watcher.Poll() {
		t.Fatal("poll with health alerts off attempted a send")
	}
	// Enabling later treats the ongoing degradation as a fresh onset.
	cfg.HealthAlerts = true
	if !watcher.Poll() {
		t.Fatal("first enabled poll should alert on the ongoing degradation")
	}
	if got := len(fake.captured()); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}
