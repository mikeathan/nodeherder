package services_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"node-herder/internal/automations"
	"node-herder/internal/services"
	"node-herder/mocks"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/logging"
	"node-herder/models/settings"
	utils_test "node-herder/testing"
	"node-herder/utils"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEntityValueAutomationReadSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, property    string
		dataType          bridge.ExposeDataType
		initial           any
		values            []any
		triggers, updates int
	}{
		{"fresh state before debounce", "brightness", bridge.NumericDataType, float64(0), []any{float64(1), float64(2), float64(2)}, 2, 2},
		{"identical physical events", "action", bridge.EnumDataType, "single", []any{"single", "single"}, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			device := devices.NewDevice(tc.name)
			device.SetAvailability(devices.OnlineAvailability)
			entity := devices.NewEntity(tc.property)
			entity.Type = tc.dataType
			entity.Data.SetValue(tc.initial)
			device.Exposes[tc.property] = entity
			app := settings.NewAppConfig()
			cfg := settings.NewDeviceConfig(device.Id)
			cfg.DebounceOverrides[tc.property] = utils.IntervalFromSeconds(10)
			app.AddDeviceConfig(cfg)
			cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
			triggers, updates := 0, 0
			var expected any
			events := &devices.DeviceRequestEvents{
				OnDeviceUpdated: func(*devices.Device, *devices.UpdatePackage) { updates++ },
				OnDeviceAutomationTriggered: func(d *devices.Device, payload map[string]interface{}) {
					triggers++
					if d.Exposes[tc.property].Data.Value() != expected || payload[tc.property] != expected {
						t.Error("automation did not receive fresh state/event")
					}
					// A callback may read/write the entity; no model lock may surround it.
					d.Exposes[tc.property].Data.SetValue(expected)
				},
			}
			clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) })
			service := services.NewDeviceLifetimeService(device, events, cache,
				mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
			for _, value := range tc.values {
				expected = value
				service.Update(map[string]interface{}{tc.property: value})
			}
			if triggers != tc.triggers || updates != tc.updates {
				t.Fatalf("triggers/updates = %d/%d, want %d/%d", triggers, updates, tc.triggers, tc.updates)
			}
		})
	}
}

func TestAvailabilityMonitorConcurrentConfiguration(t *testing.T) {
	device := devices.NewDevice("monitor-concurrent")
	device.SetAvailability(devices.OnlineAvailability)
	device.SetLastSeen(time.Now().Format(time.RFC3339))
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		AvailabilityTimeout:         time.Hour,
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { t.Error("unexpected expiry") },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	enabled, disabled := settings.NewDeviceConfig(device.Id), settings.NewDeviceConfig(device.Id)
	disabled.Disabled = true
	t.Cleanup(func() { service.OnConfigUpdated(disabled) })
	start := make(chan struct{})
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 100; i++ {
				service.OnConfigUpdated(disabled)
				service.OnConfigUpdated(enabled)
			}
		}()
	}
	close(start)
	wg.Wait()
	service.OnConfigUpdated(disabled)
	service.OnConfigUpdated(disabled)
}

func TestAvailabilityMonitorCallbackCanDisableAndReenable(t *testing.T) {
	device := devices.NewDevice("monitor-reentry")
	device.SetAvailability(devices.OnlineAvailability)
	old := time.Now().Add(-time.Hour).Format(time.RFC3339)
	device.SetLastSeen(old)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	enabled, disabled := settings.NewDeviceConfig(device.Id), settings.NewDeviceConfig(device.Id)
	disabled.Disabled = true
	var service *services.DeviceLifetimeService
	var callbacks atomic.Int32
	finished := make(chan struct{}, 1)
	events := &devices.DeviceRequestEvents{AvailabilityTimeout: time.Second}
	events.OnDeviceAvailabilityChanged = func(p *devices.UpdatePackage) {
		if p.Availability != devices.OfflineAvailability {
			t.Errorf("unexpected availability: %v", p.Availability)
		}
		service.OnConfigUpdated(disabled) // must not wait for this callback
		switch callbacks.Add(1) {
		case 1:
			device.SetAvailability(devices.OnlineAvailability)
			device.SetLastSeen(old)
			service.OnConfigUpdated(enabled)
		case 2:
			finished <- struct{}{}
		default:
			t.Error("unexpected duplicate availability callback")
		}
	}
	service = services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	t.Cleanup(func() { service.OnConfigUpdated(disabled) })
	service.OnConfigUpdated(disabled)
	service.OnConfigUpdated(enabled)
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("monitor callback/re-enable blocked or replacement monitor was lost")
	}
	if callbacks.Load() != 2 {
		t.Fatalf("callbacks = %d, want 2", callbacks.Load())
	}
}

func TestAvailabilityMonitorResumesAfterOnlineUpdate(t *testing.T) {
	device := devices.NewDevice("monitor-reset")
	device.SetAvailability(devices.OnlineAvailability)
	old := time.Now().Add(-time.Hour).Format(time.RFC3339)
	device.SetLastSeen(old)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	changed := make(chan struct{}, 2)
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Second,
		OnDeviceAvailabilityChanged: func(p *devices.UpdatePackage) {
			if p.Availability != devices.OfflineAvailability {
				t.Errorf("unexpected availability: %v", p.Availability)
			}
			changed <- struct{}{}
		},
		OnDeviceUpdated: func(*devices.Device, *devices.UpdatePackage) {},
	}
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	disabled := settings.NewDeviceConfig(device.Id)
	disabled.Disabled = true
	t.Cleanup(func() { service.OnConfigUpdated(disabled) })
	service.OnConfigUpdated(disabled)
	service.OnConfigUpdated(settings.NewDeviceConfig(device.Id))
	awaitOffline := func() {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("availability monitor did not expire")
		}
	}
	awaitOffline()
	service.Update(map[string]interface{}{"last_seen": old})
	if !device.IsAvailable() {
		t.Fatal("update did not bring device online")
	}
	awaitOffline() // Reset must resume the same monitor after its ticker stopped.
}

func TestDeviceLifetimeServiceLastSeenConcurrentRead(t *testing.T) {
	device := utils_test.CreateLightDevice("last-seen", "timestamp test", "brightness", -1.0)
	device.SetAvailability(devices.OnlineAvailability)
	initial := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	device.SetLastSeen(initial.Format(time.RFC3339))
	app := settings.NewAppConfig()
	app.Hub.Devices.Defaults.DefaultDebounceByCategory = nil
	repo := &mocks.NopSettingsrepo{}
	cache := settings.NewDeviceConfigCache(repo, app, &sync.RWMutex{})
	var expected string
	callbacks := 0
	events := &devices.DeviceRequestEvents{OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) {
		callbacks++
		if p.LastSeen != expected {
			t.Errorf("payload timestamp = %q, want %q", p.LastSeen, expected)
		}
		// Read from a callback too: the setter must not retain the device lock.
		if _, err := device.LastSeenTime(); err != nil {
			t.Error(err)
		}
	}}
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	ready, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		close(ready)
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := device.LastSeenTime(); err != nil {
					t.Error(err)
					return
				}
			}
		}
	}()
	<-ready
	for i := 0; i < 200; i++ {
		expected = initial.Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		service.Update(map[string]interface{}{"brightness": float64(i), "last_seen": expected})
	}
	close(stop)
	<-done
	if callbacks != 200 {
		t.Fatalf("updates emitted = %d, want 200", callbacks)
	}
	actual, err := device.LastSeenTime()
	if err != nil || actual.Format(time.RFC3339) != expected {
		t.Fatalf("final LastSeen = %v (%v), want %s", actual, err, expected)
	}
}

func TestDeviceLifetimeService_Seed(t *testing.T) {
	device := utils_test.CreateDevice("x01234", "testDevice", "brightness", 124, 0.0, 255.0)
	var added int
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnNewDevice: func(d *devices.Device) {
			added++
			if d != device || d.Id != "x01234" {
				t.Errorf("OnNewDevice returned unexpected device: %v", d)
			}
			if got := d.Exposes["brightness"].Data.Value(); got != 10.2 {
				t.Errorf("seed value = %v, want 10.2", got)
			}
			if got := d.GetAvailability(); got != devices.OnlineAvailability {
				t.Errorf("seed availability = %v, want online", got)
			}
		},
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)
	service.Seed(map[string]interface{}{"brightness": 10.2})
	if added != 1 {
		t.Fatalf("OnNewDevice calls = %d, want 1", added)
	}
}

// TestSeedOnRestoredDeviceMarksOnline covers spec 102 AC-04: a device loaded
// from persisted snapshots (availability unknown, values present, no lifetime
// service yet) transitions exactly like a fresh placeholder on its first live
// report — Seed primes it online and automation sees only the live payload.
func TestSeedOnRestoredDeviceMarksOnline(t *testing.T) {
	device := devices.NewDevice("0xrestored")
	device.SetAvailability(devices.UnknownAvailability)
	entity := devices.NewEntity("brightness")
	entity.Type = bridge.NumericDataType
	entity.Data.SetValue(float64(10))
	device.Exposes["brightness"] = entity

	triggers := 0
	var triggerValue any
	events := &devices.DeviceRequestEvents{
		OnDeviceAutomationTriggered: func(_ *devices.Device, payload map[string]interface{}) {
			triggers++
			triggerValue = payload["brightness"]
		},
		OnNewDevice:                 func(*devices.Device) {},
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) {},
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) {},
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) {},
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)

	service.Seed(map[string]interface{}{"brightness": float64(42)})

	if got := device.GetAvailability(); got != devices.OnlineAvailability {
		t.Fatalf("availability after seed = %v, want online", got)
	}
	if triggers != 1 || triggerValue != float64(42) {
		t.Fatalf("automation triggers = %d value = %v, want 1 trigger with live payload 42 (not restored 10)", triggers, triggerValue)
	}
	if got := entity.Data.Value(); got != float64(42) {
		t.Fatalf("expose value after seed = %v, want 42", got)
	}
}

// Stop through the existing configuration API; lifecycle joining belongs to T014.
func stopLifetimeAfterTest(t *testing.T, service *services.DeviceLifetimeService, id string) {
	t.Helper()
	t.Cleanup(func() {
		cfg := settings.NewDeviceConfig(id)
		cfg.Disabled = true
		service.OnConfigUpdated(cfg)
	})
}

func TestDeviceLifetimeService_UpdateWithNewData(t *testing.T) {
	wg := sync.WaitGroup{}
	wg.Add(1)

	device := utils_test.CreateLightDevice("x01234", "testDevice", "brightness", 124.2)
	device.Availability = devices.OfflineAvailability

	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			if d != device {
				t.Errorf("OnDeviceUpdated device = %v, want %v", d, device)
			}
			if p.Data["brightness"] != 35.4 {
				t.Errorf("OnDeviceUpdated payload.Exposes[brightness].Data = %v, want %v", p.Data["brightness"], 35.4)
			}
			if p.Availability != devices.OnlineAvailability {
				t.Errorf("OnDeviceUpdated availability = %v, want %v", p.Availability, devices.OnlineAvailability)
			}
			wg.Done()
		}, OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) {

		},
	}

	// needs refacoring !!!!!!
	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, utils.NewRealClock())
	payload := map[string]interface{}{"brightness": 35.4, "last_seen": "2023-01-01T00:00:00Z"}
	t.Cleanup(func() {
		disabled := settings.NewDeviceConfig(device.Id)
		disabled.Disabled = true
		service.OnConfigUpdated(disabled)
	})

	service.Update(payload)

	wg.Wait()
	if device.Exposes["brightness"].Data.Value() != 35.4 {
		t.Errorf("Device value not updated")
	}

	if device.GetAvailability() != devices.OnlineAvailability {
		t.Errorf("Device availability not updated")
	}
	if device.LastSeen != "2023-01-01T00:00:00Z" {
		t.Errorf("Device last seen not updated")
	}
}

func TestDeviceLifetimeService_UpdateWithSameData(t *testing.T) {

	device := utils_test.CreateLightDevice("x01234", "testDevice", "brightness", 124.2)
	device.Availability = devices.OnlineAvailability

	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			t.Error("OnDeviceUpdated should not be called")
		},
	}

	// needs refacoring !!!!!!
	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})

	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, utils.NewRealClock())
	payload := map[string]interface{}{"brightness": 124.2, "last_seen": "2023-01-01T00:00:00Z"}

	service.Update(payload)
	if device.Exposes["brightness"].Data.Value() != 124.2 {
		t.Errorf("Device value not updated")
	}

	if device.GetAvailability() != devices.OnlineAvailability {
		t.Errorf("Device availability not updated")
	}
	if device.LastSeen != "2023-01-01T00:00:00Z" {
		t.Errorf("Device last seen not updated")
	}
}

func TestDeviceLifetimeService_UnchangedOnlineReportOnlyRefreshesLastSeen(t *testing.T) {
	device := devices.NewDevice("unchanged-online")
	device.SetAvailability(devices.OnlineAvailability)
	for _, entity := range []*devices.Entity{
		spatialTestEntity("target_x", bridge.NumericDataType, "mm", float64(1000)),
		spatialTestEntity("target_y", bridge.NumericDataType, "mm", float64(2000)),
		spatialTestEntity("target_active", bridge.BinaryDataType, "", true),
	} {
		device.Exposes[entity.Name] = entity
	}
	old := time.Now().Add(-time.Hour).Format(time.RFC3339)
	device.SetLastSeen(old)

	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.Spatial = &settings.SpatialConfig{Scale: 6000, Mappings: []settings.SpatialMapping{{X: "target_x", Y: "target_y", Active: "target_active"}}}
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { t.Error("unchanged report published a live update") },
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) { t.Error("unchanged report triggered automation") },
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) { t.Error("unchanged report stored metrics") },
		OnDeviceStateAccepted:       func(*devices.Device, map[string]interface{}) { t.Error("unchanged report notified accepted state") },
		OnSpatialTargets:            func(*devices.SpatialFrame) { t.Error("unchanged report published spatial targets") },
	}
	service := services.NewDeviceLifetimeService(device, events, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	t.Cleanup(service.Close)

	before := time.Now().Truncate(time.Second)
	service.Update(map[string]interface{}{
		"target_x":      float64(1000),
		"target_y":      float64(2000),
		"target_active": true,
	})
	after := time.Now()

	seen, err := time.Parse(time.RFC3339, device.GetLastSeen())
	if err != nil {
		t.Fatalf("last_seen %q is not RFC3339: %v", device.GetLastSeen(), err)
	}
	if seen.Before(before) || seen.After(after) {
		t.Fatalf("last_seen %s was not refreshed to receipt time", seen)
	}
}

func TestDeviceLifetimeService_UnchangedReportStillRestoresAvailability(t *testing.T) {
	for _, availability := range []devices.AvailabilityType{devices.UnknownAvailability, devices.OfflineAvailability} {
		t.Run(string(availability), func(t *testing.T) {
			state := utils_test.CreateEntity("state", "enum", "OFF")
			device := utils_test.CreateDeviceWithExposes("unchanged-restore-"+string(availability), "Restored sensor", []*devices.Entity{state})
			device.SetAvailability(availability)
			device.SetLastSeen(time.Now().Add(-time.Hour).Format(time.RFC3339))
			cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
			var updates []*devices.UpdatePackage
			service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
				AvailabilityTimeout: time.Hour,
				OnDeviceUpdated:     func(_ *devices.Device, update *devices.UpdatePackage) { updates = append(updates, update) },
			}, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
			t.Cleanup(service.Close)

			service.Update(map[string]interface{}{"state": "OFF"})

			if got := device.GetAvailability(); got != devices.OnlineAvailability {
				t.Fatalf("availability = %q, want online", got)
			}
			if len(updates) != 1 || updates[0].Availability != devices.OnlineAvailability || updates[0].HasData() {
				t.Fatalf("updates = %+v, want one availability-only restoration", updates)
			}
		})
	}
}

func TestDeviceLifetimeService_UpdateWithDebouncer(t *testing.T) {

	device := utils_test.CreateLightDevice("x01234", "testDevice", "brightness", 124.1)
	device.Availability = devices.OnlineAvailability

	var updates, liveUpdates int
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			liveUpdates++
		},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) { updates++ },
	}
	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})
	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	d1.MetricsEnabled = true
	device.Exposes["brightness"].Category = bridge.MeasurementCategory
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"brightness": utils.IntervalFromSeconds(3),
	}
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	testCases := []struct {
		payload      map[string]interface{}
		timestamp    time.Time
		shouldUpdate bool
	}{
		{
			payload:      map[string]interface{}{"brightness": 124.2},
			timestamp:    createTimestamp(11, 05, 10),
			shouldUpdate: true,
		},
		{
			payload:      map[string]interface{}{"brightness": 124.5},
			timestamp:    createTimestamp(11, 05, 11),
			shouldUpdate: false,
		},
		{
			payload:      map[string]interface{}{"brightness": 124.6},
			timestamp:    createTimestamp(11, 05, 14),
			shouldUpdate: true,
		},
		{
			payload:      map[string]interface{}{"brightness": 124.7},
			timestamp:    createTimestamp(11, 05, 17),
			shouldUpdate: true,
		},
		{
			payload:      map[string]interface{}{"brightness": 124.8},
			timestamp:    createTimestamp(11, 05, 18),
			shouldUpdate: false,
		},
		{
			payload:      map[string]interface{}{"brightness": 124.9},
			timestamp:    createTimestamp(11, 05, 19),
			shouldUpdate: false,
		},
	}

	for _, tc := range testCases {
		updates = 0
		liveUpdates = 0
		mockClock.SetMockTime(tc.timestamp)

		service.Update(tc.payload)

		if device.Exposes["brightness"].Data.Value() != tc.payload["brightness"] {
			t.Errorf("Device value not updated (should always be fresh). want %v, got %v", tc.payload["brightness"], device.Exposes["brightness"].Data.Value())
		}

		if liveUpdates != 1 {
			t.Errorf("live updates = %d, want 1", liveUpdates)
		}
		expectedUpdates := 0
		if tc.shouldUpdate {
			expectedUpdates = 1
		}
		if updates != expectedUpdates {
			t.Errorf("at time %v, expected %d updates, got %d", tc.timestamp, expectedUpdates, updates)
		}
	}
}

func TestDeviceLifetimeService_ShouldChangeAvailability_ToOffline(t *testing.T) {
	device := &devices.Device{Id: "testDevice", Availability: devices.OnlineAvailability}
	offline := make(chan *devices.UpdatePackage, 1)
	added := 0
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: 10 * time.Second,
		OnNewDevice: func(d *devices.Device) {
			added++
			if got := d.GetAvailability(); got != devices.OnlineAvailability {
				t.Errorf("seed availability = %v, want online", got)
			}
		},
		OnDeviceAvailabilityChanged: func(p *devices.UpdatePackage) { offline <- p },
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)
	// Seed reads last_seen from its payload; assigning the device field first is
	// ineffective because Seed overwrites it. Keep the real one-second monitor tick.
	service.Seed(map[string]interface{}{
		"last_seen": time.Now().Add(-11 * time.Second).Format(time.RFC3339),
	})
	if added != 1 {
		t.Fatalf("OnNewDevice calls = %d, want 1", added)
	}
	select {
	case p := <-offline:
		if p.Id != device.Id || p.Availability != devices.OfflineAvailability {
			t.Fatalf("offline update = %+v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("availability monitor did not report offline")
	}
	if got := device.GetAvailability(); got != devices.OfflineAvailability {
		t.Errorf("availability = %v, want offline", got)
	}
}

func TestDeviceLifetimeService_MetricsAvailabilityWithMetricsEnabled(t *testing.T) {
	var updatesCount int
	var measurementsCount int

	brightness := utils_test.CreateEntity("brightness", "number", 12.5)
	brightness.Category = bridge.MeasurementCategory
	battery := utils_test.CreateEntity("battery", "number", 80)
	battery.Category = bridge.DiagnosticCategory
	color_temp := utils_test.CreateEntity("color_temp", "number", 156)
	color_temp.Category = bridge.MeasurementCategory
	linkquality := utils_test.CreateEntity("linkquality", "number", 112)
	linkquality.Category = bridge.DiagnosticCategory

	device := utils_test.CreateDeviceWithExposes("x01234", "testDevice", []*devices.Entity{brightness, battery, color_temp, linkquality})
	device.Availability = devices.OnlineAvailability

	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: 30000,

		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			if d != device {
				t.Errorf("OnDeviceUpdated device = %v, want %v", d, device)
			}
			updatesCount++
		},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) {

			_, ok1 := p["brightness"]
			_, ok2 := p["color_temp"]

			if !ok1 && !ok2 {
				t.Errorf("OnDeviceMetricsAvailable metrics = %v, want brightness and/or color_temp", p)
			}
			measurementsCount++
		},
	}

	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	d1.MetricsEnabled = true
	d1.DebounceOverrides["battery"] = utils.IntervalFromMilliseconds(5000)
	d1.DebounceOverrides["linkquality"] = utils.IntervalFromMilliseconds(5000)
	d1.DebounceOverrides["brightness"] = utils.IntervalFromMilliseconds(10)
	d1.DebounceOverrides["color_temp"] = utils.IntervalFromMilliseconds(10)

	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	testCases := []struct {
		payload         map[string]interface{}
		expectedUpdates int
	}{
		{
			payload:         map[string]interface{}{"battery": 34, "brightness": 34.5},
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 23, "brightness": 120},
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 12, "brightness": 120}, // live diagnostic change; no sampled metric
			expectedUpdates: 1,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5}, // 1st debounced and 2nd change
			expectedUpdates: 1,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5, "color_temp": 106.5}, //1 st changed, 2nd debounced and 3rd changed
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5, "color_temp": 12.5, "brightness": 12},
			expectedUpdates: 2,
		},
	}

	for _, tc := range testCases {

		payload := tc.payload

		// Advance time 100ms between test cases so the 10ms brightness/color_temp
		// debounce expires, but the 5s battery/linkquality debounce stays active
		now = now.Add(100 * time.Millisecond)
		mockClock.SetMockTime(now)

		updatesCount = 0
		measurementsCount = 0

		service.Update(payload)

		totalFired := updatesCount + measurementsCount
		if totalFired != tc.expectedUpdates {
			t.Errorf("For payload %v, expected %d updates, got %d", payload, tc.expectedUpdates, totalFired)
		}
	}
}

func TestDeviceLifetimeService_NormalizesBinaryMeasurementValues(t *testing.T) {

	device := utils_test.CreateDoorSensorDevice("x0binary", "door sensor", false)

	var measurements map[string]interface{}
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) {
			measurements = p
		},
	}

	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.MetricsEnabled = true
	app.AddDeviceConfig(cfg)

	repo := mocks.NopSettingsrepo{}
	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, utils.NewRealClock())

	payload := map[string]interface{}{"contact": "open"}
	service.Update(payload)

	if measurements == nil {
		t.Fatalf("expected measurements to be emitted")
	}

	val, ok := measurements["contact"].(bool)
	if !ok {
		t.Fatalf("expected binary measurement to be bool, got %T", measurements["contact"])
	}

	if !val {
		t.Fatalf("expected contact measurement to be true")
	}
}

func TestDeviceLifetimeService_MetricsAvailabilityWithAutomationEnabled(t *testing.T) {
	wg := sync.WaitGroup{}

	brightness := utils_test.CreateEntity("brightness", "number", 12.5)
	brightness.Category = bridge.MeasurementCategory
	battery := utils_test.CreateEntity("battery", "number", 80)
	battery.Category = bridge.DiagnosticCategory
	color_temp := utils_test.CreateEntity("color_temp", "number", 156)
	color_temp.Category = bridge.MeasurementCategory
	linkquality := utils_test.CreateEntity("linkquality", "number", 112)
	linkquality.Category = bridge.DiagnosticCategory

	device := utils_test.CreateDeviceWithExposes("x01234", "testDevice", []*devices.Entity{brightness, battery, color_temp, linkquality})
	device.Availability = devices.OfflineAvailability

	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: 30000,

		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			if d != device {
				t.Errorf("OnDeviceUpdated device = %v, want %v", d, device)
			}
			wg.Done()
		},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) {

			_, ok1 := p["brightness"]
			_, ok2 := p["color_temp"]

			if !ok1 && !ok2 {
				t.Errorf("OnDeviceMetricsAvailable metrics = %v, want brightness and/or color_temp", p)
			}
			wg.Done()
		},
	}

	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	d1.MetricsEnabled = true
	d1.DebounceOverrides["battery"] = utils.IntervalFromMilliseconds(5000)
	d1.DebounceOverrides["linkquality"] = utils.IntervalFromMilliseconds(5000)
	d1.DebounceOverrides["brightness"] = utils.IntervalFromMilliseconds(10)
	d1.DebounceOverrides["color_temp"] = utils.IntervalFromMilliseconds(10)

	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}

	// enable automation for device so we can collect measurement data changes
	deviceQuerier := mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{"x01234": true})
	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	testCases := []struct {
		payload         map[string]interface{}
		expectedUpdates int
	}{
		{
			payload:         map[string]interface{}{"battery": 34, "brightness": 34.5},
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 23, "brightness": 120},
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 12, "brightness": 120}, // live diagnostic change; no sampled metric
			expectedUpdates: 1,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5}, // 1st debounced and 2nd change
			expectedUpdates: 1,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5, "color_temp": 106.5}, //1 st changed, 2nd debounced and 3rd changed
			expectedUpdates: 2,
		},
		{
			payload:         map[string]interface{}{"battery": 34, "linkquality": 12.5, "color_temp": 12.5, "brightness": 12},
			expectedUpdates: 2,
		},
	}

	for _, tc := range testCases {

		payload := tc.payload

		// Advance time 100ms between test cases so the 10ms brightness/color_temp
		// debounce expires, but the 5s battery/linkquality debounce stays active
		now = now.Add(100 * time.Millisecond)
		mockClock.SetMockTime(now)

		if tc.expectedUpdates > 0 {
			wg.Add(tc.expectedUpdates)
		}
		service.Update(payload)

		if tc.expectedUpdates > 0 {
			wg.Wait()
		}
	}
}

func TestOnConfigUpdated_ShouldDisableDevice(t *testing.T) {
	testDeviceDisableTransition(t, false)
}

func TestOnConfigUpdated_ShouldDisableDevice_OnStartUp(t *testing.T) {
	testDeviceDisableTransition(t, true)
}

func testDeviceDisableTransition(t *testing.T, initiallyDisabled bool) {
	t.Helper()
	device := utils_test.CreateDevice("x01234", "testDevice", "brightness", 124.0, 0.0, 255.0)
	device.SetAvailability(devices.OnlineAvailability)
	added, updated := 0, 0
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnNewDevice:         func(*devices.Device) { added++ },
		OnDeviceUpdated:     func(*devices.Device, *devices.UpdatePackage) { updated++ },
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) {
			t.Error("metrics are disabled")
		},
	}
	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.Disabled = initiallyDisabled
	cfg.DebounceOverrides["brightness"] = utils.IntervalFromSeconds(0)
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)
	service.Seed(map[string]interface{}{"brightness": 10.2})
	service.Update(map[string]interface{}{"brightness": 12.5})
	wantAdded, wantUpdated, wantValue := 1, 1, 12.5
	if initiallyDisabled {
		wantAdded, wantUpdated, wantValue = 0, 0, 124.0
	}
	if added != wantAdded || updated != wantUpdated || device.Exposes["brightness"].Data.Value() != wantValue {
		t.Fatalf("before config: added/updated/value = %d/%d/%v, want %d/%d/%v",
			added, updated, device.Exposes["brightness"].Data.Value(), wantAdded, wantUpdated, wantValue)
	}
	changed := settings.NewDeviceConfig(device.Id)
	changed.Disabled = !initiallyDisabled
	service.OnConfigUpdated(changed)
	service.Update(map[string]interface{}{"brightness": 20.5})
	if initiallyDisabled {
		wantUpdated, wantValue = 1, 20.5
	}
	if added != wantAdded || updated != wantUpdated || device.Exposes["brightness"].Data.Value() != wantValue {
		t.Fatalf("after config: added/updated/value = %d/%d/%v, want %d/%d/%v",
			added, updated, device.Exposes["brightness"].Data.Value(), wantAdded, wantUpdated, wantValue)
	}
}

func createTimestamp(hour, minute, second int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), hour, minute, second, 0, now.Location())
}

func TestDeviceLifetimeService_UnchangedValuesNeverConsumeDebounce(t *testing.T) {
	// This test asserts that if the same value is sent repeatedly, it never
	// triggers an update — even after the debounce window has expired.
	// This verifies the ordering: value-check BEFORE debounce.

	updateCount := 0

	device := utils_test.CreateLightDevice("x01234", "testDevice", "brightness", 50.0)
	device.Availability = devices.OnlineAvailability

	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			updateCount++
		},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) {},
	}

	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"brightness": utils.IntervalFromSeconds(5),
	}
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	// Send the same value 50.0 many times, advancing past the debounce window each time
	for i := 0; i < 10; i++ {
		now = now.Add(6 * time.Second) // well past the 5s debounce
		mockClock.SetMockTime(now)
		service.Update(map[string]interface{}{"brightness": 50.0})
	}

	if updateCount != 0 {
		t.Errorf("Expected 0 updates for unchanged values, got %d", updateCount)
	}

	// Now send an actually changed value — it SHOULD trigger an update
	now = now.Add(6 * time.Second)
	mockClock.SetMockTime(now)
	service.Update(map[string]interface{}{"brightness": 75.0})

	if updateCount != 1 {
		t.Errorf("Expected exactly 1 update after real value change, got %d", updateCount)
	}
}

func TestDeviceLifetimeService_NoisyValuesDebouncedCorrectly(t *testing.T) {
	// This test simulates a noisy sensor (like linkquality bouncing between 80 and 81)
	// and asserts that the debouncer correctly throttles even when values change.

	updateCount, liveCount := 0, 0

	brightness := utils_test.CreateEntity("brightness", "number", 80.0)
	brightness.Category = bridge.MeasurementCategory

	device := utils_test.CreateDeviceWithExposes("x01234", "testDevice", []*devices.Entity{brightness})
	device.Availability = devices.OnlineAvailability

	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {
			liveCount++
		},
		OnDeviceMeasurementsUpdated: func(d *devices.Device, p map[string]interface{}) { updateCount++ },
	}

	now := time.Now()
	mockClock := mocks.NewMockClock(func() time.Time {
		return now
	})

	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	d1.MetricsEnabled = true
	d1.DebounceOverrides = map[string]*utils.TimeInterval{
		"brightness": utils.IntervalFromSeconds(60),
	}
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}
	deviceQuerier := mocks.NewMockAutomationDeviceQuerier()

	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	// First update: value changes from 80 -> 81, should go through (first event)
	service.Update(map[string]interface{}{"brightness": 81.0})
	if updateCount != 1 {
		t.Fatalf("Expected 1 update after first change, got %d", updateCount)
	}

	// Noisy updates every 10s with alternating values — all should be debounced
	values := []float64{80.0, 81.0, 80.0, 81.0, 80.0}
	for _, v := range values {
		now = now.Add(10 * time.Second)
		mockClock.SetMockTime(now)
		service.Update(map[string]interface{}{"brightness": v})
	}

	// Only the initial update should have gone through; the rest are debounced
	if updateCount != 1 {
		t.Errorf("Expected 1 total update (noisy values should be debounced), got %d", updateCount)
	}

	if liveCount != 6 {
		t.Errorf("live count = %d, want 6", liveCount)
	}

	// After 60s, the next changed value should go through
	now = now.Add(61 * time.Second)
	mockClock.SetMockTime(now)
	service.Update(map[string]interface{}{"brightness": 82.0})

	if updateCount != 2 {
		t.Errorf("Expected 2 total updates after debounce window expired, got %d", updateCount)
	}
}

func TestDeviceLifetimeService_AutomationTriggersOnChanges(t *testing.T) {
	device := utils_test.CreateDoorSensorDevice("x01234", "testDoor", false)
	device.Availability = devices.OnlineAvailability

	var triggers int
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(d *devices.Device, p *devices.UpdatePackage) {},
		OnDeviceAutomationTriggered: func(d *devices.Device, p map[string]interface{}) {
			triggers++
		},
	}

	app := settings.NewAppConfig()
	d1 := settings.NewDeviceConfig("x01234")
	app.AddDeviceConfig(d1)
	repo := mocks.NopSettingsrepo{}

	// Mock querier: automation is enabled
	deviceQuerier := mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{"x01234": true})
	cache := settings.NewDeviceConfigCache(&repo, app, &sync.RWMutex{})
	mockClock := mocks.NewMockClock(func() time.Time { return time.Now() })

	service := services.NewDeviceLifetimeService(device, events, cache, deviceQuerier, mockClock)

	// Update 1: Should trigger automation
	service.Update(map[string]interface{}{"contact": true})

	// Update 2: Immediately after, should trigger again (no cooldown)
	service.Update(map[string]interface{}{"contact": false})

	// Update 3: Still immediately after, should trigger again
	service.Update(map[string]interface{}{"contact": true})

	if triggers != 3 {
		t.Fatalf("Expected exactly 3 triggers (no cooldown), got %d", triggers)
	}
}

// Characterize the distinct seed/update contracts before extracting their output
// handling: seed supplies the original payload, updates supply changed exposes,
// and automation precedes sampled metrics and live UI even inside a sampling window.
func TestDeviceLifetimeService_SeedAndUpdateOutputSequence(t *testing.T) {
	brightness := utils_test.CreateEntity("brightness", "numeric", 0.0)
	brightness.Category = bridge.MeasurementCategory
	battery := utils_test.CreateEntity("battery", "numeric", 0.0)
	battery.Category = bridge.DiagnosticCategory
	device := utils_test.CreateDeviceWithExposes("baseline", "baseline", []*devices.Entity{brightness, battery})
	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.MetricsEnabled = true
	for _, name := range []string{"brightness", "battery"} {
		cfg.DebounceOverrides[name] = utils.IntervalFromSeconds(10)
	}
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time {
		return time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	})
	type output struct {
		stage string
		data  map[string]interface{}
	}
	var got []output
	record := func(stage string, data map[string]interface{}) {
		got = append(got, output{stage, maps.Clone(data)})
	}
	expectedBrightness := 10.0
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnDeviceAutomationTriggered: func(d *devices.Device, data map[string]interface{}) {
			if value := d.Exposes["brightness"].Data.Value(); value != expectedBrightness {
				t.Errorf("automation read %v, want fresh value %v", value, expectedBrightness)
			}
			record("automation", data)
		},
		OnDeviceMeasurementsUpdated: func(_ *devices.Device, data map[string]interface{}) { record("metrics", data) },
		OnNewDevice:                 func(*devices.Device) { record("added", nil) },
		OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) {
			record("updated", p.Data)
		},
	}
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
	stopLifetimeAfterTest(t, service, device.Id)
	seed := map[string]interface{}{"brightness": 10.0, "battery": 80.0, "unrecognized": "ignored"}
	service.Seed(seed)

	clock.Advance(time.Second)
	expectedBrightness = 11.0
	service.Update(map[string]interface{}{"brightness": 11.0, "battery": 80.0, "unrecognized": "ignored"})
	// Identical state must produce no automation, metrics or UI output.
	service.Update(map[string]interface{}{"brightness": 11.0, "battery": 80.0})
	clock.Advance(10 * time.Second)
	expectedBrightness = 12.0
	service.Update(map[string]interface{}{"brightness": 12.0, "battery": 80.0})

	want := []output{
		{"automation", seed},
		{"metrics", map[string]interface{}{"brightness": 10.0}},
		{"added", nil},
		{"automation", map[string]interface{}{"brightness": 11.0}},
		{"updated", map[string]interface{}{"brightness": 11.0}},
		{"automation", map[string]interface{}{"brightness": 12.0}},
		{"metrics", map[string]interface{}{"brightness": 12.0}},
		{"updated", map[string]interface{}{"brightness": 12.0}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("output sequence:\n got: %#v\nwant: %#v", got, want)
	}
}

// Regression replays for the defects characterized before the live-update repair.
// All devices, clocks and callbacks are synthetic; no MQTT connection is opened.
type liveUpdateReplay struct {
	now        time.Time
	device     *devices.Device
	service    *services.DeviceLifetimeService
	broadcasts []float64
	metrics    []float64
	automation []float64
}

func newLiveUpdateReplay(property string, enabled bool, onAutomation func(*devices.Device, map[string]interface{})) *liveUpdateReplay {
	r := &liveUpdateReplay{now: time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)}
	r.device = devices.NewDevice("investigation-sensor")
	r.device.SetAvailability(devices.OnlineAvailability)
	e := devices.NewEntity(property)
	e.Type, e.Category = bridge.NumericDataType, bridge.MeasurementCategory
	e.Data.SetValue(float64(0))
	r.device.Exposes[property] = e
	app := settings.NewAppConfig()
	// These replays isolate delta filtering/history; interval behavior has separate fake-clock coverage.
	app.Hub.Devices.Defaults.LiveIntervalByCategory = map[string]*utils.TimeInterval{}
	app.Hub.Devices.Defaults.MetricsEnabled = true
	app.Hub.Devices.Defaults.ReportingThresholds = map[string]float64{"illuminance": 5, "target_distance": .1}
	app.Hub.Devices.Defaults.MetricOverrides = map[string]bool{"target_distance": true}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) {
			r.broadcasts = append(r.broadcasts, p.Data[property].(float64))
		},
		OnDeviceMeasurementsUpdated: func(_ *devices.Device, p map[string]interface{}) {
			r.metrics = append(r.metrics, p[property].(float64))
		},
		OnDeviceAutomationTriggered: func(d *devices.Device, p map[string]interface{}) {
			r.automation = append(r.automation, p[property].(float64))
			if onAutomation != nil {
				onAutomation(d, p)
			}
		},
	}
	clock := mocks.NewMockClock(func() time.Time { return r.now })
	r.service = services.NewDeviceLifetimeService(r.device, events, cache,
		mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{r.device.Id: enabled}), clock)
	return r
}

func (r *liveUpdateReplay) report(after time.Duration, property string, value float64) {
	r.now = r.now.Add(after)
	r.service.Update(map[string]interface{}{property: value})
}

func TestLiveNumericEchoBypassesMetricsSampling(t *testing.T) {
	for _, property := range []string{"illuminance", "illuminance_lux", "brightness"} {
		t.Run(property, func(t *testing.T) {
			r := newLiveUpdateReplay(property, true, nil)
			r.report(0, property, 100)
			r.report(2*time.Second, property, 150)
			r.report(2*time.Second, property, 200)
			if got := r.device.Exposes[property].Data.Value(); got != float64(200) {
				t.Fatalf("accepted state = %v, want 200", got)
			}
			if !reflect.DeepEqual(r.broadcasts, []float64{100, 150, 200}) || !reflect.DeepEqual(r.metrics, []float64{100}) {
				t.Fatalf("broadcasts/metrics = %v/%v, want all live values and only first metric", r.broadcasts, r.metrics)
			}
			if !reflect.DeepEqual(r.automation, []float64{100, 150, 200}) {
				t.Fatalf("automation state = %v, want all three fresh values", r.automation)
			}
			r.report(57*time.Second, property, 220) // t=61s, outside the sampling window
			if !reflect.DeepEqual(r.broadcasts, []float64{100, 150, 200, 220}) || !reflect.DeepEqual(r.metrics, []float64{100, 220}) {
				t.Fatalf("broadcasts after waiting = %v", r.broadcasts)
			}
			t.Log("all live reports delivered immediately; metrics retain the 60-second sampling window")
		})
	}
}

func TestLiveFinalValueDeliveredBeforeSilence(t *testing.T) {
	r := newLiveUpdateReplay("illuminance", true, nil)
	r.report(0, "illuminance", 100)
	r.report(time.Second, "illuminance", 200)
	if !reflect.DeepEqual(r.broadcasts, []float64{100, 200}) {
		t.Fatalf("broadcasts = %v; want final live value before any later report", r.broadcasts)
	}
	if got := r.device.Exposes["illuminance"].Data.Value(); got != float64(200) {
		t.Fatalf("accepted final value = %v, want 200", got)
	}
	r.report(2*time.Minute, "illuminance", 200)
	if !reflect.DeepEqual(r.broadcasts, []float64{100, 200}) || !reflect.DeepEqual(r.metrics, []float64{100}) {
		t.Fatalf("unchanged read-only state produced extra output: %v/%v", r.broadcasts, r.metrics)
	}
}

type unmatchedPresenceTrigger struct {
	automations.BaseTrigger
	matches int
}

func (t *unmatchedPresenceTrigger) Process(automations.AutomationContext) error {
	t.matches++
	return nil
}

func TestRoutineDispatchDoesNotSpamDebugLogs(t *testing.T) {
	utils.SetLogLevel("debug")
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})
	var (
		mu         sync.Mutex
		messages   []string
		unexpected []string
	)
	snapshot := func() (captured, wrong []string) {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), messages...), append([]string(nil), unexpected...)
	}
	// The hook broadcasts the structured entry directly (spec 092, PERF-07). This callback
	// runs on the availability goroutine, so it records under the lock instead of touching
	// *testing.T or a bare slice.
	utils.RegisterRemoteLoggerHook(mocks.NewMockRemoteLoggerEmitter(func(_ string, payload interface{}) error {
		entry, ok := payload.(logging.LogMessage)
		mu.Lock()
		defer mu.Unlock()
		if !ok {
			unexpected = append(unexpected, fmt.Sprintf("%T", payload))
			return nil
		}
		messages = append(messages, entry.Message)
		return nil
	}))
	utils.EnableRemoteLoggerHook(true)
	for _, enabled := range []bool{true, false} {
		mu.Lock()
		messages, unexpected = nil, nil
		mu.Unlock()
		// Exercise the hook so the payload contract is checked even when no routine log fires.
		utils.LogDebugf("remote logger probe")
		trigger := &unmatchedPresenceTrigger{BaseTrigger: automations.BaseTrigger{Name: "presence"}}
		automation := automations.NewDevice("investigation-sensor")
		automation.Triggers = automations.TriggerList{trigger}
		r := newLiveUpdateReplay("illuminance", enabled, func(d *devices.Device, p map[string]interface{}) {
			automation.Evaluate(automations.NewDeviceEvent(d, p))
		})
		for i := 1; i <= 100; i++ {
			r.report(1600*time.Millisecond, "illuminance", float64(i))
		}
		needle := "triggering automation for changed exposes"
		if !enabled {
			needle = "automation disabled, skipping"
		}
		captured, wrong := snapshot()
		if len(wrong) != 0 {
			t.Fatalf("remote logger payload types = %v, want logging.LogMessage", wrong)
		}
		count := 0
		for _, message := range captured {
			if strings.Contains(message, needle) || strings.Contains(message, "dispatching changed exposes") {
				count++
			}
		}
		wantDispatches := 0
		if enabled {
			wantDispatches = 100
		}
		if count != 0 || trigger.matches != 0 || len(r.automation) != wantDispatches {
			t.Fatalf("enabled=%v: debug lines=%d, trigger matches=%d; want 0/0", enabled, count, trigger.matches)
		}
		t.Logf("enabled=%v: 100 changed reports, 0 routine debug lines, %d automation dispatches, 0 trigger matches, %d sampled broadcasts", enabled, len(r.automation), len(r.broadcasts))
	}
}

func TestLiveUnchangedWritableReportConfirmsWithoutRetriggering(t *testing.T) {
	for _, mode := range []bridge.ExposeAccessMode{bridge.WriteAccessMode, bridge.ReadWriteAccessMode, bridge.ReadAccessMode, bridge.UnknownAccessMode} {
		t.Run(mode, func(t *testing.T) {
			r := newLiveUpdateReplay("brightness", true, nil)
			r.device.Exposes["brightness"].AccessMode = mode
			r.report(0, "brightness", 100)
			r.report(time.Second, "brightness", 100)
			r.report(time.Second, "brightness", 0)
			want := []float64{100, 0}
			if mode == bridge.WriteAccessMode || mode == bridge.ReadWriteAccessMode {
				want = []float64{100, 100, 0}
			}
			if !reflect.DeepEqual(r.broadcasts, want) || !reflect.DeepEqual(r.automation, []float64{100, 0}) || !reflect.DeepEqual(r.metrics, []float64{100}) {
				t.Fatalf("live/automation/metrics = %v/%v/%v", r.broadcasts, r.automation, r.metrics)
			}
		})
	}
}

func TestSensorObservationsFilterNoiseButPreserveRawAutomationInputs(t *testing.T) {
	r := newLiveUpdateReplay("illuminance", true, func(d *devices.Device, delta map[string]interface{}) {
		if d.Exposes["illuminance"].Data.Value() != delta["illuminance"] {
			t.Fatal("automation read stale state")
		}
	})
	e := r.device.Exposes["illuminance"]
	e.AccessMode, e.Unit = bridge.ReadAccessMode, "lx"
	for _, value := range []float64{163, 165, 168, 169, 170, 173} {
		r.report(time.Second, "illuminance", value)
	}
	if !reflect.DeepEqual(r.broadcasts, []float64{163, 168, 173}) {
		t.Fatalf("observations = %v", r.broadcasts)
	}
	if len(r.automation) != 6 || e.Data.Value() != float64(173) {
		t.Fatal("raw automation evidence lost")
	}
	// The last significant observation was delivered immediately, with no timer or later report.
}

func TestDistanceHistorySupportsOlderDiagnosticMetadata(t *testing.T) {
	r := newLiveUpdateReplay("target_distance", false, nil)
	e := r.device.Exposes["target_distance"]
	e.AccessMode, e.Unit, e.Category = bridge.ReadAccessMode, "m", bridge.DiagnosticCategory
	r.report(0, "target_distance", 2)
	r.report(time.Second, "target_distance", 2.03)
	r.report(301*time.Second, "target_distance", 2.2)
	if !reflect.DeepEqual(r.broadcasts, []float64{2, 2.2}) {
		t.Fatalf("distance observations = %v", r.broadcasts)
	}
	if !reflect.DeepEqual(r.metrics, []float64{2, 2.2}) {
		t.Fatalf("distance metrics = %v", r.metrics)
	}
}

type selectiveAutomationQueries struct{ selected int }

func (q *selectiveAutomationQueries) IsAutomationEnabled(string) bool { return true }
func (q *selectiveAutomationQueries) ShouldEvaluateDevice(_ string, changes map[string]interface{}) bool {
	q.selected++
	_, relevant := changes["presence"]
	return relevant
}

func TestUnrelatedTelemetryNeverDispatchesAutomation(t *testing.T) {
	device := devices.NewDevice("sensor")
	device.SetAvailability(devices.OnlineAvailability)
	for _, property := range []string{"linkquality", "presence"} {
		e := devices.NewEntity(property)
		e.AccessMode = bridge.ReadAccessMode
		e.Type = bridge.NumericDataType
		e.Data.SetValue(float64(134))
		device.Exposes[property] = e
	}
	device.Exposes["presence"].Type = bridge.BinaryDataType
	device.Exposes["presence"].Data.SetValue(false)
	radar := devices.NewEntity("radar_sensitivity")
	radar.Type, radar.AccessMode, radar.Category = bridge.NumericDataType, bridge.ReadWriteAccessMode, bridge.ConfigCategory
	radar.Data.SetValue(float64(6))
	device.Exposes[radar.Name] = radar
	queries := &selectiveAutomationQueries{}
	dispatched, broadcast := 0, 0
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { broadcast++ },
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) { dispatched++ },
	}
	app := settings.NewAppConfig()
	app.Hub.Devices.Defaults.ReportingThresholds = map[string]float64{"linkquality": 10}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache, queries, utils.NewRealClock())
	for i := 0; i < 10_000; i++ {
		service.Update(map[string]interface{}{"linkquality": float64(134 + (i%2)*4), "radar_sensitivity": float64(6)})
	}
	if dispatched != 0 || broadcast != 0 {
		t.Fatalf("noise dispatch/broadcast = %d/%d", dispatched, broadcast)
	}
	service.Update(map[string]interface{}{"presence": true, "linkquality": float64(136)})
	if dispatched != 1 || broadcast != 1 || device.Exposes["linkquality"].Data.Value() != float64(136) {
		t.Fatal("mixed payload lost relevant input/raw state")
	}
}

func TestWritableEchoNeedsAnUnexpiredCommandInterest(t *testing.T) {
	r := newLiveUpdateReplay("radar_sensitivity", true, nil)
	e := r.device.Exposes["radar_sensitivity"]
	e.AccessMode, e.Category = bridge.ReadWriteAccessMode, bridge.ConfigCategory
	r.report(0, "radar_sensitivity", 100)
	r.report(time.Second, "radar_sensitivity", 100) // Unsolicited cached echo is noise.
	e.Data.ExpectReportUntil(r.now.Add(5 * time.Second))
	r.report(time.Second, "radar_sensitivity", 100) // Actual requested same-value report.
	r.report(time.Second, "radar_sensitivity", 100) // Interest is consumed exactly once.
	e.Data.ExpectReportUntil(r.now.Add(time.Second))
	r.report(2*time.Second, "radar_sensitivity", 100) // Expired interest cannot force output.
	if !reflect.DeepEqual(r.broadcasts, []float64{100, 100}) {
		t.Fatalf("echo observations = %v", r.broadcasts)
	}
	if !reflect.DeepEqual(r.automation, []float64{100}) {
		t.Fatalf("echo triggered automation: %v", r.automation)
	}
}

func TestDiagnosticLiveIntervalPreservesRawAutomationAndCancelsOnDisable(t *testing.T) {
	device := devices.NewDevice("diagnostic-live")
	device.SetAvailable(true)
	expose := devices.NewEntity("new_diagnostic")
	expose.Type, expose.AccessMode, expose.Category = bridge.NumericDataType, bridge.ReadAccessMode, bridge.DiagnosticCategory
	expose.Data.SetValue(float64(100))
	device.Exposes[expose.Name] = expose
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC) })
	published, evaluated := 0, 0
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(*devices.Device, *devices.UpdatePackage) { published++ },
		OnDeviceAutomationTriggered: func(_ *devices.Device, delta map[string]interface{}) {
			evaluated++
			if expose.Data.Value() != delta[expose.Name] {
				t.Fatal("automation saw stale raw value")
			}
		},
	}
	service := services.NewDeviceLifetimeService(device, events, cache, mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
	service.Update(map[string]interface{}{expose.Name: float64(101)})
	clock.Advance(time.Second)
	service.Update(map[string]interface{}{expose.Name: float64(102)})
	if evaluated != 2 || published != 0 {
		t.Fatalf("raw/live separation failed: %d/%d", evaluated, published)
	}
	clock.Advance(29 * time.Second)
	if published != 1 {
		t.Fatal("latest diagnostic did not flush")
	}
	service.Update(map[string]interface{}{expose.Name: float64(103)})
	disabled := settings.NewDeviceConfig(device.Id)
	disabled.Disabled = true
	service.OnConfigUpdated(disabled)
	clock.Advance(time.Minute)
	if published != 1 {
		t.Fatal("disabled device flushed queued data")
	}
}

func TestLifetimeCloseRetiresPendingUpdatesAndConfiguration(t *testing.T) {
	device := devices.NewDevice("retired-lifetime")
	device.SetAvailable(true)
	expose := devices.NewEntity("reading")
	expose.Type, expose.AccessMode, expose.Category = bridge.NumericDataType, bridge.ReadAccessMode, bridge.DiagnosticCategory
	expose.Data.SetValue(float64(100))
	device.Exposes[expose.Name] = expose
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC) })
	ctx := newTrackedShutdownContext(t)
	seeds, updates := 0, 0
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		AvailabilityTimeout:         time.Hour,
		OnNewDevice:                 func(*devices.Device) { seeds++ },
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { updates++ },
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { t.Error("retired lifetime reported availability") },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock, ctx)
	t.Cleanup(service.Close)
	service.Seed(map[string]interface{}{"reading": float64(100)})
	service.Update(map[string]interface{}{"reading": float64(101)})
	service.Close()
	service.Close()
	if ctx.active.Load() != 0 {
		t.Fatal("closed lifetime retained its parent registration")
	}
	service.OnConfigUpdated(settings.NewDeviceConfig(device.Id))
	service.Update(map[string]interface{}{"reading": float64(102)})
	service.Seed(map[string]interface{}{"reading": float64(103)})
	clock.Advance(time.Minute)
	if seeds != 1 || updates != 0 || expose.Data.Value() != float64(101) {
		t.Fatalf("retired lifetime accepted work: seeds=%d updates=%d value=%v", seeds, updates, expose.Data.Value())
	}
}

func TestLifetimeRetirementKeepsPendingReadingOnFailure(t *testing.T) {
	device := devices.NewDevice("retirement-failure")
	device.SetAvailable(true)
	e := devices.NewEntity("reading")
	e.Type, e.AccessMode, e.Category = bridge.NumericDataType, bridge.ReadAccessMode, bridge.DiagnosticCategory
	e.Data.SetValue(float64(100))
	device.Exposes[e.Name] = e
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC) })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	ctx := newTrackedShutdownContext(t)
	published := []any{}
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) { published = append(published, p.Data[e.Name]) }}, cache, mocks.NewMockAutomationDeviceQuerier(), clock, ctx)
	t.Cleanup(service.Close)
	service.Update(map[string]interface{}{e.Name: float64(101)})
	failure := errors.New("storage unavailable")
	if err := service.Retire(func() error { return failure }); !errors.Is(err, failure) {
		t.Fatal("lost deletion error", err)
	}
	clock.Advance(30 * time.Second)
	if !reflect.DeepEqual(published, []any{float64(101)}) || ctx.active.Load() != 1 {
		t.Fatal("failed retirement cancelled pending publication")
	}
	service.Update(map[string]interface{}{e.Name: float64(102)})
	deleted := false
	if err := service.Retire(func() error { deleted = true; return nil }); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	if !deleted || len(published) != 1 || ctx.active.Load() != 0 {
		t.Fatal("successful retirement left pending work")
	}
}

func TestSpatialFramesFollowAcceptedState(t *testing.T) {
	device := devices.NewDevice("spatial-frames")
	device.SetAvailability(devices.OnlineAvailability)
	for _, entity := range []*devices.Entity{
		spatialTestEntity("target_x", bridge.NumericDataType, "mm", float64(1000)),
		spatialTestEntity("target_y", bridge.NumericDataType, "mm", float64(2000)),
		spatialTestEntity("target_active", bridge.BinaryDataType, "", true),
	} {
		device.Exposes[entity.Name] = entity
	}
	app := settings.NewAppConfig()
	config := settings.NewDeviceConfig(device.Id)
	config.Spatial = &settings.SpatialConfig{Scale: 6000, Mappings: []settings.SpatialMapping{{X: "target_x", Y: "target_y", Active: "target_active"}}}
	app.AddDeviceConfig(config)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC) })
	var frames []*devices.SpatialFrame
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnNewDevice:      func(*devices.Device) {},
		OnSpatialTargets: func(frame *devices.SpatialFrame) { frames = append(frames, frame) },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(service.Close)

	service.Seed(map[string]interface{}{"target_x": float64(1000), "target_y": float64(2000), "target_active": true})
	if len(frames) != 1 {
		t.Fatalf("seed frames = %d, want 1", len(frames))
	}
	seeded := frames[0]
	if seeded.Id != device.Id || len(seeded.Targets) != 1 {
		t.Fatalf("seed frame = %+v", seeded)
	}
	if target := seeded.Targets[0]; target.ID != 1 || !target.Active || target.X == nil || target.X.Value != 1000 || target.Y == nil || target.Y.Value != 2000 {
		t.Fatalf("seed target = %+v", seeded.Targets[0])
	}

	// A change inside the interval is deferred, not dropped.
	service.Update(map[string]interface{}{"target_x": float64(1100)})
	if len(frames) != 1 {
		t.Fatalf("emitted inside the interval: %d", len(frames))
	}
	clock.Advance(100 * time.Millisecond)
	if len(frames) != 2 || frames[1].Targets[0].X.Value != 1100 {
		t.Fatalf("trailing flush = %+v", frames)
	}

	// Unchanged content stays silent, however long the device keeps reporting.
	service.Update(map[string]interface{}{"target_x": float64(1100)})
	clock.Advance(time.Second)
	service.Update(map[string]interface{}{"target_x": float64(1100)})
	if len(frames) != 2 {
		t.Fatalf("identical reports produced frames: %d", len(frames))
	}

	// A cleared slot reports the flag without coordinates.
	service.Update(map[string]interface{}{"target_active": false})
	clock.Advance(100 * time.Millisecond)
	cleared := frames[len(frames)-1].Targets[0]
	if cleared.Active || cleared.X != nil || cleared.Y != nil {
		t.Fatalf("cleared slot = %+v", cleared)
	}
}

func TestSpatialFramesRequireSavedMapping(t *testing.T) {
	device := devices.NewDevice("spatial-unmapped")
	device.SetAvailability(devices.OnlineAvailability)
	for _, entity := range []*devices.Entity{
		spatialTestEntity("target_x", bridge.NumericDataType, "mm", float64(1000)),
		spatialTestEntity("target_y", bridge.NumericDataType, "mm", float64(2000)),
		spatialTestEntity("target_active", bridge.BinaryDataType, "", true),
	} {
		device.Exposes[entity.Name] = entity
	}
	app := settings.NewAppConfig()
	app.AddDeviceConfig(settings.NewDeviceConfig(device.Id))
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC) })
	frames := 0
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnNewDevice:      func(*devices.Device) {},
		OnSpatialTargets: func(*devices.SpatialFrame) { frames++ },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(service.Close)

	service.Seed(map[string]interface{}{"target_x": float64(1000)})
	service.Update(map[string]interface{}{"target_x": float64(1200)})
	clock.Advance(time.Second)
	if frames != 0 {
		t.Fatalf("frames without a mapping = %d", frames)
	}
}

func TestSpatialFramesStopWhenDeviceGoesOffline(t *testing.T) {
	device := devices.NewDevice("spatial-offline")
	device.SetAvailability(devices.OnlineAvailability)
	for _, entity := range []*devices.Entity{
		spatialTestEntity("target_x", bridge.NumericDataType, "mm", float64(1000)),
		spatialTestEntity("target_y", bridge.NumericDataType, "mm", float64(2000)),
		spatialTestEntity("target_active", bridge.BinaryDataType, "", true),
	} {
		device.Exposes[entity.Name] = entity
	}
	app := settings.NewAppConfig()
	config := settings.NewDeviceConfig(device.Id)
	config.Spatial = &settings.SpatialConfig{Scale: 6000, Mappings: []settings.SpatialMapping{{X: "target_x", Y: "target_y", Active: "target_active"}}}
	app.AddDeviceConfig(config)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC) })
	var frames []*devices.SpatialFrame
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnNewDevice:      func(*devices.Device) {},
		OnSpatialTargets: func(frame *devices.SpatialFrame) { frames = append(frames, frame) },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(service.Close)

	service.Update(map[string]interface{}{"target_x": float64(1000)})
	service.Update(map[string]interface{}{"target_x": float64(1400)})
	service.ProviderOffline()
	clock.Advance(time.Second)
	if len(frames) != 1 {
		t.Fatalf("offline discard flushed pending work: %d", len(frames))
	}

	// A device that reports again is online again and must be visible immediately.
	service.Update(map[string]interface{}{"target_x": float64(1500)})
	if len(frames) != 2 || frames[1].Targets[0].X.Value != 1500 {
		t.Fatalf("revived frame = %+v", frames)
	}
}

func TestLifetimeRetirementFencesDelayedSnapshotWrite(t *testing.T) {
	device := devices.NewDevice("retirement-fence")
	device.SetAvailable(true)
	e := devices.NewEntity("reading")
	e.Type, e.AccessMode, e.Category = bridge.NumericDataType, bridge.ReadAccessMode, bridge.DiagnosticCategory
	e.Data.SetValue(float64(100))
	device.Exposes[e.Name] = e
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC) })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var order []string
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{OnDeviceUpdated: func(*devices.Device, *devices.UpdatePackage) {
		close(entered)
		<-release
		mu.Lock()
		order = append(order, "snapshot write")
		mu.Unlock()
	}}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	defer func() { once.Do(func() { close(release) }); service.Close() }()
	service.Update(map[string]interface{}{e.Name: float64(101)})
	flushed := make(chan struct{})
	go func() { clock.Advance(30 * time.Second); close(flushed) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("delayed output did not start")
	}
	attempted, retired := make(chan struct{}), make(chan error, 1)
	go func() {
		close(attempted)
		retired <- service.Retire(func() error { mu.Lock(); order = append(order, "delete"); mu.Unlock(); return nil })
	}()
	<-attempted
	once.Do(func() { close(release) })
	select {
	case err := <-retired:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retirement blocked")
	}
	select {
	case <-flushed:
	case <-time.After(5 * time.Second):
		t.Fatal("publication blocked")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(order, []string{"snapshot write", "delete"}) {
		t.Fatalf("deletion raced snapshot persistence: %v", order)
	}
}

func TestLifetimeConcurrentCloseCannotRestartMonitoring(t *testing.T) {
	device := devices.NewDevice("retirement-config")
	device.SetAvailable(true)
	clock := mocks.NewMockClock(func() time.Time { return time.Now() })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	ctx := newTrackedShutdownContext(t)
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{AvailabilityTimeout: time.Hour}, cache, mocks.NewMockAutomationDeviceQuerier(), clock, ctx)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 100; j++ {
				cfg := settings.NewDeviceConfig(device.Id)
				cfg.Disabled = j%2 == 0
				service.OnConfigUpdated(cfg)
			}
		}()
	}
	service.Close()
	workers.Wait()
	service.Close()
	if ctx.active.Load() != 0 {
		t.Fatal("retirement retained context while configuration changed")
	}
}

func TestLifetimeHubCancellationRejectsNewReports(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	device := devices.NewDevice("hub-cancelled-lifetime")
	device.SetAvailable(true)
	expose := devices.NewEntity("temperature")
	expose.Type, expose.AccessMode = bridge.NumericDataType, bridge.ReadAccessMode
	expose.Data.SetValue(float64(20))
	device.Exposes[expose.Name] = expose
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Now() })
	updates := 0
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		AvailabilityTimeout:         time.Hour,
		OnNewDevice:                 func(*devices.Device) {},
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { updates++ },
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { t.Error("cancelled hub emitted availability") },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock, ctx)
	service.Seed(map[string]interface{}{expose.Name: float64(20)})
	cancel()
	service.OnConfigUpdated(settings.NewDeviceConfig(device.Id))
	service.Update(map[string]interface{}{expose.Name: float64(21)})
	service.Close() // Join cancellation/monitor cleanup before the assertion and test exit.
	if updates != 0 || expose.Data.Value() != float64(20) {
		t.Fatal("hub cancellation did not retire input handling")
	}
}

func TestTargetDistanceMeasurementReportsEveryChange(t *testing.T) {
	for _, filtered := range []bool{false, true} {
		t.Run(fmt.Sprintf("explicitFilter=%v", filtered), func(t *testing.T) {
			entity, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
				Property: "target_distance", Type: bridge.NumericDataType,
				Access: devices.StateBridgeAccessMode, Category: bridge.DiagnosticCategory, Unit: "m",
			}, float64(0))
			if err != nil {
				t.Fatal(err)
			}
			device := devices.NewDevice("distance-sensor")
			device.Exposes[entity.Name] = entity
			device.SetAvailability(devices.OnlineAvailability)
			app := settings.NewAppConfig()
			if filtered {
				cfg := settings.NewDeviceConfig(device.Id)
				cfg.ReportingThresholds = map[string]float64{entity.Name: .1}
				app.AddDeviceConfig(cfg)
			}
			cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
			clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC) })
			var live, automation []float64
			events := &devices.DeviceRequestEvents{
				OnDeviceUpdated: func(_ *devices.Device, update *devices.UpdatePackage) {
					live = append(live, update.Data[entity.Name].(float64))
				},
				OnDeviceAutomationTriggered: func(d *devices.Device, delta map[string]interface{}) {
					value := delta[entity.Name].(float64)
					if d.Exposes[entity.Name].Data.Value() != value {
						t.Error("automation read stale state")
					}
					automation = append(automation, value)
				},
			}
			service := services.NewDeviceLifetimeService(device, events, cache,
				mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
			t.Cleanup(service.Close)
			values := []float64{1.71, 1.72, 1.69}
			for _, value := range values {
				service.Update(map[string]interface{}{entity.Name: value})
				// Assert before advancing time: there must be no implicit delay.
				if !filtered && (len(live) == 0 || live[len(live)-1] != value) {
					t.Fatal("measurement was delayed")
				}
				clock.Advance(time.Second)
			}
			service.Update(map[string]interface{}{entity.Name: 1.69})
			wantLive := values
			if filtered {
				wantLive = values[:1]
			}
			if !reflect.DeepEqual(live, wantLive) || !reflect.DeepEqual(automation, values) {
				t.Fatalf("live/automation = %v/%v; want %v/%v", live, automation, wantLive, values)
			}
		})
	}
}

func TestDeviceMeasurementCategoryDelaysOnlyLiveOutput(t *testing.T) {
	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig("custom")
	cfg.LiveIntervalByCategory = map[string]*utils.TimeInterval{bridge.MeasurementCategory: utils.IntervalFromSeconds(5)}
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	for _, id := range []string{"custom", "inherited"} {
		t.Run(id, func(t *testing.T) {
			device := devices.NewDevice(id)
			device.SetAvailability(devices.OnlineAvailability)
			entity := devices.NewEntity("target_distance")
			entity.Category, entity.Type, entity.AccessMode = bridge.MeasurementCategory, bridge.NumericDataType, bridge.ReadAccessMode
			entity.Data.SetValue(float64(0))
			device.Exposes[entity.Name] = entity
			clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC) })
			var live, automation []float64
			events := &devices.DeviceRequestEvents{
				OnDeviceUpdated: func(_ *devices.Device, update *devices.UpdatePackage) {
					live = append(live, update.Data[entity.Name].(float64))
				},
				OnDeviceAutomationTriggered: func(d *devices.Device, delta map[string]interface{}) {
					value := delta[entity.Name].(float64)
					if d.Exposes[entity.Name].Data.Value() != value {
						t.Fatal("stale automation read")
					}
					automation = append(automation, value)
				},
			}
			service := services.NewDeviceLifetimeService(device, events, cache, mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{id: true}), clock)
			t.Cleanup(service.Close)
			for _, value := range []float64{1, 2} {
				service.Update(map[string]interface{}{entity.Name: value})
			}
			if !reflect.DeepEqual(automation, []float64{1, 2}) {
				t.Fatalf("automation delayed: %v", automation)
			}
			if id == "custom" {
				if len(live) != 0 {
					t.Fatalf("category interval ignored: %v", live)
				}
				clock.Advance(5 * time.Second)
				if !reflect.DeepEqual(live, []float64{2}) {
					t.Fatalf("latest reading not flushed: %v", live)
				}
			} else if !reflect.DeepEqual(live, []float64{1, 2}) {
				t.Fatalf("another device was throttled: %v", live)
			}
		})
	}
}

func TestQuietProviderAvailabilityBelongsToSession(t *testing.T) {
	device := devices.NewDevice("quiet-provider")
	device.Provider = "esphome"
	app := settings.NewAppConfig()
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	offline := make(chan struct{}, 1)
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Millisecond,
		OnNewDevice:         func(*devices.Device) {},
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) {
			select {
			case offline <- struct{}{}:
			default:
			}
		},
	}, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock(), context.Background())
	defer service.Close()
	service.Seed(map[string]interface{}{})
	device.SetLastSeen(time.Now().Add(-48 * time.Hour).Format(time.RFC3339))
	// The existing monitor uses a real one-second ticker; cross that boundary without
	// manufacturing reports. Provider availability must remain owned by the session.
	select {
	case <-offline:
		t.Fatal("quiet connected provider marked offline")
	case <-time.After(1200 * time.Millisecond):
	}
	if !device.IsAvailable() {
		t.Fatal("provider availability expired")
	}
	service.ProviderOffline()
	if device.IsAvailable() {
		t.Fatal("session disconnect did not mark provider offline")
	}
}

func TestApplyDeviceAvailabilityOnlineIsLivenessOnly(t *testing.T) {
	state := utils_test.CreateEntity("state", "enum", "OFF")
	device := utils_test.CreateDeviceWithExposes("bridge-online", "Door sensor", []*devices.Entity{state})
	device.SetAvailability(devices.OfflineAvailability)
	device.SetLastSeen("2026-12-19T20:00:00Z")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	var updates []*devices.UpdatePackage
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnNewDevice:                 func(*devices.Device) { t.Error("availability created a new-device event") },
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { t.Error("availability entered the state-update path") },
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) { t.Error("availability triggered automation") },
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) { t.Error("availability stored metrics") },
		OnSpatialTargets:            func(*devices.SpatialFrame) { t.Error("availability emitted spatial targets") },
		OnDeviceAvailabilityChanged: func(p *devices.UpdatePackage) { updates = append(updates, p) },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(service.Close)

	if !service.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("online availability did not emit an availability snapshot")
	}
	if got := device.GetAvailability(); got != devices.OnlineAvailability {
		t.Fatalf("availability = %q, want online", got)
	}
	wantSeen := now.Format(time.RFC3339)
	if got := device.GetLastSeen(); got != wantSeen {
		t.Fatalf("last_seen = %q, want %q", got, wantSeen)
	}
	if got := device.Exposes["state"].Data.Value(); got != "OFF" {
		t.Fatalf("state expose = %v, availability payload must not alter exposes", got)
	}
	if len(updates) != 1 {
		t.Fatalf("availability updates = %d, want 1", len(updates))
	}
	update := updates[0]
	if update.Id != device.Id || update.Availability != devices.OnlineAvailability || update.LastSeen != wantSeen || len(update.Data) != 0 {
		t.Fatalf("availability snapshot = %+v", update)
	}

	// A repeated online report is a heartbeat: refresh last_seen and emit again.
	now = now.Add(45 * time.Second)
	if !service.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("online heartbeat did not emit an availability snapshot")
	}
	wantSeen = now.Format(time.RFC3339)
	if got := device.GetLastSeen(); got != wantSeen {
		t.Fatalf("heartbeat last_seen = %q, want %q", got, wantSeen)
	}
	if len(updates) != 2 || updates[1].LastSeen != wantSeen {
		t.Fatalf("heartbeat snapshots = %+v", updates)
	}
	if got := device.Exposes["state"].Data.Value(); got != "OFF" {
		t.Fatalf("heartbeat changed state expose to %v", got)
	}
}

func TestApplyDeviceAvailabilityOfflinePreservesStateAndLastSeen(t *testing.T) {
	state := utils_test.CreateEntity("state", "enum", "ON")
	device := utils_test.CreateDeviceWithExposes("bridge-offline", "Door sensor", []*devices.Entity{state})
	device.SetAvailability(devices.OnlineAvailability)
	oldSeen := "2026-12-19T20:00:00Z"
	device.SetLastSeen(oldSeen)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	var updates []*devices.UpdatePackage
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnDeviceUpdated:             func(*devices.Device, *devices.UpdatePackage) { t.Error("offline entered the state-update path") },
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) { t.Error("offline triggered automation") },
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) { t.Error("offline stored metrics") },
		OnDeviceAvailabilityChanged: func(p *devices.UpdatePackage) { updates = append(updates, p) },
	}, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(service.Close)

	if !service.ApplyDeviceAvailability(devices.OfflineAvailability) {
		t.Fatal("offline availability did not emit an availability snapshot")
	}
	if got := device.GetAvailability(); got != devices.OfflineAvailability {
		t.Fatalf("availability = %q, want offline", got)
	}
	if got := device.GetLastSeen(); got != oldSeen {
		t.Fatalf("last_seen = %q, offline must preserve %q", got, oldSeen)
	}
	if got := device.Exposes["state"].Data.Value(); got != "ON" {
		t.Fatalf("state expose = %v, offline must preserve ON", got)
	}
	if len(updates) != 1 {
		t.Fatalf("availability updates = %d, want 1", len(updates))
	}
	if update := updates[0]; update.Availability != devices.OfflineAvailability || update.LastSeen != oldSeen || len(update.Data) != 0 {
		t.Fatalf("offline snapshot = %+v", update)
	}

	// Duplicate offline is idempotent and emits no extra snapshot.
	if service.ApplyDeviceAvailability(devices.OfflineAvailability) {
		t.Fatal("duplicate offline emitted an availability snapshot")
	}
	if len(updates) != 1 {
		t.Fatalf("duplicate offline updates = %d, want 1", len(updates))
	}

	// Online again refreshes last_seen and resumes updates.
	now = now.Add(time.Minute)
	if !service.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("online after offline did not emit an availability snapshot")
	}
	if got := device.GetLastSeen(); got != now.Format(time.RFC3339) {
		t.Fatalf("revived last_seen = %q, want %q", got, now.Format(time.RFC3339))
	}
	if len(updates) != 2 {
		t.Fatalf("updates after revival = %d, want 2", len(updates))
	}
}

func TestApplyDeviceAvailabilityIgnoresDisabledProviderAndUnknownStates(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	app := settings.NewAppConfig()
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})

	events := &devices.DeviceRequestEvents{
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { t.Error("ignored availability emitted a snapshot") },
	}
	provider := utils_test.CreateDeviceWithExposes("bridge-provider", "Provider", []*devices.Entity{utils_test.CreateEntity("state", "enum", "OFF")})
	provider.Provider = "esphome"
	providerService := services.NewDeviceLifetimeService(provider, events, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(providerService.Close)
	if providerService.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("provider device accepted bridge availability")
	}

	disabled := utils_test.CreateDeviceWithExposes("bridge-disabled", "Disabled", []*devices.Entity{utils_test.CreateEntity("state", "enum", "OFF")})
	disabledCfg := settings.NewDeviceConfig(disabled.Id)
	disabledCfg.Disabled = true
	app.AddDeviceConfig(disabledCfg)
	disabledService := services.NewDeviceLifetimeService(disabled, events, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(disabledService.Close)
	if disabledService.ApplyDeviceAvailability(devices.OfflineAvailability) {
		t.Fatal("disabled device accepted bridge availability")
	}

	unknown := utils_test.CreateDeviceWithExposes("bridge-unknown-state", "Unknown state", []*devices.Entity{utils_test.CreateEntity("state", "enum", "OFF")})
	unknownService := services.NewDeviceLifetimeService(unknown, events, cache, mocks.NewMockAutomationDeviceQuerier(), clock)
	t.Cleanup(unknownService.Close)
	if unknownService.ApplyDeviceAvailability(devices.UnknownAvailability) {
		t.Fatal("unknown availability state emitted a snapshot")
	}
	if got := unknown.GetLastSeen(); got == now.Format(time.RFC3339) {
		t.Fatal("rejected availability state refreshed last_seen")
	}
}

func TestBrokerManagedAvailabilitySuspendsLocalTimeout(t *testing.T) {
	device := utils_test.CreateDeviceWithExposes("bridge-managed", "Managed", []*devices.Entity{utils_test.CreateEntity("state", "enum", "OFF")})
	device.SetAvailability(devices.OnlineAvailability)
	old := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	device.SetLastSeen(old)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: 10 * time.Millisecond,
		OnNewDevice:         func(*devices.Device) {},
	}
	callbacks := make(chan devices.AvailabilityType, 8)
	events.OnDeviceAvailabilityChanged = func(p *devices.UpdatePackage) { callbacks <- p.Availability }
	service := services.NewDeviceLifetimeService(device, events, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	t.Cleanup(service.Close)

	// Start the unmanaged lifetime and local timeout worker first, then hand liveness to
	// the bridge; the stopped worker must not mark the device offline afterwards.
	service.Seed(map[string]interface{}{"last_seen": old})
	select {
	case got := <-callbacks:
		t.Fatalf("unexpected availability callback before broker report: %q", got)
	default:
	}
	if !service.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("bridge online did not emit an availability snapshot")
	}
	if got := <-callbacks; got != devices.OnlineAvailability {
		t.Fatalf("first callback = %q, want online", got)
	}
	device.SetLastSeen(old) // Even with a stale timestamp the bridge now owns timeout.
	select {
	case got := <-callbacks:
		t.Fatalf("broker-managed device was expired locally: %q", got)
	case <-time.After(1200 * time.Millisecond):
	}
	if !device.IsAvailable() {
		t.Fatal("broker-managed device is no longer online")
	}
}

func TestUpdateRestoresUnknownAvailabilityAndMissingLastSeen(t *testing.T) {
	state := utils_test.CreateEntity("state", "enum", "OFF")
	device := utils_test.CreateDeviceWithExposes("restored-online", "Restored sensor", []*devices.Entity{state})
	device.SetAvailability(devices.UnknownAvailability)
	device.SetLastSeen("2026-12-19T20:00:00Z")
	before := time.Now().Add(-time.Second)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	var updates []*devices.UpdatePackage
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		AvailabilityTimeout:         time.Hour,
		OnDeviceUpdated:             func(_ *devices.Device, p *devices.UpdatePackage) { updates = append(updates, p) },
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) {},
	}, cache, mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	t.Cleanup(service.Close)

	service.Update(map[string]interface{}{"state": "ON"})

	if got := device.GetAvailability(); got != devices.OnlineAvailability {
		t.Fatalf("availability after report = %q, want online", got)
	}
	if len(updates) != 1 {
		t.Fatalf("updates = %d, want 1", len(updates))
	}
	if updates[0].Availability != devices.OnlineAvailability {
		t.Fatalf("update availability = %q, want online", updates[0].Availability)
	}
	if updates[0].Data["state"] != "ON" {
		t.Fatalf("update state = %v, want ON", updates[0].Data["state"])
	}
	seen, err := time.Parse(time.RFC3339, device.GetLastSeen())
	if err != nil {
		t.Fatalf("last_seen %q is not RFC3339: %v", device.GetLastSeen(), err)
	}
	if seen.Before(before) || seen.After(time.Now()) {
		t.Fatalf("last_seen %v was not refreshed to receipt time", seen)
	}
}

func TestAvailabilityBeforeFirstStateAllowsNormalUpdateAndAutomation(t *testing.T) {
	state := utils_test.CreateEntity("state", "enum", "OFF")
	device := utils_test.CreateDeviceWithExposes("bridge-prestate", "Prestate", []*devices.Entity{state})
	device.SetAvailability(devices.OfflineAvailability)
	device.SetLastSeen("")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	var availabilityUpdates int
	var liveUpdates int
	var automations []map[string]interface{}
	service := services.NewDeviceLifetimeService(device, &devices.DeviceRequestEvents{
		OnNewDevice:                 func(*devices.Device) { t.Error("availability before state emitted new-device") },
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { availabilityUpdates++ },
		OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) {
			liveUpdates++
			if p.Data["state"] != "ON" {
				t.Errorf("live data = %v", p.Data)
			}
		},
		OnDeviceAutomationTriggered: func(_ *devices.Device, delta map[string]interface{}) { automations = append(automations, delta) },
	}, cache, mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
	t.Cleanup(service.Close)

	if !service.ApplyDeviceAvailability(devices.OnlineAvailability) {
		t.Fatal("pre-state online availability did not emit a snapshot")
	}
	if availabilityUpdates != 1 || liveUpdates != 0 || len(automations) != 0 {
		t.Fatalf("availability callbacks = availability:%d live:%d automations:%d, want 1/0/0", availabilityUpdates, liveUpdates, len(automations))
	}
	if device.Exposes["state"].Data.Value() != "OFF" {
		t.Fatal("availability mutated pre-state expose value")
	}

	reportSeen := now.Add(2 * time.Minute).Format(time.RFC3339)
	service.Update(map[string]interface{}{"state": "ON", "last_seen": reportSeen})
	if device.Exposes["state"].Data.Value() != "ON" {
		t.Fatal("normal state update after availability was lost")
	}
	if liveUpdates != 1 || len(automations) != 1 || automations[0]["state"] != "ON" {
		t.Fatalf("state update callbacks = live:%d automations:%v, want normal update + one automation", liveUpdates, automations)
	}
	if got := device.GetLastSeen(); got != reportSeen {
		t.Fatalf("state report last_seen = %q, want %q", got, reportSeen)
	}
	if got := device.GetAvailability(); got != devices.OnlineAvailability {
		t.Fatalf("availability after state report = %q, want online", got)
	}
}

func TestAcceptedStateCallbackObservesFilteredBatteryTransition(t *testing.T) {
	device := devices.NewDevice("accepted-battery")
	device.SetAvailability(devices.OnlineAvailability)
	battery := devices.NewEntity("battery")
	battery.Type, battery.AccessMode, battery.Category = bridge.NumericDataType, bridge.ReadAccessMode, bridge.DiagnosticCategory
	battery.Data.SetValue(float64(21))
	device.Exposes[battery.Name] = battery
	app := settings.NewAppConfig()
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.ReportingThresholds = map[string]float64{"battery": 10}
	app.AddDeviceConfig(cfg)
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, app, &sync.RWMutex{})
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) })
	var published, accepted, evaluated int
	events := &devices.DeviceRequestEvents{
		OnDeviceUpdated: func(*devices.Device, *devices.UpdatePackage) { published++ },
		OnDeviceStateAccepted: func(d *devices.Device, delta map[string]interface{}) {
			accepted++
			if got := d.Exposes[battery.Name].Data.Value(); got != float64(19) {
				t.Fatalf("accepted callback read %v, want 19", got)
			}
			if got := delta[battery.Name]; got != float64(19) {
				t.Fatalf("accepted delta battery = %v, want 19", got)
			}
		},
		OnDeviceAutomationTriggered: func(*devices.Device, map[string]interface{}) { evaluated++ },
	}
	service := services.NewDeviceLifetimeService(device, events, cache, mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
	t.Cleanup(service.Close)
	service.Update(map[string]interface{}{"battery": float64(19)})
	service.Update(map[string]interface{}{"battery": float64(19)}) // unchanged: no accepted callback
	clock.Advance(time.Minute)
	if published != 0 {
		t.Fatalf("filtered battery change published %d live updates, want 0", published)
	}
	if accepted != 1 || evaluated != 1 {
		t.Fatalf("accepted/automation callbacks = %d/%d, want 1/1", accepted, evaluated)
	}
	if battery.Data.Value() != float64(19) {
		t.Fatalf("accepted battery state = %v, want 19", battery.Data.Value())
	}
}

func TestDeviceLifetimeFirmwareSideChannelIsolation(t *testing.T) {
	device := devices.NewDevice("0xFW1")
	device.SetFriendlyName("Firmware sensor")
	device.ConnectionType = "mqtt"
	state := devices.NewEntity("state")
	state.Type = bridge.BinaryDataType
	state.Data.SetValue("ON")
	device.Exposes["state"] = state
	initialSeen := "2026-12-29T09:00:00Z"
	device.SetLastSeen(initialSeen)
	device.SetAvailability(devices.OnlineAvailability)

	var updates []*devices.UpdatePackage
	automationTriggers := 0
	metricsCalls := 0
	availabilityCalls := 0
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnDeviceUpdated: func(_ *devices.Device, p *devices.UpdatePackage) {
			updates = append(updates, p)
		},
		OnDeviceAutomationTriggered: func(_ *devices.Device, payload map[string]interface{}) {
			automationTriggers++
			if _, exists := payload["update"]; exists {
				t.Error("firmware object reached automation delta")
			}
		},
		OnDeviceMeasurementsUpdated: func(*devices.Device, map[string]interface{}) { metricsCalls++ },
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) { availabilityCalls++ },
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	clock := mocks.NewMockClock(func() time.Time { return now })
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerierWithValues(map[string]bool{device.Id: true}), clock)
	stopLifetimeAfterTest(t, service, device.Id)

	service.Update(map[string]interface{}{
		"update": map[string]any{"state": "available", "installed_version": "1.0.0", "latest_version": "1.1.0"},
	})
	if len(updates) != 1 {
		t.Fatalf("firmware-only updates = %d, want 1", len(updates))
	}
	if updates[0].Firmware == nil || updates[0].Firmware.State != devices.FirmwareStateAvailable ||
		updates[0].Firmware.InstalledVersion != "1.0.0" || len(updates[0].Data) != 0 || updates[0].LastSeen != "" {
		t.Fatalf("firmware-only update package = %+v", updates[0])
	}
	if device.GetLastSeen() != initialSeen || device.GetAvailability() != devices.OnlineAvailability {
		t.Fatalf("firmware-only report changed liveness: lastSeen=%q availability=%v", device.GetLastSeen(), device.GetAvailability())
	}
	if automationTriggers != 0 || metricsCalls != 0 || availabilityCalls != 0 {
		t.Fatalf("firmware-only side effects: automation=%d metrics=%d availability=%d", automationTriggers, metricsCalls, availabilityCalls)
	}

	// Identical and malformed reports are no-ops.
	service.Update(map[string]interface{}{
		"update": map[string]any{"state": "available", "installed_version": "1.0.0", "latest_version": "1.1.0"},
	})
	service.Update(map[string]interface{}{"update": "malformed"})
	if len(updates) != 1 {
		t.Fatalf("duplicate/malformed firmware reports emitted %d updates", len(updates))
	}

	// A firmware report for an offline device still updates display state but
	// never restores availability or refreshes last-seen.
	device.SetAvailability(devices.OfflineAvailability)
	service.Update(map[string]interface{}{
		"update": map[string]any{"state": "updating", "progress": 25.0, "remaining": 120.0},
	})
	if len(updates) != 2 || updates[1].Firmware == nil || updates[1].Firmware.State != devices.FirmwareStateUpdating ||
		updates[1].Firmware.Progress == nil || *updates[1].Firmware.Progress != 25 {
		t.Fatalf("offline firmware update = %+v", updates)
	}
	if device.GetAvailability() != devices.OfflineAvailability || device.GetLastSeen() != initialSeen || availabilityCalls != 0 {
		t.Fatalf("offline firmware report changed liveness: availability=%v lastSeen=%q calls=%d",
			device.GetAvailability(), device.GetLastSeen(), availabilityCalls)
	}

	// Combined expose+firmware payloads keep normal device semantics.
	device.SetAvailability(devices.OnlineAvailability)
	service.Update(map[string]interface{}{
		"state":  "OFF",
		"update": map[string]any{"state": "idle"},
	})
	if len(updates) != 3 {
		t.Fatalf("combined updates = %d, want 3", len(updates))
	}
	if updates[2].Data["state"] != "OFF" || updates[2].Firmware == nil || updates[2].Firmware.State != devices.FirmwareStateIdle {
		t.Fatalf("combined update package = %+v", updates[2])
	}
	if automationTriggers != 1 {
		t.Fatalf("combined automation triggers = %d, want 1", automationTriggers)
	}
	if got := device.GetLastSeen(); got == initialSeen {
		t.Fatal("combined expose report did not refresh last-seen")
	}
	if device.GetFirmware() == nil || device.GetFirmware().State != devices.FirmwareStateIdle || device.GetFirmware().Progress != nil {
		t.Fatalf("combined firmware state = %+v", device.GetFirmware())
	}
}

func TestDeviceLifetimeFirmwareSeedParsesInitialUpdate(t *testing.T) {
	device := devices.NewDevice("0xFW2")
	device.ConnectionType = "mqtt"
	state := devices.NewEntity("state")
	state.Type = bridge.BinaryDataType
	state.Data.SetValue("ON")
	device.Exposes["state"] = state

	var announced *devices.Device
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnNewDevice:         func(d *devices.Device) { announced = d },
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)

	service.Seed(map[string]interface{}{
		"state":  "ON",
		"update": map[string]any{"state": "available", "installed_version": "2.0", "latest_version": "2.1"},
	})
	if announced != device {
		t.Fatal("seed did not announce the device")
	}
	summary := device.GetFirmware()
	if summary == nil || summary.State != devices.FirmwareStateAvailable ||
		summary.InstalledVersion != "2.0" || summary.LatestVersion != "2.1" {
		t.Fatalf("seeded firmware summary = %+v", summary)
	}
}

func TestDeviceLifetimeFirmwareOnlySeedDoesNotMarkOnline(t *testing.T) {
	device := devices.NewDevice("0xFW3")
	device.ConnectionType = "mqtt"
	state := devices.NewEntity("state")
	state.Type = bridge.BinaryDataType
	state.Data.SetValue("ON")
	device.Exposes["state"] = state
	device.SetAvailability(devices.UnknownAvailability)
	initialSeen := "2026-12-29T09:00:00Z"
	device.SetLastSeen(initialSeen)

	announced, updates := 0, 0
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnNewDevice:         func(*devices.Device) { announced++ },
		OnDeviceUpdated:     func(*devices.Device, *devices.UpdatePackage) { updates++ },
	}
	cache := settings.NewDeviceConfigCache(&mocks.NopSettingsrepo{}, settings.NewAppConfig(), &sync.RWMutex{})
	service := services.NewDeviceLifetimeService(device, events, cache,
		mocks.NewMockAutomationDeviceQuerier(), utils.NewRealClock())
	stopLifetimeAfterTest(t, service, device.Id)

	service.Seed(map[string]interface{}{"update": map[string]any{"state": "available"}})
	if announced != 0 || updates != 0 {
		t.Fatalf("firmware-only seed emitted new=%d updates=%d", announced, updates)
	}
	if device.GetAvailability() != devices.UnknownAvailability || device.GetLastSeen() != initialSeen {
		t.Fatalf("firmware-only seed changed liveness: availability=%v lastSeen=%q", device.GetAvailability(), device.GetLastSeen())
	}
	if summary := device.GetFirmware(); summary == nil || summary.State != devices.FirmwareStateAvailable {
		t.Fatalf("firmware-only seed did not merge summary: %+v", summary)
	}
}
