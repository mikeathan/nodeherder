package systemhealth

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// escapePrometheusLabel escapes a bounded label value for Prometheus text exposition.
func escapePrometheusLabel(value string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(value)
}

func prometheusBool(value bool) int {
	if value {
		return 1
	}
	return 0
}

// Prometheus renders an operational health snapshot as Prometheus text exposition
// (version 0.0.4). It exposes only bounded process, transport, storage, queue and
// maintenance counters: no device names, values, topics, URLs or raw error text.
func Prometheus(snapshot Snapshot) string {
	var b strings.Builder
	line := func(format string, args ...any) {
		_, _ = fmt.Fprintf(&b, format+"\n", args...)
	}
	help := func(name, text string) {
		line("# HELP %s %s", name, text)
		line("# TYPE %s gauge", name)
	}
	helpCounter := func(name, text string) {
		line("# HELP %s %s", name, text)
		line("# TYPE %s counter", name)
	}
	seconds := func(value *time.Time) string {
		if value == nil {
			return ""
		}
		return strconv.FormatFloat(float64(value.UnixNano())/1e9, 'f', 3, 64)
	}

	help("nodeherder_info", "NodeHerder build information.")
	line(`nodeherder_info{version="%s"} 1`, escapePrometheusLabel(snapshot.Version))
	help("nodeherder_hub_status", "Aggregate hub health status (one-hot).")
	for _, status := range []State{StateOK, StateDegraded, StateUnknown} {
		line(`nodeherder_hub_status{status="%s"} %d`, status, prometheusBool(snapshot.Status == status))
	}
	help("nodeherder_uptime_seconds", "Hub process uptime in seconds.")
	line("nodeherder_uptime_seconds %d", snapshot.UptimeSeconds)

	help("nodeherder_mqtt_connected", "Whether the MQTT broker link is connected (1/0).")
	line("nodeherder_mqtt_connected %d", prometheusBool(snapshot.MQTT.Connected))
	helpCounter("nodeherder_mqtt_reconnects_total", "MQTT reconnect attempts since hub start.")
	line("nodeherder_mqtt_reconnects_total %d", snapshot.MQTT.Reconnects)
	if snapshot.MQTT.LastMessageAt != nil {
		help("nodeherder_mqtt_last_message_timestamp_seconds", "Unix time of the last MQTT message.")
		line("nodeherder_mqtt_last_message_timestamp_seconds %s", seconds(snapshot.MQTT.LastMessageAt))
	}

	help("nodeherder_zigbee_bridge_state", "Current Zigbee2MQTT bridge state (one series, bounded label).")
	line(`nodeherder_zigbee_bridge_state{state="%s"} 1`, escapePrometheusLabel(string(snapshot.Zigbee2MQTT.State)))
	if snapshot.Zigbee2MQTT.LastDevicesAt != nil {
		help("nodeherder_zigbee_last_devices_timestamp_seconds", "Unix time of the last bridge/devices snapshot.")
		line("nodeherder_zigbee_last_devices_timestamp_seconds %s", seconds(snapshot.Zigbee2MQTT.LastDevicesAt))
	}

	help("nodeherder_storage_bytes", "Size of one reported storage entry in bytes.")
	for _, entry := range snapshot.Storage.Entries {
		line(`nodeherder_storage_bytes{id="%s"} %d`, escapePrometheusLabel(entry.ID), entry.Bytes)
	}
	help("nodeherder_data_dir_bytes", "Bytes under the hub data directory.")
	line("nodeherder_data_dir_bytes %d", snapshot.Storage.DataDirBytes)
	help("nodeherder_disk_free_bytes", "Free bytes on the data filesystem.")
	line("nodeherder_disk_free_bytes %d", snapshot.Storage.DiskFreeBytes)
	help("nodeherder_disk_total_bytes", "Total bytes on the data filesystem.")
	line("nodeherder_disk_total_bytes %d", snapshot.Storage.DiskTotalBytes)
	help("nodeherder_disk_low", "Whether free disk space is below 5% (1/0).")
	line("nodeherder_disk_low %d", prometheusBool(snapshot.Storage.LowDisk))

	helpCounter("nodeherder_metrics_writes_total", "Metrics readings accepted for storage since hub start.")
	line("nodeherder_metrics_writes_total %d", snapshot.Storage.MetricsWrites)
	helpCounter("nodeherder_metrics_write_failures_total", "Metrics write failures since hub start.")
	line("nodeherder_metrics_write_failures_total %d", snapshot.Storage.MetricsWriteFailures)
	helpCounter("nodeherder_metrics_flushes_total", "Metrics flush batches since hub start.")
	line("nodeherder_metrics_flushes_total %d", snapshot.Storage.MetricsFlushes)
	helpCounter("nodeherder_metrics_queries_total", "Metrics queries served since hub start.")
	line("nodeherder_metrics_queries_total %d", snapshot.Storage.MetricsQueries)
	helpCounter("nodeherder_metrics_pruned_readings_total", "Metrics readings pruned or purged since hub start.")
	line("nodeherder_metrics_pruned_readings_total %d", snapshot.Storage.MetricsPrunedReadings)
	helpCounter("nodeherder_metrics_rollup_failures_total", "Metrics rollup failures since hub start.")
	line("nodeherder_metrics_rollup_failures_total %d", snapshot.Storage.MetricsRollupFailures)
	if snapshot.Storage.MetricsMigrationState != "" {
		help("nodeherder_metrics_migration_state", "Current metrics storage migration state.")
		line(`nodeherder_metrics_migration_state{state="%s"} 1`, escapePrometheusLabel(snapshot.Storage.MetricsMigrationState))
	}
	if snapshot.Storage.MetricsRollupState != "" {
		help("nodeherder_metrics_rollup_state", "Current metrics rollup worker state.")
		line(`nodeherder_metrics_rollup_state{state="%s"} 1`, escapePrometheusLabel(snapshot.Storage.MetricsRollupState))
	}
	if snapshot.Storage.LastMetricsPruneAt != nil {
		help("nodeherder_metrics_last_prune_timestamp_seconds", "Unix time of the last metrics prune.")
		line("nodeherder_metrics_last_prune_timestamp_seconds %s", seconds(snapshot.Storage.LastMetricsPruneAt))
	}
	if snapshot.Storage.LastMetricsWriteAt != nil {
		help("nodeherder_metrics_last_write_timestamp_seconds", "Unix time of the last metrics write.")
		line("nodeherder_metrics_last_write_timestamp_seconds %s", seconds(snapshot.Storage.LastMetricsWriteAt))
	}

	help("nodeherder_lanes_busy", "Busy lane workers.")
	line("nodeherder_lanes_busy %d", snapshot.Lanes.Busy)
	help("nodeherder_lanes_queued", "Queued lane tasks.")
	line("nodeherder_lanes_queued %d", snapshot.Lanes.Queued)
	help("nodeherder_lanes_capacity", "Lane queue capacity.")
	line("nodeherder_lanes_capacity %d", snapshot.Lanes.Capacity)
	helpCounter("nodeherder_lanes_rejected_total", "Lane tasks rejected since hub start.")
	line("nodeherder_lanes_rejected_total %d", snapshot.Lanes.Rejected)

	helpCounter("nodeherder_ws_session_errors_total", "WebSocket session errors since hub start.")
	line("nodeherder_ws_session_errors_total %d", snapshot.WebSocket.SessionErrors)
	helpCounter("nodeherder_ws_client_drops_total", "WebSocket client drops since hub start.")
	line("nodeherder_ws_client_drops_total %d", snapshot.WebSocket.ClientDrops)
	helpCounter("nodeherder_ws_dropped_frames_total", "WebSocket dropped frames since hub start.")
	line("nodeherder_ws_dropped_frames_total %d", snapshot.WebSocket.DroppedFrames)
	helpCounter("nodeherder_ws_oversized_frames_total", "WebSocket oversized frames since hub start.")
	line("nodeherder_ws_oversized_frames_total %d", snapshot.WebSocket.OversizedFrames)

	if snapshot.Integrations.present {
		help("nodeherder_integrations_available", "Whether the integration runtime is available (1/0).")
		line("nodeherder_integrations_available %d", prometheusBool(snapshot.Integrations.Available))
		help("nodeherder_integrations_queue_depth", "Integration refresh queue depth.")
		line("nodeherder_integrations_queue_depth %d", snapshot.Integrations.QueueDepth)
		help("nodeherder_integrations_running", "Integration refresh operations running.")
		line("nodeherder_integrations_running %d", snapshot.Integrations.Running)
		help("nodeherder_integrations_capacity", "Integration refresh queue capacity.")
		line("nodeherder_integrations_capacity %d", snapshot.Integrations.Capacity)
		help("nodeherder_integrations_status", "Integration runtime aggregate status.")
		line(`nodeherder_integrations_status{status="%s"} 1`, escapePrometheusLabel(string(snapshot.Integrations.Status)))
	}

	if snapshot.Notifications != nil {
		help("nodeherder_notifications_configured", "Whether outbound notifications are configured (1/0).")
		line("nodeherder_notifications_configured %d", prometheusBool(snapshot.Notifications.Configured))
		helpCounter("nodeherder_notifications_sent_total", "Outbound notification sends since hub start.")
		line("nodeherder_notifications_sent_total %d", snapshot.Notifications.SentCount)
		helpCounter("nodeherder_notifications_suppressed_total", "Outbound notifications suppressed by dedupe.")
		line("nodeherder_notifications_suppressed_total %d", snapshot.Notifications.SuppressedCount)
		if snapshot.Notifications.LastSentAt != nil {
			help("nodeherder_notifications_last_sent_timestamp_seconds", "Unix time of the last outbound notification.")
			line("nodeherder_notifications_last_sent_timestamp_seconds %s", seconds(snapshot.Notifications.LastSentAt))
		}
	}
	return b.String()
}
