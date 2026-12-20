package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"node-herder/internal/automations"
	"node-herder/internal/lanes"
	"node-herder/internal/services"
	"node-herder/mocks"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/logging"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/store"
	utils_test "node-herder/testing"
	"node-herder/utils"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type failureEventHub struct {
	*mocks.MockEventHub
	calls       *[]string
	err         error
	lastEvent   string
	lastPayload interface{}
}

func (h *failureEventHub) Broadcast(event string, payload interface{}) error {
	*h.calls = append(*h.calls, "broadcast")
	h.lastEvent, h.lastPayload = event, payload
	return h.err
}

func (h *failureEventHub) EmitDevice(name string) error {
	*h.calls = append(*h.calls, "emit:"+name)
	return h.err
}

type failureStore struct {
	store.AppStore
	calls *[]string
	err   error
}

func (s *failureStore) StoreDevice(string, *devices.Device) error {
	*s.calls = append(*s.calls, "store")
	return s.err
}

func (s *failureStore) RemoveDeviceById(string) error {
	*s.calls = append(*s.calls, "remove")
	return s.err
}

func (s *failureStore) StoreMetrics(string, map[string]any) error {
	*s.calls = append(*s.calls, "metrics")
	return s.err
}

type disabledFailureEngine struct{ automations.Engine }

func (disabledFailureEngine) IsAutomationEnabled(string) bool { return false }

func TestDeviceOutputFailuresPreserveIndependentEffects(t *testing.T) {
	broadcastErr, storeErr := errors.New("broadcast unavailable"), errors.New("store unavailable")
	for _, tc := range []struct {
		name                   string
		broadcastErr, storeErr error
	}{
		{"success", nil, nil},
		{"broadcast fails", broadcastErr, nil},
		{"store fails", nil, storeErr},
		{"both fail", broadcastErr, storeErr},
	} {
		for _, added := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "/updated", true: "/added"}[added], func(t *testing.T) {
				var calls []string
				h := &HubController{
					eventHub: &failureEventHub{calls: &calls, err: tc.broadcastErr},
					store:    &failureStore{calls: &calls, err: tc.storeErr},
				}
				device := devices.NewDevice("fixture")
				var err error
				if added {
					err = h.handleDeviceAdded(device)
				} else {
					err = h.handleDeviceUpdated(device, devices.NewUpdatePackage(device.Id))
				}
				if !reflect.DeepEqual(calls, []string{"broadcast", "store"}) {
					t.Fatalf("effects = %v, want broadcast then store, once each", calls)
				}
				for _, want := range []error{tc.broadcastErr, tc.storeErr} {
					if want != nil && !errors.Is(err, want) {
						t.Errorf("error = %v, missing cause %v", err, want)
					}
				}
				if tc.broadcastErr == nil && tc.storeErr == nil && err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestDeviceCallbackFailuresAreReportedWithoutRetry(t *testing.T) {
	app := utils_test.CreateStore()
	entity := utils_test.CreateEntity("brightness", "numeric", 0.0)
	entity.Category = bridge.MeasurementCategory
	device := utils_test.CreateDeviceWithExposes("fixture", "fixture", []*devices.Entity{entity})
	if err := app.StoreDevice(device.FriendlyName, device); err != nil {
		t.Fatal(err)
	}
	cfg := settings.NewDeviceConfig(device.Id)
	cfg.MetricsEnabled = true
	cfg.DebounceOverrides["brightness"] = utils.IntervalFromSeconds(0)
	if err := app.AppConfig().SetDeviceConfigOverrides(cfg); err != nil {
		t.Fatal(err)
	}
	var calls []string
	storageErr, broadcastErr := errors.New("fixture storage failed"), errors.New("fixture broadcast failed")
	w := &failureEventHub{calls: &calls, err: broadcastErr}
	h := &HubController{
		store: &failureStore{AppStore: app, calls: &calls, err: storageErr}, eventHub: w,
		automationEngine: disabledFailureEngine{}, DeviceAvailabilityTimeoutOverrideInHours: 1,
	}
	h.registrar = services.NewHubRegisterService(h.store, w, 0)
	// Observe existing logger output without replacing process stdout. The hook is
	// process-wide, so keep only this device's output reports: background work left
	// by other tests may log unrelated errors while this test runs.
	var mu sync.Mutex
	var messages []string
	reportPrefix := "device " + device.Id + " output failed"
	utils.RegisterRemoteLoggerHook(mocks.NewMockRemoteLoggerEmitter(func(_ string, data interface{}) error {
		payload := data.(logging.LogMessage)
		if payload.Level == "error" && strings.HasPrefix(payload.Message, reportPrefix) {
			mu.Lock()
			messages = append(messages, payload.Message)
			mu.Unlock()
		}
		return nil
	}))
	utils.EnableRemoteLoggerHook(true)
	t.Cleanup(func() { utils.EnableRemoteLoggerHook(false); utils.RemoveRemoteLoggerHook() })
	processor := h.createDeviceProcessor()
	t.Cleanup(func() {
		disabled := settings.NewDeviceConfig(device.Id)
		disabled.Disabled = true
		processor.OnDeviceConfigUpdated(disabled)
	})
	for _, value := range []float64{1, 2} {
		if err := processor.CreateOrUpdateDevice(device.FriendlyName, "mqtt", map[string]interface{}{"brightness": value}); err != nil {
			t.Fatal(err)
		}
	}
	h.handleDeviceAvailabilityChanged(devices.NewUpdatePackage(device.Id))
	if want := []string{"metrics", "broadcast", "store", "metrics", "broadcast", "store", "broadcast"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("effects = %v, want %v (no retries or suppressed effects)", calls, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(messages) != 5 {
		t.Fatalf("error reports = %v, want five", messages)
	}
	for _, stage := range []string{"store metrics", "broadcast deviceAdded", "broadcast deviceUpdated", "store device", "broadcast availability"} {
		if !strings.Contains(strings.Join(messages, "\n"), stage) {
			t.Errorf("missing stage %q in %v", stage, messages)
		}
	}
}

type recordingRemovalStore struct {
	store.AppStore
	removed atomic.Bool
}

func (s *recordingRemovalStore) RemoveDeviceById(id string) error {
	s.removed.Store(true)
	return s.AppStore.RemoveDeviceById(id)
}

type recordingRemovalLanes struct {
	*lanes.Executor
	entered chan string
}

func (l *recordingRemovalLanes) Do(ctx context.Context, key string, task func() error) error {
	l.entered <- key
	return l.Executor.Do(ctx, key, task)
}

func TestBridgeRemovalWaitsForDeviceLaneAndLeavesOtherLanesFree(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	executor := &recordingRemovalLanes{Executor: lanes.New(), entered: make(chan string, 1)}
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer func() {
		releaseOnce.Do(func() { close(release) })
		cancel()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := executor.Shutdown(shutdown); err != nil {
			t.Error(err)
		}
	}()
	app := &recordingRemovalStore{AppStore: utils_test.CreateStoreFromDeviceRepo(repository.NewMemoryDeviceRepo())}
	registrar := services.NewHubRegisterService(app, &mocks.MockEventHub{}, 0)
	seeded := make(chan *devices.Device, 1)
	events := &devices.DeviceRequestEvents{
		AvailabilityTimeout: time.Hour,
		OnNewDevice: func(device *devices.Device) {
			seeded <- device
			<-release // The first snapshot has not reached storage yet.
			if err := app.StoreDevice(device.FriendlyName, device); err != nil {
				t.Error(err)
			}
		},
		OnDeviceAvailabilityChanged: func(*devices.UpdatePackage) {},
	}
	processor := services.NewDeviceProcessorBuilder().WithContext(ctx).WithRegistrar(registrar).WithStore(app).WithEvents(events).WithAutomationQuerier(mocks.NewMockAutomationDeviceQuerier()).Build()
	var calls []string
	controller := &HubController{ctx: ctx, registrar: registrar, deviceLanes: executor,
		responseHandlers: map[string]handler{}, eventHub: &failureEventHub{calls: &calls},
		getDeviceProcessor: func() *services.DeviceProcessor { return processor }}
	seedResult := make(chan error, 1)
	if err := executor.Submit("retire-lane", func() {
		seedResult <- processor.CreateOrUpdateDevice("retire-lane", "mqtt", map[string]interface{}{"temperature": float64(1)})
	}); err != nil {
		t.Fatal(err)
	}
	var device *devices.Device
	select {
	case device = <-seeded:
	case <-time.After(5 * time.Second):
		t.Fatal("seed did not start")
	}
	payload, err := json.Marshal(map[string]interface{}{"status": "ok", "data": map[string]interface{}{"id": device.Id}})
	if err != nil {
		t.Fatal(err)
	}
	handler := controller.responseHandler("bridge/response/device/remove")
	removed := make(chan error, 1)
	go func() { removed <- handler.ProcessPayload("bridge/response/device/remove", "mqtt", payload) }()
	select {
	case key := <-executor.entered:
		if key != device.FriendlyName {
			t.Fatalf("wrong retirement lane %q", key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removal bypassed device lane")
	}
	if app.removed.Load() {
		t.Fatal("storage deletion bypassed in-flight Seed")
	}
	unrelated := make(chan struct{})
	if err := executor.Submit("other-device", func() { close(unrelated) }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-unrelated:
	case <-time.After(5 * time.Second):
		t.Fatal("removal blocked unrelated lanes")
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case err := <-seedResult:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Seed did not finish")
	}
	select {
	case err := <-removed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removal did not finish")
	}
	if _, err := app.FindDeviceById(device.Id); err == nil {
		t.Fatal("removed device was reinserted by earlier work")
	}
	if !reflect.DeepEqual(calls, []string{"broadcast"}) {
		t.Fatalf("removal response changed: %v", calls)
	}
}

// TestHandleDeviceAvailabilityChangedPersistsSnapshot covers the spec 102
// availability-persistence branch with a bridge-configured mapper, so the
// device is stored under its IEEE key and FindDeviceById(p.Id) succeeds.
func TestHandleDeviceAvailabilityChangedPersistsSnapshot(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo, err := repository.NewFileDeviceRepoFromFile(filename, repository.WithDeviceFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	app, err := store.NewAppStore(repo, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StoreBridgeInfoList([]*devices.BridgeInfo{{
		FriendlyName: "Test Area 2",
		IeeeAddress:  "0xavail",
	}}); err != nil {
		t.Fatal(err)
	}

	device, err := devices.CreateNewDevice("0xavail", "Test Area 2", "mqtt", nil, map[string]interface{}{
		"id":         "0xavail",
		"brightness": 10,
		"last_seen":  "2026-12-09T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StoreDevice("Test Area 2", device); err != nil {
		t.Fatal(err)
	}

	// Simulate the availability timer's transition on the shared device.
	expose, ok := device.GetExpose("brightness")
	if !ok {
		t.Fatal("brightness expose missing")
	}
	expose.SetData(float64(42))
	device.SetAvailability(devices.OfflineAvailability)
	device.SetLastSeen("2026-12-09T11:00:00Z")

	eventHub := mocks.NewMockEventHub()
	eventHub.SetMockBroadcastEvent(func(string, interface{}) error { return nil })
	h := &HubController{store: app, eventHub: eventHub}
	h.handleDeviceAvailabilityChanged(&devices.UpdatePackage{
		Id:           "0xavail",
		Availability: devices.OfflineAvailability,
		LastSeen:     "2026-12-09T11:00:00Z",
	})

	if err := repo.FlushPending(); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := repository.NewFileDeviceRepoFromFile(filename, repository.WithDeviceFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	loaded, err := reopened.FindDevice("0xavail")
	if err != nil {
		t.Fatalf("availability snapshot was not persisted: %v", err)
	}
	loadedExpose, ok := loaded.GetExpose("brightness")
	if !ok {
		t.Fatal("restored brightness expose missing")
	}
	if got := loadedExpose.GetData(); got != float64(42) {
		t.Fatalf("persisted brightness = %v, want 42 (availability-change snapshot)", got)
	}
	if loaded.LastSeen != "2026-12-09T11:00:00Z" {
		t.Fatalf("persisted last_seen = %q, want availability-change time", loaded.LastSeen)
	}
}

func TestHubLocationsEqual(t *testing.T) {
	place := &settings.HubLocationConfig{Label: "Sheffield, England", Latitude: 53.3811, Longitude: -1.4701}
	same := &settings.HubLocationConfig{Label: "Sheffield, England", Latitude: 53.3811, Longitude: -1.4701}
	if !hubLocationsEqual(place, same) || !hubLocationsEqual(nil, nil) {
		t.Fatal("equal places (and nil/nil) must compare equal")
	}
	if hubLocationsEqual(place, nil) || hubLocationsEqual(nil, same) {
		t.Fatal("set vs unset must differ")
	}
	if hubLocationsEqual(place, &settings.HubLocationConfig{Label: "Leeds, England", Latitude: 53.3811, Longitude: -1.4701}) {
		t.Fatal("different label must differ")
	}
	if hubLocationsEqual(place, &settings.HubLocationConfig{Label: place.Label, Latitude: 53.0, Longitude: -1.4701}) {
		t.Fatal("different coordinates must differ")
	}
}

func TestAutomationIDFromPayload(t *testing.T) {
	cases := []struct {
		name   string
		value  interface{}
		want   string
		wantOK bool
	}{
		{name: "valid", value: map[string]interface{}{"automationId": "0x01"}, want: "0x01", wantOK: true},
		{name: "missing", value: map[string]interface{}{}, wantOK: false},
		{name: "empty", value: map[string]interface{}{"automationId": ""}, wantOK: false},
		{name: "wrong type", value: map[string]interface{}{"automationId": 1}, wantOK: false},
		{name: "oversized", value: map[string]interface{}{"automationId": strings.Repeat("x", maxAutomationIDLength+1)}, wantOK: false},
		{name: "nil payload", value: nil, wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := automationIDFromPayload(tc.value)
			if (err == nil) != tc.wantOK || got != tc.want {
				t.Fatalf("got %q, err %v; want %q ok=%t", got, err, tc.want, tc.wantOK)
			}
		})
	}
}

func TestBoundedAutomationError(t *testing.T) {
	err := boundedAutomationError("move failed", errors.New("line one\nline two\t"+strings.Repeat("x", 400)))
	text := err.Error()
	if len([]rune(text)) > len("move failed: ")+maxAutomationErrorLength {
		t.Fatalf("error not bounded: %d runes", len([]rune(text)))
	}
	if strings.ContainsAny(text, "\n\r\t") {
		t.Fatalf("control characters survived: %q", text)
	}
	if !strings.HasPrefix(text, "move failed: line one line two ") {
		t.Fatalf("error = %q", text)
	}
}

type blockingShutdownLane struct {
	release chan struct{}
}

func (l *blockingShutdownLane) Submit(string, func()) error { return nil }
func (l *blockingShutdownLane) Do(context.Context, string, func() error) error {
	return nil
}
func (l *blockingShutdownLane) Shutdown(ctx context.Context) error {
	select {
	case <-l.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (l *blockingShutdownLane) Stats() lanes.Stats { return lanes.Stats{} }

func TestHubControllerShutdownHonorsContextWhileLanesDrain(t *testing.T) {
	release := make(chan struct{})
	lane := &blockingShutdownLane{release: release}
	h := &HubController{
		ingress:      lane,
		deviceLanes:  lane,
		shutdownDone: make(chan struct{}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := h.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown error = %v, want context deadline", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("Shutdown blocked for %v past its context", elapsed)
	}
	close(release)
	select {
	case <-h.shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("background shutdown did not finish after lanes released")
	}
}

type integrationSignalChange struct {
	instanceID string
	removed    bool
}

type recordingIntegrationEngine struct {
	automations.Engine
	gate    chan struct{}
	mu      sync.Mutex
	revs    []uint64
	changes []integrationSignalChange
	started chan struct{}
	once    sync.Once
}

func (e *recordingIntegrationEngine) RevalidateIntegrationReferences(instanceID string, removed bool) {
	e.mu.Lock()
	e.changes = append(e.changes, integrationSignalChange{instanceID: instanceID, removed: removed})
	e.mu.Unlock()
}

func (e *recordingIntegrationEngine) HandleIntegrationPublication(event automations.IntegrationPublication) {
	e.once.Do(func() { close(e.started) })
	<-e.gate
	e.mu.Lock()
	e.revs = append(e.revs, event.Revision)
	e.mu.Unlock()
}

func TestIntegrationPublicationLaneSerializesAndBounds(t *testing.T) {
	engine := &recordingIntegrationEngine{gate: make(chan struct{}), started: make(chan struct{})}
	h := &HubController{
		ingress:          lanes.New(),
		deviceLanes:      lanes.New(),
		integrationLanes: lanes.New(lanes.WithCapacity(2)),
		automationEngine: engine,
	}
	h.HandleIntegrationPublication(automations.IntegrationPublication{InstanceID: "inst-1", Revision: 1})
	select {
	case <-engine.started:
	case <-time.After(time.Second):
		t.Fatal("first publication did not start")
	}
	for revision := uint64(2); revision <= 4; revision++ {
		h.HandleIntegrationPublication(automations.IntegrationPublication{InstanceID: "inst-1", Revision: revision})
	}
	stats := h.LaneStats()
	if stats.Busy != 1 || stats.Queued != 2 || stats.Rejected != 1 {
		t.Fatalf("lane stats while blocked = %+v, want busy=1 queued=2 rejected=1", stats)
	}
	close(engine.gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		engine.mu.Lock()
		revs := append([]uint64(nil), engine.revs...)
		engine.mu.Unlock()
		if len(revs) == 3 {
			if revs[0] != 1 || revs[1] != 2 || revs[2] != 3 {
				t.Fatalf("publication order = %v, want [1 2 3]", revs)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("publication lane did not drain: %v", revs)
		}
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.integrationLanes.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestHubControllerDelegatesIntegrationSignalChanges(t *testing.T) {
	engine := &recordingIntegrationEngine{}
	h := &HubController{automationEngine: engine}
	h.HandleIntegrationSignalChange("inst-1", true)
	h.HandleIntegrationSignalChange("", false)
	engine.mu.Lock()
	changes := append([]integrationSignalChange(nil), engine.changes...)
	engine.mu.Unlock()
	if len(changes) != 2 || changes[0] != (integrationSignalChange{instanceID: "inst-1", removed: true}) ||
		changes[1] != (integrationSignalChange{}) {
		t.Fatalf("integration signal changes = %+v", changes)
	}
	var nilController *HubController
	nilController.HandleIntegrationSignalChange("ignored", true)
}
