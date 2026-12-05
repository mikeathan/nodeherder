package systemhealth

import (
	"context"
	"node-herder/utils"
	"sync"
	"time"
)

const defaultPollInterval = 5 * time.Second

// Monitor polls a collector and broadcasts only when the operator-visible
// signature changes. It owns one goroutine and its timer chain; Stop is the
// parent context, and Wait joins the goroutine for tests and shutdown.
type Monitor struct {
	collector *Collector
	clock     utils.Clock
	interval  time.Duration
	broadcast func(Snapshot) error

	pollMu        sync.Mutex
	lastSignature string
	stateMu       sync.Mutex
	done          chan struct{}
}

// NewMonitor builds a monitor. A non-positive interval uses 5 seconds; a nil
// broadcast is allowed and still records the last signature.
func NewMonitor(collector *Collector, clock utils.Clock, interval time.Duration, broadcast func(Snapshot) error) *Monitor {
	if interval <= 0 {
		interval = defaultPollInterval
	}
	if clock == nil {
		clock = utils.NewRealClock()
	}
	return &Monitor{
		collector: collector,
		clock:     clock,
		interval:  interval,
		broadcast: broadcast,
	}
}

// Start begins polling and returns immediately. Calling Start again while the
// monitor is running is a no-op; the parent context owns shutdown.
func (m *Monitor) Start(ctx context.Context) {
	m.stateMu.Lock()
	if m.done != nil {
		m.stateMu.Unlock()
		return
	}
	done := make(chan struct{})
	m.done = done
	m.stateMu.Unlock()

	go m.loop(ctx, done)
}

// Wait blocks until the monitor goroutine exits. It returns immediately when the
// monitor was never started or has already stopped.
func (m *Monitor) Wait() {
	m.stateMu.Lock()
	done := m.done
	m.stateMu.Unlock()
	if done != nil {
		<-done
	}
}

// Poll collects one snapshot and broadcasts it when the signature changed. It
// returns true when a broadcast was attempted. Tests call it directly; Start
// calls it on the owned timer chain.
func (m *Monitor) Poll() bool {
	if m.collector == nil {
		return false
	}
	m.pollMu.Lock()
	defer m.pollMu.Unlock()

	snapshot := m.collector.Snapshot(m.clock.Now())
	signature := snapshot.signature()
	if signature == m.lastSignature {
		return false
	}
	m.lastSignature = signature
	if m.broadcast == nil {
		return true
	}
	if err := m.broadcast(snapshot); err != nil {
		// Health collection is not on the device path, so a failed publish must
		// stay local and must not re-enter the WebSocket logger hook.
		utils.LogLocalWarnf("system health broadcast failed: %v", err)
	}
	return true
}

func (m *Monitor) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	m.Poll()
	for {
		wake := make(chan struct{}, 1)
		timer := m.clock.AfterFunc(m.interval, func() {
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
		m.Poll()
	}
}
