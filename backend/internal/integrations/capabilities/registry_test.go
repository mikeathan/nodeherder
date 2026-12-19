package capabilities_test

// Checks capability registration, dispatch and source discovery.

import (
	"testing"

	"node-herder/internal/integrations/capabilities"
	"node-herder/internal/integrations/capabilities/waste"
	model "node-herder/models/integrations"
)

func TestRegistryRejectsInvalidRegistrations(t *testing.T) {
	if _, err := capabilities.NewRegistry(nil); err == nil {
		t.Fatal("nil adapter accepted")
	}
	if _, err := capabilities.NewRegistry(waste.Adapter{}, waste.Adapter{}); err == nil {
		t.Fatal("duplicate adapter replaced registration")
	}
	registry, err := capabilities.NewRegistry(waste.Adapter{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = registry.Resolve("missing/v1"); err == nil {
		t.Fatal("unknown capability accepted")
	}
	if err = registry.ValidateDefinition(model.Definition{Capability: model.WasteCapability, IntegrationType: "different"}); err == nil {
		t.Fatal("mismatched category accepted")
	}
	descriptors := registry.Descriptors()
	descriptors[0].Name = "changed"
	if registry.Descriptors()[0].Name == "changed" {
		t.Fatal("caller changed catalogue metadata")
	}
}

// This source capability deliberately has no waste/weather resource fields.
type opaqueSourceCapability struct{ waste.Adapter }

func (opaqueSourceCapability) Descriptor() capabilities.Descriptor {
	return capabilities.Descriptor{Capability: "opaque/v1", IntegrationType: "opaque", Name: "Opaque"}
}
func (opaqueSourceCapability) Sources(resource model.Resource) ([]model.SourceReference, error) {
	return []model.SourceReference{{Kind: "opaque_value", ResourceID: resource.ResourceID, ServiceID: "channel"}}, nil
}

func TestSourceDiscoveryUsesCapabilityInterface(t *testing.T) {
	registry, err := capabilities.NewRegistry(opaqueSourceCapability{})
	if err != nil {
		t.Fatal(err)
	}
	resource, err := model.NewResource(map[string]any{"contract_version": "opaque/v1", "resource_id": "reading", "revision": 1})
	if err != nil {
		t.Fatal(err)
	}
	sources, err := registry.Sources(resource)
	if err != nil || len(sources) != 1 || sources[0].Kind != "opaque_value" || sources[0].ServiceID != "channel" {
		t.Fatal("source discovery interpreted the payload", sources, err)
	}
	resource.ContractVersion = "removed/v1"
	if _, err = registry.Sources(resource); err == nil {
		t.Fatal("removed capability advertised a source")
	}
}

// opaqueSignalCapability publishes one signal without exposing its resource schema.
type opaqueSignalCapability struct{ waste.Adapter }

func (opaqueSignalCapability) Descriptor() capabilities.Descriptor {
	return capabilities.Descriptor{Capability: "opaque/v1", IntegrationType: "opaque", Name: "Opaque"}
}

func (opaqueSignalCapability) Signals() []model.SignalDescriptor {
	return []model.SignalDescriptor{{ID: "reading", Label: "Reading", Kind: model.SignalKindNumber}}
}

func (opaqueSignalCapability) ReadSignal(resource model.Resource, signal string) (model.SignalValue, bool, error) {
	if signal != "reading" {
		return model.SignalValue{}, false, model.Fail("unknown_signal", "This integration signal is not supported.")
	}
	var payload struct {
		Reading *float64 `json:"reading"`
	}
	if err := resource.Decode(&payload); err != nil {
		return model.SignalValue{}, false, err
	}
	value, ok := model.NumberSignal(payload.Reading)
	return value, ok, nil
}

func TestSignalDispatchUsesCapabilityInterface(t *testing.T) {
	registry, err := capabilities.NewRegistry(opaqueSignalCapability{})
	if err != nil {
		t.Fatal(err)
	}
	descriptors, err := registry.SignalDescriptors("opaque/v1")
	if err != nil || len(descriptors) != 1 || descriptors[0].ID != "reading" {
		t.Fatal("signal descriptors", descriptors, err)
	}
	descriptors[0].Label = "changed"
	fresh, err := registry.SignalDescriptors("opaque/v1")
	if err != nil || fresh[0].Label != "Reading" {
		t.Fatal("caller mutated capability descriptors", fresh, err)
	}
	resource, err := model.NewResource(map[string]any{"contract_version": "opaque/v1", "resource_id": "reading", "revision": 1, "reading": 4.5})
	if err != nil {
		t.Fatal(err)
	}
	value, ok, err := registry.ReadSignal(resource, "reading")
	if err != nil || !ok || value.Kind != model.SignalKindNumber || value.Number == nil || *value.Number != 4.5 {
		t.Fatal("signal read", value, ok, err)
	}
	missing, err := model.NewResource(map[string]any{"contract_version": "opaque/v1", "resource_id": "reading", "revision": 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err = registry.ReadSignal(missing, "reading"); err != nil || ok {
		t.Fatal("absent signal must not become a value", ok, err)
	}
	for _, signal := range []string{"", "other"} {
		if _, _, err = registry.ReadSignal(resource, signal); err == nil {
			t.Fatalf("unknown signal %q accepted", signal)
		}
	}
	resource.ContractVersion = "removed/v1"
	if _, _, err = registry.ReadSignal(resource, "reading"); err == nil {
		t.Fatal("removed capability returned a signal")
	}
	// The waste adapter has no SignalProvider: it lists no signals and rejects reads.
	wasteResource, err := model.NewResource(map[string]any{"contract_version": model.WasteCapability, "resource_id": "w", "revision": 1})
	if err != nil {
		t.Fatal(err)
	}
	wasteRegistry, err := capabilities.NewRegistry(waste.Adapter{})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := wasteRegistry.SignalDescriptors(model.WasteCapability)
	if err != nil || len(empty) != 0 {
		t.Fatal("capability without signals", empty, err)
	}
	if _, _, err = wasteRegistry.ReadSignal(wasteResource, "x"); err == nil {
		t.Fatal("capability without signals accepted a read")
	}
}
