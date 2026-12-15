package systemhealth

import (
	"fmt"
	"time"
)

const startupWindow = 30 * time.Second

// failedState mirrors the metrics domain's "failed" category for migrations and rollups;
// the package intentionally keeps local telemetry types instead of importing that domain.
const failedState = "failed"

// MQTTTelemetry is the broker-link view a collector consumes. It mirrors the
// MQTT client's status without making this package depend on that transport.
type MQTTTelemetry struct {
	Connected          bool
	Reconnects         uint64
	LastConnectedAt    time.Time
	LastErrorAt        time.Time
	LastError          string
	LastMessageAt      time.Time
	BridgeState        string
	BridgeStateAt      time.Time
	LastDevicesAt      time.Time
	ConnectAttemptedAt time.Time
}

// MaintenanceTelemetry is the last metrics-prune result, migration/rollup state and
// process-lifetime metrics counters. LastError, LastWriteError, MigrationError and
// RollupError are bounded categories; zero times mean the operation has not run in this
// process.
type MaintenanceTelemetry struct {
	LastStartedAt  time.Time
	LastFinishedAt time.Time
	LastError      string

	WriteCount     uint64
	WriteFailures  uint64
	FlushCount     uint64
	QueryCount     uint64
	PrunedReadings uint64
	LastWriteAt    time.Time
	LastWriteError string
	MigrationState string
	MigrationError string

	RollupState    string
	RollupThrough  time.Time
	RollupFailures uint64
	RollupError    string
}

// IntegrationsTelemetry is the local integration-runtime summary. Error is the
// already-sanitized catalog message.
type IntegrationsTelemetry struct {
	Available  bool
	Error      string
	QueueDepth int
	Running    int
	Capacity   int
}

// NotificationsTelemetry mirrors the notify dispatcher's operator status
// without this package importing the delivery domain.
type NotificationsTelemetry struct {
	Configured      bool
	LastError       string
	LastSentAt      *time.Time
	SentCount       uint64
	SuppressedCount uint64
}

// Sources supplies read-only observations. Nil functions are treated as
// unavailable and produce unknown/zero sections; they are never called.
type Sources struct {
	MQTT          func() MQTTTelemetry
	Storage       func() StorageUsage
	Maintenance   func() MaintenanceTelemetry
	Lanes         func() LanesStatus
	WebSocket     func() WebSocketStatus
	Integrations  func() IntegrationsTelemetry
	Notifications func() NotificationsTelemetry
}

// Collector derives one snapshot from injected sources. It owns no goroutines
// and performs no I/O beyond the source calls.
type Collector struct {
	sources   Sources
	version   string
	startedAt time.Time
}

// NewCollector builds a collector. startedAt is the process start used for
// uptime; zero falls back to the collector creation time.
func NewCollector(sources Sources, version string, startedAt time.Time) *Collector {
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	if version == "" {
		version = "dev"
	}
	return &Collector{sources: sources, version: version, startedAt: startedAt}
}

// Snapshot collects a health snapshot. now is supplied by the caller so the
// monitor and tests share one clock; it must not be before the process start.
func (c *Collector) Snapshot(now time.Time) Snapshot {
	mqtt, mqttTelemetry := c.mqtt(now)
	zigbee := c.zigbee(mqtt, mqttTelemetry)
	storage := c.storage()
	lanes := c.lanes()
	websocket := c.websocket()
	integrations := c.integrations()

	status := StateOK
	switch mqtt.Status {
	case MQTTUnknown:
		status = StateUnknown
	case MQTTDisconnected:
		status = StateDegraded
	}
	if zigbee.Status == StateDegraded || storage.Status == StateDegraded || integrations.Status == StateDegraded {
		status = StateDegraded
	}

	uptime := int64(now.Sub(c.startedAt) / time.Second)
	if uptime < 0 {
		uptime = 0
	}
	return Snapshot{
		Status:        status,
		GeneratedAt:   now,
		UptimeSeconds: uptime,
		Version:       c.version,
		MQTT:          mqtt,
		Zigbee2MQTT:   zigbee,
		Storage:       storage,
		Lanes:         lanes,
		WebSocket:     websocket,
		Integrations:  integrations,
		Notifications: c.notifications(),
	}
}

// notifications reads the optional delivery-telemetry source. A nil source
// omits the section entirely (older wiring/tests keep the exact old shape).
func (c *Collector) notifications() *NotificationsStatus {
	if c.sources.Notifications == nil {
		return nil
	}
	telemetry := c.sources.Notifications()
	return &NotificationsStatus{
		Configured:      telemetry.Configured,
		LastError:       telemetry.LastError,
		LastSentAt:      telemetry.LastSentAt,
		SentCount:       telemetry.SentCount,
		SuppressedCount: telemetry.SuppressedCount,
	}
}

// MQTTState reports only the broker-link state used by the readiness route. It reads
// the injected MQTT source and performs no storage, filesystem or network access.
func (c *Collector) MQTTState(now time.Time) MQTTConnectionState {
	mqtt, _ := c.mqtt(now)
	return mqtt.Status
}

func (c *Collector) mqtt(now time.Time) (MQTTStatus, MQTTTelemetry) {
	if c.sources.MQTT == nil {
		return MQTTStatus{Status: MQTTUnknown}, MQTTTelemetry{}
	}
	telemetry := c.sources.MQTT()
	status := MQTTStatus{
		Connected:       telemetry.Connected,
		Reconnects:      telemetry.Reconnects,
		LastConnectedAt: timePtr(telemetry.LastConnectedAt),
		LastErrorAt:     timePtr(telemetry.LastErrorAt),
		LastError:       telemetry.LastError,
		LastMessageAt:   timePtr(telemetry.LastMessageAt),
	}
	switch {
	case telemetry.Connected:
		status.Status = MQTTConnected
	case telemetry.LastConnectedAt.IsZero() &&
		(telemetry.ConnectAttemptedAt.IsZero() || now.Sub(telemetry.ConnectAttemptedAt) < startupWindow):
		status.Status = MQTTUnknown
	default:
		status.Status = MQTTDisconnected
	}
	return status, telemetry
}

func (c *Collector) zigbee(link MQTTStatus, telemetry MQTTTelemetry) ZigbeeStatus {
	state := BridgeUnknown
	// A cached bridge value says nothing about the bridge while the broker link is down.
	if link.Status == MQTTConnected {
		switch telemetry.BridgeState {
		case string(BridgeOnline):
			state = BridgeOnline
		case string(BridgeOffline):
			state = BridgeOffline
		}
	}
	status := StateUnknown
	switch state {
	case BridgeOnline:
		status = StateOK
	case BridgeOffline:
		status = StateDegraded
	}
	return ZigbeeStatus{
		Status:        status,
		State:         state,
		StateAt:       timePtr(telemetry.BridgeStateAt),
		LastDevicesAt: timePtr(telemetry.LastDevicesAt),
	}
}

func (c *Collector) storage() StorageStatus {
	status := StorageStatus{Status: StateUnknown}
	if c.sources.Storage != nil {
		status.StorageUsage = c.sources.Storage()
		status.LowDisk = isLowDisk(status.DiskFreeBytes, status.DiskTotalBytes)
		status.Status = StateOK
		if status.LowDisk {
			status.Status = StateDegraded
		}
	}
	if c.sources.Maintenance != nil {
		maintenance := c.sources.Maintenance()
		finished := maintenance.LastFinishedAt
		if finished.IsZero() {
			finished = maintenance.LastStartedAt
		}
		status.LastMetricsPruneAt = timePtr(finished)
		status.LastMetricsPruneError = maintenance.LastError
		status.MetricsWrites = maintenance.WriteCount
		status.MetricsWriteFailures = maintenance.WriteFailures
		status.MetricsFlushes = maintenance.FlushCount
		status.MetricsQueries = maintenance.QueryCount
		status.MetricsPrunedReadings = maintenance.PrunedReadings
		status.LastMetricsWriteAt = timePtr(maintenance.LastWriteAt)
		status.LastMetricsWriteError = maintenance.LastWriteError
		status.MetricsMigrationState = maintenance.MigrationState
		status.MetricsMigrationError = maintenance.MigrationError
		status.MetricsRollupState = maintenance.RollupState
		status.MetricsRollupThrough = timePtr(maintenance.RollupThrough)
		status.MetricsRollupFailures = maintenance.RollupFailures
		status.MetricsRollupError = maintenance.RollupError
		if maintenance.LastError != "" {
			status.Status = StateDegraded
		}
		// A failed migration keeps the hub on the slow v1 layout; surface it as a
		// current condition even though queries still work.
		if maintenance.MigrationState == failedState {
			status.Status = StateDegraded
		}
		// Failed rollups only slow long-range history (queries fall back to raw), so
		// they are degraded but not an outage.
		if maintenance.RollupState == failedState {
			status.Status = StateDegraded
		}
	}
	return status
}

func (c *Collector) lanes() LanesStatus {
	if c.sources.Lanes == nil {
		return LanesStatus{}
	}
	return c.sources.Lanes()
}

func (c *Collector) websocket() WebSocketStatus {
	if c.sources.WebSocket == nil {
		return WebSocketStatus{}
	}
	return c.sources.WebSocket()
}

func (c *Collector) integrations() IntegrationsStatus {
	if c.sources.Integrations == nil {
		return IntegrationsStatus{Status: StateUnknown}
	}
	telemetry := c.sources.Integrations()
	status := IntegrationsStatus{
		Status:     StateOK,
		Available:  telemetry.Available,
		QueueDepth: telemetry.QueueDepth,
		Running:    telemetry.Running,
		Capacity:   telemetry.Capacity,
		Error:      telemetry.Error,
		present:    true,
	}
	if !telemetry.Available {
		status.Status = StateDegraded
	}
	return status
}

// signature returns the fields that change what an operator needs to see. It
// excludes uptime, generated time, sizes and queue depth; reconnects marks a
// link transition, and the notification delivery counters are included so the
// health UI reflects delivery activity (spec 105 AC-10).
func (s Snapshot) signature() string {
	pruneAt := ""
	if s.Storage.LastMetricsPruneAt != nil {
		pruneAt = s.Storage.LastMetricsPruneAt.UTC().Format(time.RFC3339Nano)
	}
	errorAt := ""
	if s.MQTT.LastErrorAt != nil {
		errorAt = s.MQTT.LastErrorAt.UTC().Format(time.RFC3339Nano)
	}
	rollupThrough := ""
	if s.Storage.MetricsRollupThrough != nil {
		rollupThrough = s.Storage.MetricsRollupThrough.UTC().Format(time.RFC3339Nano)
	}
	notifyConfigured := false
	notifyError := ""
	notifySentAt := ""
	var notifySent, notifySuppressed uint64
	if s.Notifications != nil {
		notifyConfigured = s.Notifications.Configured
		notifyError = s.Notifications.LastError
		notifySent = s.Notifications.SentCount
		notifySuppressed = s.Notifications.SuppressedCount
		if s.Notifications.LastSentAt != nil {
			notifySentAt = s.Notifications.LastSentAt.UTC().Format(time.RFC3339Nano)
		}
	}
	return fmt.Sprintf(
		"%s|%s|%d|%s|%s|%s|%s|%s|%t|%s|%s|%s|%s|%s|%s|%s|%d|%s|%t|%s|%s|%t|%s|%s|%d|%d",
		s.Status,
		s.MQTT.Status,
		s.MQTT.Reconnects,
		s.MQTT.LastError,
		errorAt,
		s.Zigbee2MQTT.State,
		s.Storage.Status,
		pruneAt,
		s.Storage.LowDisk,
		s.Storage.LastMetricsPruneError,
		s.Storage.LastMetricsWriteError,
		s.Storage.MetricsMigrationState,
		s.Storage.MetricsMigrationError,
		s.Storage.MetricsRollupState,
		s.Storage.MetricsRollupError,
		rollupThrough,
		s.Storage.MetricsRollupFailures,
		s.Integrations.Status,
		s.Integrations.Available,
		s.Integrations.Error,
		s.Version,
		notifyConfigured,
		notifyError,
		notifySentAt,
		notifySent,
		notifySuppressed,
	)
}

func timePtr(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copy := value
	return &copy
}
