package store

import (
	"context"
	"errors"
	"fmt"
	"node-herder/internal/backup"
	metrics "node-herder/internal/metrics/domain"
	"node-herder/models/assistant"
	"node-herder/models/devices"
	"node-herder/models/hub"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/utils"
	"node-herder/utils/storage"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type AppStoreDirtyFlagCallback func()

// appStore exposes the bounded shutdown capability to the HTTP server.
var _ ContextCloser = (*appStore)(nil)

// HubStateRevisions is an optional capability used by the hub-state handler to cache
// per-device JSON fragments. Test doubles that do not implement it keep the full-snapshot
// path, so the capability can evolve without widening AppStore.
type HubStateRevisions interface {
	DeviceRevision(deviceID string) uint64
	ConfigRevision() uint64
	NotifyDeviceStateChanged(deviceID string)
}

// DatabaseCompactor is an optional capability for online compaction of the databases
// owned by the application store. IDs are the fixed storage entries: metrics, devices,
// settings and assistant.
type DatabaseCompactor interface {
	CompactDatabase(id string) (storage.CompactionResult, error)
}

// NotifyDeviceStateChanged invalidates one device's hub-state fragment when live state
// changed without a persistence write (for example the availability timer). It is a no-op
// for stores without the revision capability.
func NotifyDeviceStateChanged(app AppStore, deviceID string) {
	if revisions, ok := app.(HubStateRevisions); ok {
		revisions.NotifyDeviceStateChanged(deviceID)
	}
}

// ContextCloser releases store-owned resources within a shutdown budget. The HTTP server
// prefers it over Close so buffered owners can honour the hook deadline; a close that
// outlives the context may finish in the background.
type ContextCloser interface {
	CloseContext(context.Context) error
}

type AppStore interface {
	StoreDevice(friendlyName string, device *devices.Device) error
	RemoveDeviceById(id string) error

	FindDeviceByFriendlyName(friendlyName string) (*devices.Device, error)
	FindDeviceById(id string) (*devices.Device, error)
	FindDeviceByIds(ids []string) ([]*devices.Device, error)
	AllDevices() ([]*devices.Device, error)

	// HasDeviceFriendlyName reports whether name is the current friendly name of a
	// stored device. It rejects removed devices, stale mapper aliases and provider-only
	// names, so the MQTT wildcard handler can use it as a topic authority.
	HasDeviceFriendlyName(name string) bool

	LoadHubState() (*hub.HubState, error)
	AppConfig() *settings.AppConfigCache

	StoreBridgeInfoList(bridgeInfoList []*devices.BridgeInfo) error
	FindBridgeInfoByFriendlyName(friendlyName string) (*devices.BridgeInfo, error)
	FindBridgeInfoById(id string) (*devices.BridgeInfo, error)

	StoreMetrics(friendlyName string, data map[string]any) error
	// MetricsMaintenance reports the last metrics retention prune for health collection.
	MetricsMaintenance() metrics.MaintenanceStatus
	// PurgeMetricsBefore deletes readings strictly before cutoff. Device/config state is untouched.
	PurgeMetricsBefore(cutoff time.Time) error
	// CompactMetrics rewrites the metrics database file and reports its size before/after.
	CompactMetrics() (storage.CompactionResult, error)
	ViewMetrics(device *devices.Device, from time.Time, to time.Time) (*metrics.DeviceMetricsResult, error)
	QueryDevice(deviceID string, from, to time.Time, filters []metrics.MetricFilter, collectors map[string]metrics.ExposeResult) (*metrics.DeviceMetricsResult, error)
	RollupThrough() (time.Time, bool)
	RollupFrom() (time.Time, bool)
	QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]metrics.ExposeResult) error
	ResolveFriendlyName(friendlyName string) string
	RegisterIsDirtyCallback(cb AppStoreDirtyFlagCallback)
	AppendAssistantMessage(conversationID string, role assistant.Role, content string) error
	LoadAssistantHistory(conversationID string) (*assistant.Conversation, error)
	ListAssistantConversations() ([]assistant.ConversationSummary, error)
	DeleteAssistantConversation(conversationID string) error
	// BackupSources lists the databases and files owned by this store for an archive.
	BackupSources() []backup.Source
}

type appStore struct {
	metrics          metrics.Repository
	devices          devices.Repository
	config           *settings.AppConfigCache
	assistantRepo    assistant.Repository
	deviceIdMapper   *repository.DeviceIdMapper
	dirtyMu          sync.RWMutex
	isDirtyCallbacks []AppStoreDirtyFlagCallback
	deviceWriteMu    sync.Mutex

	revisionMu      sync.Mutex
	deviceRevisions map[string]uint64
	configRevision  uint64

	// authorityMu makes a bridge-list/mapper refresh atomic with the MQTT topic
	// authority check, so a message cannot observe the new bridge list with a stale mapper
	// (or vice versa).
	authorityMu sync.RWMutex
}

func NewAppStore(devices devices.Repository, metrics metrics.Repository, config *settings.AppConfigCache, assistantRepo assistant.Repository) (AppStore, error) {

	app := &appStore{
		metrics:          metrics,
		devices:          devices,
		config:           config,
		assistantRepo:    assistantRepo,
		deviceIdMapper:   repository.NewDeviceIdMapper(devices),
		isDirtyCallbacks: []AppStoreDirtyFlagCallback{},
		deviceRevisions:  make(map[string]uint64),
	}
	// Seed topic authority from persisted devices so retained MQTT frames delivered
	// before bridge/devices after a restart are not dropped as unknown topics. The first
	// bridge refresh switches to bridge-only authority.
	if devices != nil {
		app.deviceIdMapper.SeedPersistedDevices()
	}
	if config != nil {
		// Hub state embeds the configuration, so a settings save must invalidate it just like a
		// device write does (spec 075 AC-18). The listener only bumps a counter: it runs while
		// the config cache lock is held and must not read config back.
		config.RegisterChangeListener(func() {
			app.bumpConfigRevision()
			app.markDirty()
		})
	}

	return app, nil
}

func (s *appStore) RegisterIsDirtyCallback(cb AppStoreDirtyFlagCallback) {
	s.dirtyMu.Lock()
	defer s.dirtyMu.Unlock()
	// Publish an immutable slice: notifications can retain their snapshot after
	// releasing the lock, including when a callback registers another callback.
	callbacks := make([]AppStoreDirtyFlagCallback, len(s.isDirtyCallbacks)+1)
	copy(callbacks, s.isDirtyCallbacks)
	callbacks[len(s.isDirtyCallbacks)] = cb
	s.isDirtyCallbacks = callbacks
}

func (s *appStore) markDirty() {
	s.dirtyMu.RLock()
	callbacks := s.isDirtyCallbacks
	s.dirtyMu.RUnlock()
	for _, cb := range callbacks {
		cb()
	}
}

func (s *appStore) bumpDeviceRevision(deviceID string) {
	if deviceID == "" {
		return
	}
	s.revisionMu.Lock()
	s.deviceRevisions[deviceID]++
	s.revisionMu.Unlock()
}

func (s *appStore) bumpConfigRevision() {
	s.revisionMu.Lock()
	s.configRevision++
	s.revisionMu.Unlock()
}

// DeviceRevision returns the monotonic revision for one device. A removed device keeps a
// tombstone revision so re-adding the same ID cannot reuse cached bytes.
func (s *appStore) DeviceRevision(deviceID string) uint64 {
	s.revisionMu.Lock()
	defer s.revisionMu.Unlock()
	return s.deviceRevisions[deviceID]
}

// ConfigRevision returns the monotonic revision across successful settings writes.
func (s *appStore) ConfigRevision() uint64 {
	s.revisionMu.Lock()
	defer s.revisionMu.Unlock()
	return s.configRevision
}

// NotifyDeviceStateChanged invalidates one device fragment without writing device state.
func (s *appStore) NotifyDeviceStateChanged(deviceID string) {
	if deviceID == "" {
		return
	}
	s.bumpDeviceRevision(deviceID)
	s.markDirty()
}

func (s *appStore) LoadHubState() (*hub.HubState, error) {
	devs, err := s.AllDevices()
	if err != nil {
		return nil, fmt.Errorf("OnLoadHubState failed during loading devices. Error: %v ", err.Error())
	}
	appConfig, err := s.config.LoadAppConfig()
	if err != nil {
		return nil, fmt.Errorf("OnLoadHubState failed during loading appconfig. Error: %v ", err.Error())
	}

	return hub.NewHubState(appConfig, devs), nil
}

func (s *appStore) MetricsMaintenance() metrics.MaintenanceStatus {
	return s.metrics.Maintenance()
}

func (s *appStore) PurgeMetricsBefore(cutoff time.Time) error {
	return s.metrics.DeleteBefore(cutoff)
}

// CompactMetrics rewrites the metrics database file and reports its size before/after.
func (s *appStore) CompactMetrics() (storage.CompactionResult, error) {
	if s.metrics == nil {
		return storage.CompactionResult{}, errors.New("metrics storage is unavailable")
	}
	return s.metrics.Compact()
}

// CompactDatabase compacts one of the store-owned key-value databases by id.
func (s *appStore) CompactDatabase(id string) (storage.CompactionResult, error) {
	switch id {
	case "metrics":
		return s.CompactMetrics()
	case "devices":
		compactor, ok := s.devices.(interface {
			Compact() (storage.CompactionResult, error)
		})
		if !ok {
			return storage.CompactionResult{}, errors.New("devices storage cannot be compacted")
		}
		return compactor.Compact()
	case "settings":
		if s.config == nil {
			return storage.CompactionResult{}, errors.New("settings storage is unavailable")
		}
		return s.config.Compact()
	case "assistant":
		if s.assistantRepo == nil {
			return storage.CompactionResult{}, errors.New("assistant storage is unavailable")
		}
		compactor, ok := s.assistantRepo.(interface {
			Compact() (storage.CompactionResult, error)
		})
		if !ok {
			return storage.CompactionResult{}, errors.New("assistant storage cannot be compacted")
		}
		return compactor.Compact()
	default:
		return storage.CompactionResult{}, fmt.Errorf("unknown database %q", id)
	}
}

func (s *appStore) ViewMetrics(device *devices.Device, from time.Time, to time.Time) (*metrics.DeviceMetricsResult, error) {
	utils.LogDebugf("ViewMetrics: deviceId=%s from=%s to=%s exposeCount=%d", device.Id, from.Format(time.RFC3339), to.Format(time.RFC3339), device.ExposeCount())
	result, err := s.metrics.ViewDeviceTimeRange(device, from, to)
	if err != nil {
		utils.LogDebugf("ViewMetrics: error for deviceId=%s: %v", device.Id, err)
		return nil, err
	}
	utils.LogDebugf("ViewMetrics: deviceId=%s returned %d exposes", device.Id, len(result.Exposes))
	return result, nil
}

func (s *appStore) QueryDevice(deviceID string, from, to time.Time, filters []metrics.MetricFilter, collectors map[string]metrics.ExposeResult) (*metrics.DeviceMetricsResult, error) {
	return s.metrics.QueryDevice(deviceID, from, to, filters, collectors)
}

// RollupThrough reports the newest persisted history rollup window.
func (s *appStore) RollupThrough() (time.Time, bool) {
	return s.metrics.RollupThrough()
}

// RollupFrom reports the earliest retained history rollup bucket.
func (s *appStore) RollupFrom() (time.Time, bool) {
	return s.metrics.RollupFrom()
}

// QueryRollups scans persisted history rollup buckets for one device.
func (s *appStore) QueryRollups(deviceID string, from, to time.Time, resolution string, collectors map[string]metrics.ExposeResult) error {
	return s.metrics.QueryRollups(deviceID, from, to, resolution, collectors)
}

func (s *appStore) AppConfig() *settings.AppConfigCache {
	return s.config
}

func (s *appStore) StoreMetrics(friendlyName string, data map[string]any) error {
	id := s.ResolveFriendlyName(friendlyName)
	utils.LogTracef("StoreMetrics: friendlyName=%s resolvedId=%s exposeCount=%d", friendlyName, id, len(data))

	config, err := s.config.GetDeviceConfig(id)
	if err != nil {
		utils.LogTracef("StoreMetrics: config lookup failed for id=%s, skipping", id)
		return nil
	}

	if !config.MetricsEnabled {
		// Derived presence devices follow the source device's history switch; requiring a second
		// opt-in for the projection would make zone history look broken.
		if !s.derivedHistoryEnabled(id) {
			utils.LogTracef("StoreMetrics: metrics disabled for id=%s, skipping", id)
			return nil
		}
	}

	return s.metrics.Store(id, data)
}

// derivedHistoryEnabled reports whether a derived presence device should record because its
// source sensor has history enabled.
func (s *appStore) derivedHistoryEnabled(id string) bool {
	const prefix, provider = "presence-", "presence"
	if len(id) <= len(prefix) || id[:len(prefix)] != prefix {
		return false
	}
	device, err := s.FindDeviceById(id)
	if err != nil || device == nil || device.Provider != provider {
		return false
	}
	// An explicit derived-device configuration (including metrics off) wins over inheritance.
	if s.config.GetDeviceConfigCache().HasOverride(id) {
		return false
	}
	source, err := s.config.GetDeviceConfig(id[len(prefix):])
	return err == nil && source.MetricsEnabled
}

func (s *appStore) RemoveDeviceById(id string) error {
	err := s.devices.Remove(id)
	if err != nil {
		return err
	}

	s.bumpDeviceRevision(id)
	s.markDirty()
	return nil
}

func (s *appStore) StoreDevice(friendlyName string, device *devices.Device) error {
	if device == nil {
		return fmt.Errorf("device is required")
	}
	s.deviceWriteMu.Lock()
	id := s.ResolveFriendlyName(friendlyName)
	err := s.storeDevice(friendlyName, device)
	s.deviceWriteMu.Unlock()
	if err != nil {
		return err
	}
	s.bumpDeviceRevision(id)
	s.bumpDeviceRevision(device.Id)
	s.markDirty()
	return nil
}

func (s *appStore) storeDevice(friendlyName string, device *devices.Device) error {
	id := s.ResolveFriendlyName(friendlyName)
	ids := []string{id}
	if device.Provider != "" {
		if device.Id == "" || friendlyName == "" {
			return fmt.Errorf("provider device identity is required")
		}
		ids = append(ids, device.Id)
	}
	existing, err := s.devices.FindDevices(ids)
	if err != nil {
		return fmt.Errorf("check device identity: %w", err)
	}
	for _, other := range existing {
		if other == nil {
			continue
		}
		if device.Provider == "" && other.Provider != "" {
			return fmt.Errorf("device identity is already in use")
		}
		if device.Provider != "" && (other.Id != device.Id || other.Provider != device.Provider) {
			return fmt.Errorf("device identity or name is already in use")
		}
	}
	if device.Provider != "" {
		id = device.Id
	}

	_, err = s.devices.Store(id, device)
	if err != nil {
		return err
	}

	// if isNew {
	// 	err := s.initialiseDeviceConfig(device)
	// 	if err != nil {
	// 		return err
	// 	}
	// }

	if device.Provider != "" {
		s.deviceIdMapper.UpdateProviderId(friendlyName, id)
	} else {
		s.deviceIdMapper.UpdateId(friendlyName, id)
	}

	return nil
}

func (s *appStore) StoreBridgeInfoList(bridgeInfoList []*devices.BridgeInfo) error {
	s.authorityMu.Lock()
	defer s.authorityMu.Unlock()
	err := s.devices.StoreBridge(bridgeInfoList)
	if err != nil {
		return err
	}

	s.deviceIdMapper.Configure()
	return nil
}

func (s *appStore) FindDeviceByFriendlyName(friendlyName string) (*devices.Device, error) {

	id := s.ResolveFriendlyName(friendlyName)

	return s.FindDeviceById(id)
}

// HasDeviceFriendlyName reports whether name is the current friendly name of a stored
// Zigbee2MQTT device or an active bridge device. The mapper can retain a removed or
// renamed alias, so the current device or bridge record is checked rather than trusting
// the mapping alone. Provider devices are rejected because they are not MQTT topics.
func (s *appStore) HasDeviceFriendlyName(name string) bool {
	s.authorityMu.RLock()
	defer s.authorityMu.RUnlock()
	id, ok := s.deviceIdMapper.LookupFriendlyName(name)
	if !ok {
		return false
	}
	// A bridge record is the current Zigbee2MQTT truth and also covers active devices
	// that were not stored because they have no exposes. Fall back to the stored device
	// for non-bridge entries.
	if bridge, err := s.devices.FindBridgeInfo(id); err == nil && bridge != nil {
		return bridge.IsActive() && bridge.FriendlyName == name
	}
	if device, err := s.devices.FindDevice(id); err == nil && device != nil {
		return device.Provider == "" && device.GetFriendlyName() == name
	}
	return false
}

func (s *appStore) FindDeviceById(id string) (*devices.Device, error) {
	return s.devices.FindDevice(id)
}

func (s *appStore) FindBridgeInfoByFriendlyName(friendlyName string) (*devices.BridgeInfo, error) {

	id := s.ResolveFriendlyName(friendlyName)
	return s.FindBridgeInfoById(id)
}

func (s *appStore) FindBridgeInfoById(id string) (*devices.BridgeInfo, error) {
	return s.devices.FindBridgeInfo(id)
}

func (s *appStore) FindDeviceByIds(ids []string) ([]*devices.Device, error) {
	return s.devices.FindDevices(ids)
}

func (s *appStore) FindDevices(ids []string) ([]*devices.Device, error) {
	return s.devices.FindDevices(ids)
}

func (s *appStore) AllDevices() ([]*devices.Device, error) {

	devs, err := s.devices.AllDevices()

	// maybe that can by done in differntway, with specific query for ordering ?
	if err == nil {
		// sort by friendly name
		sort.Slice(devs, func(i, j int) bool {
			return devs[i].GetFriendlyName() < devs[j].GetFriendlyName()
		})
	}

	return devs, err
}

func (s *appStore) ResolveFriendlyName(friendlyName string) string {
	return s.deviceIdMapper.ResolveFriendlyName(friendlyName)
}

// Close flushes and releases resources owned by the store with a five-second shutdown
// budget. The HTTP server calls CloseContext through a shutdown hook after requests have
// drained. Device snapshots flush through the file-backed device repository (spec 102);
// bridge state stays memory-only and is rebuilt from MQTT.
func (s *appStore) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.CloseContext(ctx)
}

// CloseContext flushes and releases the metrics writer, settings and assistant stores
// within ctx, joining their errors. If a repository close outlives ctx it continues in the
// background, because bbolt cannot cancel an in-flight transaction.
func (s *appStore) CloseContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var errs []error
	if s.metrics != nil {
		if closer, ok := s.metrics.(interface {
			CloseContext(context.Context) error
		}); ok {
			errs = append(errs, closer.CloseContext(ctx))
		} else {
			errs = append(errs, closeStoreResource(ctx, "metrics", s.metrics.Close))
		}
	}
	if s.config != nil {
		errs = append(errs, closeStoreResource(ctx, "settings", s.config.Close))
	}
	if s.assistantRepo != nil {
		errs = append(errs, closeStoreResource(ctx, "assistant", s.assistantRepo.Close))
	}
	if s.devices != nil {
		errs = append(errs, closeStoreResource(ctx, "devices", s.devices.Close))
	}
	return errors.Join(errs...)
}

// closeStoreResource bounds the wait for a repository close that cannot accept a context.
func closeStoreResource(ctx context.Context, name string, closeFn func() error) error {
	done := make(chan error, 1)
	go func() { done <- closeFn() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		utils.LogWarnf("%s close continuing after shutdown deadline", name)
		return ctx.Err()
	}
}

// BackupSources names the persisted state owned by the store. Device snapshots
// are included when the device repository can snapshot (spec 102); bridge
// inventory stays memory-only and is rebuilt from retained MQTT messages.
func (s *appStore) BackupSources() []backup.Source {
	sources := make([]backup.Source, 0, 5)
	if s.config != nil {
		sources = append(sources, backup.Source{Name: "settings.db", Snapshotter: s.config})
	}
	if s.metrics != nil {
		sources = append(sources, backup.Source{Name: "metrics.db", Snapshotter: s.metrics})
	}
	if s.assistantRepo != nil {
		sources = append(sources, backup.Source{Name: "assistant.db", Snapshotter: s.assistantRepo})
	}
	if snapshotter, ok := s.devices.(storage.Snapshotter); ok {
		sources = append(sources, backup.Source{Name: "devices.db", Snapshotter: snapshotter})
	}
	revokedSessions := filepath.Join(utils.GetDataDir(), "revoked-sessions.json")
	sources = append(sources, backup.Source{Name: "revoked-sessions.json", File: revokedSessions, Optional: true})
	return sources
}
