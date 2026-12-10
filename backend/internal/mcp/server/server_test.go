package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	mcpintegrations "node-herder/internal/mcp/integrations"
	"node-herder/internal/mcp/resolver"
	"node-herder/internal/mcp/server"
	"node-herder/models/devices"
	"node-herder/models/hub"
	model "node-herder/models/integrations"
	"node-herder/models/settings"
	"node-herder/store"
	"node-herder/utils/storage"
	"strings"
	"testing"
)

// mockDeviceStore implements server.DeviceStore for testing
type mockDeviceStore struct {
	devices     []*devices.Device
	err         error
	configCache *settings.AppConfigCache
}

func (m *mockDeviceStore) LoadHubState() (*hub.HubState, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &hub.HubState{Devices: m.devices}, nil
}

func (m *mockDeviceStore) RegisterIsDirtyCallback(cb store.AppStoreDirtyFlagCallback) {
	// no-op for tests
}

func (m *mockDeviceStore) AppConfig() *settings.AppConfigCache {
	return m.configCache
}

// mockSettingsRepo implements settings.Repository
type mockSettingsRepo struct {
	config *settings.AppConfig
}

func (m *mockSettingsRepo) SaveAppConfig(config *settings.AppConfig) error {
	m.config = config
	return nil
}
func (m *mockSettingsRepo) Load() (*settings.AppConfig, error) {
	if m.config == nil {
		return settings.NewAppConfig(), nil
	}
	return m.config, nil
}
func (m *mockSettingsRepo) LoadBridgeConfig() (*settings.BridgeConfig, error) {
	return settings.NewBridgeConfig(), nil
}
func (m *mockSettingsRepo) SaveBridgeConfig(bridgeConfig *settings.BridgeConfig) error {
	return nil
}
func (m *mockSettingsRepo) SaveHubConfig(hubConfig *settings.HubConfig) error {
	return nil
}
func (m *mockSettingsRepo) LoadOrDefaultDeviceConfig(id string) (*settings.DeviceConfig, error) {
	return settings.NewDeviceConfig(id), nil
}
func (m *mockSettingsRepo) SaveDeviceConfig(deviceConfig *settings.DeviceConfig) error {
	return nil
}
func (m *mockSettingsRepo) DeleteDeviceConfig(id string) error {
	return nil
}
func (m *mockSettingsRepo) Close() error {
	return nil
}

func (m *mockSettingsRepo) Snapshot() (storage.Snapshot, error) {
	return storage.Snapshot{Size: 0, WriteTo: func(w io.Writer) (int64, error) { return 0, nil }, Close: func() error { return nil }}, nil
}

// mockMetricsRepo implements metrics.Repository for minimal testing
type mockMetricsRepo struct{}

func TestServer_New(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	store := &mockDeviceStore{
		configCache: cache,
		devices: []*devices.Device{
			{
				Id:           "dev-001",
				FriendlyName: "Test device",
				Exposes:      make(map[string]*devices.Entity),
			},
		},
	}

	// Note: QueryService requires a full AppStore, so we test with nil
	// In a real test, you'd use a proper mock
	srv := server.New(store, cache, nil)

	if srv == nil {
		t.Fatal("New() returned nil")
	}
}

func TestServer_VerifyDeviceStoreAdapter(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	// Test that the device store adapter correctly converts devices
	store := &mockDeviceStore{
		configCache: cache,
		devices: []*devices.Device{
			{Id: "dev-001", FriendlyName: "Device One"},
			{Id: "dev-002", FriendlyName: "Device Two"},
		},
	}

	// Verify the store works correctly
	state, err := store.LoadHubState()
	if err != nil {
		t.Fatalf("LoadHubState() error = %v", err)
	}

	if len(state.Devices) != 2 {
		t.Errorf("LoadHubState() returned %d devices, want 2", len(state.Devices))
	}
}

// TestMCPServerIntegration tests the full MCP flow
// This is a lightweight integration test
func TestMCPServerIntegration(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	// Create a store with test devices
	store := &mockDeviceStore{
		configCache: cache,
		devices: []*devices.Device{
			{
				Id:           "sensor-attic-01",
				FriendlyName: "Test Temperature Sensor",
				Exposes: map[string]*devices.Entity{
					"temperature": {
						Name: "temperature",
						Type: "numeric",
						Unit: "°C",
					},
				},
			},
		},
	}

	// Create server (without QueryService for this test)
	srv := server.New(store, cache, nil)

	if srv == nil {
		t.Fatal("Failed to create MCP server")
	}

	// The server should be ready to serve
	// Note: We can't test ServeStdio directly in unit tests
	// as it blocks on stdin. That requires integration testing
	// with the MCP Inspector or a mock stdio implementation.
}

// TestResolverIntegration tests the resolver with the device store adapter pattern
func TestResolverIntegration(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	// This tests the pattern used in server.go where DeviceStore is adapted
	store := &mockDeviceStore{
		configCache: cache,
		devices: []*devices.Device{
			{Id: "dev-001", FriendlyName: "Test Temperature Sensor"},
			{Id: "dev-002", FriendlyName: "Test Light 4"},
			{Id: "dev-003", FriendlyName: "Test Area 2 humidity sensor"},
		},
	}

	// Create adapter (simulating what server.New does)
	adapter := &deviceInfoAdapter{store: store}

	// Create resolver with adapted store
	r := resolver.New(adapter)

	// Test resolution
	tests := []struct {
		name   string
		target string
		wantID string
	}{
		{
			name:   "resolve test sensor",
			target: "test temperature",
			wantID: "dev-001",
		},
		{
			name:   "resolve test area 2 sensor",
			target: "test area 2 humidity",
			wantID: "dev-003",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, _, err := r.Resolve(tt.target)
			if err != nil {
				t.Errorf("Resolve(%q) error = %v", tt.target, err)
				return
			}
			if id != tt.wantID {
				t.Errorf("Resolve(%q) = %q, want %q", tt.target, id, tt.wantID)
			}
		})
	}
}

// deviceInfoAdapter adapts mockDeviceStore to resolver.DeviceStore
type deviceInfoAdapter struct {
	store *mockDeviceStore
}

func (a *deviceInfoAdapter) AllDeviceInfo() ([]resolver.DeviceInfo, error) {
	state, err := a.store.LoadHubState()
	if err != nil {
		return nil, err
	}
	result := make([]resolver.DeviceInfo, len(state.Devices))
	for i, d := range state.Devices {
		result[i] = resolver.DeviceInfo{
			ID:   d.Id,
			Name: d.FriendlyName,
		}
	}
	return result, nil
}

// Compile-time check that mockDeviceStore implements server.DeviceStore
var _ server.DeviceStore = (*mockDeviceStore)(nil)

// Compile-time check that deviceInfoAdapter implements resolver.DeviceStore
var _ resolver.DeviceStore = (*deviceInfoAdapter)(nil)

func TestHandleRequest_ResourcesList(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	// Setup mock store with devices
	store := &mockDeviceStore{
		configCache: cache,
		devices: []*devices.Device{
			{Id: "dev-001", FriendlyName: "Test device"},
		},
	}
	srv := server.New(store, cache, nil)

	// First, send initialize request
	initReq := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]interface{}{
				"name":    "test",
				"version": "1.0",
			},
		},
	}
	initBytes, _ := json.Marshal(initReq)
	srv.HandleRequest(t.Context(), initBytes)

	// Now test resources/list
	req := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/list",
	}
	reqBytes, _ := json.Marshal(req)

	respBytes := srv.HandleRequest(t.Context(), reqBytes)

	if respBytes == nil {
		t.Fatal("HandleRequest returned nil")
	}

	// Just verify we got a valid JSON response
	var resp map[string]interface{}
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if resp["error"] != nil {
		t.Errorf("Expected success, got error: %v", resp["error"])
	}
}

func TestNotificationListener(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)

	store := &mockDeviceStore{configCache: cache}
	srv := server.New(store, cache, nil)

	// Track notifications
	var receivedURI string
	listener := func(uri string) {
		receivedURI = uri
	}

	srv.RegisterNotificationListener(listener)

	// The store's dirty callback should trigger the listener
	// In a real scenario, this would be called when devices change
	// For this test, we directly test the listener registration
	if receivedURI != "" {
		t.Errorf("Expected no notification yet, got %q", receivedURI)
	}
}

func TestServer_Initialize(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)
	store := &mockDeviceStore{configCache: cache}
	srv := server.New(store, cache, nil)

	// 1. Test Initialize with default config (Enabled: false)
	err := srv.Initialize()
	if err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if srv.Running() {
		t.Error("Expected server to be stopped by default")
	}

	// 2. Test Initialize with Enabled: true
	// 2. Test Initialize with Enabled: true
	cache.SaveMCPConfig(&settings.MCPConfig{Enabled: true})

	err = srv.Initialize()
	if err != nil {
		t.Fatalf("Initialize() enabled error = %v", err)
	}
	if !srv.Running() {
		t.Error("Expected server to be running")
	}

	// 3. Test Initialize with Enabled: false again
	// 3. Test Initialize with Enabled: false again
	cache.SaveMCPConfig(&settings.MCPConfig{Enabled: false})

	err = srv.Initialize()
	if err != nil {
		t.Fatalf("Initialize() disabled error = %v", err)
	}
	if srv.Running() {
		t.Error("Expected server to be stopped")
	}
}

type fakeIntegrationSource struct {
	instances []mcpintegrations.Instance
}

func (f *fakeIntegrationSource) Instances() ([]mcpintegrations.Instance, error) {
	return f.instances, nil
}
func (f *fakeIntegrationSource) Providers() ([]mcpintegrations.Provider, error) {
	return nil, nil
}

func TestIntegrationToolsAndResource(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)
	store := &mockDeviceStore{configCache: cache}
	resource, err := model.NewResource(map[string]any{
		"contract_version": "waste/v1", "resource_id": "r1", "revision": 1, "collections": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(store, cache, nil, server.WithIntegrations(&fakeIntegrationSource{
		instances: []mcpintegrations.Instance{{
			ID: "int-1", Name: "Bins", ProviderKey: "waste_collection/whenisbins", Status: "ready", Enabled: true,
			Resources: []model.Resource{resource},
		}},
	}))

	call := func(id int, method string, params any) map[string]any {
		body := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
		if params != nil {
			body["params"] = params
		}
		raw, _ := json.Marshal(body)
		resp := srv.HandleRequest(t.Context(), raw)
		var decoded map[string]any
		if err := json.Unmarshal(resp, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}

	call(1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "1"},
	})
	tools := call(2, "tools/list", nil)
	if tools["error"] != nil {
		t.Fatalf("tools/list error = %v", tools["error"])
	}
	if !strings.Contains(fmt.Sprint(tools), "list_integrations") || !strings.Contains(fmt.Sprint(tools), "query_integration") {
		t.Fatalf("integration tools missing: %v", tools)
	}
	listed := call(3, "tools/call", map[string]any{"name": "list_integrations", "arguments": map[string]any{}})
	if listed["error"] != nil || !strings.Contains(fmt.Sprint(listed), "Bins") {
		t.Fatalf("list result = %v", listed)
	}
	queried := call(4, "tools/call", map[string]any{"name": "query_integration", "arguments": map[string]any{"target_name": "Bins"}})
	if queried["error"] != nil || !strings.Contains(fmt.Sprint(queried), "r1") {
		t.Fatalf("query result = %v", queried)
	}
	resources := call(5, "resources/read", map[string]any{"uri": server.IntegrationsResourceURI})
	if resources["error"] != nil || !strings.Contains(fmt.Sprint(resources), "Bins") {
		t.Fatalf("resource result = %v", resources)
	}
}

func TestNoIntegrationSourceLeavesDeviceToolsOnly(t *testing.T) {
	repo := &mockSettingsRepo{}
	cache, _ := settings.NewAppConfigCache(repo, nil)
	store := &mockDeviceStore{configCache: cache}
	srv := server.New(store, cache, nil)
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	resp := string(srv.HandleRequest(t.Context(), raw))
	if strings.Contains(resp, "list_integrations") || strings.Contains(resp, "query_integration") {
		t.Fatalf("integration tools registered without a source: %s", resp)
	}
}
