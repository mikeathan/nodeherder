package settings_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/mocks"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/utils"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDeviceConfigSpatialClone(t *testing.T) {
	original := settings.NewDeviceConfig("sensor")
	original.Spatial = &settings.SpatialConfig{Scale: 6000, Mappings: []settings.SpatialMapping{{X: "original"}}}
	clone := settings.NewDeviceConfigFrom(original)
	clone.Spatial.Mappings[0].X = "changed"
	if original.Spatial.Mappings[0].X != "original" {
		t.Fatal("spatial mappings were shared")
	}
}

// This repository intentionally retains pointers, like the file repository's
// memory cache. All access below goes through AppConfigCache's lock.
type bridgeSnapshotRepo struct {
	mocks.NopSettingsrepo
	bridge *settings.BridgeConfig
}

func (r *bridgeSnapshotRepo) Load() (*settings.AppConfig, error) {
	config := settings.NewAppConfig()
	config.Bridge = r.bridge
	return config, nil
}

func (r *bridgeSnapshotRepo) LoadBridgeConfig() (*settings.BridgeConfig, error) {
	return r.bridge, nil
}

func (r *bridgeSnapshotRepo) SaveBridgeConfig(config *settings.BridgeConfig) error {
	r.bridge = config
	return nil
}

func TestBridgeConfigSnapshotOwnership(t *testing.T) {
	repo := &bridgeSnapshotRepo{bridge: settings.DefaultBridgeConfig()}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	old, err := cache.LoadBridgeConfig()
	if err != nil {
		t.Fatal(err)
	}
	app, err := cache.LoadAppConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.SaveBridgePermitJoin(true); err != nil {
		t.Fatal(err)
	}
	if old.PermitJoin || app.Bridge.PermitJoin {
		t.Fatal("save mutated previously returned configuration")
	}
	old.TimeExpireAt.Value = 999
	current, err := cache.LoadBridgeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !current.PermitJoin || current.TimeExpireAt.Value != 120 {
		t.Fatalf("unexpected persisted bridge configuration: %+v", current)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 100; i++ {
				if worker == 0 {
					if err := cache.SaveBridgePermitJoin(i%2 == 0); err != nil {
						t.Error(err)
					}
				} else {
					bridge, err := cache.LoadBridgeConfig()
					if err != nil {
						t.Error(err)
						return
					}
					app, err := cache.LoadAppConfig()
					if err != nil {
						t.Error(err)
						return
					}
					_ = bridge.PermitJoin
					_ = app.Bridge.PermitJoin
				}
			}
		}(worker)
	}
	close(start)
	wg.Wait()
}

func TestAppConfigSnapshotOwnsHub(t *testing.T) {
	repo := &bridgeSnapshotRepo{bridge: settings.DefaultBridgeConfig()}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	devicesCache := cache.GetDeviceConfigCache()
	if err := devicesCache.SetDebounce("dial", "brightness", utils.IntervalFromSeconds(1)); err != nil {
		t.Fatal(err)
	}
	if err := cache.SaveDashboardGroup(&settings.DashboardGroup{Name: "living", DeviceGroup: map[string]*settings.DeviceGroup{"dial": settings.NewDeviceGroup("dial")}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := cache.LoadAppConfig()
	if err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if live, _ := cache.LoadAppConfig(); !bytes.Equal(before, mustMarshal(t, live)) {
		t.Fatal("snapshot payload differs from configuration")
	}

	// Writers that replace or mutate Hub content must not reach a returned snapshot.
	if err := devicesCache.SetDebounce("dial", "brightness", utils.IntervalFromSeconds(5)); err != nil {
		t.Fatal(err)
	}
	if err := devicesCache.SetDebounce("switch", "state", utils.IntervalFromSeconds(2)); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.RenameDashboardGroup("living", "kitchen"); err != nil {
		t.Fatal(err)
	}
	if err := cache.SetDeviceConfigDefaults(&settings.DeviceConfig{MetricsEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.SaveLoggerConfig(&settings.LoggerConfig{Level: "debug"}); err != nil {
		t.Fatal(err)
	}
	if after := mustMarshal(t, snapshot); !bytes.Equal(before, after) {
		t.Fatalf("snapshot changed after writes:\n%s\n%s", before, after)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 50; i++ {
				switch worker {
				case 0:
					if err := devicesCache.SetDebounce("sensor", "temperature", utils.IntervalFromSeconds(i+1)); err != nil {
						t.Error(err)
					}
					if err := cache.SetDeviceConfigDefaults(&settings.DeviceConfig{MetricsEnabled: i%2 == 0}); err != nil {
						t.Error(err)
					}
				case 1:
					if err := cache.SaveDashboardGroup(&settings.DashboardGroup{Name: fmt.Sprint("group", i%3)}); err != nil {
						t.Error(err)
					}
					if err := cache.DeleteDashboardGroup(fmt.Sprint("group", (i+1)%3)); err != nil {
						t.Error(err)
					}
				default:
					config, err := cache.LoadAppConfig()
					if err != nil {
						t.Error(err)
						return
					}
					mustMarshal(t, config)
				}
			}
		}(worker)
	}
	close(start)
	wg.Wait()
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Error(err)
	}
	return data
}

func TestNewDeviceConfigCache(t *testing.T) {

	appConfig := settings.NewAppConfig()

	d1 := settings.NewDeviceConfig("device1")
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromMilliseconds(1000),
		"expose2": utils.IntervalFromMilliseconds(2000),
	}

	appConfig.AddDeviceConfig(d1)
	d2 := settings.NewDeviceConfig("device2")
	d2.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose3": utils.IntervalFromMilliseconds(3000),
		"expose4": utils.IntervalFromMilliseconds(4000),
	}
	appConfig.AddDeviceConfig(d2)

	repo := mocks.NopSettingsrepo{}
	cache := settings.NewDeviceConfigCache(&repo, appConfig, &sync.RWMutex{})

	if cache.Size() != 2 {
		t.Errorf("Expected cache to have 2 devices, got %d", cache.Size())
	}

	expose1Debounce, ok := cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose1 debounce to be found, got %v", ok)
	}
	if expose1Debounce != 1000*time.Millisecond {
		t.Errorf("Expected expose1 debounce to be 1000ms, got %v", expose1Debounce)
	}
	expose2Debounce, ok := cache.GetDebounce("device1", "expose2", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose2 debounce to be found, got %v", ok)
	}
	if expose2Debounce != 2000*time.Millisecond {
		t.Errorf("Expected expose2 debounce to be 2000ms, got %v", expose2Debounce)
	}

	expose3Debounce, ok := cache.GetDebounce("device2", "expose3", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose3 debounce to be found, got %v", ok)
	}
	if expose3Debounce != 3000*time.Millisecond {
		t.Errorf("Expected expose3 debounce to be 3000ms, got %v", expose3Debounce)
	}
	expose4Debounce, ok := cache.GetDebounce("device2", "expose4", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose4 debounce to be found, got %v", ok)
	}
	if expose4Debounce != 4000*time.Millisecond {
		t.Errorf("Expected expose4 debounce to be 4000ms, got %v", expose4Debounce)
	}
}

func TestDeviceConfigCache_Get(t *testing.T) {
	repo := mocks.NopSettingsrepo{}

	cache := settings.NewDeviceConfigCache(&repo, settings.NewAppConfig(), &sync.RWMutex{})
	device1 := settings.NewDeviceConfig("device1")
	cache.Set(device1)

	device, err := cache.Get("device1")
	if err != nil || device == nil {
		t.Errorf("Expected to get device1, got nil")
	}

	_, err = cache.Get("device2")
	if err != nil {
		t.Errorf("Expected to not get device2")
	}
}

func TestDeviceConfigCache_Set(t *testing.T) {

	repo := mocks.NopSettingsrepo{}
	appConfig := settings.NewAppConfig()
	device1 := settings.NewDeviceConfig("device1")
	device1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromMilliseconds(1000),
	}
	appConfig.AddDeviceConfig(device1)
	cache := settings.NewDeviceConfigCache(&repo, appConfig, &sync.RWMutex{})

	// add a second debounce to device1 after initialization
	device1.DebounceOverrides["expose2"] = utils.IntervalFromMilliseconds(2000)

	cache.Set(device1)
	debounce, ok := cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose1 debounce to be set")
	}
	if debounce != 1*time.Second {
		t.Errorf("Expected expose1 debounce to be set")
	}
	debounce, ok = cache.GetDebounce("device1", "expose2", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose2 debounce to be set")
	}
	if debounce != 2*time.Second {
		t.Errorf("Expected expose2 debounce to be set")
	}
}

func TestDeviceConfigCache_DeleteDebounce(t *testing.T) {
	repo := mocks.NopSettingsrepo{}
	app := settings.NewAppConfig()
	device1 := settings.NewDeviceConfig("device1")
	device1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromMilliseconds(1000),
		"expose2": utils.IntervalFromMilliseconds(2000),
	}
	app.AddDeviceConfig(device1)

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	cache.Set(device1)

	// assert that the debounce is set
	debounce, ok := cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose1 debounce to be set")
	}
	if debounce != 1*time.Second {
		t.Errorf("Expected expose1 debounce to be set")
	}
	debounce, ok = cache.GetDebounce("device1", "expose2", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose2 debounce to be set")
	}
	if debounce != 2*time.Second {
		t.Errorf("Expected expose2 debounce to be set")
	}

	// delete the debounce
	ok, err := cache.DeleteDebounce("device1", "expose2")
	if err != nil {
		t.Fatalf("DeleteDebounce returned error: %v", err)
	}
	if !ok {
		t.Errorf("Expected expose2 debounce to be deleted")
	}

	// assert that the expose2 debounce is deleted and falls back to default 60s
	debounce, ok = cache.GetDebounce("device1", "expose2", bridge.MeasurementCategory)
	if !ok || debounce != 60*time.Second {
		t.Errorf("Expected expose2 debounce to fall back to 60s default")
	}

	// assert that the expose1 debounce is still set
	_, ok = cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose1 debounce to be set")
	}
}

func TestDeviceConfigCache_SetDebounce_Persists(t *testing.T) {
	repo := &mocks.TrackingSettingsRepo{}
	app := settings.NewAppConfig()
	device1 := settings.NewDeviceConfig("device1")
	app.AddDeviceConfig(device1)

	cache := settings.NewDeviceConfigCache(repo, app, &sync.RWMutex{})

	err := cache.SetDebounce("device1", "expose1", utils.IntervalFromMilliseconds(500))
	if err != nil {
		t.Fatalf("SetDebounce returned error: %v", err)
	}

	if repo.SaveDeviceConfigCallCount != 1 {
		t.Errorf("Expected SaveDeviceConfig to be called 1 time, got %d", repo.SaveDeviceConfigCallCount)
	}

	// Verify the value was set in memory
	debounce, ok := cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok {
		t.Errorf("Expected expose1 debounce to be found")
	}
	if debounce != 500*time.Millisecond {
		t.Errorf("Expected expose1 debounce to be 500ms, got %v", debounce)
	}
}

func TestDeviceConfigCache_DeleteDebounce_Persists(t *testing.T) {
	repo := &mocks.TrackingSettingsRepo{}
	app := settings.NewAppConfig()
	device1 := settings.NewDeviceConfig("device1")
	device1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromMilliseconds(1000),
	}
	app.AddDeviceConfig(device1)

	cache := settings.NewDeviceConfigCache(repo, app, &sync.RWMutex{})

	ok, err := cache.DeleteDebounce("device1", "expose1")
	if err != nil {
		t.Fatalf("DeleteDebounce returned error: %v", err)
	}
	if !ok {
		t.Errorf("Expected DeleteDebounce to return true")
	}

	if repo.SaveDeviceConfigCallCount != 1 {
		t.Errorf("Expected SaveDeviceConfig to be called 1 time, got %d", repo.SaveDeviceConfigCallCount)
	}

	// Verify it was deleted from memory and fell back to 60s default
	debounce, ok := cache.GetDebounce("device1", "expose1", bridge.MeasurementCategory)
	if !ok || debounce != 60*time.Second {
		t.Errorf("Expected expose1 debounce to fall back to 60s default")
	}
}

func TestDeviceDebouncer_DebounceExpose(t *testing.T) {
	repo := mocks.NopSettingsrepo{}
	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	appConfig := settings.NewAppConfig()

	d1 := settings.NewDeviceConfig("device1")
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromSeconds(1),
		"expose2": utils.IntervalFromSeconds(2),
	}

	appConfig.AddDeviceConfig(d1)
	d2 := settings.NewDeviceConfig("device2")
	d2.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose3": utils.IntervalFromSeconds(3),
		"expose4": utils.IntervalFromSeconds(4),
	}

	appConfig.AddDeviceConfig(d2)

	cache := settings.NewDeviceConfigCache(&repo, appConfig, &sync.RWMutex{})

	debouncer := settings.NewDeviceDebouncer("device1", cache, mockClock)

	// Test First Event
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true { // First event should not be debounced
		t.Error("First event should not be debounced")
	}

	// Test Debounced Event (within duration)
	now = now.Add(500 * time.Millisecond)
	mockClock.SetMockTime(now)
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == false { // Event within duration should be debounced
		t.Error("Event within duration should be debounced")
	}

	// Test After Duration
	now = now.Add(500 * time.Millisecond)
	mockClock.SetMockTime(now)
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true { // Event after duration should not be debounced
		t.Error("Event after duration should not be debounced")
	}

	// Test No Debounce Config
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose3", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) {
		t.Error("Event with no debounce config should not be debounced")
	}
	//Test multiple exposes.
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose2", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) {
		t.Error("First expose2 event should not be debounced")
	}

	now = now.Add(1 * time.Second)
	mockClock.SetMockTime(now)

	if !debouncer.DebounceExpose(&devices.Entity{Name: "expose2", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) {
		t.Error("expose2 event within duration should be debounced")
	}

	// second device
	now2 := time.Now()
	mockClock.SetMockTime(now2)
	debouncer2 := settings.NewDeviceDebouncer("device2", cache, mockClock)

	if debouncer2.DebounceExpose(&devices.Entity{Name: "expose4", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) {
		t.Error("First expose4 event should not be debounced")
	}

	now2 = now2.Add(3 * time.Second)
	mockClock.SetMockTime(now2)

	if !debouncer2.DebounceExpose(&devices.Entity{Name: "expose4", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) {
		t.Error("Second expose4 event should be debounced")
	}
}

func TestDeviceDebouncer_DiagnosticsDebouncerWhenOverrideIsNotAvailable(t *testing.T) {

	repo := mocks.NopSettingsrepo{}
	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	appConfig := settings.NewAppConfig()

	d1 := settings.NewDeviceConfig("device1")
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"expose1": utils.IntervalFromSeconds(1),
	}
	appConfig.Hub.Devices.Defaults.DefaultDebounceByCategory[bridge.DiagnosticCategory] = utils.IntervalFromSeconds(5)

	appConfig.AddDeviceConfig(d1)
	cache := settings.NewDeviceConfigCache(&repo, appConfig, &sync.RWMutex{})
	debouncer := settings.NewDeviceDebouncer("device1", cache, mockClock)

	// Test expose 1 event with debounce overrides
	// ############################################################################
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true { // First event should not be debounced
		t.Error("First expose event should not be debounced")
	}

	now = now.Add(100 * time.Millisecond)
	mockClock.SetMockTime(now)
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == false {
		t.Error("Second expose event should be debounced")
	}

	now = now.Add(1 * time.Second)
	mockClock.SetMockTime(now)

	if debouncer.DebounceExpose(&devices.Entity{Name: "expose1", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true {
		t.Error("Third expose event should be not debounced")
	}

	// now test diagnostics expose with no override but using default debounce
	// ############################################################################
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose2", Category: bridge.DiagnosticCategory, Type: bridge.NumericDataType}) == true {
		t.Error("First expose2 event should not be debounced")
	}
	now = now.Add(2 * time.Second)
	mockClock.SetMockTime(now)

	if debouncer.DebounceExpose(&devices.Entity{Name: "expose2", Category: bridge.DiagnosticCategory, Type: bridge.NumericDataType}) == false {
		t.Error("Second expose2 event should be debounced")
	}

	now = now.Add(4 * time.Second)
	mockClock.SetMockTime(now)

	if debouncer.DebounceExpose(&devices.Entity{Name: "expose2", Category: bridge.DiagnosticCategory, Type: bridge.NumericDataType}) == true {
		t.Error("Third expose2 event should not be debounced")
	}

	// now test non-diagnostics expose with no override, it should be debounced with default 60s
	// ############################################################################
	if debouncer.DebounceExpose(&devices.Entity{Name: "expose3", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true {
		t.Error("First expose3 event should not be debounced")
	}

	now = now.Add(1 * time.Second)
	mockClock.SetMockTime(now)

	if debouncer.DebounceExpose(&devices.Entity{Name: "expose3", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == false {
		t.Error("Second expose3 event SHOULD be debounced (60s default)")
	}

	now = now.Add(60 * time.Second)
	mockClock.SetMockTime(now)

	if debouncer.DebounceExpose(&devices.Entity{Name: "expose3", Category: bridge.MeasurementCategory, Type: bridge.NumericDataType}) == true {
		t.Error("Third expose3 event should NOT be debounced (past 60s default)")
	}
}

func TestDeviceConfigCache_UpdateDefaultsRefreshesCachedDevices(t *testing.T) {
	tempFile, err := os.CreateTemp("", "settings-*.db")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	tempFile.Close()
	defer os.Remove(tempFile.Name())

	settingsRepo, err := repository.NewFileSettingsRepoFromFile(tempFile.Name())
	if err != nil {
		t.Fatalf("failed to create settings repo: %v", err)
	}
	defer settingsRepo.Close()

	configCache, err := settings.NewAppConfigCache(settingsRepo, []settings.Task{})
	if err != nil {
		t.Fatalf("failed to create app config cache: %v", err)
	}

	deviceCache := configCache.GetDeviceConfigCache()

	// prime the cache with a default device config
	defaultId := "device-default"
	cfg, err := deviceCache.Get(defaultId)
	if err != nil {
		t.Fatalf("failed to load default device config: %v", err)
	}
	if cfg.MetricsEnabled {
		t.Fatalf("expected metrics to be disabled by default")
	}

	// add an explicit override that should not be changed by default updates
	override := settings.NewDeviceConfig("device-override")
	override.MetricsEnabled = false
	if err := configCache.SetDeviceConfigOverrides(override); err != nil {
		t.Fatalf("failed to set device override: %v", err)
	}

	// enable metrics via defaults
	newDefaults := settings.DefaultDeviceConfig()
	newDefaults.MetricsEnabled = true

	if err := configCache.SetDeviceConfigDefaults(newDefaults); err != nil {
		t.Fatalf("failed to update device defaults: %v", err)
	}

	updatedCfg, err := deviceCache.Get(defaultId)
	if err != nil {
		t.Fatalf("failed to load updated default device config: %v", err)
	}
	if !updatedCfg.MetricsEnabled {
		t.Fatalf("expected metrics to be enabled after updating defaults")
	}

	overrideCfg, err := deviceCache.Get("device-override")
	if err != nil {
		t.Fatalf("failed to load override device config: %v", err)
	}
	if overrideCfg.MetricsEnabled {
		t.Fatalf("expected override to remain unchanged after default update")
	}
}

func TestGetDebounce_FallsBackToDefaultsForUnconfiguredDevice(t *testing.T) {
	repo := mocks.NopSettingsrepo{}
	appConfig := settings.NewAppConfig()
	// Don't add any device overrides — this device is completely unconfigured

	cache := settings.NewDeviceConfigCache(&repo, appConfig, &sync.RWMutex{})

	// Measurement category has a 60s default
	debounce, ok := cache.GetDebounce("unconfigured-device", "temperature", bridge.MeasurementCategory)
	if !ok {
		t.Fatal("Expected GetDebounce to return true for unconfigured device with Measurement default")
	}
	if debounce != 60*time.Second {
		t.Errorf("Expected 60s default debounce for Measurement, got %v", debounce)
	}

	// Diagnostic category has a 300s default
	debounce, ok = cache.GetDebounce("unconfigured-device", "linkquality", bridge.DiagnosticCategory)
	if !ok {
		t.Fatal("Expected GetDebounce to return true for unconfigured device with Diagnostic default")
	}
	if debounce != 300*time.Second {
		t.Errorf("Expected 300s default debounce for Diagnostic, got %v", debounce)
	}

	// Config category has no default — should return false
	_, ok = cache.GetDebounce("unconfigured-device", "some_config", bridge.ConfigCategory)
	if ok {
		t.Error("Expected GetDebounce to return false for Config category with no default")
	}
}

func TestReportingThresholdPrecedenceAndValidation(t *testing.T) {
	app := settings.NewAppConfig()
	app.Hub.Devices.Defaults.ReportingThresholds = map[string]float64{"target_distance": .2, "illuminance": 5}
	cfg := settings.NewDeviceConfig("sensor")
	cfg.ReportingThresholds = map[string]float64{"target_distance": 0}
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	e := devices.NewEntity("target_distance")
	e.Unit = "m"
	if got := cache.GetReportingPolicy("sensor", e).MinimumChange; got != 0 {
		t.Fatalf("device zero = %v", got)
	}
	if got := cache.GetReportingPolicy("other", e).MinimumChange; got != .2 {
		t.Fatalf("global = %v", got)
	}
	e.Name, e.Unit = "illuminance", "lx"
	if got := cache.GetReportingPolicy("sensor", e).MinimumChange; got != 5 {
		t.Fatalf("builtin = %v", got)
	}
	e.Unit = "unknown"
	if got := cache.GetReportingPolicy("sensor", e).MinimumChange; got != 5 {
		t.Fatalf("configured threshold must use native units = %v", got)
	}
	cfg.ReportingThresholds["target_distance"] = -1
	if err := cache.Set(cfg); err == nil {
		t.Fatal("negative threshold accepted")
	}
}

type failingReportingRepository struct {
	mocks.NopSettingsrepo
	fail bool
}

func (r *failingReportingRepository) SaveDeviceConfig(*settings.DeviceConfig) error {
	if r.fail {
		return fmt.Errorf("save failed")
	}
	return nil
}
func (r *failingReportingRepository) SaveAppConfig(*settings.AppConfig) error {
	if r.fail {
		return fmt.Errorf("save failed")
	}
	return nil
}

func TestReportingThresholdsSnapshotAndFailedSave(t *testing.T) {
	repo := &failingReportingRepository{}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := settings.NewDeviceConfig("sensor")
	cfg.ReportingThresholds = map[string]float64{"target_distance": .2, "illuminance": 5}
	if err := cache.SetDeviceConfigOverrides(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.ReportingThresholds["target_distance"] = 99
	snapshot, _ := cache.LoadAppConfig()
	snapshot.Hub.Devices.Overrides["sensor"].ReportingThresholds["target_distance"] = 88
	e := devices.NewEntity("target_distance")
	e.Unit = "m"
	if got := cache.GetDeviceConfigCache().GetReportingPolicy("sensor", e).MinimumChange; got != .2 {
		t.Fatalf("snapshot alias changed threshold %v", got)
	}
	repo.fail = true
	if err := cache.SetDeviceConfigOverrides(cfg); err == nil {
		t.Fatal("failed save hidden")
	}
	if got := cache.GetDeviceConfigCache().GetReportingPolicy("sensor", e).MinimumChange; got != .2 {
		t.Fatalf("failed save changed threshold %v", got)
	}
	defaults := settings.DefaultDeviceConfig()
	defaults.ReportingThresholds = map[string]float64{"target_distance": .5}
	if err := cache.SetDeviceConfigDefaults(defaults); err == nil {
		t.Fatal("failed defaults save hidden")
	}
	if got := cache.GetDeviceConfigCache().GetReportingPolicy("other", e).MinimumChange; got != 0 {
		t.Fatalf("failed save changed default %v", got)
	}
}

func TestReportingPolicyIsEntirelyConfigurationDriven(t *testing.T) {
	app := settings.NewAppConfig()
	e := devices.NewEntity("new_sensor_property")
	e.Category = bridge.DiagnosticCategory
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	if policy := cache.GetReportingPolicy("sensor", e); policy.MinimumChange != 0 || policy.RecordMetrics {
		t.Fatal("unconfigured property acquired a policy")
	}
	app.Hub.Devices.Defaults.ReportingThresholds = map[string]float64{e.Name: 12.5}
	app.Hub.Devices.Defaults.MetricOverrides = map[string]bool{e.Name: true}
	if policy := cache.GetReportingPolicy("sensor", e); policy.MinimumChange != 12.5 || !policy.RecordMetrics {
		t.Fatal("new configured property ignored")
	}
	override := settings.NewDeviceConfig("sensor")
	override.ReportingThresholds = map[string]float64{e.Name: 0}
	override.MetricOverrides = map[string]bool{e.Name: false}
	app.AddDeviceConfig(override)
	if policy := cache.GetReportingPolicy("sensor", e); policy.MinimumChange != 0 || policy.RecordMetrics {
		t.Fatal("explicit zero/false did not override global")
	}
	if err := cache.Delete("sensor"); err != nil {
		t.Fatal(err)
	}
	if policy := cache.GetReportingPolicy("sensor", e); policy.MinimumChange != 12.5 || !policy.RecordMetrics {
		t.Fatal("removing override did not restore inheritance")
	}
}

func TestCommandConfirmationTimeoutUsesConfiguredHierarchy(t *testing.T) {
	app := settings.NewAppConfig()
	global, local := 12000, 2500
	app.Hub.Devices.Defaults.CommandConfirmationTimeoutMs = &global
	override := settings.NewDeviceConfig("sensor")
	override.CommandConfirmationTimeoutMs = &local
	app.AddDeviceConfig(override)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	if got := cache.GetCommandConfirmationTimeout("sensor"); got != 2500*time.Millisecond {
		t.Fatal(got)
	}
	if got := cache.GetCommandConfirmationTimeout("other"); got != 12*time.Second {
		t.Fatal(got)
	}
	override.CommandConfirmationTimeoutMs = nil
	if got := cache.GetCommandConfirmationTimeout("sensor"); got != 12*time.Second {
		t.Fatal(got)
	}
}

func TestLiveIntervalsSnapshotAndFailedSave(t *testing.T) {
	repo := &failingReportingRepository{}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := settings.NewDeviceConfig("sensor")
	cfg.LiveIntervalOverrides = map[string]*utils.TimeInterval{"distance": utils.IntervalFromSeconds(10)}
	if err := cache.SetDeviceConfigOverrides(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.LiveIntervalOverrides["distance"].Value = 99
	snapshot, _ := cache.LoadAppConfig()
	snapshot.Hub.Devices.Overrides["sensor"].LiveIntervalOverrides["distance"].Value = 88
	expose := devices.NewEntity("distance")
	if got := cache.GetDeviceConfigCache().GetReportingPolicy("sensor", expose).LiveInterval; got != 10*time.Second {
		t.Fatalf("snapshot mutated policy: %v", got)
	}
	repo.fail = true
	if cache.SetDeviceConfigOverrides(cfg) == nil {
		t.Fatal("failed save hidden")
	}
	if got := cache.GetDeviceConfigCache().GetReportingPolicy("sensor", expose).LiveInterval; got != 10*time.Second {
		t.Fatalf("failed save changed policy: %v", got)
	}
}

type legacyLiveIntervalRepository struct {
	mocks.NopSettingsrepo
	config *settings.AppConfig
}

func (r *legacyLiveIntervalRepository) Load() (*settings.AppConfig, error) { return r.config, nil }

func TestLiveIntervalLegacyHydrationPreservesExplicitEmpty(t *testing.T) {
	for _, missing := range []bool{true, false} {
		config := settings.NewAppConfig()
		config.Hub.Devices.Defaults.LiveIntervalByCategory = nil
		if !missing {
			config.Hub.Devices.Defaults.LiveIntervalByCategory = map[string]*utils.TimeInterval{}
		}
		config.Hub.Devices.Defaults.DefaultDebounceByCategory[bridge.DiagnosticCategory] = utils.IntervalFromSeconds(123)
		cache, err := settings.NewAppConfigCache(&legacyLiveIntervalRepository{config: config}, nil)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, _ := cache.LoadAppConfig()
		got := snapshot.Hub.Devices.Defaults.LiveIntervalByCategory[bridge.DiagnosticCategory]
		if missing && (got == nil || got.Duration() != 30*time.Second) {
			t.Fatal("legacy live defaults not hydrated")
		}
		if !missing && got != nil {
			t.Fatal("explicit empty category settings replaced")
		}
		interval, _ := cache.GetDeviceConfigCache().GetDebounce("sensor", "link", bridge.DiagnosticCategory)
		if interval != 123*time.Second {
			t.Fatal("legacy history configuration changed")
		}
	}
}

func TestHistoryIntervalMutationFailedSaveKeepsActivePolicy(t *testing.T) {
	repo := &failingReportingRepository{}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	devices := cache.GetDeviceConfigCache()
	original := utils.IntervalFromSeconds(10)
	if err := devices.SetDebounce("sensor", "distance", original); err != nil {
		t.Fatal(err)
	}
	original.Value = 99
	repo.fail = true
	if devices.SetDebounce("sensor", "distance", utils.IntervalFromSeconds(20)) == nil {
		t.Fatal("save failure hidden")
	}
	if _, err := devices.DeleteDebounce("sensor", "distance"); err == nil {
		t.Fatal("delete failure hidden")
	}
	if got, _ := devices.GetDebounce("sensor", "distance", bridge.MeasurementCategory); got != 10*time.Second {
		t.Fatalf("failed mutation changed active history: %v", got)
	}
}

func TestDerivedDeviceConfigCannotMutateDefaultIntervals(t *testing.T) {
	app := settings.NewAppConfig()
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	cfg, err := cache.Get("sensor")
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultDebounceByCategory[bridge.DiagnosticCategory].Value = 1
	cfg.LiveIntervalByCategory[bridge.DiagnosticCategory].Value = 1
	if got, _ := cache.GetDebounce("other", "link", bridge.DiagnosticCategory); got != 300*time.Second {
		t.Fatal("derived config mutated history defaults")
	}
	e := devices.NewEntity("link")
	e.Category = bridge.DiagnosticCategory
	if got := cache.GetReportingPolicy("other", e).LiveInterval; got != 30*time.Second {
		t.Fatal("derived config mutated live defaults")
	}
}

func TestConfigurationListenersOwnIndependentSnapshots(t *testing.T) {
	for _, scope := range []string{"defaults", "device"} {
		t.Run(scope, func(t *testing.T) {
			cache, err := settings.NewAppConfigCache(&failingReportingRepository{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var received *settings.DeviceConfig
			cache.RegisterDeviceConfigUpdateListener(func(cfg *settings.DeviceConfig) {
				cfg.Disabled = true
				cfg.ReportingThresholds["distance"] = 99
			})
			cache.RegisterDeviceConfigUpdateListener(func(cfg *settings.DeviceConfig) { received = cfg })
			cfg := settings.NewDeviceConfig("sensor")
			cfg.ReportingThresholds = map[string]float64{"distance": .2}
			save := cache.SetDeviceConfigOverrides
			if scope == "defaults" {
				cfg.Id = ""
				save = cache.SetDeviceConfigDefaults
			}
			if err := save(cfg); err != nil {
				t.Fatal(err)
			}
			if received == nil || received.Disabled || received.ReportingThresholds["distance"] != .2 {
				t.Fatal("listener changed another listener's snapshot")
			}
			cfg.ReportingThresholds["distance"] = 88
			if received.ReportingThresholds["distance"] != .2 {
				t.Fatal("caller changed retained listener snapshot")
			}
			snapshot, _ := cache.LoadAppConfig()
			active := snapshot.Hub.Devices.Overrides["sensor"]
			if scope == "defaults" {
				active = snapshot.Hub.Devices.Defaults
			}
			if active.Disabled || active.ReportingThresholds["distance"] != .2 {
				t.Fatal("notification mutated active persisted configuration")
			}
		})
	}
}

func TestFailedConfigurationSaveDoesNotNotifyListeners(t *testing.T) {
	repo := &failingReportingRepository{fail: true}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	cache.RegisterDeviceConfigUpdateListener(func(*settings.DeviceConfig) { calls++ })
	cfg := settings.NewDeviceConfig("sensor")
	if cache.SetDeviceConfigOverrides(cfg) == nil {
		t.Fatal("override failure hidden")
	}
	cfg.Id = ""
	if cache.SetDeviceConfigDefaults(cfg) == nil {
		t.Fatal("default failure hidden")
	}
	if calls != 0 {
		t.Fatal("failed configuration save notified consumers")
	}
}

func TestSpatialMappingsReturnsOwnedCopy(t *testing.T) {
	app := settings.NewAppConfig()
	config := settings.NewDeviceConfig("spatial-copy")
	config.Spatial = &settings.SpatialConfig{Scale: 6000, Mappings: []settings.SpatialMapping{{X: "x", Y: "y", Active: "a"}}}
	app.AddDeviceConfig(config)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})

	mappings := cache.SpatialMappings("spatial-copy")
	if len(mappings) != 1 || mappings[0].X != "x" || mappings[0].Active != "a" {
		t.Fatalf("mappings = %+v", mappings)
	}
	mappings[0].X = "mutated"
	if again := cache.SpatialMappings("spatial-copy"); again[0].X != "x" {
		t.Fatal("caller mutation reached the cache")
	}
	if mappings := cache.SpatialMappings("unknown-device"); mappings != nil {
		t.Fatalf("unmapped device returned %+v", mappings)
	}
}

func TestSpatialZonesReturnsOwnedCopy(t *testing.T) {
	app := settings.NewAppConfig()
	config := settings.NewDeviceConfig("zones-copy")
	config.Spatial = &settings.SpatialConfig{
		Scale:    6000,
		Mappings: []settings.SpatialMapping{{X: "x", Y: "y", Active: "a"}},
		Workspace: &settings.SpatialWorkspace{
			Version: 1,
			Zones: []settings.SpatialZone{{
				ID: "desk", Name: "Desk", Kind: "detection", Shape: "rectangle",
				Points:   []settings.SpatialPoint{{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}, {X: 0, Y: 100}},
				Entities: map[string]string{"beginX": "beginX"},
			}},
		},
	}
	app.AddDeviceConfig(config)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})

	zones := cache.SpatialZones("zones-copy")
	if len(zones) != 1 || zones[0].ID != "desk" || len(zones[0].Points) != 4 {
		t.Fatalf("zones = %+v", zones)
	}
	zones[0].Points[0].X = 999
	zones[0].Entities["beginX"] = "mutated"
	again := cache.SpatialZones("zones-copy")
	if again[0].Points[0].X != 0 || again[0].Entities["beginX"] != "beginX" {
		t.Fatal("caller mutation reached the cache")
	}
	if got := cache.SpatialZones("unknown"); got != nil {
		t.Fatalf("unknown device returned %+v", got)
	}
}

func TestSaveHubSettingsValidatesAndPersists(t *testing.T) {
	cache, err := settings.NewAppConfigCache(&mocks.NopSettingsrepo{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := cache.SaveHubSettings("Europe/Berlin", "home/zigbee", nil)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Hub.Timezone != "Europe/Berlin" || snapshot.MQTT == nil || snapshot.MQTT.BaseTopic != "home/zigbee" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if got := cache.HubTimezone(); got != "Europe/Berlin" {
		t.Fatalf("HubTimezone() = %q", got)
	}
	if got := cache.MQTTBaseTopic(); got != "home/zigbee" {
		t.Fatalf("MQTTBaseTopic() = %q", got)
	}

	if _, err := cache.SaveHubSettings("Not/AZone", "home/zigbee", nil); err == nil {
		t.Fatal("invalid timezone was accepted")
	}
	if _, err := cache.SaveHubSettings("Europe/Berlin", "home/#", nil); err == nil {
		t.Fatal("wildcard base topic was accepted")
	}
	// A rejected save keeps the previous values active.
	if got := cache.HubTimezone(); got != "Europe/Berlin" {
		t.Fatalf("HubTimezone() after failure = %q", got)
	}
	if got := cache.MQTTBaseTopic(); got != "home/zigbee" {
		t.Fatalf("MQTTBaseTopic() after failure = %q", got)
	}
}

func TestSaveHubSettingsLocationLifecycle(t *testing.T) {
	cache, err := settings.NewAppConfigCache(&mocks.NopSettingsrepo{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.HubLocation(); got != nil {
		t.Fatalf("HubLocation() before any save = %+v, want nil", got)
	}

	place := &settings.HubLocationConfig{Label: " Sheffield, England ", Latitude: 53.3811, Longitude: -1.4701}
	snapshot, err := cache.SaveHubSettings("Europe/London", "zigbee2mqtt", place)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Hub.Location == nil || snapshot.Hub.Location.Label != "Sheffield, England" {
		t.Fatalf("snapshot location = %+v, want trimmed label", snapshot.Hub.Location)
	}
	place.Label = "mutated"
	if got := cache.HubLocation(); got == nil || got.Label != "Sheffield, England" {
		t.Fatalf("HubLocation() aliased caller input: %+v", got)
	}

	// nil location leaves the stored place unchanged on a timezone-only save.
	if _, err := cache.SaveHubSettings("Europe/Berlin", "zigbee2mqtt", nil); err != nil {
		t.Fatal(err)
	}
	if got := cache.HubLocation(); got == nil || got.Label != "Sheffield, England" {
		t.Fatalf("HubLocation() after nil-location save = %+v, want unchanged", got)
	}

	// Invalid coordinates reject the whole save, timezone included.
	bad := &settings.HubLocationConfig{Label: "Nowhere", Latitude: 91, Longitude: 0}
	if _, err := cache.SaveHubSettings("America/New_York", "zigbee2mqtt", bad); err == nil {
		t.Fatal("out-of-range latitude was accepted")
	}
	if got := cache.HubTimezone(); got != "Europe/Berlin" {
		t.Fatalf("HubTimezone() after rejected save = %q, want untouched Europe/Berlin", got)
	}
	if got := cache.HubLocation(); got == nil || got.Label != "Sheffield, England" {
		t.Fatalf("HubLocation() after rejected save = %+v, want untouched", got)
	}

	// An empty label clears the place.
	if _, err := cache.SaveHubSettings("Europe/Berlin", "zigbee2mqtt", &settings.HubLocationConfig{}); err != nil {
		t.Fatal(err)
	}
	if got := cache.HubLocation(); got != nil {
		t.Fatalf("HubLocation() after clear = %+v, want nil", got)
	}
}

func TestNotifyConfigDefaultsValidationAndFailureRestore(t *testing.T) {
	repo, err := repository.NewFileSettingsRepoFromFile(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	// Legacy record without a notify section backfills disabled/default.
	legacy := settings.NewAppConfig()
	legacy.Hub.Notify = nil
	if err := repo.SaveAppConfig(legacy); err != nil {
		t.Fatal(err)
	}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded := cache.LoadNotifyConfig()
	if loaded.Enabled || loaded.ServerURL != settings.DefaultNotifyServerURL || !loaded.HealthAlerts ||
		loaded.DeviceOfflineAlerts || loaded.DeviceBatteryAlerts {
		t.Fatalf("backfilled notify config = %+v, want disabled/default/health-on/device-alerts-off", loaded)
	}

	valid := &settings.NotifyConfig{
		Enabled: true, ServerURL: "https://ntfy.example.com", Topic: "home-alerts_1", HealthAlerts: false,
		DeviceOfflineAlerts: true, DeviceBatteryAlerts: true,
	}
	if err := cache.SaveNotifyConfig(valid); err != nil {
		t.Fatal(err)
	}
	valid.Topic = "mutated-topic"
	valid.DeviceOfflineAlerts = false
	if got := cache.LoadNotifyConfig(); !got.Enabled || got.Topic != "home-alerts_1" || got.HealthAlerts ||
		!got.DeviceOfflineAlerts || !got.DeviceBatteryAlerts {
		t.Fatalf("notify config after save = %+v, want saved values unaliased incl device alerts", got)
	}

	invalid := []*settings.NotifyConfig{
		{Enabled: true, ServerURL: "https://ntfy.example.com", Topic: ""},
		{Enabled: true, ServerURL: "ftp://ntfy.example.com", Topic: "ok-topic"},
		{Enabled: true, ServerURL: "https://user:pw@ntfy.example.com", Topic: "ok-topic"},
		{Enabled: false, ServerURL: "https://ntfy.example.com", Topic: "bad topic!"},
	}
	for _, config := range invalid {
		if err := cache.SaveNotifyConfig(config); err == nil {
			t.Fatalf("invalid notify config accepted: %+v", config)
		}
	}
	if got := cache.LoadNotifyConfig(); got.Topic != "home-alerts_1" || !got.DeviceOfflineAlerts || !got.DeviceBatteryAlerts {
		t.Fatalf("notify config after rejected saves = %+v, want untouched", got)
	}

	// A failing repository leaves the in-memory config untouched.
	failing, err := settings.NewAppConfigCache(&failingSaveRepo{Repository: repo, err: errors.New("disk full")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := failing.SaveNotifyConfig(&settings.NotifyConfig{Enabled: true, Topic: "other-topic", DeviceOfflineAlerts: true}); err == nil {
		t.Fatal("save against failing repo should error")
	}
	if got := failing.LoadNotifyConfig(); got.Topic != "home-alerts_1" || !got.DeviceOfflineAlerts || !got.DeviceBatteryAlerts {
		t.Fatalf("in-memory notify config after failed save = %+v, want unchanged", got)
	}
}

// failingSaveRepo wraps a real settings repo and fails AppConfig saves, to
// prove SaveBackupConfig leaves in-memory state untouched on failure.
type failingSaveRepo struct {
	settings.Repository
	err error
}

func (r *failingSaveRepo) SaveAppConfig(*settings.AppConfig) error {
	return r.err
}

func TestBackupConfigBackfillClampAndCopyIsolation(t *testing.T) {
	repo, err := repository.NewFileSettingsRepoFromFile(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	// Legacy record without a backup section backfills disabled/default.
	legacy := settings.NewAppConfig()
	legacy.Hub.Backup = nil
	if err := repo.SaveAppConfig(legacy); err != nil {
		t.Fatal(err)
	}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded := cache.LoadBackupConfig()
	if loaded.Enabled || loaded.RetentionCount != settings.DefaultBackupRetentionCount {
		t.Fatalf("backfilled backup config = %+v, want disabled/default", loaded)
	}

	// Out-of-range retention clamps to the default at load.
	legacy.Hub.Backup = &settings.BackupConfig{Enabled: true, RetentionCount: 99}
	if err := repo.SaveAppConfig(legacy); err != nil {
		t.Fatal(err)
	}
	cache, err = settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.LoadBackupConfig(); !got.Enabled || got.RetentionCount != settings.DefaultBackupRetentionCount {
		t.Fatalf("clamped backup config = %+v, want enabled/default retention", got)
	}

	// Saves and loads copy: mutating either side never aliases cache state.
	input := &settings.BackupConfig{Enabled: true, RetentionCount: 3}
	if err := cache.SaveBackupConfig(input); err != nil {
		t.Fatal(err)
	}
	input.RetentionCount = 30
	loaded = cache.LoadBackupConfig()
	loaded.RetentionCount = 28
	if got := cache.LoadBackupConfig(); got.RetentionCount != 3 {
		t.Fatalf("aliasing leaked into cache: retention = %d, want 3", got.RetentionCount)
	}
}

func TestSaveBackupConfigFailureLeavesMemoryUnchanged(t *testing.T) {
	repo, err := repository.NewFileSettingsRepoFromFile(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	cache, err := settings.NewAppConfigCache(&failingSaveRepo{Repository: repo, err: errors.New("disk full")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.SaveBackupConfig(&settings.BackupConfig{Enabled: true, RetentionCount: 5}); err == nil {
		t.Fatal("save against failing repo should error")
	}
	if got := cache.LoadBackupConfig(); got.Enabled || got.RetentionCount != settings.DefaultBackupRetentionCount {
		t.Fatalf("in-memory backup config after failed save = %+v, want unchanged default", got)
	}
	if err := cache.SaveBackupConfig(&settings.BackupConfig{Enabled: true, RetentionCount: 99}); err == nil {
		t.Fatal("out-of-range retention should be rejected before save")
	}
}

func TestLoadClearsInvalidLocationAndDisablesInvalidNotify(t *testing.T) {
	repo, err := repository.NewFileSettingsRepoFromFile(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()

	// Hand-broken record (bypasses save validation): out-of-range location
	// coordinates and an enabled notify config with an invalid topic.
	broken := settings.NewAppConfig()
	broken.Hub.Location = &settings.HubLocationConfig{Label: "Nowhere", Latitude: 999, Longitude: 0}
	broken.Hub.Notify = &settings.NotifyConfig{Enabled: true, ServerURL: "not a url", Topic: "bad topic!", HealthAlerts: true}
	if err := repo.SaveAppConfig(broken); err != nil {
		t.Fatal(err)
	}

	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.HubLocation(); got != nil {
		t.Fatalf("HubLocation() after load of invalid record = %+v, want cleared nil", got)
	}
	notify := cache.LoadNotifyConfig()
	if notify.Enabled || notify.ServerURL != settings.DefaultNotifyServerURL ||
		notify.DeviceOfflineAlerts || notify.DeviceBatteryAlerts {
		t.Fatalf("LoadNotifyConfig() after invalid record = %+v, want disabled default with device alerts off", notify)
	}
}

func TestHubSettingsBackfillFromEnvironment(t *testing.T) {
	t.Setenv("HUB_TIMEZONE", "")
	t.Setenv("TZ", "America/New_York")
	t.Setenv("MQTT_BASE_TOPIC", "env/zigbee")
	cache, err := settings.NewAppConfigCache(&mocks.NopSettingsrepo{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.HubTimezone(); got != "America/New_York" {
		t.Fatalf("HubTimezone() = %q", got)
	}
	if got := cache.MQTTBaseTopic(); got != "env/zigbee" {
		t.Fatalf("MQTTBaseTopic() = %q", got)
	}
}

func TestValidateMQTTBaseTopic(t *testing.T) {
	for _, topic := range []string{"zigbee2mqtt", "home/zigbee", "a_b-c"} {
		if err := settings.ValidateMQTTBaseTopic(topic); err != nil {
			t.Fatalf("valid topic %q rejected: %v", topic, err)
		}
	}
	for _, topic := range []string{"", " ", "#", "zigbee/+", "/zigbee", "zigbee/", "zigbee//mqtt", "zig bee", "zig\tbee"} {
		if err := settings.ValidateMQTTBaseTopic(topic); err == nil {
			t.Fatalf("invalid topic %q accepted", topic)
		}
	}
}

func TestDefaultMQTTConfigRejectsInvalidEnvironment(t *testing.T) {
	t.Setenv("MQTT_BASE_TOPIC", "zigbee/#")
	if got := settings.DefaultMQTTConfig().BaseTopic; got != settings.DefaultMQTTBaseTopic {
		t.Fatalf("DefaultMQTTConfig() = %q, want %q", got, settings.DefaultMQTTBaseTopic)
	}
}

type invalidHubSettingsRepo struct {
	mocks.NopSettingsrepo
}

func (r *invalidHubSettingsRepo) Load() (*settings.AppConfig, error) {
	config := settings.NewAppConfig()
	config.Hub.Timezone = "Not/AZone"
	config.MQTT = &settings.MQTTConfig{BaseTopic: "bad/#"}
	return config, nil
}

func TestInvalidSavedHubSettingsFallBack(t *testing.T) {
	cache, err := settings.NewAppConfigCache(&invalidHubSettingsRepo{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.HubTimezone(); got != settings.FallbackHubTimezone {
		t.Fatalf("HubTimezone() = %q, want %q", got, settings.FallbackHubTimezone)
	}
	if got := cache.MQTTBaseTopic(); got != settings.DefaultMQTTBaseTopic {
		t.Fatalf("MQTTBaseTopic() = %q, want %q", got, settings.DefaultMQTTBaseTopic)
	}
	snapshot, err := cache.LoadAppConfig()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Hub.Timezone != settings.FallbackHubTimezone {
		t.Fatalf("snapshot timezone = %q, want %q", snapshot.Hub.Timezone, settings.FallbackHubTimezone)
	}
	if snapshot.MQTT == nil || snapshot.MQTT.BaseTopic != settings.DefaultMQTTBaseTopic {
		t.Fatalf("snapshot MQTT = %+v", snapshot.MQTT)
	}
}

func TestSaveBridgePermitJoinStatePersistsExpiry(t *testing.T) {
	repo := &bridgeSnapshotRepo{bridge: settings.DefaultBridgeConfig()}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	endsAt := "2026-12-29T16:55:00Z"
	if err := cache.SaveBridgePermitJoinState(true, endsAt); err != nil {
		t.Fatal(err)
	}
	current, err := cache.LoadBridgeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !current.PermitJoin || current.PermitJoinEndsAt != endsAt {
		t.Fatalf("saved bridge config = %+v", current)
	}
	// The legacy boolean-only save clears any stale expiry.
	if err := cache.SaveBridgePermitJoin(false); err != nil {
		t.Fatal(err)
	}
	current, err = cache.LoadBridgeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if current.PermitJoin || current.PermitJoinEndsAt != "" {
		t.Fatalf("cleared bridge config = %+v", current)
	}
}
