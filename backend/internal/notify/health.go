package notify

import (
	"context"
	"node-herder/internal/systemhealth"
	"node-herder/models/settings"
	"node-herder/utils"
	"sync"
	"time"
)

// DefaultHealthPollInterval bounds how often the watcher re-reads the
// health snapshot. Degradations are operator events, not device data, so
// tens of seconds is responsive without busy polling.
const DefaultHealthPollInterval = 30 * time.Second

// HealthRepeatWindow caps re-alerts for a flapping component: after an
// onset/recovery alert, the next onset alert for the same component waits
// at least this long. A recovery sends only when its episode's onset was
// actually attempted (see healthComponentState.alerted).
const HealthRepeatWindow = 15 * time.Minute

const healthAlertTitle = "NodeHerder needs attention"

// healthComponent is one watched snapshot slice. evaluate maps a snapshot
// to (degraded, known); unknown slices (startup evidence gaps) are ignored.
type healthComponent struct {
	key      string
	onset    string
	recovery string
	evaluate func(systemhealth.Snapshot) (degraded bool, known bool)
}

var healthComponents = []healthComponent{
	{
		key:      "mqtt",
		onset:    "MQTT broker disconnected. Open System health for details.",
		recovery: "MQTT broker recovered.",
		evaluate: func(s systemhealth.Snapshot) (bool, bool) {
			switch s.MQTT.Status {
			case systemhealth.MQTTDisconnected:
				return true, true
			case systemhealth.MQTTConnected:
				return false, true
			default:
				return false, false
			}
		},
	},
	{
		key:      "storage",
		onset:    "Storage is degraded. Open System health for details.",
		recovery: "Storage recovered.",
		evaluate: func(s systemhealth.Snapshot) (bool, bool) {
			return s.Storage.Status == systemhealth.StateDegraded,
				s.Storage.Status == systemhealth.StateDegraded || s.Storage.Status == systemhealth.StateOK
		},
	},
	{
		key:      "integrations",
		onset:    "Integrations are unavailable. Open System health for details.",
		recovery: "Integrations recovered.",
		evaluate: func(s systemhealth.Snapshot) (bool, bool) {
			return s.Integrations.Status == systemhealth.StateDegraded,
				s.Integrations.Status == systemhealth.StateDegraded || s.Integrations.Status == systemhealth.StateOK
		},
	},
	{
		// The aggregate status is deliberately NOT watched: it is the union
		// of the slices above, so watching it would send a second alert for
		// one incident (MQTT down, for example). The bridge is separate
		// because Zigbee2MQTT can be offline while the broker link is fine.
		key:      "zigbee2mqtt",
		onset:    "Zigbee2MQTT is offline. Open System health for details.",
		recovery: "Zigbee2MQTT is back online.",
		evaluate: func(s systemhealth.Snapshot) (bool, bool) {
			return s.Zigbee2MQTT.Status == systemhealth.StateDegraded,
				s.Zigbee2MQTT.Status == systemhealth.StateDegraded || s.Zigbee2MQTT.Status == systemhealth.StateOK
		},
	},
}

// Watcher polls health snapshots and sends on component transitions.
// It owns one goroutine and its timer chain (mirroring
// systemhealth.Monitor); the parent context owns shutdown.
type Watcher struct {
	snapshot func() systemhealth.Snapshot
	dispatch *Dispatcher
	config   func() *settings.NotifyConfig
	clock    utils.Clock
	interval time.Duration

	mu       sync.Mutex
	states   map[string]*healthComponentState
	done     chan struct{}
	doneOnce sync.Once
	startMu  sync.Mutex
	started  bool
	ctx      context.Context
}

type healthComponentState struct {
	degraded bool
	// alerted records that an onset alert was attempted for the current
	// episode; recoveries only send after an attempted onset, so a
	// window-suppressed flap stays silent in both directions (spec 105 AC-08).
	// "Attempted", not "delivered": a failed/suppressed onset still arms
	// its recovery, matching the transition-consumed design (send errors
	// remain visible in dispatcher status).
	alerted bool
	// pendingOnset marks an onset suppressed by the repeat window; while the
	// component stays degraded, the alert is retried once the window
	// expires so a persistent outage is never silently hidden (spec 105 AC-08).
	pendingOnset bool
	lastAlertAt  time.Time
}

// NewWatcher builds a watcher. A nil dispatcher or snapshot func yields a
// watcher whose Poll is a no-op (hub wiring keeps both optional).
func NewWatcher(snapshot func() systemhealth.Snapshot, dispatch *Dispatcher, config func() *settings.NotifyConfig, clock utils.Clock, interval time.Duration) *Watcher {
	if clock == nil {
		clock = utils.NewRealClock()
	}
	if interval <= 0 {
		interval = DefaultHealthPollInterval
	}
	return &Watcher{
		snapshot: snapshot,
		dispatch: dispatch,
		config:   config,
		clock:    clock,
		interval: interval,
		states:   make(map[string]*healthComponentState),
	}
}

// Start begins polling on the owned timer chain; calling it twice is a
// no-op. The parent context owns shutdown.
func (w *Watcher) Start(ctx context.Context) {
	w.startMu.Lock()
	if w.started {
		w.startMu.Unlock()
		return
	}
	w.started = true
	w.done = make(chan struct{})
	done := w.done
	w.ctx = ctx
	w.startMu.Unlock()
	go w.loop(ctx, done)
}

// Wait blocks until the watcher goroutine exits (immediately if never
// started). Shutdown hooks call it after cancelling the parent context.
func (w *Watcher) Wait() {
	w.startMu.Lock()
	done := w.done
	w.startMu.Unlock()
	if done != nil {
		<-done
	}
}

// Poll reads one snapshot and sends transition alerts. It returns true
// when at least one send was attempted. Tests call Poll directly; Start
// calls it on the timer chain.
func (w *Watcher) Poll() bool {
	if w.dispatch == nil || w.snapshot == nil {
		return false
	}
	cfg := w.currentConfig()
	if cfg == nil || !cfg.Enabled || !cfg.HealthAlerts {
		// Disabled: forget transition state so enabling later treats a
		// currently-degraded component as a fresh onset, not a recovery.
		w.mu.Lock()
		w.states = make(map[string]*healthComponentState)
		w.mu.Unlock()
		return false
	}

	snapshot := w.snapshot()
	now := w.clock.Now()

	// Decide transitions under the lock, send outside it: a slow provider
	// (bounded 10 s per attempt) must never stall the poll loop, state
	// readers, or shutdown joining. States are updated before sending, so
	// a concurrent Poll cannot double-generate the same transition.
	var outgoing []Message
	w.mu.Lock()
	for _, component := range healthComponents {
		degraded, known := component.evaluate(snapshot)
		if !known {
			continue
		}
		state := w.states[component.key]
		if state == nil {
			state = &healthComponentState{}
			w.states[component.key] = state
		}
		switch {
		case degraded && !state.degraded:
			state.degraded = true
			if !state.lastAlertAt.IsZero() && now.Sub(state.lastAlertAt) < HealthRepeatWindow {
				state.pendingOnset = true
				continue
			}
			state.lastAlertAt = now
			state.alerted = true
			state.pendingOnset = false
			outgoing = append(outgoing, Message{Title: healthAlertTitle, Body: component.onset, Priority: 4})
		case degraded && state.degraded && state.pendingOnset:
			// Still degraded after a window-suppressed onset: alert now that
			// the window has elapsed instead of hiding the ongoing outage.
			if !state.lastAlertAt.IsZero() && now.Sub(state.lastAlertAt) >= HealthRepeatWindow {
				state.lastAlertAt = now
				state.alerted = true
				state.pendingOnset = false
				outgoing = append(outgoing, Message{Title: healthAlertTitle, Body: component.onset, Priority: 4})
			}
		case !degraded && state.degraded:
			state.degraded = false
			state.pendingOnset = false
			if state.alerted {
				state.alerted = false
				state.lastAlertAt = now
				outgoing = append(outgoing, Message{Title: healthAlertTitle, Body: component.recovery, Priority: 3})
			}
		}
	}
	w.mu.Unlock()

	// Send errors are recorded by the dispatcher status; the watcher
	// intentionally does not retry each poll (the transition is consumed
	// so a dead server cannot spam). Sends ride the loop context so hub
	// shutdown cancels in-flight attempts instead of outliving them.
	sendCtx := w.sendContext()
	for _, msg := range outgoing {
		_ = w.dispatch.Send(sendCtx, msg)
	}
	return len(outgoing) > 0
}

// sendContext returns the Start context (cancellation reaches in-flight
// sends), or Background for direct Poll callers (tests).
func (w *Watcher) sendContext() context.Context {
	w.startMu.Lock()
	defer w.startMu.Unlock()
	if w.ctx != nil {
		return w.ctx
	}
	return context.Background()
}

func (w *Watcher) loop(ctx context.Context, done chan struct{}) {
	defer w.doneOnce.Do(func() { close(done) })
	w.Poll()
	for {
		wake := make(chan struct{}, 1)
		timer := w.clock.AfterFunc(w.interval, func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
		}
		if ctx.Err() != nil {
			return
		}
		w.Poll()
	}
}

func (w *Watcher) currentConfig() *settings.NotifyConfig {
	if w.config == nil {
		return nil
	}
	return w.config()
}
