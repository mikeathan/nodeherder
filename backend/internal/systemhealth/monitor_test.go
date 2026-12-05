package systemhealth

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestMonitorBroadcastsOnlyWhenSignatureChanges(t *testing.T) {
	var connected atomic.Bool
	connected.Store(true)
	sources := Sources{
		MQTT: func() MQTTTelemetry {
			return MQTTTelemetry{
				Connected:       connected.Load(),
				LastConnectedAt: time.Now().Add(-time.Minute),
				BridgeState:     "online",
			}
		},
		Integrations: func() IntegrationsTelemetry { return IntegrationsTelemetry{Available: true} },
	}
	collector := NewCollector(sources, "test", time.Now())
	updates := make(chan Snapshot, 4)
	monitor := NewMonitor(collector, nil, 10*time.Millisecond, func(snapshot Snapshot) error {
		updates <- snapshot
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	monitor.Start(ctx)
	defer func() {
		cancel()
		monitor.Wait()
	}()

	select {
	case <-updates:
	case <-time.After(time.Second):
		t.Fatal("monitor did not publish the initial snapshot")
	}

	connected.Store(false)
	select {
	case snapshot := <-updates:
		if snapshot.Status != StateDegraded {
			t.Fatalf("broadcast status = %q, want degraded", snapshot.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("monitor did not publish the changed snapshot")
	}

	if monitor.Poll() {
		t.Fatal("Poll broadcast an unchanged snapshot")
	}
}

func TestMonitorIgnoresBroadcastErrorsAndDuplicateStart(t *testing.T) {
	calls := 0
	monitor := NewMonitor(
		NewCollector(Sources{}, "", time.Now()),
		nil,
		time.Hour,
		func(Snapshot) error {
			calls++
			return errors.New("no clients")
		},
	)
	ctx, cancel := context.WithCancel(context.Background())
	monitor.Start(ctx)
	monitor.Start(ctx) // no-op
	monitor.Poll()     // unchanged signature
	cancel()
	monitor.Wait()
	if calls != 1 {
		t.Fatalf("broadcast calls = %d, want 1", calls)
	}
}
