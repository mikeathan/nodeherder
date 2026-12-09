package systemhealth

import (
	"encoding/json"
	metricsdomain "node-herder/internal/metrics/domain"
	"strings"
	"testing"
	"time"
)

func healthySources(now time.Time) Sources {
	return Sources{
		MQTT: func() MQTTTelemetry {
			return MQTTTelemetry{
				Connected:          true,
				LastConnectedAt:    now.Add(-time.Minute),
				LastMessageAt:      now.Add(-time.Second),
				BridgeState:        "online",
				BridgeStateAt:      now.Add(-time.Minute),
				ConnectAttemptedAt: now.Add(-time.Minute),
			}
		},
		Storage: func() StorageUsage {
			return StorageUsage{DiskFreeBytes: 90, DiskTotalBytes: 100, Entries: []StorageEntry{{ID: "metrics", Label: "Metrics database"}}}
		},
		Maintenance: func() MaintenanceTelemetry {
			return MaintenanceTelemetry{LastStartedAt: now.Add(-time.Hour), LastFinishedAt: now.Add(-time.Hour)}
		},
		Lanes:     func() LanesStatus { return LanesStatus{Busy: 1, Queued: 2, Capacity: 10, Rejected: 1} },
		WebSocket: func() WebSocketStatus { return WebSocketStatus{SessionErrors: 1} },
		Integrations: func() IntegrationsTelemetry {
			return IntegrationsTelemetry{Available: true, Capacity: 64}
		},
	}
}

func snapshotWith(t *testing.T, mutate func(*Sources)) Snapshot {
	t.Helper()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sources := healthySources(now)
	if mutate != nil {
		mutate(&sources)
	}
	return NewCollector(sources, "1.2.3", now.Add(-time.Minute)).Snapshot(now)
}

func TestSnapshotAggregatesHealthyState(t *testing.T) {
	snapshot := snapshotWith(t, nil)
	if snapshot.Status != StateOK || snapshot.Version != "1.2.3" || snapshot.UptimeSeconds != 60 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if snapshot.MQTT.Status != MQTTConnected || snapshot.Zigbee2MQTT.State != BridgeOnline || snapshot.Storage.Status != StateOK {
		t.Fatalf("component statuses = %+v %+v %+v", snapshot.MQTT, snapshot.Zigbee2MQTT, snapshot.Storage)
	}
}

func TestSnapshotKeepsStartupUnknownThenDegrades(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sources := healthySources(now)
	sources.MQTT = func() MQTTTelemetry {
		return MQTTTelemetry{ConnectAttemptedAt: now.Add(-10 * time.Second)}
	}
	snapshot := NewCollector(sources, "", now.Add(-time.Minute)).Snapshot(now)
	if snapshot.MQTT.Status != MQTTUnknown || snapshot.Status != StateUnknown {
		t.Fatalf("startup snapshot = %+v / %+v", snapshot.MQTT, snapshot.Status)
	}

	sources.MQTT = func() MQTTTelemetry {
		return MQTTTelemetry{ConnectAttemptedAt: now.Add(-31 * time.Second)}
	}
	snapshot = NewCollector(sources, "", now.Add(-time.Minute)).Snapshot(now)
	if snapshot.MQTT.Status != MQTTDisconnected || snapshot.Status != StateDegraded {
		t.Fatalf("expired startup snapshot = %+v / %+v", snapshot.MQTT, snapshot.Status)
	}
}

func TestMQTTStateSkipsOtherSources(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	called := false
	collector := NewCollector(Sources{
		MQTT: func() MQTTTelemetry { return MQTTTelemetry{Connected: true} },
		Storage: func() StorageUsage {
			called = true
			return StorageUsage{}
		},
	}, "", now.Add(-time.Minute))

	if got := collector.MQTTState(now); got != MQTTConnected {
		t.Fatalf("state = %q, want connected", got)
	}
	if called {
		t.Fatal("MQTTState called the storage source")
	}

	disconnected := NewCollector(Sources{
		MQTT: func() MQTTTelemetry {
			return MQTTTelemetry{LastConnectedAt: now.Add(-time.Minute), ConnectAttemptedAt: now.Add(-time.Minute)}
		},
	}, "", now.Add(-2*time.Minute))
	if got := disconnected.MQTTState(now); got != MQTTDisconnected {
		t.Fatalf("state = %q, want disconnected", got)
	}

	unknown := NewCollector(Sources{MQTT: func() MQTTTelemetry {
		return MQTTTelemetry{ConnectAttemptedAt: now.Add(-time.Second)}
	}}, "", now.Add(-time.Minute))
	if got := unknown.MQTTState(now); got != MQTTUnknown {
		t.Fatalf("state = %q, want unknown", got)
	}
}

func TestSnapshotDegradesOnLossOfflineStorageAndIntegrations(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*Sources, time.Time)
	}{
		{"mqtt loss", func(s *Sources, now time.Time) {
			s.MQTT = func() MQTTTelemetry {
				return MQTTTelemetry{LastConnectedAt: now.Add(-time.Minute), LastError: "connection_lost", LastErrorAt: now}
			}
		}},
		{"bridge offline", func(s *Sources, now time.Time) {
			s.MQTT = func() MQTTTelemetry { return MQTTTelemetry{Connected: true, BridgeState: "offline"} }
		}},
		{"low disk", func(s *Sources, now time.Time) {
			s.Storage = func() StorageUsage { return StorageUsage{DiskFreeBytes: 4, DiskTotalBytes: 100} }
		}},
		{"prune failure", func(s *Sources, now time.Time) {
			s.Maintenance = func() MaintenanceTelemetry { return MaintenanceTelemetry{LastError: "prune_failed"} }
		}},
		{"integrations unavailable", func(s *Sources, now time.Time) {
			s.Integrations = func() IntegrationsTelemetry { return IntegrationsTelemetry{Available: false, Error: "unavailable"} }
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sources := healthySources(now)
			tt.mutate(&sources, now)
			snapshot := NewCollector(sources, "", now).Snapshot(now)
			if snapshot.Status != StateDegraded {
				t.Fatalf("status = %q, want degraded; snapshot = %+v", snapshot.Status, snapshot)
			}
		})
	}
}

func TestSnapshotKeepsUnknownBridgeStateOutOfAggregateFailure(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sources := healthySources(now)
	sources.MQTT = func() MQTTTelemetry {
		return MQTTTelemetry{Connected: true, BridgeState: "unknown"}
	}
	snapshot := NewCollector(sources, "", now).Snapshot(now)
	if snapshot.Zigbee2MQTT.Status != StateUnknown || snapshot.Zigbee2MQTT.State != BridgeUnknown {
		t.Fatalf("bridge = %+v, want unknown", snapshot.Zigbee2MQTT)
	}
	if snapshot.Status != StateOK {
		t.Fatalf("aggregate = %q, want ok when only the bridge state is unknown", snapshot.Status)
	}
}

func TestSignatureIgnoresVolatileFields(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	first := NewCollector(healthySources(now), "1", now).Snapshot(now)
	second := NewCollector(healthySources(now), "1", now).Snapshot(now.Add(time.Minute))
	second.Storage.DataDirBytes = 9999
	second.Lanes.Queued = 99
	second.WebSocket.SessionErrors = 99
	second.MQTT.LastMessageAt = timePtr(now.Add(time.Minute))
	if first.signature() != second.signature() {
		t.Fatalf("volatile fields changed the signature:\n%s\n%s", first.signature(), second.signature())
	}

	second.MQTT.Reconnects = 1
	if first.signature() == second.signature() {
		t.Fatal("reconnects did not change the signature")
	}
}

func TestSnapshotPayloadIsBoundedAndFreeOfHouseholdIdentifiers(t *testing.T) {
	snapshot := snapshotWith(t, nil)
	payload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) >= 8*1024 {
		t.Fatalf("health payload = %d bytes, want under 8 KiB", len(payload))
	}
	text := strings.ToLower(string(payload))
	for _, forbidden := range []string{"zigbee2mqtt/", "/var/", "password", "token", "0x"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("payload contains %q: %s", forbidden, payload)
		}
	}

	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"status", "generatedAt", "uptimeSeconds", "version", "mqtt", "zigbee2mqtt", "storage", "lanes", "websocket", "integrations"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("payload lacks %q: %s", key, payload)
		}
	}
}

func TestBridgeStateIsUnknownWhenBrokerLinkIsDown(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sources := healthySources(now)
	sources.MQTT = func() MQTTTelemetry {
		return MQTTTelemetry{
			LastConnectedAt: now.Add(-time.Minute),
			BridgeState:     "online",
			BridgeStateAt:   now.Add(-time.Minute),
		}
	}
	snapshot := NewCollector(sources, "", now).Snapshot(now)
	if snapshot.Zigbee2MQTT.State != BridgeUnknown || snapshot.Zigbee2MQTT.Status != StateUnknown {
		t.Fatalf("bridge = %+v, want unknown while MQTT is disconnected", snapshot.Zigbee2MQTT)
	}
	if snapshot.Status != StateDegraded {
		t.Fatalf("aggregate = %q, want degraded from MQTT loss", snapshot.Status)
	}
}

func TestSnapshotProjectsMetricsCounters(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snapshot := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{
				LastStartedAt: now.Add(-time.Hour), LastFinishedAt: now.Add(-time.Hour),
				WriteCount: 42, WriteFailures: 1, FlushCount: 3, QueryCount: 7, PrunedReadings: 11,
				LastWriteAt: now.Add(-time.Minute), LastWriteError: "write_failed",
				MigrationState: "complete",
			}
		}
	})
	if snapshot.Storage.MetricsWrites != 42 || snapshot.Storage.MetricsWriteFailures != 1 ||
		snapshot.Storage.MetricsFlushes != 3 || snapshot.Storage.MetricsQueries != 7 ||
		snapshot.Storage.MetricsPrunedReadings != 11 || snapshot.Storage.LastMetricsWriteError != "write_failed" ||
		snapshot.Storage.MetricsMigrationState != "complete" {
		t.Fatalf("metrics counters = %+v", snapshot.Storage)
	}
	if snapshot.Status != StateOK {
		// A write error is operator-visible but does not degrade the whole hub; prune errors do.
		t.Fatalf("write-only failure degraded status: %s", snapshot.Status)
	}
}

func TestFailedMetricsMigrationDegradesStorage(t *testing.T) {
	snapshot := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{MigrationState: "failed", MigrationError: "migration_failed"}
		}
	})
	if snapshot.Storage.MetricsMigrationState != "failed" || snapshot.Storage.MetricsMigrationError != "migration_failed" {
		t.Fatalf("migration fields = %+v", snapshot.Storage)
	}
	if snapshot.Storage.Status != StateDegraded || snapshot.Status != StateDegraded {
		t.Fatalf("failed migration status = %q/%q, want degraded", snapshot.Storage.Status, snapshot.Status)
	}
}

func TestSnapshotProjectsRollupState(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snapshot := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{
				RollupState: "ready", RollupThrough: now.Add(-time.Minute),
				RollupFailures: 2, RollupError: "",
			}
		}
	})
	if snapshot.Storage.MetricsRollupState != "ready" || snapshot.Storage.MetricsRollupFailures != 2 ||
		snapshot.Storage.MetricsRollupThrough == nil || !snapshot.Storage.MetricsRollupThrough.Equal(now.Add(-time.Minute)) {
		t.Fatalf("rollup fields = %+v", snapshot.Storage)
	}
	if snapshot.Status != StateOK {
		t.Fatalf("ready rollups degraded status: %s", snapshot.Status)
	}
}

func TestFailedRollupsDegradeStorage(t *testing.T) {
	snapshot := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{RollupState: "failed", RollupError: "rollup_failed"}
		}
	})
	if snapshot.Storage.MetricsRollupState != "failed" || snapshot.Storage.Status != StateDegraded || snapshot.Status != StateDegraded {
		t.Fatalf("failed rollup status = %+v / %q", snapshot.Storage, snapshot.Status)
	}
}

func TestMigrationFailureStateMatchesDomain(t *testing.T) {
	if failedState != metricsdomain.MigrationStateFailed {
		t.Fatalf("migration failure state = %q, domain = %q", failedState, metricsdomain.MigrationStateFailed)
	}
}

func TestRollupProgressChangesHealthSignature(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{RollupState: "ready", RollupThrough: now.Add(-time.Minute)}
		}
	})
	second := snapshotWith(t, func(s *Sources) {
		s.Maintenance = func() MaintenanceTelemetry {
			return MaintenanceTelemetry{RollupState: "ready", RollupThrough: now}
		}
	})
	if first.signature() == second.signature() {
		t.Fatal("rollup watermark did not change the health signature")
	}
}

func TestSnapshotNotificationsSectionAndSignature(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sources := healthySources(now)
	lastSent := now.Add(-time.Minute)
	sources.Notifications = func() NotificationsTelemetry {
		return NotificationsTelemetry{Configured: true, LastError: "send_failed", LastSentAt: &lastSent}
	}
	snapshot := NewCollector(sources, "1", now).Snapshot(now)
	if snapshot.Notifications == nil {
		t.Fatal("notifications section missing when source is wired")
	}
	if !snapshot.Notifications.Configured || snapshot.Notifications.LastError != "send_failed" {
		t.Fatalf("notifications = %+v", snapshot.Notifications)
	}
	if snapshot.Status != StateOK {
		t.Fatalf("notification failures must stay informational, aggregate = %s", snapshot.Status)
	}

	// Without a source the section is omitted entirely (old shape).
	plain := NewCollector(healthySources(now), "1", now).Snapshot(now)
	if plain.Notifications != nil {
		t.Fatalf("notifications = %+v, want nil without a source", plain.Notifications)
	}

	// A changed last-error category changes the broadcast signature.
	sources.Notifications = func() NotificationsTelemetry {
		return NotificationsTelemetry{Configured: true, LastError: "", LastSentAt: &lastSent}
	}
	changed := NewCollector(sources, "1", now).Snapshot(now)
	if snapshot.signature() == changed.signature() {
		t.Fatal("notification error change did not change the signature")
	}
}
