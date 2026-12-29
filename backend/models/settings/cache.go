package settings

import (
	"fmt"
	"maps"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	observationsmodel "node-herder/models/observations"
	"node-herder/utils"
	"node-herder/utils/storage"
	"strings"
	"sync"
	"time"
)

type DeviceConfigUpdateListener func(cfg *DeviceConfig)

// Debouncer
type DeviceDebouncer struct {
	clock       utils.Clock
	configCache *DeviceConfigCache
	id          string
	debounceMap map[string]time.Time
	mutex       sync.RWMutex
}

func NewDeviceDebouncer(deviceId string, configCache *DeviceConfigCache, clock utils.Clock) *DeviceDebouncer {
	return &DeviceDebouncer{
		id:          deviceId,
		clock:       clock,
		configCache: configCache,
		debounceMap: map[string]time.Time{},
		mutex:       sync.RWMutex{},
	}
}

func (d *DeviceDebouncer) DebounceExpose(expose *devices.Entity) bool {
	if expose == nil {
		return false
	}

	if expose.Type == bridge.BinaryDataType || expose.Type == bridge.EnumDataType {
		return false
	}

	duration, ok := d.configCache.GetDebounce(d.id, expose.Name, expose.Category)
	if !ok {
		// no debounce time set, so don't debounce
		return false
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()

	now := d.clock.Now()
	if lastEvent, ok := d.debounceMap[expose.Name]; ok {
		if now.Sub(lastEvent) < duration {
			return true
		}
	}

	// update the last event time
	d.debounceMap[expose.Name] = now
	return false
}

type DeviceConfigCache struct {
	appConfig *AppConfig
	mutex     *sync.RWMutex
	store     Repository
}

func NewDeviceConfigCache(store Repository, appconfig *AppConfig, mutex *sync.RWMutex) *DeviceConfigCache {
	return &DeviceConfigCache{
		store:     store,
		appConfig: appconfig,
		mutex:     mutex,
	}
}

// HasOverride reports whether this device has an explicit saved configuration. Used to respect
// an explicit derived-device choice instead of inheriting the source history flag.
func (d *DeviceConfigCache) HasOverride(id string) bool {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	return d.appConfig != nil && d.appConfig.Hub != nil && d.appConfig.Hub.Devices.Overrides != nil && d.appConfig.Hub.Devices.Overrides[id] != nil
}

func (d *DeviceConfigCache) Size() int {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	return len(d.appConfig.Hub.Devices.Overrides)
}

func (d *DeviceConfigCache) IsMetricsEnabled(deviceId string) bool {
	config, err := d.Get(deviceId)
	if err != nil {
		return false
	}
	return config.MetricsEnabled
}

func (d *DeviceConfigCache) IsDeviceDisabled(deviceId string) bool {
	config, err := d.Get(deviceId)
	if err != nil {
		return false
	}
	return config.Disabled
}

func (d *DeviceConfigCache) Get(id string) (*DeviceConfig, error) {

	d.mutex.RLock()
	defer d.mutex.RUnlock()

	if deviceConfig, ok := d.appConfig.Hub.Devices.Overrides[id]; ok {
		return deviceConfig, nil
	}

	// Not in overrides, return default derived from AppConfig
	defaultConfig := NewDeviceConfigFrom(d.appConfig.Hub.Devices.Defaults)
	defaultConfig.Id = id
	return defaultConfig, nil
}

// SpatialMappings returns the saved target mapping rows for one device. The result is an
// owned copy: callers may read or retain it after the cache lock is released, and later
// configuration writes cannot mutate it. Rows are returned in saved order, so row index
// continues to identify the target slot.
func (d *DeviceConfigCache) SpatialMappings(id string) []SpatialMapping {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	config := d.appConfig.Hub.Devices.Overrides[id]
	if config == nil {
		config = d.appConfig.Hub.Devices.Defaults
	}
	if config == nil || config.Spatial == nil || len(config.Spatial.Mappings) == 0 {
		return nil
	}
	return append([]SpatialMapping(nil), config.Spatial.Mappings...)
}

// SpatialZones returns an owned copy of the saved zone overlays for one device. Presence
// derivation reads it under the lock and keeps no reference to cache state.
func (d *DeviceConfigCache) SpatialZones(id string) []SpatialZone {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	config := d.appConfig.Hub.Devices.Overrides[id]
	if config == nil {
		config = d.appConfig.Hub.Devices.Defaults
	}
	if config == nil || config.Spatial == nil || config.Spatial.Workspace == nil || len(config.Spatial.Workspace.Zones) == 0 {
		return nil
	}
	zones := make([]SpatialZone, 0, len(config.Spatial.Workspace.Zones))
	for _, zone := range config.Spatial.Workspace.Zones {
		copied := zone
		copied.Points = append([]SpatialPoint(nil), zone.Points...)
		if zone.Entities != nil {
			copied.Entities = make(map[string]string, len(zone.Entities))
			for key, value := range zone.Entities {
				copied.Entities[key] = value
			}
		}
		zones = append(zones, copied)
	}
	return zones
}

func (d *DeviceConfigCache) Set(deviceConfig *DeviceConfig) error {
	if err := deviceConfig.ValidateReportingSettings(); err != nil {
		return err
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()

	deviceConfig = cloneDeviceConfig(deviceConfig)
	if err := d.store.SaveDeviceConfig(deviceConfig); err != nil {
		return err
	}
	d.appConfig.Hub.Devices.AddOverride(deviceConfig)
	return nil
}

func (d *DeviceConfigCache) Delete(id string) error {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	err := d.store.DeleteDeviceConfig(id)
	if err != nil {
		return err
	}

	d.appConfig.Hub.Devices.DeleteOverride(id)
	return nil
}

// DeleteDebounce retains the legacy history API while using copy-before-save, just
// like whole-config updates: a failed write must not change active sampling policy.
func (d *DeviceConfigCache) DeleteDebounce(id string, exposeName string) (bool, error) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	config, exists := d.appConfig.Hub.Devices.Overrides[id]
	if !exists {
		return false, nil
	}
	config = cloneDeviceConfig(config)
	delete(config.DebounceOverrides, exposeName)
	if err := d.store.SaveDeviceConfig(config); err != nil {
		return false, err
	}
	d.appConfig.Hub.Devices.AddOverride(config)
	return true, nil
}

func (d *DeviceConfigCache) SetDebounce(id string, exposeName string, interval *utils.TimeInterval) error {
	if exposeName == "" || !validReportingInterval(interval) {
		return fmt.Errorf("invalid history interval for %q", exposeName)
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()
	config := cloneDeviceConfig(d.appConfig.Hub.Devices.Overrides[id])
	if config == nil {
		config = NewDeviceConfig(id)
	}
	if config.DebounceOverrides == nil {
		config.DebounceOverrides = map[string]*utils.TimeInterval{}
	}
	config.DebounceOverrides[exposeName] = clonePointer(interval)
	if err := d.store.SaveDeviceConfig(config); err != nil {
		return err
	}
	d.appConfig.Hub.Devices.AddOverride(config)
	return nil
}

func (d *DeviceConfigCache) GetDebounce(id string, exposeName string, category bridge.ExposeCategory) (time.Duration, bool) {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	config := d.appConfig.Hub.Devices.Overrides[id]
	var fields, categories map[string]*utils.TimeInterval
	if config != nil {
		fields = config.DebounceOverrides
		categories = config.DefaultDebounceByCategory
	}
	interval := resolveInterval(fields, d.appConfig.Hub.Devices.Defaults.DebounceOverrides, categories, d.appConfig.Hub.Devices.Defaults.DefaultDebounceByCategory, exposeName, category)
	_, deviceRule := fields[exposeName]
	_, globalRule := d.appConfig.Hub.Devices.Defaults.DebounceOverrides[exposeName]
	_, categoryRule := d.appConfig.Hub.Devices.Defaults.DefaultDebounceByCategory[category]
	_, deviceCategoryRule := categories[category]
	return interval.Duration(), deviceRule || globalRule || deviceCategoryRule || categoryRule

}

type AppConfigCache struct {
	deviceCache           *DeviceConfigCache
	store                 Repository
	changes               *changeNotifier
	tasks                 []Task
	configUpdateListeners []DeviceConfigUpdateListener
	appConfig             *AppConfig
	mutex                 sync.RWMutex
}

func NewAppConfigCache(store Repository, task []Task) (*AppConfigCache, error) {

	config, err := store.Load()
	if err != nil {
		return nil, err
	}

	if config.Hub.Devices.Defaults.LiveIntervalByCategory == nil {
		config.Hub.Devices.Defaults.LiveIntervalByCategory = defaultLiveIntervals()
	}
	if config.Hub.Devices.Defaults.CommandConfirmationTimeoutMs == nil {
		config.Hub.Devices.Defaults.CommandConfirmationTimeoutMs = newDefaultConfirmationTimeout()
	}
	// Fields added after the first settings record was written resolve their
	// environment/default value here; invalid legacy/manual values are replaced so
	// the public snapshot cannot carry a zone the browser formatter rejects.
	timezone := strings.TrimSpace(config.Hub.Timezone)
	if timezone == "" {
		config.Hub.Timezone = DefaultHubTimezone()
	} else if _, err := time.LoadLocation(timezone); err != nil {
		utils.LogWarnf("saved hub timezone %q is not a known IANA zone; using the default", timezone)
		config.Hub.Timezone = DefaultHubTimezone()
	} else {
		config.Hub.Timezone = timezone
	}
	// Backup scheduling backfills disabled for legacy records; an out-of-range
	// retention count (manual edits) clamps to the default instead of failing.
	if config.Hub.Backup == nil {
		config.Hub.Backup = DefaultBackupConfig()
	} else if config.Hub.Backup.RetentionCount < MinBackupRetentionCount || config.Hub.Backup.RetentionCount > MaxBackupRetentionCount {
		config.Hub.Backup.RetentionCount = DefaultBackupRetentionCount
	}
	// Notify backfills disabled for legacy records (spec 105); a manually
	// broken record (invalid URL/topic) disables instead of failing startup.
	if config.Hub.Notify == nil {
		config.Hub.Notify = DefaultNotifyConfig()
	} else if err := ValidateNotifyConfig(config.Hub.Notify); err != nil {
		utils.LogWarnf("saved notify config is invalid (%v); disabling notifications", err)
		config.Hub.Notify = DefaultNotifyConfig()
	}
	// Energy tariffs are optional. A manually broken record clears with a warning so a
	// bad settings edit never blocks startup or exposes invalid rates to the Power lens.
	if config.Hub.EnergyTariff != nil {
		normalized, err := normalizeEnergyTariff(config.Hub.EnergyTariff)
		if err != nil {
			utils.LogWarnf("saved energy tariff is invalid (%v); clearing it", err)
			config.Hub.EnergyTariff = nil
		} else {
			config.Hub.EnergyTariff = normalized
		}
	}
	// Observation calibration backfills shared defaults for legacy records. A manually
	// broken record falls back to defaults with a warning rather than failing startup.
	if config.Hub.Observation == nil {
		observation := observationsmodel.DefaultRangeCalibrationConfig()
		config.Hub.Observation = &observation
	} else if err := config.Hub.Observation.Validate(); err != nil {
		utils.LogWarnf("saved observation calibration is invalid (%v); using defaults", err)
		observation := observationsmodel.DefaultRangeCalibrationConfig()
		config.Hub.Observation = &observation
	}
	// Location stays nil for legacy records (unset); a manually broken one
	// clears instead of failing startup or arming timers on garbage.
	if config.Hub.Location != nil {
		if err := ValidateHubLocation(config.Hub.Location); err != nil {
			utils.LogWarnf("saved hub location is invalid (%v); clearing it", err)
			config.Hub.Location = nil
		} else if strings.TrimSpace(config.Hub.Location.Label) == "" {
			config.Hub.Location = nil
		} else {
			config.Hub.Location.Label = strings.TrimSpace(config.Hub.Location.Label)
		}
	}
	if config.MQTT == nil {
		config.MQTT = DefaultMQTTConfig()
	} else {
		baseTopic := strings.TrimSpace(config.MQTT.BaseTopic)
		if baseTopic == "" {
			config.MQTT.BaseTopic = DefaultMQTTConfig().BaseTopic
		} else if err := ValidateMQTTBaseTopic(baseTopic); err != nil {
			utils.LogWarnf("saved MQTT base topic %q is invalid; using the environment/default", baseTopic)
			config.MQTT.BaseTopic = DefaultMQTTConfig().BaseTopic
		} else {
			config.MQTT.BaseTopic = baseTopic
		}
	}
	changes := &changeNotifier{}
	cache := &AppConfigCache{
		store:                 &notifyingRepository{Repository: store, notifier: changes},
		changes:               changes,
		tasks:                 task,
		configUpdateListeners: []DeviceConfigUpdateListener{},
		appConfig:             config,
	}
	cache.deviceCache = NewDeviceConfigCache(cache.store, config, &cache.mutex)

	cache.startTasks(config)
	return cache, nil
}

// RegisterChangeListener adds a callback run after every successful settings write (any
// section: hub, bridge, device overrides, Home). It may run while the cache lock is held, so it
// must return quickly and must not call AppConfigCache methods.
func (s *AppConfigCache) RegisterChangeListener(listener func()) {
	s.changes.register(listener)
}

func (s *AppConfigCache) RegisterDeviceConfigUpdateListener(listener DeviceConfigUpdateListener) {
	s.configUpdateListeners = append(s.configUpdateListeners, listener)
}

func (s *AppConfigCache) GetDeviceConfigCache() *DeviceConfigCache {
	return s.deviceCache
}

// Close releases the settings repository owned by the cache. The store calls it during
// shutdown after requests have drained; in-flight transactions finish first.
func (s *AppConfigCache) Close() error {
	if s.store == nil {
		return nil
	}
	return s.store.Close()
}

// Snapshot opens a consistent read view of the settings database for backup. The cache
// wrapper forwards to the file repository that owns the handle.
func (s *AppConfigCache) Snapshot() (storage.Snapshot, error) {
	if s.store == nil {
		return storage.Snapshot{}, fmt.Errorf("settings storage is unavailable")
	}
	return s.store.Snapshot()
}

// Compact rewrites the settings database in place when the wrapped repository supports
// online compaction. Current settings remain readable through the cache.
func (s *AppConfigCache) Compact() (storage.CompactionResult, error) {
	if s.store == nil {
		return storage.CompactionResult{}, fmt.Errorf("settings storage is unavailable")
	}
	compactor, ok := s.store.(interface {
		Compact() (storage.CompactionResult, error)
	})
	if !ok {
		return storage.CompactionResult{}, fmt.Errorf("settings storage cannot be compacted")
	}
	return compactor.Compact()
}

// LoadAppConfig returns an owned public snapshot, excluding private Home placement references.
func (s *AppConfigCache) LoadAppConfig() (*AppConfig, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.publicSnapshotLocked(), nil
}

// cloneHubConfig copies everything writers replace or mutate under the cache lock
// (device defaults/overrides and their debounce maps, dashboard groups, sections),
// so callers may read or encode the snapshot after the lock is released.
// Device interval values are copied as part of policy snapshots. Expose lists are
// replaced by writers, never mutated, and stay shared.
func cloneHubConfig(hub *HubConfig) *HubConfig {
	if hub == nil {
		return nil
	}
	copy := *hub
	if hub.Devices != nil {
		devices := DeviceSettings{Defaults: cloneDeviceConfig(hub.Devices.Defaults)}
		if hub.Devices.Overrides != nil {
			devices.Overrides = make(map[string]*DeviceConfig, len(hub.Devices.Overrides))
			for id, override := range hub.Devices.Overrides {
				devices.Overrides[id] = cloneDeviceConfig(override)
			}
		}
		copy.Devices = &devices
	}
	if hub.DashboardGroups != nil {
		copy.DashboardGroups = make(map[string]*DashboardGroup, len(hub.DashboardGroups))
		for name, group := range hub.DashboardGroups {
			if group != nil {
				groupCopy := *group
				groupCopy.DeviceGroup = make(map[string]*DeviceGroup, len(group.DeviceGroup))
				for id, device := range group.DeviceGroup {
					if device != nil {
						copy := *device
						copy.Exposes = append([]string(nil), device.Exposes...)
						device = &copy
					}
					groupCopy.DeviceGroup[id] = device
				}
				groupCopy.Order = clonePointer(group.Order)
				group = &groupCopy
			}
			copy.DashboardGroups[name] = group
		}
	}
	copy.History = clonePointer(hub.History)
	copy.Logger = clonePointer(hub.Logger)
	copy.MCP = clonePointer(hub.MCP)
	copy.Assistant = clonePointer(hub.Assistant)
	copy.Backup = clonePointer(hub.Backup)
	copy.Notify = clonePointer(hub.Notify)
	copy.EnergyTariff = hub.EnergyTariff.Clone()
	if hub.Observation != nil {
		observation := hub.Observation.Clone()
		copy.Observation = &observation
	}
	copy.Location = clonePointer(hub.Location)
	return &copy
}

func cloneDeviceConfig(config *DeviceConfig) *DeviceConfig {
	if config == nil {
		return nil
	}
	copy := *config
	if config.Spatial != nil {
		spatial := *config.Spatial
		spatial.Workspace = cloneSpatialWorkspace(config.Spatial.Workspace)
		spatial.Mappings = append([]SpatialMapping(nil), config.Spatial.Mappings...)
		copy.Spatial = &spatial
	}
	copy.LiveIntervalByCategory = cloneIntervals(config.LiveIntervalByCategory)
	copy.LiveIntervalOverrides = cloneIntervals(config.LiveIntervalOverrides)
	copy.CommandConfirmationTimeoutMs = clonePointer(config.CommandConfirmationTimeoutMs)
	copy.MetricOverrides = maps.Clone(config.MetricOverrides)
	copy.ReportingThresholds = maps.Clone(config.ReportingThresholds)
	copy.DefaultDebounceByCategory = cloneIntervals(config.DefaultDebounceByCategory)
	copy.DebounceOverrides = cloneIntervals(config.DebounceOverrides)
	return &copy
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (s *AppConfigCache) LoadBridgeConfig() (*BridgeConfig, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	config, err := s.store.LoadBridgeConfig()
	if err != nil {
		return nil, err
	}

	return cloneBridgeConfig(config), nil
}

func cloneBridgeConfig(config *BridgeConfig) *BridgeConfig {
	if config == nil {
		return nil
	}
	copy := *config
	if config.TimeExpireAt != nil {
		interval := *config.TimeExpireAt
		copy.TimeExpireAt = &interval
	}
	return &copy
}

// cloneMQTTConfig returns an owned copy so a settings snapshot cannot be changed
// by a later save through the shared pointer.
func cloneMQTTConfig(config *MQTTConfig) *MQTTConfig {
	if config == nil {
		return nil
	}
	copy := *config
	return &copy
}

// SaveBridgePermitJoin persists only the permit-join boolean and clears any
// absolute end instant. Prefer SaveBridgePermitJoinState when the expiry is known.
func (s *AppConfigCache) SaveBridgePermitJoin(enabled bool) error {
	return s.SaveBridgePermitJoinState(enabled, "")
}

// SaveBridgePermitJoinState persists the permit-join flag and its optional
// absolute end instant (UTC RFC3339, empty when inactive). The cache owns the
// cloned bridge config so readers cannot observe a partially updated value
// (spec 158).
func (s *AppConfigCache) SaveBridgePermitJoinState(enabled bool, endsAt string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	config := cloneBridgeConfig(s.appConfig.Bridge)
	config.PermitJoin = enabled
	config.PermitJoinEndsAt = endsAt
	s.appConfig.Bridge = config

	return s.store.SaveBridgeConfig(s.appConfig.Bridge)
}

// SaveLoggerConfig persists logging settings and returns the public configuration projection.
func (s *AppConfigCache) SaveLoggerConfig(loggerConfig *LoggerConfig) (*AppConfig, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.appConfig.Hub.Logger = loggerConfig

	err := s.store.SaveAppConfig(s.appConfig)
	if err != nil {
		return nil, err
	}

	s.reloadTasks(s.appConfig)

	return s.publicSnapshotLocked(), nil
}

// SaveAssistantConfig persists assistant settings without exposing private Home placements.
func (s *AppConfigCache) SaveAssistantConfig(assistantConfig *AssistantConfig) (*AppConfig, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.appConfig.Hub.Assistant = assistantConfig

	err := s.store.SaveAppConfig(s.appConfig)
	if err != nil {
		return nil, err
	}

	s.reloadTasks(s.appConfig)

	return s.publicSnapshotLocked(), nil
}

func (s *AppConfigCache) LoadLoggerConfig() (*LoggerConfig, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.appConfig.Hub.Logger, nil
}

// HubTimezone reports the saved IANA zone, falling back to the environment/default
// for a record that predates the field. The returned value is safe to retain.
func (s *AppConfigCache) HubTimezone() string {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil {
		return DefaultHubTimezone()
	}
	name := strings.TrimSpace(s.appConfig.Hub.Timezone)
	if name == "" {
		return DefaultHubTimezone()
	}
	if _, err := time.LoadLocation(name); err != nil {
		utils.LogWarnf("saved hub timezone %q is not a known IANA zone; using the default", name)
		return DefaultHubTimezone()
	}
	return name
}

// MQTTBaseTopic reports the saved Zigbee2MQTT prefix, falling back to the
// environment/default for a record that predates the field.
func (s *AppConfigCache) MQTTBaseTopic() string {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.MQTT == nil {
		return DefaultMQTTConfig().BaseTopic
	}
	baseTopic := strings.TrimSpace(s.appConfig.MQTT.BaseTopic)
	if baseTopic == "" {
		return DefaultMQTTConfig().BaseTopic
	}
	if err := ValidateMQTTBaseTopic(baseTopic); err != nil {
		utils.LogWarnf("saved MQTT base topic %q is invalid; using the environment/default", baseTopic)
		return DefaultMQTTConfig().BaseTopic
	}
	return baseTopic
}

// HubLocation returns an owned copy of the picked hub place, or nil when
// none is set (sun triggers then never arm). The copy is safe to retain.
func (s *AppConfigCache) HubLocation() *HubLocationConfig {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil || s.appConfig.Hub.Location == nil {
		return nil
	}
	return clonePointer(s.appConfig.Hub.Location)
}

// SaveHubSettings persists the timezone, MQTT base topic and picked hub
// location after validating them. A nil location leaves the stored place
// unchanged; a present location with an empty label clears it. A rejected
// value leaves the active configuration untouched. The base topic takes
// effect after a hub restart; the timezone and location are applied live
// by the controller (engine reload).
func (s *AppConfigCache) SaveHubSettings(timezone, baseTopic string, location *HubLocationConfig) (*AppConfig, error) {
	timezone = strings.TrimSpace(timezone)
	baseTopic = strings.TrimSpace(baseTopic)
	if timezone == "" {
		return nil, fmt.Errorf("timezone is required")
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return nil, fmt.Errorf("unknown timezone %q", timezone)
	}
	if err := ValidateMQTTBaseTopic(baseTopic); err != nil {
		return nil, err
	}
	if location != nil {
		location = clonePointer(location)
		location.Label = strings.TrimSpace(location.Label)
		if err := ValidateHubLocation(location); err != nil {
			return nil, err
		}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.Hub.Timezone = timezone
	candidate.MQTT = &MQTTConfig{BaseTopic: baseTopic}
	if location != nil {
		if location.Label == "" {
			candidate.Hub.Location = nil
		} else {
			candidate.Hub.Location = clonePointer(location)
		}
	}
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		utils.LogErrorf("save hub settings: %v", err)
		return nil, fmt.Errorf("hub settings could not be saved")
	}
	s.appConfig.Hub.Timezone = timezone
	s.appConfig.MQTT = candidate.MQTT
	if location != nil {
		s.appConfig.Hub.Location = candidate.Hub.Location
	}

	return s.publicSnapshotLocked(), nil
}

// SaveNotifyConfig persists notification settings after validation. The
// in-memory pointer is restored on save failure so readers never observe
// settings that were not persisted (backup-config pattern).
func (s *AppConfigCache) SaveNotifyConfig(notifyConfig *NotifyConfig) error {
	if err := ValidateNotifyConfig(notifyConfig); err != nil {
		return err
	}
	candidate := clonePointer(notifyConfig)
	candidate.ServerURL = strings.TrimSpace(candidate.ServerURL)
	if candidate.ServerURL == "" {
		candidate.ServerURL = DefaultNotifyServerURL
	}
	candidate.Topic = strings.TrimSpace(candidate.Topic)

	s.mutex.Lock()
	defer s.mutex.Unlock()

	previous := s.appConfig.Hub.Notify
	s.appConfig.Hub.Notify = candidate
	if err := s.store.SaveAppConfig(s.appConfig); err != nil {
		s.appConfig.Hub.Notify = previous
		return err
	}
	return nil
}

// LoadNotifyConfig returns an owned copy of the notification settings, or
// the disabled default when none has been saved yet.
func (s *AppConfigCache) LoadNotifyConfig() *NotifyConfig {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil || s.appConfig.Hub.Notify == nil {
		return DefaultNotifyConfig()
	}
	return clonePointer(s.appConfig.Hub.Notify)
}

// SaveEnergyTariff persists a validated electricity tariff, or clears it when tariff
// is nil. Validation runs on an owned copy before locking; the cache lock covers the
// store write and the previous value is restored if that write fails, so readers never
// observe an unsaved tariff.
func (s *AppConfigCache) SaveEnergyTariff(tariff *EnergyTariffConfig) error {
	var candidate *EnergyTariffConfig
	if tariff != nil {
		normalized, err := normalizeEnergyTariff(tariff)
		if err != nil {
			return err
		}
		candidate = normalized
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	previous := s.appConfig.Hub.EnergyTariff
	s.appConfig.Hub.EnergyTariff = candidate
	if err := s.store.SaveAppConfig(s.appConfig); err != nil {
		s.appConfig.Hub.EnergyTariff = previous
		return err
	}
	return nil
}

// LoadEnergyTariff returns an owned copy of the saved electricity tariff, or nil when
// no tariff is configured. Callers may retain the returned copy.
func (s *AppConfigCache) LoadEnergyTariff() *EnergyTariffConfig {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil {
		return nil
	}
	return s.appConfig.Hub.EnergyTariff.Clone()
}

// HistoryRetention returns the configured metrics retention, falling back to the default.
func (s *AppConfigCache) HistoryRetention() time.Duration {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil || s.appConfig.Hub.History == nil || s.appConfig.Hub.History.ExpireAt == nil {
		return DefaultHistoryConfig().ExpireAt.Duration()
	}
	return s.appConfig.Hub.History.ExpireAt.Duration()
}

// SaveHistoryConfig persists history settings and returns the public configuration projection.
func (s *AppConfigCache) SaveHistoryConfig(historyConfig *HistoryConfig) (*AppConfig, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.appConfig.Hub.History = historyConfig

	err := s.store.SaveAppConfig(s.appConfig)
	if err != nil {
		return nil, err
	}

	s.reloadTasks(s.appConfig)

	return s.publicSnapshotLocked(), nil
}

// SaveBackupConfig persists scheduled-backup settings after validation. The
// caller (backup maintenance handler) re-arms the scheduler only on success.
// The in-memory pointer is restored on save failure so readers never observe
// settings that were not persisted.
func (s *AppConfigCache) SaveBackupConfig(backupConfig *BackupConfig) error {
	if err := ValidateBackupConfig(backupConfig); err != nil {
		return err
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()

	previous := s.appConfig.Hub.Backup
	s.appConfig.Hub.Backup = clonePointer(backupConfig)

	if err := s.store.SaveAppConfig(s.appConfig); err != nil {
		s.appConfig.Hub.Backup = previous
		return err
	}
	return nil
}

// LoadBackupConfig returns an owned copy of the scheduled-backup settings, or
// the disabled default when none has been saved yet.
func (s *AppConfigCache) LoadBackupConfig() *BackupConfig {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	if s.appConfig == nil || s.appConfig.Hub == nil || s.appConfig.Hub.Backup == nil {
		return DefaultBackupConfig()
	}
	return clonePointer(s.appConfig.Hub.Backup)
}

// SaveMCPConfig persists MCP settings without exposing private Home placements.
func (s *AppConfigCache) SaveMCPConfig(mcpConfig *MCPConfig) (*AppConfig, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.appConfig.Hub.MCP = mcpConfig

	err := s.store.SaveAppConfig(s.appConfig)
	if err != nil {
		return nil, err
	}

	s.reloadTasks(s.appConfig)

	return s.publicSnapshotLocked(), nil
}

// RenameDashboardGroup preserves canonical placement identities when adapting a legacy area rename.
func (s *AppConfigCache) RenameDashboardGroup(oldName string, newName string) (*DashboardGroup, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.appConfig.HomeLayout != nil {
		layout, err := s.homeLayoutLocked()
		if err != nil {
			return nil, err
		}
		index := -1
		for i := range layout.Blocks {
			if layout.Blocks[i].Kind == "group" && layout.Blocks[i].Name == oldName {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, homeFailure("not_found", "That area no longer exists.")
		}
		groups, err := s.deviceGroupsLocked()
		if err != nil {
			return nil, err
		}
		if binding := homeBlockGroupBinding(layout.Blocks[index], groups); binding != "" {
			proposal := groups.Clone()
			for i := range proposal.Groups {
				if proposal.Groups[i].ID == binding {
					proposal.Groups[i].Name = newName
					break
				}
			}
			if _, err := s.commitDeviceGroupsLocked(proposal, groups.Revision); err != nil {
				return nil, err
			}
			saved, err := s.homeLayoutLocked()
			if err != nil {
				return nil, err
			}
			return saved.DeviceGroups()[newName], nil
		}
		layout.Blocks[index].Name = newName
		saved, err := s.commitHomeLocked(layout, layout.Revision)
		if err != nil {
			return nil, err
		}
		return saved.DeviceGroups()[newName], nil
	}

	group, ok := s.appConfig.Hub.DashboardGroups[oldName]
	if !ok {
		return nil, fmt.Errorf("dashboard group %q not found", oldName)
	}

	groups := cloneHubConfig(s.appConfig.Hub).DashboardGroups
	delete(groups, oldName)
	group = groups[newName] // Reject overwriting another area's contents.
	if group != nil && oldName != newName {
		return nil, homeFailure("invalid_input", "An area already has this name.")
	}
	renamed := *s.appConfig.Hub.DashboardGroups[oldName]
	renamed.Name = newName
	groups[newName] = &renamed
	if err := s.commitLegacyGroupsLocked(groups); err != nil {
		return nil, err
	}
	return groups[newName], nil
}

// SaveDashboardGroup atomically adapts legacy device membership/order while retaining integration cards.
func (s *AppConfigCache) SaveDashboardGroup(exposeGroup *DashboardGroup) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if exposeGroup == nil {
		return invalidHome()
	}
	if s.appConfig.HomeLayout != nil {
		return s.saveLegacyHomeGroupLocked(exposeGroup)
	}
	groups := cloneHubConfig(s.appConfig.Hub).DashboardGroups
	groups[exposeGroup.Name] = exposeGroup
	return s.commitLegacyGroupsLocked(groups)
}

// DeleteDashboardGroup removes an area's placements, never its device or integration sources.
func (s *AppConfigCache) DeleteDashboardGroup(name string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.appConfig.HomeLayout != nil {
		layout, err := s.homeLayoutLocked()
		if err != nil {
			return err
		}
		blocks := make([]HomeBlock, 0, len(layout.Blocks))
		for _, block := range layout.Blocks {
			if block.Kind != "group" || block.Name != name {
				blocks = append(blocks, block)
			}
		}
		layout.Blocks = blocks
		_, err = s.commitHomeLocked(layout, layout.Revision)
		return err
	}
	groups := cloneHubConfig(s.appConfig.Hub).DashboardGroups
	delete(groups, name)
	return s.commitLegacyGroupsLocked(groups)
}

// ImportDashboardGroups replaces legacy device groups, retaining displaced integration cards on Home.
func (s *AppConfigCache) ImportDashboardGroups(groups map[string]*DashboardGroup) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.appConfig.HomeLayout != nil {
		return s.importLegacyHomeLocked(groups)
	}
	return s.commitLegacyGroupsLocked(groups)
}

func (d *AppConfigCache) SetDeviceConfigOverrides(deviceConfig *DeviceConfig) error {
	// Capture the value submitted for persistence before notifying consumers.
	// The caller and each listener retain separate ownership of their snapshots.
	deviceConfig = cloneDeviceConfig(deviceConfig)
	err := d.deviceCache.Set(deviceConfig)
	if err != nil {
		return err
	}
	d.setDirty(deviceConfig)
	return nil
}

func (d *AppConfigCache) DeleteDeviceConfigOverrides(id string) error {
	if err := d.deviceCache.Delete(id); err != nil {
		return err
	}
	cfg, err := d.deviceCache.Get(id)
	if err != nil {
		return err
	}
	d.setDirty(cfg)
	return nil
}

func (s *AppConfigCache) setDirty(cfg *DeviceConfig) {
	for _, listener := range s.configUpdateListeners {
		// A listener may retain or adapt its snapshot without changing active
		// policy or the values delivered to any other listener.
		listener(cloneDeviceConfig(cfg))
	}
}

func (s *AppConfigCache) SetDeviceConfigDefaults(deviceDefaults *DeviceConfig) error {
	if err := deviceDefaults.ValidateReportingSettings(); err != nil {
		return err
	}

	// Persist a candidate before replacing active defaults. Notify listeners
	// outside the cache lock, with an owned snapshot for each consumer.
	s.mutex.Lock()

	deviceDefaults = cloneDeviceConfig(deviceDefaults)
	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.Hub.Devices.Defaults = deviceDefaults
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		s.mutex.Unlock()
		return err
	}
	s.appConfig.Hub.Devices.Defaults = deviceDefaults

	// Call listeners outside the cache lock: they may resolve current reporting policy.
	s.mutex.Unlock()
	s.setDirty(deviceDefaults)
	return nil
}

func (d *AppConfigCache) GetDeviceConfig(id string) (*DeviceConfig, error) {
	return d.deviceCache.Get(id)
}

func (s *AppConfigCache) startTasks(config *AppConfig) {

	for _, task := range s.tasks {
		err := task.Start(config)
		if err != nil {
			utils.LogErrorf("Error starting task: %v\n", err)
		}
	}
}

func (s *AppConfigCache) reloadTasks(config *AppConfig) {

	for _, task := range s.tasks {
		err := task.Stop()
		if err != nil {
			utils.LogErrorf("Error stopping task: %v\n", err)
			continue
		}

		err = task.Start(config)
		if err != nil {
			utils.LogErrorf("Error starting task: %v\n", err)
		}
	}
}
