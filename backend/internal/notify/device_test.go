package notify

import (
	"context"
	"errors"
	"fmt"
	"math"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordingAlertChannel struct {
	mu       sync.Mutex
	messages []Message
	sent     chan Message
	err      error
	block    bool
	started  chan struct{}
	canceled chan struct{}
}

func (c *recordingAlertChannel) Send(ctx context.Context, msg Message) error {
	if c.started != nil {
		select {
		case c.started <- struct{}{}:
		default:
		}
	}
	if c.block {
		<-ctx.Done()
		if c.canceled != nil {
			c.canceled <- struct{}{}
		}
		return ctx.Err()
	}
	if c.err != nil {
		return c.err
	}
	c.mu.Lock()
	c.messages = append(c.messages, msg)
	c.mu.Unlock()
	if c.sent != nil {
		c.sent <- msg
	}
	return nil
}

func (c *recordingAlertChannel) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.messages)
}

type deviceAlertHarness struct {
	cfg        *settings.NotifyConfig
	clock      *stubClock
	dispatcher *Dispatcher
	channel    *recordingAlertChannel
	watcher    *DeviceWatcher
	cancel     context.CancelFunc
}

func newDeviceAlertHarness(t *testing.T, mutate func(*settings.NotifyConfig)) *deviceAlertHarness {
	t.Helper()
	return newDeviceAlertHarnessAt(t, mutate, true)
}

func newDeviceAlertHarnessAt(t *testing.T, mutate func(*settings.NotifyConfig), settle bool) *deviceAlertHarness {
	t.Helper()
	cfg := &settings.NotifyConfig{
		Enabled:             true,
		ServerURL:           "https://ntfy.example.com",
		Topic:               "home-alerts",
		HealthAlerts:        true,
		DeviceOfflineAlerts: true,
		DeviceBatteryAlerts: true,
	}
	if mutate != nil {
		mutate(cfg)
	}
	clock := &stubClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	dispatcher := NewDispatcher(func() *settings.NotifyConfig { return cfg }, clock)
	channel := &recordingAlertChannel{sent: make(chan Message, 32)}
	dispatcher.channel = func(*settings.NotifyConfig) Channel { return channel }
	watcher := NewDeviceWatcher(dispatcher, func() *settings.NotifyConfig { return cfg }, clock)
	ctx, cancel := context.WithCancel(context.Background())
	watcher.Start(ctx)
	if settle {
		clock.Advance(DefaultStartupSettleWindow + time.Second)
	}
	h := &deviceAlertHarness{cfg: cfg, clock: clock, dispatcher: dispatcher, channel: channel, watcher: watcher, cancel: cancel}
	t.Cleanup(func() {
		cancel()
		watcher.Wait()
	})
	return h
}

func (h *deviceAlertHarness) expect(t *testing.T, title, body string, priority int) {
	t.Helper()
	select {
	case msg := <-h.channel.sent:
		if msg.Title != title || msg.Body != body || msg.Priority != priority {
			t.Fatalf("message = %+v, want title=%q body=%q priority=%d", msg, title, body, priority)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for device alert")
	}
}

func (h *deviceAlertHarness) pending() int {
	h.watcher.mu.Lock()
	defer h.watcher.mu.Unlock()
	return len(h.watcher.queue)
}

func (h *deviceAlertHarness) expectNoMore(t *testing.T) {
	t.Helper()
	if got := h.pending(); got != 0 {
		t.Fatalf("pending alerts = %d, want 0", got)
	}
	select {
	case msg := <-h.channel.sent:
		t.Fatalf("unexpected extra alert %+v", msg)
	default:
	}
}

func percent(value float64) *float64 { return &value }

func TestDeviceWatcherOfflineTransitionsBaselineAndRecovery(t *testing.T) {
	h := newDeviceAlertHarness(t, nil)
	online := DeviceObservation{ID: "dev-1", Name: "Hallway Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(80)}
	offline := online
	offline.Availability = devices.OfflineAvailability

	// First observation is a silent baseline.
	h.watcher.Observe(online)
	h.expectNoMore(t)

	h.watcher.Observe(offline)
	h.expect(t, "Device offline", "Hallway Sensor is offline.", 4)
	h.watcher.Observe(offline) // duplicate offline: no repeat
	h.expectNoMore(t)

	h.watcher.Observe(online)
	h.expect(t, "Device back online", "Hallway Sensor is back online.", 3)
	h.watcher.Observe(online) // duplicate online: no repeat
	h.expectNoMore(t)

	// A later genuine offline transition alerts again after the dedupe window.
	h.clock.Advance(DedupeWindow + time.Second)
	h.watcher.Observe(offline)
	h.expect(t, "Device offline", "Hallway Sensor is offline.", 4)
}

func TestDeviceWatcherStartupSettleSuppressesRetainedReplay(t *testing.T) {
	h := newDeviceAlertHarnessAt(t, nil, false)
	// Retained state and retained availability may replay in either order during
	// the settle window; neither ordering may produce an onset or recovery alert.
	online := DeviceObservation{ID: "dev-1", Name: "Hallway Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(80)}
	offline := online
	offline.Availability = devices.OfflineAvailability
	h.watcher.Observe(online)
	h.watcher.Observe(offline)
	h.watcher.Observe(online)
	h.expectNoMore(t)

	// Already-offline and low-battery devices establish silent baselines.
	door := DeviceObservation{ID: "dev-2", Name: "Door Sensor", Availability: devices.OfflineAvailability}
	h.watcher.Observe(door)
	low := DeviceObservation{ID: "dev-3", Name: "Battery Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(15)}
	h.watcher.Observe(low)
	h.expectNoMore(t)

	h.clock.Advance(DefaultStartupSettleWindow + time.Second)
	doorOnline := door
	doorOnline.Availability = devices.OnlineAvailability
	h.watcher.Observe(doorOnline) // baseline offline -> online is not a recovery
	recovered := low
	recovered.BatteryPercent = percent(35)
	h.watcher.Observe(recovered) // baseline low -> normal is not a recovery
	h.expectNoMore(t)

	// A real transition after the settle window alerts normally.
	h.watcher.Observe(offline)
	h.expect(t, "Device offline", "Hallway Sensor is offline.", 4)
}

func TestDeviceWatcherLowBatteryThresholdAndRecovery(t *testing.T) {
	h := newDeviceAlertHarness(t, nil)
	observation := func(battery float64) DeviceObservation {
		return DeviceObservation{ID: "dev-1", Name: "Hallway Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(battery)}
	}
	h.watcher.Observe(observation(21)) // baseline above threshold
	h.watcher.Observe(observation(20)) // exactly 20 is not low
	h.expectNoMore(t)

	h.watcher.Observe(observation(19))
	h.expect(t, "Low battery", "Hallway Sensor battery is low (19%).", 3)
	h.watcher.Observe(observation(18)) // still low: no repeat
	h.watcher.Observe(observation(19))
	h.expectNoMore(t)

	h.watcher.Observe(observation(20)) // back at threshold: one recovery
	h.expect(t, "Battery recovered", "Hallway Sensor battery is back at 20%.", 2)
	h.watcher.Observe(observation(20))
	h.expectNoMore(t)

	// Invalid readings neither alert nor clear state; a later low reading
	// after recovery alerts again.
	h.clock.Advance(DedupeWindow + time.Second)
	h.watcher.Observe(observation(float64(math.NaN())))
	h.watcher.Observe(DeviceObservation{ID: "dev-1", Name: "Hallway Sensor", Availability: devices.OnlineAvailability})
	h.watcher.Observe(observation(101))
	h.watcher.Observe(observation(-1))
	h.expectNoMore(t)
	h.watcher.Observe(observation(17))
	h.expect(t, "Low battery", "Hallway Sensor battery is low (17%).", 3)
}

func TestDeviceWatcherDisableRemoveAndOptionReset(t *testing.T) {
	h := newDeviceAlertHarness(t, nil)
	online := DeviceObservation{ID: "dev-1", Name: "Hallway Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(80)}
	offline := online
	offline.Availability = devices.OfflineAvailability
	h.watcher.Observe(online)

	// Turning the offline option off resets without alerting; re-enabling
	// starts with a fresh baseline rather than retrospectively alerting.
	h.cfg.DeviceOfflineAlerts = false
	h.watcher.Observe(offline)
	h.expectNoMore(t)
	h.cfg.DeviceOfflineAlerts = true
	h.watcher.Observe(offline)
	h.expectNoMore(t)
	h.watcher.Observe(online)
	h.expectNoMore(t)
	h.watcher.Observe(offline)
	h.expect(t, "Device offline", "Hallway Sensor is offline.", 4)

	// Disabling the device forgets the episode; enabling later is silent.
	disabled := offline
	disabled.Disabled = true
	h.watcher.Observe(disabled)
	h.watcher.Observe(offline)
	h.expectNoMore(t)

	// Explicit Forget does the same for removal.
	if h.watcher.pendingLen() != 0 {
		t.Fatal("unexpected pending alert before Forget")
	}
	h.watcher.Forget("dev-1")
	h.watcher.Observe(offline)
	h.expectNoMore(t)

	// Disabling the whole channel clears state; re-enabling does not replay.
	h.watcher.Observe(online)
	h.watcher.Observe(offline)
	h.clock.Advance(DedupeWindow + time.Second)
	h.watcher.Observe(offline)
	// (first offline after online already emitted; consume it before config off)
	h.expect(t, "Device offline", "Hallway Sensor is offline.", 4)
	h.cfg.Enabled = false
	h.watcher.Observe(offline)
	h.cfg.Enabled = true
	h.watcher.Observe(offline)
	h.expectNoMore(t)

	// Reset clears baselines and does not alert current conditions.
	h.cfg.DeviceOfflineAlerts = true
	h.watcher.Reset()
	h.watcher.Observe(offline)
	h.expectNoMore(t)

	// Battery option off/on behaves the same way on a fresh device.
	batteryDevice := DeviceObservation{ID: "dev-battery", Name: "Hallway Sensor", Availability: devices.OnlineAvailability, BatteryPercent: percent(15)}
	h.watcher.Observe(batteryDevice) // baseline online + low battery
	h.expectNoMore(t)
	h.cfg.DeviceBatteryAlerts = false
	batteryDevice.BatteryPercent = percent(80)
	h.watcher.Observe(batteryDevice)
	h.cfg.DeviceBatteryAlerts = true
	h.watcher.Observe(batteryDevice)
	h.expectNoMore(t)
	batteryDevice.BatteryPercent = percent(15)
	h.watcher.Observe(batteryDevice)
	h.expect(t, "Low battery", "Hallway Sensor battery is low (15%).", 3)
}

// pendingLen is a tiny test helper kept on the watcher to assert state under lock.
func (w *DeviceWatcher) pendingLen() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.queue)
}

func TestDeviceWatcherSanitizesNamesAndIgnoresInvalidReadings(t *testing.T) {
	h := newDeviceAlertHarness(t, nil)
	name := "  Front\n\tDoor " + strings.Repeat("x", 120) + "\x00 "
	online := DeviceObservation{ID: "dev-1", Name: name, Availability: devices.OnlineAvailability}
	offline := online
	offline.Availability = devices.OfflineAvailability
	h.watcher.Observe(online)
	h.watcher.Observe(offline)
	h.expect(t, "Device offline", sanitizeDeviceName(name)+" is offline.", 4)
	body := h.channel.messages[0].Body
	if strings.ContainsAny(body, "\n\r\t\x00") {
		t.Fatalf("control characters survived in %q", body)
	}
	if runes := []rune(strings.TrimSuffix(body, " is offline.")); len(runes) > maxDeviceNameRunes {
		t.Fatalf("sanitized name length = %d, want <= %d", len(runes), maxDeviceNameRunes)
	}

	empty := DeviceObservation{ID: "dev-2", Name: " \n\t ", Availability: devices.OnlineAvailability, BatteryPercent: percent(50)}
	h.watcher.Observe(empty)
	emptyOffline := empty
	emptyOffline.Availability = devices.OfflineAvailability
	h.watcher.Observe(emptyOffline)
	h.expect(t, "Device offline", "Unnamed device is offline.", 4)

	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -5, 150} {
		invalid := DeviceObservation{ID: "dev-3", Name: "Bad Battery", Availability: devices.OnlineAvailability, BatteryPercent: percent(50)}
		h.watcher.Observe(invalid)
		invalid.BatteryPercent = percent(bad)
		h.watcher.Observe(invalid)
	}
	h.expectNoMore(t)
	h.watcher.Observe(DeviceObservation{ID: "dev-3", Name: "Bad Battery", Availability: devices.OnlineAvailability, BatteryPercent: percent(19)})
	h.expect(t, "Low battery", "Bad Battery battery is low (19%).", 3)
}

func TestDeviceWatcherDoesNotBlockAndJoinsOnShutdown(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: true, Topic: "home-alerts", DeviceOfflineAlerts: true}
	clock := &stubClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	dispatcher := NewDispatcher(func() *settings.NotifyConfig { return cfg }, clock)
	channel := &recordingAlertChannel{block: true, started: make(chan struct{}, 8)}
	dispatcher.channel = func(*settings.NotifyConfig) Channel { return channel }
	watcher := NewDeviceWatcher(dispatcher, func() *settings.NotifyConfig { return cfg }, clock)
	ctx, cancel := context.WithCancel(context.Background())
	watcher.Start(ctx)
	watcher.Start(ctx) // idempotent
	clock.Advance(DefaultStartupSettleWindow + time.Second)

	// First transition occupies the worker in a blocking send.
	online := DeviceObservation{ID: "dev-0", Name: "Device 0", Availability: devices.OnlineAvailability}
	offline := online
	offline.Availability = devices.OfflineAvailability
	watcher.Observe(online)
	watcher.Observe(offline)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start the first send")
	}

	// Many more alerts fill the bounded queue; Observe must return promptly.
	done := make(chan struct{})
	go func() {
		for i := 1; i <= devicePendingCapacity+10; i++ {
			obs := DeviceObservation{ID: fmt.Sprintf("queued-%d", i), Name: "Device", Availability: devices.OnlineAvailability}
			watcher.Observe(obs)
			obs.Availability = devices.OfflineAvailability
			watcher.Observe(obs)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Observe blocked on delivery backpressure")
	}
	if got := watcher.pendingLen(); got > devicePendingCapacity {
		t.Fatalf("pending queue = %d, want <= %d", got, devicePendingCapacity)
	}

	cancel()
	finished := make(chan struct{})
	go func() { watcher.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not join after context cancellation")
	}
}

func TestDeviceWatcherDeliveryFailureVisibleInStatus(t *testing.T) {
	h := newDeviceAlertHarness(t, nil)
	h.channel.err = errors.New("provider failure")
	h.watcher.Observe(DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OnlineAvailability})
	h.watcher.Observe(DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OfflineAvailability})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if status := h.dispatcher.Status(); status.LastError == ErrorCategorySendFailed {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("dispatcher status did not record delivery failure: %+v", h.dispatcher.Status())
}

func TestDeviceWatcherDisabledChannelAndUnconfiguredNoSend(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: false, Topic: "home-alerts"}
	clock := &stubClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	dispatcher := NewDispatcher(func() *settings.NotifyConfig { return cfg }, clock)
	channel := &recordingAlertChannel{sent: make(chan Message, 4)}
	dispatcher.channel = func(*settings.NotifyConfig) Channel { return channel }
	watcher := NewDeviceWatcher(dispatcher, func() *settings.NotifyConfig { return cfg }, clock)
	ctx, cancel := context.WithCancel(context.Background())
	watcher.Start(ctx)
	clock.Advance(DefaultStartupSettleWindow + time.Second)

	online := DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OnlineAvailability}
	offline := online
	offline.Availability = devices.OfflineAvailability
	watcher.Observe(online)
	watcher.Observe(offline)
	if watcher.pendingLen() != 0 || channel.count() != 0 {
		t.Fatalf("disabled channel queued/sent alerts: pending=%d sent=%d", watcher.pendingLen(), channel.count())
	}

	// Enabled but no topic: dispatcher reports not configured, nothing leaves.
	cfg.Enabled = true
	cfg.Topic = ""
	watcher.Observe(online) // fresh baseline after channel was disabled
	watcher.Observe(offline)
	cancel()
	watcher.Wait()
	if channel.count() != 0 {
		t.Fatal("unconfigured channel transmitted an alert")
	}
	if status := dispatcher.Status(); status.Configured {
		t.Fatalf("unconfigured dispatcher status = %+v", status)
	}
}

func newRawDeviceAlertWatcher(t *testing.T, cfg *settings.NotifyConfig, channel *recordingAlertChannel) (*DeviceWatcher, *Dispatcher, *stubClock, context.CancelFunc) {
	t.Helper()
	clock := &stubClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	dispatcher := NewDispatcher(func() *settings.NotifyConfig { return cfg }, clock)
	dispatcher.channel = func(*settings.NotifyConfig) Channel { return channel }
	watcher := NewDeviceWatcher(dispatcher, func() *settings.NotifyConfig { return cfg }, clock)
	ctx, cancel := context.WithCancel(context.Background())
	watcher.Start(ctx)
	clock.Advance(DefaultStartupSettleWindow + time.Second)
	t.Cleanup(func() {
		watcher.Shutdown()
		cancel()
		watcher.Wait()
	})
	return watcher, dispatcher, clock, cancel
}

func TestDeviceWatcherResetAndDisableClearQueueAndCancelActive(t *testing.T) {
	cfg := &settings.NotifyConfig{
		Enabled:             true,
		ServerURL:           "https://ntfy.example.com",
		Topic:               "home-alerts",
		HealthAlerts:        true,
		DeviceOfflineAlerts: true,
		DeviceBatteryAlerts: true,
	}
	channel := &recordingAlertChannel{block: true, started: make(chan struct{}, 8), canceled: make(chan struct{}, 8)}
	watcher, _, _, _ := newRawDeviceAlertWatcher(t, cfg, channel)

	// First transition becomes the active blocked delivery.
	dev1 := DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OnlineAvailability}
	watcher.Observe(dev1)
	dev1.Availability = devices.OfflineAvailability
	watcher.Observe(dev1)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start active delivery")
	}
	// Second device has a pending queued alert.
	dev2 := DeviceObservation{ID: "dev-2", Name: "Door", Availability: devices.OnlineAvailability}
	watcher.Observe(dev2)
	dev2.Availability = devices.OfflineAvailability
	watcher.Observe(dev2)
	if watcher.pendingLen() != 1 {
		t.Fatalf("pending before reset = %d, want 1", watcher.pendingLen())
	}

	watcher.Reset()
	select {
	case <-channel.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Reset did not cancel active delivery")
	}
	if watcher.pendingLen() != 0 || len(watcher.states) != 0 {
		t.Fatalf("reset state = pending:%d states:%d, want 0/0", watcher.pendingLen(), len(watcher.states))
	}
	if channel.count() != 0 {
		t.Fatal("reset delivered an alert")
	}

	// New transition occupies the worker again, then disabling the channel
	// clears the pending queue and cancels the active delivery without sending.
	dev3 := DeviceObservation{ID: "dev-3", Name: "Kitchen", Availability: devices.OnlineAvailability}
	watcher.Observe(dev3)
	dev3.Availability = devices.OfflineAvailability
	watcher.Observe(dev3)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not restart after reset")
	}
	dev4 := DeviceObservation{ID: "dev-4", Name: "Office", Availability: devices.OnlineAvailability}
	watcher.Observe(dev4)
	watcher.Observe(DeviceObservation{ID: "dev-4", Name: "Office", Availability: devices.OfflineAvailability})
	if watcher.pendingLen() != 1 {
		t.Fatalf("pending before disable = %d, want 1", watcher.pendingLen())
	}
	cfg.Enabled = false
	watcher.Observe(dev4)
	if watcher.pendingLen() != 0 || len(watcher.states) != 0 {
		t.Fatalf("disabled state = pending:%d states:%d, want 0/0", watcher.pendingLen(), len(watcher.states))
	}
	select {
	case <-channel.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("disabling channel did not cancel active delivery")
	}
	if channel.count() != 0 {
		t.Fatal("disabled channel delivered an alert")
	}
}

func TestDeviceWatcherOptionOffDropsHazardAlertsAndCancelsActive(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: true, Topic: "home-alerts", DeviceOfflineAlerts: true, DeviceBatteryAlerts: true}
	channel := &recordingAlertChannel{block: true, started: make(chan struct{}, 8), canceled: make(chan struct{}, 4)}
	watcher, _, _, _ := newRawDeviceAlertWatcher(t, cfg, channel)

	dev := DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OnlineAvailability, BatteryPercent: percent(80)}
	watcher.Observe(dev)
	offline := dev
	offline.Availability = devices.OfflineAvailability
	watcher.Observe(offline)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start offline alert")
	}
	cfg.DeviceOfflineAlerts = false
	watcher.Observe(offline)
	select {
	case <-channel.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("turning offline alerts off did not cancel active delivery")
	}
	if watcher.pendingLen() != 0 || channel.count() != 0 {
		t.Fatal("offline alert survived option-off")
	}
	// Battery alert stays independent while offline option is off.
	cfg.DeviceOfflineAlerts = true
	cfg.DeviceBatteryAlerts = true
	watcher.Observe(dev)
	low := dev
	low.BatteryPercent = percent(19)
	watcher.Observe(low)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not start battery alert")
	}
	cfg.DeviceBatteryAlerts = false
	watcher.Observe(low)
	select {
	case <-channel.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("turning battery alerts off did not cancel active delivery")
	}
}

func TestDeviceWatcherShutdownStopsIntakeAndClearsState(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: true, Topic: "home-alerts", DeviceOfflineAlerts: true}
	channel := &recordingAlertChannel{sent: make(chan Message, 4)}
	watcher, _, _, _ := newRawDeviceAlertWatcher(t, cfg, channel)
	watcher.Observe(DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OnlineAvailability})
	watcher.Shutdown()
	watcher.Wait()
	watcher.Observe(DeviceObservation{ID: "dev-1", Name: "Hallway", Availability: devices.OfflineAvailability})
	watcher.mu.Lock()
	pending, states := len(watcher.queue), len(watcher.states)
	watcher.mu.Unlock()
	if pending != 0 || states != 0 {
		t.Fatalf("post-shutdown state = pending:%d states:%d, want 0/0", pending, states)
	}
	if channel.count() != 0 {
		t.Fatal("shutdown sent an alert")
	}
}

func TestDeviceWatcherDroppedOnsetDoesNotArmRecovery(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: true, Topic: "home-alerts", DeviceOfflineAlerts: true}
	channel := &recordingAlertChannel{block: true, started: make(chan struct{}, 8), canceled: make(chan struct{}, 4)}
	watcher, _, _, _ := newRawDeviceAlertWatcher(t, cfg, channel)

	target := DeviceObservation{ID: "target", Name: "Target", Availability: devices.OnlineAvailability}
	watcher.Observe(target)
	first := DeviceObservation{ID: "blocked", Name: "Blocked", Availability: devices.OnlineAvailability}
	watcher.Observe(first)
	first.Availability = devices.OfflineAvailability
	watcher.Observe(first)
	select {
	case <-channel.started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not block on first delivery")
	}
	for i := 0; i < devicePendingCapacity; i++ {
		obs := DeviceObservation{ID: fmt.Sprintf("fill-%d", i), Name: "Fill", Availability: devices.OnlineAvailability}
		watcher.Observe(obs)
		obs.Availability = devices.OfflineAvailability
		watcher.Observe(obs)
	}
	target.Availability = devices.OfflineAvailability
	watcher.Observe(target) // onset dropped because queue is full
	target.Availability = devices.OnlineAvailability
	watcher.Observe(target) // must not produce a standalone recovery
	watcher.mu.Lock()
	state := watcher.states["target"]
	if state == nil || state.offlineAlerted {
		watcher.mu.Unlock()
		t.Fatal("dropped onset armed recovery state")
	}
	for _, item := range watcher.queue {
		if item.deviceID == "target" {
			watcher.mu.Unlock()
			t.Fatalf("target alert was queued despite full queue: %+v", item)
		}
	}
	watcher.mu.Unlock()
}

func TestDeviceWatcherConcurrentObserveResetForget(t *testing.T) {
	cfg := &settings.NotifyConfig{Enabled: true, Topic: "home-alerts", DeviceOfflineAlerts: true, DeviceBatteryAlerts: true}
	channel := &recordingAlertChannel{sent: make(chan Message, 64)}
	watcher, _, _, _ := newRawDeviceAlertWatcher(t, cfg, channel)
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				id := fmt.Sprintf("dev-%d", (worker+i)%4)
				obs := DeviceObservation{ID: id, Name: "Device", Availability: devices.OnlineAvailability, BatteryPercent: percent(float64(i % 40))}
				watcher.Observe(obs)
				if i%7 == 0 {
					watcher.Forget(id)
				}
				if i%11 == 0 {
					watcher.Reset()
				}
				obs.Availability = devices.OfflineAvailability
				watcher.Observe(obs)
			}
		}(worker)
	}
	wg.Wait()
}
