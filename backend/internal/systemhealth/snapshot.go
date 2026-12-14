// Package systemhealth aggregates read-only hub health for the HTTP API and the
// WebSocket status channel. It contains no transport code and no device state:
// every source reports operational metadata only, never household values.
package systemhealth

import "time"

// State is the aggregate or component health result. Unknown means there is not
// enough evidence yet; it is not a failure and must not be rendered as one.
type State string

const (
	StateOK       State = "ok"
	StateDegraded State = "degraded"
	StateUnknown  State = "unknown"
)

// MQTTConnectionState describes the broker link. It is separate from the
// aggregate State because a disconnected broker is a specific condition.
type MQTTConnectionState string

const (
	MQTTConnected    MQTTConnectionState = "connected"
	MQTTDisconnected MQTTConnectionState = "disconnected"
	MQTTUnknown      MQTTConnectionState = "unknown"
)

// BridgeState is Zigbee2MQTT's retained bridge/state value, mapped to a bounded
// set. Anything else is unknown rather than echoed back as payload text.
type BridgeState string

const (
	BridgeOnline  BridgeState = "online"
	BridgeOffline BridgeState = "offline"
	BridgeUnknown BridgeState = "unknown"
)

// Snapshot is the single JSON contract used by the HTTP route and the systemHealth
// WS event. Times are optional; omitted values have not happened since hub start.
type Snapshot struct {
	Status        State              `json:"status"`
	GeneratedAt   time.Time          `json:"generatedAt"`
	UptimeSeconds int64              `json:"uptimeSeconds"`
	Version       string             `json:"version"`
	MQTT          MQTTStatus         `json:"mqtt"`
	Zigbee2MQTT   ZigbeeStatus       `json:"zigbee2mqtt"`
	Storage       StorageStatus      `json:"storage"`
	Lanes         LanesStatus        `json:"lanes"`
	WebSocket     WebSocketStatus    `json:"websocket"`
	Integrations  IntegrationsStatus `json:"integrations"`
	// Notifications is omitted until a dispatcher is wired (spec 105);
	// when present it carries only bounded delivery categories.
	Notifications *NotificationsStatus `json:"notifications,omitempty"`
}

// MQTTStatus describes the broker link and message activity. Reconnects counts
// connections after the first one in this process.
type MQTTStatus struct {
	Status          MQTTConnectionState `json:"status"`
	Connected       bool                `json:"connected"`
	Reconnects      uint64              `json:"reconnects"`
	LastConnectedAt *time.Time          `json:"lastConnectedAt,omitempty"`
	LastErrorAt     *time.Time          `json:"lastErrorAt,omitempty"`
	LastError       string              `json:"lastError,omitempty"`
	LastMessageAt   *time.Time          `json:"lastMessageAt,omitempty"`
}

// ZigbeeStatus describes the Zigbee2MQTT bridge and the last retained device
// list. A stale device list alone is informational and does not degrade health.
type ZigbeeStatus struct {
	Status        State       `json:"status"`
	State         BridgeState `json:"state"`
	StateAt       *time.Time  `json:"stateAt,omitempty"`
	LastDevicesAt *time.Time  `json:"lastDevicesAt,omitempty"`
}

// StorageEntry is one database or directory size. RetentionDays is omitted for
// entries that have no history retention (for example logs).
type StorageEntry struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Bytes         int64  `json:"bytes"`
	RetentionDays int    `json:"retentionDays,omitempty"`
}

// StorageUsage is the cached filesystem report shared by the storage route and
// health. LowDisk is true below 5% free space when a total is available.
type StorageUsage struct {
	Entries                []StorageEntry `json:"entries"`
	DataDirBytes           int64          `json:"dataDirBytes"`
	DiskFreeBytes          int64          `json:"diskFreeBytes"`
	DiskTotalBytes         int64          `json:"diskTotalBytes"`
	MetricsRetentionDays   int            `json:"metricsRetentionDays"`
	PositionsRetentionDays int            `json:"positionsRetentionDays"`
	LowDisk                bool           `json:"lowDisk"`
}

// StorageStatus adds metrics-prune, migration, rollup and write counters to the filesystem
// report. LastError fields are bounded categories ("prune_failed", "write_failed",
// "migration_failed", "rollup_failed"), never raw storage text or a path.
type StorageStatus struct {
	StorageUsage
	Status                State      `json:"status"`
	LastMetricsPruneAt    *time.Time `json:"lastMetricsPruneAt,omitempty"`
	LastMetricsPruneError string     `json:"lastMetricsPruneError,omitempty"`
	MetricsWrites         uint64     `json:"metricsWrites"`
	MetricsWriteFailures  uint64     `json:"metricsWriteFailures"`
	MetricsFlushes        uint64     `json:"metricsFlushes"`
	MetricsQueries        uint64     `json:"metricsQueries"`
	MetricsPrunedReadings uint64     `json:"metricsPrunedReadings"`
	LastMetricsWriteAt    *time.Time `json:"lastMetricsWriteAt,omitempty"`
	LastMetricsWriteError string     `json:"lastMetricsWriteError,omitempty"`
	MetricsMigrationState string     `json:"metricsMigrationState,omitempty"`
	MetricsMigrationError string     `json:"metricsMigrationError,omitempty"`
	MetricsRollupState    string     `json:"metricsRollupState,omitempty"`
	MetricsRollupThrough  *time.Time `json:"metricsRollupThrough,omitempty"`
	MetricsRollupFailures uint64     `json:"metricsRollupFailures"`
	MetricsRollupError    string     `json:"metricsRollupError,omitempty"`
}

// LanesStatus reports queue pressure without lane keys, which are device names
// in normal use. Rejected is process-lifetime.
type LanesStatus struct {
	Busy     int    `json:"busy"`
	Queued   int    `json:"queued"`
	Capacity int    `json:"capacity"`
	Rejected uint64 `json:"rejected"`
}

// WebSocketStatus mirrors the existing fan-out failure counters. All values are
// process-lifetime and informational; they do not change aggregate status.
type WebSocketStatus struct {
	SessionErrors   uint64 `json:"sessionErrors"`
	ClientDrops     uint64 `json:"clientDrops"`
	DroppedFrames   uint64 `json:"droppedFrames"`
	OversizedFrames uint64 `json:"oversizedFrames"`
}

// NotificationsStatus reports outbound-notification delivery state
// (spec 105). LastError is a bounded category ("send_failed") or empty;
// it never carries provider text, URLs or topics. Informational only: a
// failed notification channel does not degrade aggregate hub status.
type NotificationsStatus struct {
	Configured      bool       `json:"configured"`
	LastError       string     `json:"lastError,omitempty"`
	LastSentAt      *time.Time `json:"lastSentAt,omitempty"`
	SentCount       uint64     `json:"sentCount"`
	SuppressedCount uint64     `json:"suppressedCount"`
}

// IntegrationsStatus reports local runtime availability and scheduler depth.
// Error is the sanitized catalog message, never connection inputs or secrets.
type IntegrationsStatus struct {
	Status     State  `json:"status"`
	Available  bool   `json:"available"`
	QueueDepth int    `json:"queueDepth"`
	Running    int    `json:"running"`
	Capacity   int    `json:"capacity"`
	Error      string `json:"error,omitempty"`

	// present is internal: true only when the collector had an Integrations
	// source, so Prometheus can omit series instead of reporting missing
	// sources as unavailable/unknown.
	present bool
}
