package settings

import (
	"fmt"
	"math"
	"net/url"
	"node-herder/models/bridge"
	observationsmodel "node-herder/models/observations"
	"node-herder/utils"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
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

// MaxHubLocationLabelRunes bounds the stored place label (an area name such
// as "Sheffield, England"), keeping settings records and UI labels small.
const MaxHubLocationLabelRunes = 120

// HubLocationConfig is the picked hub place (spec 104, FEAT-06). Label is the
// user-visible area name from the place search; Latitude/Longitude are its
// resolved coordinates, stored for the solar calculator and never entered
// by the user. A nil section (or, on the save path, an empty label) means
// no place is set and sun triggers do not arm.
type HubLocationConfig struct {
	Label     string  `json:"label"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// ValidateHubLocation rejects labels or coordinates that cannot describe a
// real place. An empty (after trimming) label denotes the explicit "clear"
// value and is valid only together with zero coordinates; a labelled place
// must carry finite, in-range coordinates.
func ValidateHubLocation(location *HubLocationConfig) error {
	if location == nil {
		return fmt.Errorf("hub location is required")
	}
	label := strings.TrimSpace(location.Label)
	if label == "" {
		if location.Latitude != 0 || location.Longitude != 0 {
			return fmt.Errorf("hub location coordinates require a label")
		}
		return nil
	}
	if utf8.RuneCountInString(label) > MaxHubLocationLabelRunes {
		return fmt.Errorf("hub location label must be at most %d characters", MaxHubLocationLabelRunes)
	}
	if err := validateCoordinates(location.Latitude, location.Longitude); err != nil {
		return err
	}
	return nil
}

// validateCoordinates checks one resolved place result (also used by the
// location search service): both values finite and within geographic range.
func validateCoordinates(latitude, longitude float64) error {
	if math.IsNaN(latitude) || math.IsInf(latitude, 0) || latitude < -90 || latitude > 90 {
		return fmt.Errorf("latitude must be between -90 and 90")
	}
	if math.IsNaN(longitude) || math.IsInf(longitude, 0) || longitude < -180 || longitude > 180 {
		return fmt.Errorf("longitude must be between -180 and 180")
	}
	return nil
}

// DefaultNotifyServerURL is the public ntfy server used when the saved
// configuration names none. Self-hosted servers override it in settings.
const DefaultNotifyServerURL = "https://ntfy.sh"

// NotifyConfig is the outbound-notification setting (spec 105, FEAT-07).
// Enabled is off by default so upgrading never starts sending; Topic is the
// ntfy topic and, in v1 (no token auth), acts as the capability — it is
// never logged and only rides the authenticated settings surface. Device
// alert options are additive opt-ins (spec 134) and default off so upgrades
// never start sending device alerts without explicit consent.
type NotifyConfig struct {
	Enabled             bool   `json:"enabled"`
	ServerURL           string `json:"serverUrl"`
	Topic               string `json:"topic"`
	HealthAlerts        bool   `json:"healthAlerts"`
	DeviceOfflineAlerts bool   `json:"deviceOfflineAlerts"`
	DeviceBatteryAlerts bool   `json:"deviceBatteryAlerts"`
}

// DefaultNotifyConfig returns the disabled-by-default notification setting
// with health alerts armed (they only send once the channel is enabled) and
// opt-in device alerts off.
func DefaultNotifyConfig() *NotifyConfig {
	return &NotifyConfig{
		Enabled:             false,
		ServerURL:           DefaultNotifyServerURL,
		Topic:               "",
		HealthAlerts:        true,
		DeviceOfflineAlerts: false,
		DeviceBatteryAlerts: false,
	}
}

var notifyTopicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidateNotifyConfig is the save-path gate for notification settings: the
// server URL must be an absolute http(s) URL without credentials, query or
// fragment, and an enabled channel must name a valid topic. A disabled
// channel may carry a partial draft so users can save server URL first.
func ValidateNotifyConfig(config *NotifyConfig) error {
	if config == nil {
		return fmt.Errorf("notify config is required")
	}
	serverURL := strings.TrimSpace(config.ServerURL)
	if serverURL == "" {
		serverURL = DefaultNotifyServerURL
	}
	parsed, err := url.Parse(serverURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("notification server URL must be an absolute http or https URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("notification server URL must not contain credentials, query or fragment")
	}
	topic := strings.TrimSpace(config.Topic)
	if config.Enabled && topic == "" {
		return fmt.Errorf("notification topic is required when enabled")
	}
	if topic != "" && !notifyTopicPattern.MatchString(topic) {
		return fmt.Errorf("notification topic must be 1-64 letters, digits, '-' or '_'")
	}
	return nil
}

// HubConfig is the persisted hub behaviour shared by every browser. Timezone is an
// IANA zone name used for schedules and display; an empty value resolves through
// DefaultHubTimezone for records saved before the field existed.
type HubConfig struct {
	Devices         *DeviceSettings                           `json:"devices"`
	History         *HistoryConfig                            `json:"history"`
	Logger          *LoggerConfig                             `json:"logger"`
	MCP             *MCPConfig                                `json:"mcp"`
	Assistant       *AssistantConfig                          `json:"assistant"`
	Backup          *BackupConfig                             `json:"backup,omitempty"`
	Notify          *NotifyConfig                             `json:"notify,omitempty"`
	EnergyTariff    *EnergyTariffConfig                       `json:"energyTariff,omitempty"`
	Observation     *observationsmodel.RangeCalibrationConfig `json:"observation,omitempty"`
	Location        *HubLocationConfig                        `json:"location,omitempty"`
	DashboardGroups map[string]*DashboardGroup                `json:"dashboardGroups"`
	Timezone        string                                    `json:"timezone,omitempty"`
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

// HubSettings is the saveHubSettings request payload. It carries the two
// shared values plus the picked hub location; the persisted config keeps
// them under hub.timezone, mqtt.baseTopic and hub.location. A nil Location
// leaves the stored place unchanged; a present empty-label Location clears
// it (spec 104).
type HubSettings struct {
	Timezone  string             `json:"timezone"`
	BaseTopic string             `json:"baseTopic"`
	Location  *HubLocationConfig `json:"location,omitempty"`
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
	// PermitJoinEndsAt is the absolute UTC RFC3339 end instant of an active
	// Zigbee2MQTT permit-join window, empty when inactive (spec 158).
	PermitJoinEndsAt string `json:"permitJoinEndsAt,omitempty"`
}

func NewBridgeConfig() *BridgeConfig {
	return &BridgeConfig{
		TimeExpireAt: utils.IntervalFromSeconds(120),
		PermitJoin:   false,
	}
}

func NewHubConfig() *HubConfig {
	observation := observationsmodel.DefaultRangeCalibrationConfig()
	return &HubConfig{
		Devices:         NewDeviceSettings(),
		History:         DefaultHistoryConfig(),
		Logger:          DefaultLoggingConfig(),
		MCP:             DefaultMCPConfig(),
		Assistant:       DefaultAssistantConfig(),
		Backup:          DefaultBackupConfig(),
		Notify:          DefaultNotifyConfig(),
		Observation:     &observation,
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
	// DeviceGroups is persisted privately; AppConfigCache strips it from ordinary snapshots.
	DeviceGroups *DeviceGroupsLayout `json:"deviceGroups,omitempty"`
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
