package resources_test

import (
	"node-herder/internal/mcp/resources"
	"node-herder/models/devices"
	"node-herder/models/hub"
	"node-herder/models/settings"
	"node-herder/store"
	utils_test "node-herder/testing"
	"testing"
	"time"
)

// mockDeviceStore implements the store interface for testing
type mockDeviceStore struct {
	devices []*devices.Device
	err     error
	onLoad  func()
	dirty   store.AppStoreDirtyFlagCallback
}

func (m *mockDeviceStore) LoadHubState() (*hub.HubState, error) {
	if m.onLoad != nil {
		m.onLoad()
	}
	if m.err != nil {
		return nil, m.err
	}
	return &hub.HubState{Devices: m.devices}, nil
}

func (m *mockDeviceStore) RegisterIsDirtyCallback(cb store.AppStoreDirtyFlagCallback) {
	m.dirty = cb
}

func TestPromptResource_GetContent(t *testing.T) {
	// Create a mock store with some devices to verify they appear in the summary
	store := &mockDeviceStore{
		devices: []*devices.Device{
			{
				Id:           "dev-001",
				FriendlyName: "Attic Sensor",
				Exposes: map[string]*devices.Entity{
					"temperature": {Name: "temperature", Type: "numeric"},
				},
			},
		},
	}

	pr := resources.NewPromptResource(store)

	content, err := pr.GetContent()
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}

	if len(content) == 0 {
		t.Error("GetContent() returned empty content")
	}

	// Verify key sections are present
	contentStr := string(content)
	expectedSections := []string{
		"query_device",
		"target_name",
		"metrics",
		"time_scope",
		"aggregation",
		"Attic Sensor", // Verify device friendly name appears
		"dev-001",      // Verify device ID appears
		"temperature",  // Verify metric appears
	}

	for _, section := range expectedSections {
		if !contains(contentStr, section) {
			t.Errorf("GetContent() missing expected section: %q", section)
		}
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsHelper(s, substr))
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestPromptResource_BinarySensorAnnotation(t *testing.T) {
	// Create a device with binary sensor that has an "on" value
	store := &mockDeviceStore{
		devices: []*devices.Device{
			{
				Id:           "dev-alarm",
				FriendlyName: "Test Alarm 1",
				Exposes: map[string]*devices.Entity{
					"alarm": {
						Name:   "alarm",
						Type:   "binary",
						Values: map[string]any{"on": true},
					},
					"temperature": {
						Name: "temperature",
						Type: "numeric",
					},
				},
			},
		},
	}

	pr := resources.NewPromptResource(store)
	content, err := pr.GetContent()
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}

	contentStr := string(content)

	// Binary sensor with "on" value should show annotation
	if !contains(contentStr, "alarm(on=true)") {
		t.Error("GetContent() should include 'alarm(on=true)' for binary sensor with on value")
	}

	// Numeric sensor should NOT have annotation
	if contains(contentStr, "temperature(on=") {
		t.Error("GetContent() should NOT include '(on=' for numeric sensors")
	}
}

func TestPromptResource_ContainsBooleanInterpretationSection(t *testing.T) {
	store := &mockDeviceStore{
		devices: []*devices.Device{
			{Id: "dev1", FriendlyName: "Test", Exposes: map[string]*devices.Entity{}},
		},
	}

	pr := resources.NewPromptResource(store)
	content, err := pr.GetContent()
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}

	contentStr := string(content)

	// Should contain the boolean interpretation section we added
	expectedSections := []string{
		"Interpreting Boolean",
		"true",
		"false",
		"active/triggered",
		"NOT active",
	}

	for _, section := range expectedSections {
		if !contains(contentStr, section) {
			t.Errorf("GetContent() missing expected boolean section: %q", section)
		}
	}
}

func TestPromptResourceSettingsSaveDoesNotDeadlock(t *testing.T) {
	appStore := utils_test.CreateStore()
	prompt := resources.NewPromptResource(appStore)

	done := make(chan error, 1)
	go func() {
		_, err := appStore.AppConfig().SaveLoggerConfig(&settings.LoggerConfig{EnableRemoteLogger: false, Level: "info"})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("saving settings deadlocked with a registered prompt resource")
	}
	if _, err := prompt.GetContent(); err != nil {
		t.Fatal(err)
	}
}

func TestPromptResourceKeepsInvalidationDuringRebuild(t *testing.T) {
	store := &mockDeviceStore{devices: []*devices.Device{{Id: "a", FriendlyName: "Alpha"}}}
	prompt := resources.NewPromptResource(store)

	store.devices = []*devices.Device{{Id: "b", FriendlyName: "Beta"}}
	store.dirty()
	// A second change lands after LoadHubState snapshots Beta but before the rebuild
	// publishes it. The cache must remain stale for the next reader.
	store.onLoad = func() { store.dirty() }
	if _, err := prompt.GetContent(); err != nil {
		t.Fatal(err)
	}

	store.devices = []*devices.Device{{Id: "c", FriendlyName: "Gamma"}}
	content, err := prompt.GetContent()
	if err != nil {
		t.Fatal(err)
	}
	if !contains(string(content), "Gamma") || contains(string(content), "Beta") {
		t.Fatalf("prompt cache lost an invalidation during rebuild: %s", content)
	}
}
