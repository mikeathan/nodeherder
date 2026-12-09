package settings

import (
	"fmt"
	"node-herder/models/bridge"
	"node-herder/utils"
	"os"
	"strings"
	"time"
)

type DeviceSettings struct {
	Defaults  *DeviceConfig            `json:"defaults"`
	Overrides map[string]*DeviceConfig `json:"overrides"`
}

func (d *DeviceSettings) AddOverride(deviceConfig *DeviceConfig) {
	if deviceConfig.Id == "" {
		return
	}

	if deviceConfig.DebounceOverrides == nil {
		deviceConfig.DebounceOverrides = make(map[string]*utils.TimeInterval)
	}

	d.Overrides[deviceConfig.Id] = deviceConfig
}

func (d *DeviceSettings) DeleteOverride(deviceId string) bool {
	if _, ok := d.Overrides[deviceId]; !ok {
		return false
	}

	delete(d.Overrides, deviceId)
	return true
}

func NewDeviceSettings() *DeviceSettings {
	return &DeviceSettings{
		Defaults:  DefaultDeviceConfig(),
		Overrides: map[string]*DeviceConfig{},
	}
}

func DefaultDeviceConfig() *DeviceConfig {
	return &DeviceConfig{
		Disabled:                     false,
		MetricsEnabled:               false,
		CommandConfirmationTimeoutMs: newDefaultConfirmationTimeout(),
		LiveIntervalByCategory:       defaultLiveIntervals(),
		DefaultDebounceByCategory: map[bridge.ExposeCategory]*utils.TimeInterval{
			bridge.DiagnosticCategory:  utils.IntervalFromSeconds(300),
			bridge.MeasurementCategory: utils.IntervalFromSeconds(60),
		},
		DebounceOverrides: nil,
	}
}

type DeviceConfig struct {
	Spatial *SpatialConfig `json:"spatial,omitempty"`
	// Live intervals quiet numeric observations; legacy debounce maps sample history.
	LiveIntervalByCategory       map[bridge.ExposeCategory]*utils.TimeInterval `json:"liveIntervalByCategory"`
	LiveIntervalOverrides        map[string]*utils.TimeInterval                `json:"liveIntervalOverrides,omitempty"`
	CommandConfirmationTimeoutMs *int                                          `json:"commandConfirmationTimeoutMs,omitempty"`
	MetricOverrides              map[string]bool                               `json:"metricOverrides,omitempty"`
	ReportingThresholds          map[string]float64                            `json:"reportingThresholds,omitempty"`
	Id                           string                                        `json:"id,omitempty"`
	Disabled                     bool                                          `json:"disabled"`
	MetricsEnabled               bool                                          `json:"metricsEnabled"`
	DefaultDebounceByCategory    map[bridge.ExposeCategory]*utils.TimeInterval `json:"defaultDebounceByCategory,omitempty"`
	DebounceOverrides            map[string]*utils.TimeInterval                `json:"debounceOverrides,omitempty"`
}

// SpatialConfig describes user-selected generic coordinate entities and display options.
type SpatialConfig struct {
	// Workspace is optional visual room/zone configuration; nil keeps existing records valid.
	Workspace   *SpatialWorkspace `json:"workspace,omitempty"`
	Mappings    []SpatialMapping  `json:"mappings"`
	Scale       int               `json:"scale"`
	Orientation int               `json:"orientation"`
}

// SpatialMapping names independent X/Y coordinates and the confirmed active flag.
// Empty identifiers leave a target unmapped.
type SpatialMapping struct {
	X      string `json:"x"`
	Y      string `json:"y"`
	Active string `json:"active"`
}

func NewDeviceConfig(id string) *DeviceConfig {
	return &DeviceConfig{
		Id:                        id,
		Disabled:                  false,
		MetricsEnabled:            false,
		DebounceOverrides:         map[string]*utils.TimeInterval{},
		DefaultDebounceByCategory: nil,
	}
}

// NewDeviceConfigFrom derives an owned settings snapshot using the same copy path
// as saves and app snapshots, including every optional policy map and interval.
func NewDeviceConfigFrom(config *DeviceConfig) *DeviceConfig {
	return cloneDeviceConfig(config)
}

type HistoryConfig struct {
	SleepTimeout *utils.TimeInterval `json:"sleepTimeout"`
	ExpireAt     *utils.TimeInterval `json:"expireAt"`
}

func NewHistoryConfig(sleepTimeout *utils.TimeInterval, expireAt *utils.TimeInterval) *HistoryConfig {
	return &HistoryConfig{
		SleepTimeout: sleepTimeout,
		ExpireAt:     expireAt,
	}
}

func DefaultHistoryConfig() *HistoryConfig {
	return &HistoryConfig{
		SleepTimeout: utils.IntervalFromHours(12),
		ExpireAt:     utils.IntervalFromDays(10),
	}
}

type LoggerConfig struct {
	EnableRemoteLogger bool   `json:"enableRemoteLogger"`
	Level              string `json:"level"`
}

func NewLoggerConfig(enableRemoteLogger bool, level string) *LoggerConfig {
	return &LoggerConfig{
		EnableRemoteLogger: enableRemoteLogger,
		Level:              level,
	}
}

func DefaultLoggingConfig() *LoggerConfig {
	return &LoggerConfig{
		EnableRemoteLogger: false,
		Level:              "info",
	}
}

type MCPConfig struct {
	Enabled bool `json:"enabled"`
}

func DefaultMCPConfig() *MCPConfig {
	return &MCPConfig{
		Enabled: false,
	}
}

func DefaultBridgeConfig() *BridgeConfig {
	return &BridgeConfig{
		TimeExpireAt: utils.IntervalFromSeconds(120),
		PermitJoin:   false,
	}
}

type AssistantConfig struct {
	Url string `json:"url"`
}

func DefaultAssistantConfig() *AssistantConfig {
	return &AssistantConfig{
		Url: "",
	}
}

// BackupConfig is the scheduled-backup setting (spec 103, FEAT-05). Scheduling
// is off by default so upgrading never starts writing archives unprompted;
// legacy records without the section backfill to these defaults.
type BackupConfig struct {
	Enabled        bool `json:"enabled"`
	RetentionCount int  `json:"retentionCount"`
}

// Backup retention bounds for scheduled archives kept in DATA_DIR/backups.
const (
	// MinBackupRetentionCount is the smallest number of scheduled archives kept.
	MinBackupRetentionCount = 1
	// MaxBackupRetentionCount bounds disk use by scheduled backups.
	MaxBackupRetentionCount = 30
	// DefaultBackupRetentionCount is the backfilled count for legacy settings.
	DefaultBackupRetentionCount = 7
)

// DefaultBackupConfig returns the disabled-by-default scheduled backup setting.
func DefaultBackupConfig() *BackupConfig {
	return &BackupConfig{
		Enabled:        false,
		RetentionCount: DefaultBackupRetentionCount,
	}
}

// ValidateBackupConfig rejects a nil config or a retention count outside the
// supported bounds. It is the save-path gate; load-time normalisation clamps
// instead of failing startup.
func ValidateBackupConfig(config *BackupConfig) error {
	if config == nil {
		return fmt.Errorf("backup config is required")
	}
	if config.RetentionCount < MinBackupRetentionCount || config.RetentionCount > MaxBackupRetentionCount {
		return fmt.Errorf("backup retention count must be between %d and %d", MinBackupRetentionCount, MaxBackupRetentionCount)
	}
	return nil
}

// HubConfig is the persisted hub behaviour shared by every browser. Timezone is an
// IANA zone name used for schedules and display; an empty value resolves through
// DefaultHubTimezone for records saved before the field existed.
type HubConfig struct {
	Devices         *DeviceSettings            `json:"devices"`
	History         *HistoryConfig             `json:"history"`
	Logger          *LoggerConfig              `json:"logger"`
	MCP             *MCPConfig                 `json:"mcp"`
	Assistant       *AssistantConfig           `json:"assistant"`
	Backup          *BackupConfig              `json:"backup,omitempty"`
	DashboardGroups map[string]*DashboardGroup `json:"dashboardGroups"`
	Timezone        string                     `json:"timezone,omitempty"`
}

// MQTTConfig is the persisted broker-topology setting. BaseTopic is the Zigbee2MQTT
// topic prefix without a trailing slash; changing it takes effect after a hub restart.
type MQTTConfig struct {
	BaseTopic string `json:"baseTopic"`
}

// FallbackHubTimezone is the zone used when neither settings nor the environment
// names a valid IANA zone. Keeping one constant stops the settings and automation
// packages from drifting apart.
const FallbackHubTimezone = "Europe/London"

// DefaultHubTimezone resolves the timezone for a record that has none. HUB_TIMEZONE
// keeps the spec 075 behaviour for existing installs; TZ follows the container default
// introduced by spec 083; FallbackHubTimezone preserves the historical fallback.
func DefaultHubTimezone() string {
	for _, candidate := range []string{os.Getenv("HUB_TIMEZONE"), os.Getenv("TZ")} {
		name := strings.TrimSpace(candidate)
		if name == "" {
			continue
		}
		if _, err := time.LoadLocation(name); err == nil {
			return name
		}
		utils.LogWarnf("timezone %q is not a known IANA zone; ignoring it", name)
	}
	return FallbackHubTimezone
}

// DefaultMQTTBaseTopic is the Zigbee2MQTT prefix when neither settings nor the
// environment names one.
const DefaultMQTTBaseTopic = "zigbee2mqtt"

// DefaultMQTTConfig seeds a new hub from MQTT_BASE_TOPIC, otherwise the Zigbee2MQTT
// default. Saved settings always win over the environment on later starts. An invalid
// env value falls back to the default instead of reaching the broker subscription.
func DefaultMQTTConfig() *MQTTConfig {
	baseTopic := strings.TrimSpace(os.Getenv("MQTT_BASE_TOPIC"))
	if baseTopic == "" {
		baseTopic = DefaultMQTTBaseTopic
	} else if err := ValidateMQTTBaseTopic(baseTopic); err != nil {
		utils.LogWarnf("MQTT_BASE_TOPIC=%q is invalid (%v); using %s", baseTopic, err, DefaultMQTTBaseTopic)
		baseTopic = DefaultMQTTBaseTopic
	}
	return &MQTTConfig{BaseTopic: baseTopic}
}

// HubSettings is the saveHubSettings request payload. It carries only the two
// shared values; the persisted config keeps them under hub.timezone and mqtt.baseTopic.
type HubSettings struct {
	Timezone  string `json:"timezone"`
	BaseTopic string `json:"baseTopic"`
}

// ValidateMQTTBaseTopic rejects values that cannot form a safe single subscription
// prefix: empty, wildcards, leading/trailing slash, empty segments, or whitespace.
func ValidateMQTTBaseTopic(baseTopic string) error {
	baseTopic = strings.TrimSpace(baseTopic)
	if baseTopic == "" {
		return fmt.Errorf("MQTT base topic is required")
	}
	if strings.ContainsAny(baseTopic, "#+") {
		return fmt.Errorf("MQTT base topic must not contain wildcards")
	}
	if strings.HasPrefix(baseTopic, "/") || strings.HasSuffix(baseTopic, "/") || strings.Contains(baseTopic, "//") {
		return fmt.Errorf("MQTT base topic must not have empty segments")
	}
	for _, r := range baseTopic {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("MQTT base topic must not contain whitespace or control characters")
		}
	}
	return nil
}

type BridgeConfig struct {
	TimeExpireAt *utils.TimeInterval `json:"maxTimeAllowed"`
	PermitJoin   bool                `json:"permitJoin"`
}

func NewBridgeConfig() *BridgeConfig {
	return &BridgeConfig{
		TimeExpireAt: utils.IntervalFromSeconds(120),
		PermitJoin:   false,
	}
}

func NewHubConfig() *HubConfig {
	return &HubConfig{
		Devices:         NewDeviceSettings(),
		History:         DefaultHistoryConfig(),
		Logger:          DefaultLoggingConfig(),
		MCP:             DefaultMCPConfig(),
		Assistant:       DefaultAssistantConfig(),
		Backup:          DefaultBackupConfig(),
		DashboardGroups: map[string]*DashboardGroup{},
		Timezone:        DefaultHubTimezone(),
	}
}

type AppConfig struct {
	Hub    *HubConfig    `json:"hub"`
	Bridge *BridgeConfig `json:"bridge"`
	MQTT   *MQTTConfig   `json:"mqtt,omitempty"`
	// HomeLayout is persisted privately; AppConfigCache strips it from ordinary snapshots.
	HomeLayout *HomeLayout `json:"homeLayout,omitempty"`
	// ObservationIdentities holds operator triage decisions keyed by opaque identity key.
	// It is persisted privately and stripped from ordinary snapshots, because identity keys
	// are household-adjacent identifiers that must not reach every settings response.
	ObservationIdentities map[string]ObservationIdentity `json:"observationIdentities,omitempty"`
}

func (s *AppConfig) AddDeviceConfig(cfg *DeviceConfig) {
	s.Hub.Devices.AddOverride(cfg)
}

func NewAppConfig() *AppConfig {
	return &AppConfig{
		Hub:    NewHubConfig(),
		Bridge: DefaultBridgeConfig(),
		MQTT:   DefaultMQTTConfig(),
	}
}
