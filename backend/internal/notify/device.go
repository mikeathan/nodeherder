package notify

import (
	"context"
	"fmt"
	"math"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/utils"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// LowBatteryAlertPercent is the shared low-battery threshold for device alerts.
// It matches the frontend's low-battery attention labels (spec 134): values
// below 20% alert, values at or above 20% recover.
const LowBatteryAlertPercent = 20.0

// DefaultStartupSettleWindow is the bounded startup period during which device
// observations only establish baselines. Retained MQTT state and availability
// frames can arrive in either order after reconnect; treating both as baseline
// prevents replay ordering from producing a false offline alert (spec 134 AC-07).
const DefaultStartupSettleWindow = 5 * time.Second

// maxDeviceNameRunes bounds the friendly name embedded in outbound messages.
const maxDeviceNameRunes = 80

// devicePendingCapacity bounds alerts waiting for the single delivery worker.
// Observation never waits for queue space or network I/O.
const devicePendingCapacity = 64

const (
	offlineAlertPriority            = 4
	offlineRecoveryAlertPriority    = 3
	lowBatteryAlertPriority         = 3
	lowBatteryRecoveryAlertPriority = 2
)

type deviceAlertKind uint8

const (
	alertOffline deviceAlertKind = iota + 1
	alertBattery
)

// DeviceObservation is one complete observed snapshot of a device's alert
// inputs. Callers supply current values from safe device getters; nil
// BatteryPercent or UnknownAvailability means that signal is not known yet.
// Disabled devices clear their alert state without emitting messages.
type DeviceObservation struct {
	ID             string
	Name           string
	Availability   devices.AvailabilityType
	BatteryPercent *float64
	Disabled       bool
}

type queuedAlert struct {
	deviceID string
	kind     deviceAlertKind
	message  Message
}

type activeAlert struct {
	deviceID string
	kind     deviceAlertKind
	cancel   context.CancelFunc
}

type pendingSend struct {
	ctx     context.Context
	cancel  context.CancelFunc
	message Message
	active  *activeAlert
}

type deviceAlertState struct {
	availabilityKnown bool
	offline           bool
	offlineAlerted    bool
	offlineEnabled    bool

	batteryKnown   bool
	lowBattery     bool
	batteryAlerted bool
	batteryEnabled bool
}

// DeviceWatcher turns observed device availability and battery transitions into
// bounded outbound messages through the shared Dispatcher (spec 134). State is
// in-memory only: the first valid observation of each hazard and the bounded
// startup settle window are silent baselines, and disabling/removing a device or
// an option resets that baseline. Observe/Forget/Reset only lock briefly and
// enqueue; one owned worker performs serial bounded sends so device lanes never
// wait on network I/O.
type DeviceWatcher struct {
	dispatch *Dispatcher
	config   func() *settings.NotifyConfig
	clock    utils.Clock

	mu            sync.Mutex
	states        map[string]*deviceAlertState
	queue         []queuedAlert
	active        *activeAlert
	stopped       bool
	settling      bool
	settlingUntil time.Time

	wake chan struct{}

	startMu sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// NewDeviceWatcher builds a device-alert watcher over the shared dispatcher.
// A nil dispatcher or config provider makes observation a no-op; a nil clock
// uses the real clock. The caller owns Start/Wait/Shutdown lifecycle alongside
// the hub context.
func NewDeviceWatcher(dispatch *Dispatcher, config func() *settings.NotifyConfig, clock utils.Clock) *DeviceWatcher {
	if clock == nil {
		clock = utils.NewRealClock()
	}
	return &DeviceWatcher{
		dispatch: dispatch,
		config:   config,
		clock:    clock,
		states:   make(map[string]*deviceAlertState),
		settling: true,
		wake:     make(chan struct{}, 1),
	}
}

// Start begins the owned delivery worker and its bounded startup baseline
// window. Calling Start more than once is a no-op; the parent context or
// Shutdown stops the worker and Wait joins it.
func (w *DeviceWatcher) Start(ctx context.Context) {
	if w == nil {
		return
	}
	w.startMu.Lock()
	if w.started {
		w.startMu.Unlock()
		return
	}
	w.started = true
	if ctx == nil {
		ctx = context.Background()
	}
	workerCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.done = make(chan struct{})
	done := w.done
	w.startMu.Unlock()

	w.mu.Lock()
	w.stopped = false
	w.settling = true
	w.settlingUntil = w.clock.Now().Add(DefaultStartupSettleWindow)
	w.mu.Unlock()

	context.AfterFunc(workerCtx, w.markStopped)
	go w.loop(workerCtx, done)
}

// Shutdown stops accepting observations, clears memory-only state and pending
// alerts, and cancels an in-flight delivery. It is safe to call more than once.
func (w *DeviceWatcher) Shutdown() {
	if w == nil {
		return
	}
	w.startMu.Lock()
	cancel := w.cancel
	w.startMu.Unlock()
	if cancel != nil {
		cancel()
	}
	w.markStopped()
}

// Wait blocks until the delivery worker exits (immediately if never started).
func (w *DeviceWatcher) Wait() {
	if w == nil {
		return
	}
	w.startMu.Lock()
	done := w.done
	w.startMu.Unlock()
	if done != nil {
		<-done
	}
}

// WaitContext waits for the worker to exit until ctx is done. It returns true
// when the worker joined and false when ctx ended first.
func (w *DeviceWatcher) WaitContext(ctx context.Context) bool {
	if w == nil {
		return true
	}
	w.startMu.Lock()
	done := w.done
	w.startMu.Unlock()
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

func (w *DeviceWatcher) markStopped() {
	w.mu.Lock()
	w.stopped = true
	clear(w.states)
	w.queue = nil
	w.cancelActiveLocked(nil)
	w.mu.Unlock()
}

// Observe applies one complete device snapshot. It never performs network I/O;
// outgoing notifications are queued for the owned worker. Unknown device IDs,
// unwired watchers and stopped watchers are ignored.
func (w *DeviceWatcher) Observe(obs DeviceObservation) {
	if w == nil || w.dispatch == nil || w.config == nil || obs.ID == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.stopped {
		return
	}
	cfg := w.config()
	if cfg == nil || !cfg.Enabled {
		clear(w.states)
		w.queue = nil
		w.cancelActiveLocked(nil)
		return
	}
	if obs.Disabled {
		delete(w.states, obs.ID)
		w.dropDeviceLocked(obs.ID)
		return
	}
	if w.settling && !w.settlingUntil.IsZero() && !w.clock.Now().Before(w.settlingUntil) {
		w.settling = false
	}
	baselineOnly := w.settling

	state := w.states[obs.ID]
	if state == nil {
		state = &deviceAlertState{
			offlineEnabled: cfg.DeviceOfflineAlerts,
			batteryEnabled: cfg.DeviceBatteryAlerts,
		}
		w.states[obs.ID] = state
	}
	w.observeAvailabilityLocked(state, obs, cfg, baselineOnly)
	w.observeBatteryLocked(state, obs, cfg, baselineOnly)
}

// Forget removes one device's alert episode state and pending alerts without
// sending anything. It is used on device removal and explicit config changes.
func (w *DeviceWatcher) Forget(deviceID string) {
	if w == nil || deviceID == "" {
		return
	}
	w.mu.Lock()
	delete(w.states, deviceID)
	w.dropDeviceLocked(deviceID)
	w.mu.Unlock()
}

// dropDeviceLocked removes pending alerts for one device. Caller holds w.mu.
func (w *DeviceWatcher) dropDeviceLocked(deviceID string) {
	kept := w.queue[:0]
	for _, item := range w.queue {
		if item.deviceID != deviceID {
			kept = append(kept, item)
		}
	}
	clear(w.queue[len(kept):])
	w.queue = kept
	w.cancelActiveLocked(func(active *activeAlert) bool { return active.deviceID == deviceID })
}

// dropDeviceKindLocked removes pending alerts of one kind for one device.
// Caller holds w.mu.
func (w *DeviceWatcher) dropDeviceKindLocked(deviceID string, kind deviceAlertKind) {
	kept := w.queue[:0]
	for _, item := range w.queue {
		if item.deviceID != deviceID || item.kind != kind {
			kept = append(kept, item)
		}
	}
	clear(w.queue[len(kept):])
	w.queue = kept
	w.cancelActiveLocked(func(active *activeAlert) bool {
		return active.deviceID == deviceID && active.kind == kind
	})
}

// cancelActiveLocked cancels the in-flight delivery when matches accepts it
// (nil matches everything). Caller holds w.mu.
func (w *DeviceWatcher) cancelActiveLocked(matches func(*activeAlert) bool) {
	if w.active == nil || (matches != nil && !matches(w.active)) {
		return
	}
	w.active.cancel()
	w.active = nil
}

// Reset clears every device alert baseline and pending alert without sending
// anything, and cancels any in-flight delivery. Saving notification settings
// uses it so turning an alert option on starts from the current observed state
// rather than replaying earlier conditions or delivering queued alerts from
// the previous settings.
func (w *DeviceWatcher) Reset() {
	if w == nil {
		return
	}
	w.mu.Lock()
	clear(w.states)
	w.queue = nil
	w.cancelActiveLocked(nil)
	w.mu.Unlock()
}

// observeAvailabilityLocked updates one device's offline episode. Caller holds
// w.mu. Baseline rules: the first valid observation, startup settle window,
// option-off, and option re-enable never alert; only an online->offline
// transition can arm onset and only an armed episode sends recovery.
func (w *DeviceWatcher) observeAvailabilityLocked(state *deviceAlertState, obs DeviceObservation, cfg *settings.NotifyConfig, baselineOnly bool) {
	valid := obs.Availability == devices.OnlineAvailability || obs.Availability == devices.OfflineAvailability
	allowed := cfg.DeviceOfflineAlerts
	if !allowed {
		state.offlineEnabled = false
		state.offlineAlerted = false
		w.dropDeviceKindLocked(obs.ID, alertOffline)
		if valid {
			state.availabilityKnown = true
			state.offline = obs.Availability == devices.OfflineAvailability
		}
		return
	}
	if baselineOnly || !state.offlineEnabled {
		state.offlineEnabled = true
		state.offlineAlerted = false
		if valid {
			state.availabilityKnown = true
			state.offline = obs.Availability == devices.OfflineAvailability
		} else {
			state.availabilityKnown = false
		}
		return
	}
	if !valid {
		return
	}
	offline := obs.Availability == devices.OfflineAvailability
	if !state.availabilityKnown {
		state.availabilityKnown = true
		state.offline = offline
		state.offlineAlerted = false
		return
	}
	name := sanitizeDeviceName(obs.Name)
	switch {
	case offline && !state.offline:
		state.offline = true
		if w.enqueueLocked(obs.ID, alertOffline, Message{Title: "Device offline", Body: name + " is offline.", Priority: offlineAlertPriority}) {
			state.offlineAlerted = true
		}
	case !offline && state.offline:
		state.offline = false
		if state.offlineAlerted {
			w.enqueueLocked(obs.ID, alertOffline, Message{Title: "Device back online", Body: name + " is back online.", Priority: offlineRecoveryAlertPriority})
			state.offlineAlerted = false
		}
	}
}

// observeBatteryLocked updates one device's low-battery episode. Caller holds
// w.mu. Missing/invalid readings leave battery state unchanged; the first valid
// reading, startup settle window, and option re-enable are baselines and never
// alert.
func (w *DeviceWatcher) observeBatteryLocked(state *deviceAlertState, obs DeviceObservation, cfg *settings.NotifyConfig, baselineOnly bool) {
	allowed := cfg.DeviceBatteryAlerts
	valid := obs.BatteryPercent != nil && validBatteryPercent(*obs.BatteryPercent)
	if !allowed {
		state.batteryEnabled = false
		state.batteryAlerted = false
		w.dropDeviceKindLocked(obs.ID, alertBattery)
		if valid {
			state.batteryKnown = true
			state.lowBattery = *obs.BatteryPercent < LowBatteryAlertPercent
		}
		return
	}
	if baselineOnly || !state.batteryEnabled {
		state.batteryEnabled = true
		state.batteryAlerted = false
		if valid {
			state.batteryKnown = true
			state.lowBattery = *obs.BatteryPercent < LowBatteryAlertPercent
		} else {
			state.batteryKnown = false
		}
		return
	}
	if !valid {
		return
	}
	value := *obs.BatteryPercent
	low := value < LowBatteryAlertPercent
	if !state.batteryKnown {
		state.batteryKnown = true
		state.lowBattery = low
		state.batteryAlerted = false
		return
	}
	name := sanitizeDeviceName(obs.Name)
	switch {
	case low && !state.lowBattery:
		state.lowBattery = true
		body := fmt.Sprintf("%s battery is low (%s%%).", name, formatBatteryPercent(value))
		if w.enqueueLocked(obs.ID, alertBattery, Message{Title: "Low battery", Body: body, Priority: lowBatteryAlertPriority}) {
			state.batteryAlerted = true
		}
	case !low && state.lowBattery:
		state.lowBattery = false
		if state.batteryAlerted {
			body := fmt.Sprintf("%s battery is back at %s%%.", name, formatBatteryPercent(value))
			w.enqueueLocked(obs.ID, alertBattery, Message{Title: "Battery recovered", Body: body, Priority: lowBatteryRecoveryAlertPriority})
			state.batteryAlerted = false
		}
	}
}

// enqueueLocked appends one message to the bounded pending queue and wakes the
// worker. Caller holds w.mu. Overflow drops the newest alert with a bounded log
// and returns false so the caller does not arm a recovery that has no onset.
func (w *DeviceWatcher) enqueueLocked(deviceID string, kind deviceAlertKind, msg Message) bool {
	if len(w.queue) >= devicePendingCapacity {
		utils.LogWarnf("device alert queue full: dropping pending alert")
		return false
	}
	w.queue = append(w.queue, queuedAlert{deviceID: deviceID, kind: kind, message: msg})
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return true
}

// beginNext pops one pending alert and marks its delivery context active so a
// reset/forget/option-off can cancel it. Stops accepting work when the worker
// context is done or the watcher is stopped.
func (w *DeviceWatcher) beginNext(parent context.Context) (pendingSend, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || parent.Err() != nil || len(w.queue) == 0 {
		return pendingSend{}, false
	}
	item := w.queue[0]
	w.queue = w.queue[1:]
	if len(w.queue) == 0 {
		w.queue = nil
	}
	sendCtx, cancel := context.WithCancel(parent)
	active := &activeAlert{deviceID: item.deviceID, kind: item.kind, cancel: cancel}
	w.active = active
	return pendingSend{ctx: sendCtx, cancel: cancel, message: item.message, active: active}, true
}

func (w *DeviceWatcher) finishSend(send pendingSend) {
	send.cancel()
	w.mu.Lock()
	if w.active == send.active {
		w.active = nil
	}
	w.mu.Unlock()
}

func (w *DeviceWatcher) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer w.markStopped()
	for {
		if ctx.Err() != nil {
			return
		}
		if send, ok := w.beginNext(ctx); ok {
			_ = w.dispatch.Send(send.ctx, send.message)
			w.finishSend(send)
			continue
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
	}
}

func validBatteryPercent(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 100
}

func formatBatteryPercent(value float64) string {
	floored := math.Floor(value*10) / 10
	return strconv.FormatFloat(floored, 'f', -1, 64)
}

// sanitizeDeviceName bounds and flattens a friendly name for outbound text.
// Control characters and whitespace runs collapse to one space; empty names use
// a generic fallback so messages never contain unbounded household labels.
func sanitizeDeviceName(name string) string {
	var builder strings.Builder
	lastSpace := false
	for _, r := range name {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			if lastSpace {
				continue
			}
			r = ' '
			lastSpace = true
		} else {
			lastSpace = false
		}
		builder.WriteRune(r)
	}
	cleaned := strings.TrimSpace(builder.String())
	runes := []rune(cleaned)
	if len(runes) > maxDeviceNameRunes {
		cleaned = strings.TrimSpace(string(runes[:maxDeviceNameRunes]))
	}
	if cleaned == "" {
		return "Unnamed device"
	}
	return cleaned
}
