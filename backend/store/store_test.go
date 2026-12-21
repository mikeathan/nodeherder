package store_test

import (
	"context"
	"fmt"
	metrics "node-herder/internal/metrics/domain"
	"node-herder/mocks"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/store"
	utils_test "node-herder/testing"
	"node-herder/utils"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBackupSourcesIncludeDevicesWhenRepoCanSnapshot(t *testing.T) {
	fileRepo, err := repository.NewFileDeviceRepoFromFile(filepath.Join(t.TempDir(), "devices.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fileRepo.Close() }()

	app, err := store.NewAppStore(fileRepo, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, source := range app.BackupSources() {
		if source.Name == "devices.db" {
			found = true
		}
	}
	if !found {
		t.Fatal("BackupSources should include devices.db for a snapshot-capable device repo (spec 102)")
	}

	memoryApp, err := store.NewAppStore(repository.NewMemoryDeviceRepo(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range memoryApp.BackupSources() {
		if source.Name == "devices.db" {
			t.Fatal("memory device repo must not contribute a devices.db backup source")
		}
	}
}

func TestDirtyCallbackMayRegisterAnotherCallback(t *testing.T) {
	app, err := store.NewAppStore(&mocks.NopRepository{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var order []int
	var once sync.Once
	app.RegisterIsDirtyCallback(func() {
		order = append(order, 1)
		once.Do(func() { app.RegisterIsDirtyCallback(func() { order = append(order, 3) }) })
	})
	app.RegisterIsDirtyCallback(func() { order = append(order, 2) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 2; i++ {
			if err := app.RemoveDeviceById("synthetic"); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("callback registration deadlocked inside a notification")
	}
	if fmt.Sprint(order) != "[1 2 1 2 3]" {
		t.Fatalf("callback snapshots/order = %v", order)
	}
}

func TestProviderDeviceKeepsStableIdentityAcrossBridgeRefresh(t *testing.T) {
	repo := repository.NewMemoryDeviceRepo()
	app, err := store.NewAppStore(repo, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := devices.NewDevice("a-provider-uuid")
	d.FriendlyName = "Provider device"
	d.Provider = "esphome"
	if err := app.StoreDevice(d.FriendlyName, d); err != nil {
		t.Fatal(err)
	}
	if got, err := app.FindDeviceById(d.Id); err != nil || got.Id != d.Id {
		t.Fatalf("ID lookup: %v %v", got, err)
	}
	if err := app.StoreBridgeInfoList(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := app.FindDeviceByFriendlyName(d.FriendlyName); err != nil || got.Id != d.Id {
		t.Fatalf("name lookup after refresh: %v %v", got, err)
	}
	imposter := devices.NewDevice("other")
	imposter.FriendlyName = d.FriendlyName
	if err := app.StoreDevice(imposter.FriendlyName, imposter); err == nil {
		t.Fatal("legacy device overwrote provider")
	}
	other := devices.NewDevice("other")
	other.FriendlyName = d.FriendlyName
	other.Provider = "second-provider"
	if err := app.StoreDevice(other.FriendlyName, other); err == nil {
		t.Fatal("provider name collision accepted")
	}
	if got, err := app.FindDeviceById(d.Id); err != nil || got.Provider != "esphome" {
		t.Fatalf("original lost: %v %v", got, err)
	}
}

func TestProviderRenameReleasesOldName(t *testing.T) {
	app, err := store.NewAppStore(repository.NewMemoryDeviceRepo(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := devices.NewDevice("first-provider")
	first.Provider, first.FriendlyName = "esphome", "Old name"
	if err := app.StoreDevice(first.FriendlyName, first); err != nil {
		t.Fatal(err)
	}
	first.FriendlyName = "New name"
	if err := app.StoreDevice(first.FriendlyName, first); err != nil {
		t.Fatal(err)
	}
	second := devices.NewDevice("second-provider")
	second.Provider, second.FriendlyName = "esphome", "Old name"
	if err := app.StoreDevice(second.FriendlyName, second); err != nil {
		t.Fatalf("old name remained reserved: %v", err)
	}
	if got, err := app.FindDeviceByFriendlyName("New name"); err != nil || got.Id != first.Id {
		t.Fatalf("new name: %v %v", got, err)
	}
	if got, err := app.FindDeviceByFriendlyName("Old name"); err != nil || got.Id != second.Id {
		t.Fatalf("old name: %v %v", got, err)
	}
}

func TestHasDeviceFriendlyNameTracksRenameRemovalAndProviders(t *testing.T) {
	app, err := store.NewAppStore(repository.NewMemoryDeviceRepo(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bridge := func(name string, active bool) []*devices.BridgeInfo {
		return []*devices.BridgeInfo{{IeeeAddress: "0x0000000000000001", FriendlyName: name, Type: "EndDevice", Disabled: !active}}
	}
	if err := app.StoreBridgeInfoList(bridge("Lamp", true)); err != nil {
		t.Fatal(err)
	}
	device := devices.NewDevice("0x0000000000000001")
	device.FriendlyName = "Lamp"
	if err := app.StoreDevice(device.FriendlyName, device); err != nil {
		t.Fatal(err)
	}
	if !app.HasDeviceFriendlyName("Lamp") {
		t.Fatal("registered device was not accepted")
	}
	if err := app.StoreBridgeInfoList(bridge("Reading lamp", true)); err != nil {
		t.Fatal(err)
	}
	if app.HasDeviceFriendlyName("Lamp") {
		t.Fatal("stale renamed alias was accepted after bridge refresh")
	}
	if !app.HasDeviceFriendlyName("Reading lamp") {
		t.Fatal("new bridge name was not accepted before the stored device caught up")
	}
	device.FriendlyName = "Reading lamp"
	if err := app.StoreDevice(device.FriendlyName, device); err != nil {
		t.Fatal(err)
	}
	if app.HasDeviceFriendlyName("Lamp") {
		t.Fatal("stale renamed alias was accepted")
	}
	if !app.HasDeviceFriendlyName("Reading lamp") {
		t.Fatal("new name was not accepted")
	}
	provider := devices.NewDevice("provider-uuid")
	provider.Provider = "esphome"
	provider.FriendlyName = "Provider lamp"
	if err := app.StoreDevice(provider.FriendlyName, provider); err != nil {
		t.Fatal(err)
	}
	if app.HasDeviceFriendlyName("Provider lamp") {
		t.Fatal("provider-only name was accepted as an MQTT topic")
	}
	if err := app.RemoveDeviceById(app.ResolveFriendlyName("Reading lamp")); err != nil {
		t.Fatal(err)
	}
	// Removal becomes authoritative with the next bridge refresh, matching the old
	// AddTopic removal latency.
	if err := app.StoreBridgeInfoList(nil); err != nil {
		t.Fatal(err)
	}
	if app.HasDeviceFriendlyName("Reading lamp") {
		t.Fatal("removed device was still accepted")
	}
}

func TestHasDeviceFriendlyNameAcceptsPersistedDeviceBeforeBridgeRefresh(t *testing.T) {
	repo := repository.NewMemoryDeviceRepo()
	device := devices.NewDevice("0x0000000000000004")
	device.FriendlyName = "Attic smoke alarm"
	device.ConnectionType = "mqtt"
	if _, err := repo.Store(device.Id, device); err != nil {
		t.Fatal(err)
	}
	app, err := store.NewAppStore(repo, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !app.HasDeviceFriendlyName(device.FriendlyName) {
		t.Fatal("persisted MQTT device was not accepted before bridge/devices arrived")
	}
	if app.HasDeviceFriendlyName("Unknown retained topic") {
		t.Fatal("unknown topic was accepted")
	}
	wifi := devices.NewDevice("wifi-device")
	wifi.FriendlyName = "HTTP sensor"
	wifi.ConnectionType = "http"
	if _, err := repo.Store(wifi.Id, wifi); err != nil {
		t.Fatal(err)
	}
	if refreshed, err := store.NewAppStore(repo, nil, nil, nil); err != nil {
		t.Fatal(err)
	} else if refreshed.HasDeviceFriendlyName(wifi.FriendlyName) {
		t.Fatal("non-MQTT stored device was accepted as an MQTT topic")
	}
	provider := devices.NewDevice("provider-uuid")
	provider.Provider = "esphome"
	provider.FriendlyName = "Provider lamp"
	if _, err := repo.Store(provider.Id, provider); err != nil {
		t.Fatal(err)
	}
	refreshed, err := store.NewAppStore(repo, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.HasDeviceFriendlyName(provider.FriendlyName) {
		t.Fatal("persisted provider device was accepted as an MQTT topic")
	}
	if err := refreshed.StoreBridgeInfoList(nil); err != nil {
		t.Fatal(err)
	}
	if refreshed.HasDeviceFriendlyName(device.FriendlyName) {
		t.Fatal("stored device removed from bridge list was re-accepted by topic authority")
	}
}

func TestHasDeviceFriendlyNameAcceptsActiveBridgeWithoutStoredDevice(t *testing.T) {
	app, err := store.NewAppStore(repository.NewMemoryDeviceRepo(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StoreBridgeInfoList([]*devices.BridgeInfo{{
		IeeeAddress:  "0x0000000000000002",
		FriendlyName: "No exposes",
		Type:         "EndDevice",
	}}); err != nil {
		t.Fatal(err)
	}
	if !app.HasDeviceFriendlyName("No exposes") {
		t.Fatal("active bridge device without exposes was rejected")
	}
	if err := app.StoreBridgeInfoList([]*devices.BridgeInfo{{
		IeeeAddress:  "0x0000000000000002",
		FriendlyName: "Disabled device",
		Type:         "EndDevice",
		Disabled:     true,
	}}); err != nil {
		t.Fatal(err)
	}
	if app.HasDeviceFriendlyName("Disabled device") {
		t.Fatal("disabled bridge device was accepted")
	}
}

func TestHasDeviceFriendlyNameConcurrentWithBridgeRefresh(t *testing.T) {
	app, err := store.NewAppStore(repository.NewMemoryDeviceRepo(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bridge := func() []*devices.BridgeInfo {
		return []*devices.BridgeInfo{{IeeeAddress: "0x0000000000000003", FriendlyName: "Lamp", Type: "EndDevice"}}
	}
	if err := app.StoreBridgeInfoList(bridge()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = app.HasDeviceFriendlyName("Lamp")
		}()
		go func() {
			defer wg.Done()
			if err := app.StoreBridgeInfoList(bridge()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestDirtyCallbackRegistrationConcurrentWithDeviceWrites(t *testing.T) {
	app, err := store.NewAppStore(&mocks.NopRepository{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var notified atomic.Int64
	app.RegisterIsDirtyCallback(func() { notified.Add(1) })
	start := make(chan struct{})
	var work sync.WaitGroup
	work.Add(2)
	go func() {
		defer work.Done()
		<-start
		for i := 0; i < 256; i++ {
			app.RegisterIsDirtyCallback(func() {})
		}
	}()
	go func() {
		defer work.Done()
		<-start
		for i := 0; i < 256; i++ {
			if err := app.RemoveDeviceById("synthetic"); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	close(start)
	work.Wait()
	if notified.Load() != 256 {
		t.Fatalf("lost notifications: %d", notified.Load())
	}
}

type cleanupLifecycleRepo struct {
	mocks.NopMetricsRepo
	prune func(time.Duration) error
}

func (r *cleanupLifecycleRepo) Prune(expiry time.Duration) error { return r.prune(expiry) }

func stopCleanupTask(t *testing.T, task settings.Task) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- task.Stop() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup Stop did not finish")
	}
}

func TestMetricsCleanupLifecycleIdleRestartAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	repo := &cleanupLifecycleRepo{prune: func(time.Duration) error { calls.Add(1); return nil }}
	task := store.NewMetricsCleanupTask(ctx, repo)
	config := settings.NewAppConfig()
	config.Hub.History.SleepTimeout = utils.IntervalFromHours(12)
	stopCleanupTask(t, task) // before Start
	t.Cleanup(func() { stopCleanupTask(t, task) })
	for i := 0; i < 10; i++ {
		if err := task.Start(config); err != nil {
			t.Fatal(err)
		}
	}
	stopCleanupTask(t, task) // must interrupt the twelve-hour wait
	stopCleanupTask(t, task)
	if calls.Load() != 0 {
		t.Fatal("cleanup pruned before its sleep elapsed")
	}
	if err := task.Start(config); err != nil {
		t.Fatal(err)
	}
	cancel()
	stopCleanupTask(t, task)
	if err := task.Start(config); err != context.Canceled {
		t.Fatalf("Start after parent cancellation: %v", err)
	}
}

func TestMetricsCleanupLifecycleConcurrentStartStop(t *testing.T) {
	task := store.NewMetricsCleanupTask(context.Background(), &cleanupLifecycleRepo{
		prune: func(time.Duration) error { t.Error("unexpected prune during long wait"); return nil },
	})
	t.Cleanup(func() { stopCleanupTask(t, task) })
	config := settings.NewAppConfig()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if err := task.Start(config); err != nil {
					t.Error(err)
				}
				if err := task.Stop(); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	stopCleanupTask(t, task)
}

func TestMetricsCleanupLifecycleStopJoinsPrune(t *testing.T) {
	entered := make(chan time.Duration, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	var calls atomic.Int32
	repo := &cleanupLifecycleRepo{prune: func(expiry time.Duration) error {
		calls.Add(1)
		entered <- expiry
		<-release
		return nil
	}}
	task := store.NewMetricsCleanupTask(context.Background(), repo)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }); stopCleanupTask(t, task) })
	config := settings.NewAppConfig()
	config.Hub.History = settings.NewHistoryConfig(utils.IntervalFromMilliseconds(1), utils.IntervalFromHours(3))
	if err := task.Start(config); err != nil {
		t.Fatal(err)
	}
	select {
	case expiry := <-entered:
		if expiry != 3*time.Hour {
			t.Fatalf("unexpected retention: %v", expiry)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("prune did not start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- task.Stop() }()
	select {
	case <-stopped:
		t.Fatal("Stop returned while Prune was still running")
	case <-time.After(20 * time.Millisecond): // bounded negative assertion, prune is gated
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not join released Prune")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exactly one prune, got %d", calls.Load())
	}
}

func TestMetricsCleanupOwnsConfigSnapshot(t *testing.T) {
	for _, factory := range []struct {
		name   string
		create func(context.Context, metrics.Repository) settings.Task
	}{
		{"constructor", store.NewMetricsCleanupTask}, {"default", store.DefaultMetricsCleanupTask},
	} {
		t.Run(factory.name, func(t *testing.T) {
			entered, release := make(chan time.Duration, 1), make(chan struct{})
			var first, released sync.Once
			task := factory.create(context.Background(), &cleanupLifecycleRepo{prune: func(expiry time.Duration) error {
				first.Do(func() { entered <- expiry; <-release })
				return nil
			}})
			t.Cleanup(func() { released.Do(func() { close(release) }); stopCleanupTask(t, task) })
			config := settings.NewAppConfig()
			config.Hub.History = settings.NewHistoryConfig(utils.IntervalFromMilliseconds(1), utils.IntervalFromHours(3))
			if err := task.Start(config); err != nil {
				t.Fatal(err)
			}
			// Start must capture values, not retain mutable configuration pointers.
			config.Hub.History.SleepTimeout.Value = 12
			config.Hub.History.SleepTimeout.Unit = utils.UnitHours
			config.Hub.History.ExpireAt.Value = 9
			select {
			case expiry := <-entered:
				if expiry != 3*time.Hour {
					t.Fatalf("retention changed after Start: %v", expiry)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("worker used modified sleep instead of its snapshot")
			}
		})
	}
}

func TestStoreLoadAllDevices(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	sort.Slice(wantDevices, func(i, j int) bool {
		return wantDevices[i].FriendlyName < wantDevices[j].FriendlyName
	})
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	// store devices in store
	for _, wd := range wantDevices {
		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error storing device %v, %v", wd.Id, err.Error())
		}
	}

	gotDevices, err := store.AllDevices()
	if err != nil {
		t.Fatalf("error loading devices %v:", err.Error())
	}

	if len(gotDevices) != len(wantDevices) {
		t.Fatalf("wrong number of devices. want %v got %v ", len(wantDevices), len(gotDevices))
	}

	for id, wd := range wantDevices {
		gt := gotDevices[id]
		utils_test.ValidateDevice(t, wd, gt)
	}
}

func TestStoreSavesLoggerConfig(t *testing.T) {
	mockClock := mocks.NewMockClock(func() time.Time {
		return time.Now().UTC()
	})

	appConfig := settings.NewAppConfig()
	appConfig.Hub.History = settings.DefaultHistoryConfig()
	appStore, cleanup, err := utils_test.CreateFileStoreWithAppConfig(appConfig, mockClock)
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	cfg := appStore.AppConfig()
	l, err := cfg.LoadLoggerConfig()
	if err != nil {
		t.Fatalf("LoadAppConfig failed. err %v ", err)
	}

	if l.EnableRemoteLogger != false {
		t.Fatalf("Logger config EnableRemoteLogger is set")
	}

	mockLoggerConfig := settings.NewLoggerConfig(true, "debug")
	cfg.SaveLoggerConfig(mockLoggerConfig)

	l, err = cfg.LoadLoggerConfig()
	if err != nil {
		t.Fatalf("LoadAppConfig failed. err %v ", err)
	}
	if l.EnableRemoteLogger != true {
		t.Fatalf("Logger config EnableRemoteLogger is not set")
	}
}

func TestStoreMetricsCleanupTasks(t *testing.T) {

	mockClock := mocks.NewMockClock(func() time.Time {
		return time.Now().UTC()
	})

	appConfig := settings.NewAppConfig()
	appConfig.Hub.History = settings.DefaultHistoryConfig()
	appStore, cleanup, err := utils_test.CreateFileStoreWithAppConfig(appConfig, mockClock)
	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)

	// store bridgeInfoList
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err = appStore.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	cfg := appStore.AppConfig()
	//Enable metrics for all devices
	for _, wd := range wantDevices {
		deviceConfig := settings.NewDeviceConfig(wd.Id)
		deviceConfig.MetricsEnabled = true
		cfg.SetDeviceConfigOverrides(deviceConfig)
		if err != nil {
			t.Fatalf("error updating device %v error: %v:", wd.FriendlyName, err.Error())
		}
	}

	if err != nil {
		t.Fatalf("CreateFileStore failed. err %v ", err)
	}
	defer cleanup()

	// configure cleanup to stay idle while we populate and verify the metrics.
	initialSleepTimeout := utils.IntervalFromMinutes(5)
	expireAt := utils.IntervalFromHours(1)

	if _, err := cfg.SaveHistoryConfig(settings.NewHistoryConfig(initialSleepTimeout, expireAt)); err != nil {
		t.Fatalf("failed to save history config: %v", err)
	}

	timestamps := utils_test.CreateDateTimeTimestamps(3, 24, 1)

	numOfEvents := 3 * 24
	// trigger multiple events for each device
	for i, timestamp := range timestamps {
		for id, wd := range wantDevices {
			for _, we := range wd.Exposes {
				we.Data.SetValue(float32((i + 1) + id*2))
			}

			payload := utils_test.Payload(wd)
			mockClock.SetMockTime(timestamp)

			err := appStore.StoreMetrics(wd.FriendlyName, payload)
			time.Sleep(time.Millisecond * 5)

			if err != nil {
				t.Fatalf("error updating device %v error: %v:", wd.FriendlyName, err.Error())
			}
		}
	}

	// reset clock its used in pruning

	mockClock.SetMockTime(time.Now().UTC())

	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), now.Day()-5, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)

	// assert that metrics are stored
	for _, wd := range wantDevices {

		result, err := appStore.ViewMetrics(wd, from, to)
		time.Sleep(time.Second * 1)
		if err != nil {
			t.Fatalf("error retreiving metrics device %v error: %v:", wd.FriendlyName, err.Error())
		}
		for _, expose := range result.Exposes {

			event := metrics.ToNumericExposeResults(expose)
			if len(event.Data) != numOfEvents {
				t.Fatalf("error metrics results mismatch for %s. want %v got %v", event.Name, numOfEvents, len(event.Data))

			}
		}
	}

	// Speed up cleanup and give it enough time to prune old entries.
	cleanupSleepTimeout := utils.IntervalFromSeconds(1)
	if _, err := cfg.SaveHistoryConfig(settings.NewHistoryConfig(cleanupSleepTimeout, expireAt)); err != nil {
		t.Fatalf("failed to save cleanup history config: %v", err)
	}
	time.Sleep(cleanupSleepTimeout.Duration() + time.Second)

	// assert that metrics are removed
	for _, wd := range wantDevices {

		result, err := appStore.ViewMetrics(wd, from, to)
		if err != nil {
			t.Fatalf("error retreiving metrics device %v error: %v:", wd.FriendlyName, err.Error())
		}

		for _, expose := range result.Exposes {

			event := metrics.ToNumericExposeResults(expose)
			for _, event := range event.Data {
				timestamp := time.UnixMilli(event.X).UTC()

				// assert for any events that are older than 1 hour
				if now.Sub(timestamp) > expireAt.Duration() {

					t.Errorf("failed to prune event timestamp %v", timestamp)
				}
			}
		}
	}

}

func TestStoreDeviceStoreDoesNotStoreMetricsIfDisabled(t *testing.T) {
	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)

	//create device repo
	deviceRepo := repository.NewMemoryDeviceRepo()

	//create settings repo
	settingsTempFile := utils_test.Tempfile()
	defer os.Remove(settingsTempFile)
	settingsRepo, err := repository.NewFileSettingsRepoFromFile(settingsTempFile)
	if err != nil {
		t.Fatalf("settings repo failed. error: %v ", err.Error())
	}

	// get first device and enable metrics
	dev1 := wantDevices[0]
	appConfig := settings.NewAppConfig()
	deviceConfig := settings.NewDeviceConfig(dev1.Id)
	deviceConfig.MetricsEnabled = false
	appConfig.AddDeviceConfig(deviceConfig)
	settingsRepo.SaveAppConfig(appConfig)

	// create metrics repo
	var metricsStoreHandler = func(id string, data map[string]any) {
		t.Fatalf("unexpected device %v invoked for metrics", id)
	}

	metricsRepo := &mocks.NopMetricsRepo{}
	metricsRepo.WithStoreHandler(metricsStoreHandler)

	//create store
	store := utils_test.CreateStoreFromRepos(deviceRepo, metricsRepo, settingsRepo)

	// store bridgeInfoList
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err = store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	// update all devices but assert that only metrics enabled device stores metrics

	// trigger multiple events for each device
	for i := 0; i < 10; i++ {
		for id, wd := range wantDevices {
			for _, we := range wd.Exposes {
				we.Data.SetValue(float32((i + 1) + id*2))
			}

			payload := utils_test.Payload(wd)
			err := store.StoreMetrics(wd.FriendlyName, payload)
			if err != nil {
				t.Fatalf("error updating device %v error: %v:", wd.FriendlyName, err.Error())
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestStoreDeviceUpdateStoresMetricsIfEnabled(t *testing.T) {
	wg := &sync.WaitGroup{}

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)

	//create device repo
	deviceRepo := repository.NewMemoryDeviceRepo()

	//create settings repo
	settingsTempFile := utils_test.Tempfile()
	defer os.Remove(settingsTempFile)
	settingsRepo, err := repository.NewFileSettingsRepoFromFile(settingsTempFile)
	if err != nil {
		t.Fatalf("settings repo failed. error: %v ", err.Error())
	}

	// get first device and enable metrics
	dev1 := wantDevices[0]
	appConfig := settings.NewAppConfig()
	deviceConfig := settings.NewDeviceConfig(dev1.Id)
	deviceConfig.MetricsEnabled = true
	appConfig.AddDeviceConfig(deviceConfig)
	settingsRepo.SaveAppConfig(appConfig)

	wg.Add(10) // Since rate limit is gone, loop below triggers it exactly 10 times
	// create metrics repo
	var metricsStoreHandler = func(id string, data map[string]any) {
		fmt.Printf("invoked with %v \n", id)
		if id != dev1.Id {
			t.Fatalf("invalid device invoked for metrics want %v got %v ", dev1.Id, id)
		}
		wg.Done()
	}

	metricsRepo := &mocks.NopMetricsRepo{}
	metricsRepo.WithStoreHandler(metricsStoreHandler)

	//create store
	store := utils_test.CreateStoreFromRepos(deviceRepo, metricsRepo, settingsRepo)

	// store bridgeInfoList
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err = store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	// update all devices but assert that only metrics enabled device stores metrics

	// trigger multiple events for each device
	for i := 0; i < 10; i++ {
		for id, wd := range wantDevices {
			for _, we := range wd.Exposes {
				we.Data.SetValue(float32((i + 1) + id*2))
			}

			payload := utils_test.Payload(wd)
			store.StoreMetrics(wd.FriendlyName, payload)
			if err != nil {
				t.Fatalf("error updating device %v error: %v:", wd.FriendlyName, err.Error())
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	wg.Wait()
}

func TestStoreUpdateDevice(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	sort.Slice(wantDevices, func(i, j int) bool {
		return wantDevices[i].FriendlyName < wantDevices[j].FriendlyName
	})
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	// store devices in store
	for _, wd := range wantDevices {
		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error storing device %v, %v", wd.Id, err.Error())
		}
	}

	// update source devices and store them
	for id, wd := range wantDevices {
		wd.ConnectionType = "test connection type"
		wd.PowerSource = "test power source"
		for _, we := range wd.Exposes {
			we.Data.SetValue(id * 2)
		}

		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error updating device %v error: %v:", wd.FriendlyName, err.Error())
		}
	}
	gotDevices, err := store.AllDevices()
	if err != nil {
		t.Fatalf("error loading devices %v:", err.Error())
	}

	if len(gotDevices) != len(wantDevices) {
		t.Fatalf("wrong number of devices. want %v got %v ", len(wantDevices), len(gotDevices))
	}

	for id, wd := range wantDevices {
		gt := gotDevices[id]
		utils_test.ValidateDevice(t, wd, gt)
	}

	for id, wd := range wantDevices {
		gt := gotDevices[id]
		utils_test.ValidateDevice(t, wd, gt)
	}
}

func TestStoreLoadFindsDeviceById(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	for _, wd := range wantDevices {
		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error storing device %v, %v", wd.Id, err.Error())
		}
	}

	for _, wd := range wantDevices {
		gotDevice, err := store.FindDeviceById(wd.Id)
		if err != nil {
			t.Fatalf("error loading device %v error: %v", wd.Id, err.Error())
		}

		utils_test.ValidateDevice(t, wd, gotDevice)
	}
}

func TestStoreLoadFindsDeviceByFriendlyName(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	// store devices in store
	for _, wd := range wantDevices {
		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error storing device %v, %v", wd.Id, err.Error())
		}
	}
	for _, wd := range wantDevices {

		gotDevice, err := store.FindDeviceByFriendlyName(wd.FriendlyName)
		if err != nil {
			t.Fatalf("error loading device %v error: %v", wd.FriendlyName, err.Error())
		}

		utils_test.ValidateDevice(t, wd, gotDevice)
	}
}

func TestStoreFindDeviceByIds(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	ids := []string{}

	// store devices in store
	for _, wd := range wantDevices {
		err := store.StoreDevice(wd.FriendlyName, wd)
		if err != nil {
			t.Fatalf("error storing device %v, %v", wd.Id, err.Error())
		}

		ids = append(ids, wd.Id)
	}

	gotDevices, err := store.FindDeviceByIds(ids)
	if err != nil {
		t.Fatalf("error loading devices by ids. error: %v", err.Error())
	}

	for id, wd := range wantDevices {
		gd := gotDevices[id]
		utils_test.ValidateDevice(t, wd, gd)
	}
}

func TestStoreFindBridgeInfoById(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	store := utils_test.CreateStore()

	// NOTE:
	// need to add bridgeinfo so the new devices can be registered withthe mapper
	// else if not found in bridge it will use the friendlyname to has the id for mapping
	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	for _, wb := range bridgeList {
		gotBridge, err := store.FindBridgeInfoById(wb.IeeeAddress)
		if err != nil {
			t.Fatalf("error loading bridge %v error: %v", wb.IeeeAddress, err.Error())
		}

		utils_test.ValidateBridge(t, wb, gotBridge)
	}
}

func TestStoreFindBridgeInfoByFriendlyName(t *testing.T) {

	wantDevices := createMockLivingRoomButtonDevices(255.0, 0.0)
	store := utils_test.CreateStore()

	bridgeList := utils_test.CreateBridgeInfoList(wantDevices)
	err := store.StoreBridgeInfoList(bridgeList)
	if err != nil {
		t.Fatalf("error storing BridgeInfoList: %v", err.Error())
	}

	for _, wb := range bridgeList {
		gotBridge, err := store.FindBridgeInfoByFriendlyName(wb.FriendlyName)
		if err != nil {
			t.Fatalf("error loading bridge %v error: %v", wb.FriendlyName, err.Error())
		}

		utils_test.ValidateBridge(t, wb, gotBridge)
	}
}

func createMockLivingRoomButtonDevices(brightnessValue float64, actionTimeValue float64) []*devices.Device {
	//var devices map[string]*devices.Device = make(map[string]*devices.Device)
	var devices = []*devices.Device{}
	testDevices := []struct {
		id       string
		name     string
		property string
		data     any
	}{
		{id: "x1234", name: "livingroom", property: "brightness", data: brightnessValue},
		{id: "x5678", name: "button", property: "action_time", data: actionTimeValue},
	}

	for _, d := range testDevices {
		devices = append(devices, utils_test.CreateDevice(d.id, d.name, d.property, d.data, 0.0, 255.0))
	}

	return devices
}

func TestHubStateRevisionsAdvanceOnDeviceAndConfigChanges(t *testing.T) {
	appStore := utils_test.CreateStore()
	revisions, ok := appStore.(store.HubStateRevisions)
	if !ok {
		t.Fatal("app store does not expose hub-state revisions")
	}
	device := devices.NewDevice("dev-1")
	device.SetFriendlyName("Device 1")
	if err := appStore.StoreDevice(device.GetFriendlyName(), device); err != nil {
		t.Fatal(err)
	}
	beforeDevice := revisions.DeviceRevision(device.Id)
	if err := appStore.StoreDevice(device.GetFriendlyName(), device); err != nil {
		t.Fatal(err)
	}
	if after := revisions.DeviceRevision(device.Id); after <= beforeDevice {
		t.Fatalf("device revision did not advance: %d -> %d", beforeDevice, after)
	}

	// A removal keeps a tombstone revision so a re-add cannot reuse old bytes.
	if err := appStore.RemoveDeviceById(device.Id); err != nil {
		t.Fatal(err)
	}
	afterRemove := revisions.DeviceRevision(device.Id)
	if afterRemove <= beforeDevice {
		t.Fatalf("remove did not advance the revision: %d", afterRemove)
	}

	beforeConfig := revisions.ConfigRevision()
	if _, err := appStore.AppConfig().SaveLoggerConfig(&settings.LoggerConfig{EnableRemoteLogger: false, Level: "info"}); err != nil {
		t.Fatal(err)
	}
	if after := revisions.ConfigRevision(); after <= beforeConfig {
		t.Fatalf("config revision did not advance: %d -> %d", beforeConfig, after)
	}

	beforeNotify := revisions.DeviceRevision(device.Id)
	store.NotifyDeviceStateChanged(appStore, device.Id)
	if after := revisions.DeviceRevision(device.Id); after <= beforeNotify {
		t.Fatalf("notification revision did not advance: %d -> %d", beforeNotify, after)
	}
}

func TestAppStoreCompactDatabaseRoutesOwnedTargets(t *testing.T) {
	app, cleanup, err := utils_test.CreateStoreWithTasks(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	compactor, ok := app.(store.DatabaseCompactor)
	if !ok {
		t.Fatal("app store does not implement DatabaseCompactor")
	}
	if _, err := compactor.CompactDatabase("metrics"); err != nil {
		t.Fatalf("metrics compact: %v", err)
	}
	if _, err := compactor.CompactDatabase("settings"); err != nil {
		t.Fatalf("settings compact: %v", err)
	}
	if _, err := compactor.CompactDatabase("assistant"); err == nil {
		t.Fatal("missing assistant storage unexpectedly compacted")
	}
	if _, err := compactor.CompactDatabase("mystery"); err == nil {
		t.Fatal("unknown database id unexpectedly compacted")
	}
}
