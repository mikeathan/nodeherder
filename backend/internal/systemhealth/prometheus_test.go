package systemhealth

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPrometheusRenderIncludesOperationalFamiliesAndEscapesLabels(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		Status:        StateDegraded,
		Version:       `1.2.3"beta`,
		GeneratedAt:   now,
		UptimeSeconds: 3600,
		MQTT: MQTTStatus{
			Status:     MQTTDisconnected,
			Reconnects: 4,
		},
		Zigbee2MQTT: ZigbeeStatus{State: BridgeOffline},
		Storage: StorageStatus{
			StorageUsage: StorageUsage{
				Entries:        []StorageEntry{{ID: "metrics", Label: "Metrics database", Bytes: 1234}, {ID: "logs", Label: "Logs", Bytes: 99}},
				DataDirBytes:   4096,
				DiskFreeBytes:  50,
				DiskTotalBytes: 100,
				LowDisk:        true,
			},
			LastMetricsPruneError: "prune_failed",
			MetricsWrites:         42,
			MetricsWriteFailures:  1,
			MetricsFlushes:        3,
			MetricsQueries:        7,
			MetricsPrunedReadings: 11,
			MetricsMigrationState: "complete",
			MetricsRollupState:    "ready",
			MetricsRollupFailures: 2,
		},
		Lanes:         LanesStatus{Busy: 1, Queued: 2, Capacity: 10, Rejected: 3},
		WebSocket:     WebSocketStatus{SessionErrors: 4, ClientDrops: 5, DroppedFrames: 6, OversizedFrames: 7},
		Integrations:  IntegrationsStatus{Status: StateOK, Available: true, QueueDepth: 1, Running: 2, Capacity: 8, present: true},
		Notifications: &NotificationsStatus{Configured: true, SentCount: 9, SuppressedCount: 2, LastSentAt: &now},
	}
	body := Prometheus(snapshot)
	for _, want := range []string{
		`# HELP nodeherder_info NodeHerder build information.`,
		`nodeherder_info{version="1.2.3\"beta"} 1`,
		`nodeherder_hub_status{status="degraded"} 1`,
		`nodeherder_hub_status{status="ok"} 0`,
		`nodeherder_uptime_seconds 3600`,
		`nodeherder_mqtt_connected 0`,
		`nodeherder_mqtt_reconnects_total 4`,
		`nodeherder_zigbee_bridge_state{state="offline"} 1`,
		`nodeherder_storage_bytes{id="metrics"} 1234`,
		`nodeherder_storage_bytes{id="logs"} 99`,
		`nodeherder_data_dir_bytes 4096`,
		`nodeherder_disk_low 1`,
		`nodeherder_metrics_writes_total 42`,
		`nodeherder_metrics_write_failures_total 1`,
		`nodeherder_metrics_flushes_total 3`,
		`nodeherder_metrics_queries_total 7`,
		`nodeherder_metrics_pruned_readings_total 11`,
		`nodeherder_metrics_migration_state{state="complete"} 1`,
		`nodeherder_metrics_rollup_state{state="ready"} 1`,
		`nodeherder_metrics_rollup_failures_total 2`,
		`nodeherder_lanes_busy 1`,
		`nodeherder_lanes_queued 2`,
		`nodeherder_lanes_capacity 10`,
		`nodeherder_lanes_rejected_total 3`,
		`nodeherder_ws_session_errors_total 4`,
		`nodeherder_ws_client_drops_total 5`,
		`nodeherder_ws_dropped_frames_total 6`,
		`nodeherder_ws_oversized_frames_total 7`,
		`nodeherder_integrations_available 1`,
		`nodeherder_integrations_queue_depth 1`,
		`nodeherder_integrations_running 2`,
		`nodeherder_integrations_capacity 8`,
		`nodeherder_integrations_status{status="ok"} 1`,
		`nodeherder_notifications_configured 1`,
		`nodeherder_notifications_sent_total 9`,
		`nodeherder_notifications_suppressed_total 2`,
		fmt.Sprintf("nodeherder_notifications_last_sent_timestamp_seconds %.3f", float64(now.UnixNano())/1e9),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Prometheus output missing %q\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"prune_failed", "device_name", "secret", "topic"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("Prometheus output leaked %q\n%s", forbidden, body)
		}
	}
}

func TestPrometheusOmitsOptionalSections(t *testing.T) {
	body := Prometheus(Snapshot{Status: StateUnknown, Version: "dev"})
	if strings.Contains(body, "nodeherder_notifications_") {
		t.Fatalf("notifications section emitted without dispatcher:\n%s", body)
	}
	if strings.Contains(body, "timestamp_seconds") {
		t.Fatalf("timestamp emitted for zero/unset times:\n%s", body)
	}
	if !strings.Contains(body, `nodeherder_hub_status{status="unknown"} 1`) {
		t.Fatalf("unknown status missing:\n%s", body)
	}
	if strings.Contains(body, "nodeherder_integrations_") {
		t.Fatalf("integrations series emitted without source:\n%s", body)
	}
}

func TestPrometheusOmitsIntegrationsWhenCollectorSourceIsAbsent(t *testing.T) {
	snapshot := snapshotWith(t, func(sources *Sources) { sources.Integrations = nil })
	body := Prometheus(snapshot)
	if strings.Contains(body, "nodeherder_integrations_") {
		t.Fatalf("integrations series emitted for missing source:\n%s", body)
	}
	if !strings.Contains(body, `nodeherder_hub_status{status="ok"} 1`) {
		t.Fatalf("missing source degraded aggregate status:\n%s", body)
	}
}
