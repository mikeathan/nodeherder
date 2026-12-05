package systemhealth

import (
	"context"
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
