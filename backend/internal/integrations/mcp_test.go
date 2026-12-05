package integrations

import (
	"testing"

	"node-herder/internal/integrations/runtime"
	model "node-herder/models/integrations"
)

type fakeMCPRuntime struct {
	instances []runtime.InstanceDTO
}

func (f *fakeMCPRuntime) Instances() ([]runtime.InstanceDTO, error) { return f.instances, nil }
func (f *fakeMCPRuntime) Catalog() (runtime.CatalogDTO, error) {
	return runtime.CatalogDTO{Providers: []runtime.ProviderDTO{{Key: "weather/open_meteo", Name: "Open-Meteo", IntegrationType: "weather"}}}, nil
}

func TestMCPSourceDropsPrivateInstanceFields(t *testing.T) {
	resource, err := model.NewResource(map[string]any{
		"contract_version": "weather/v1", "resource_id": "r1", "revision": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	source := NewMCPSource(&fakeMCPRuntime{instances: []runtime.InstanceDTO{{
		ID: "int-1", Name: "Weather", ProviderKey: "weather/open_meteo", Status: "ready", Enabled: true,
		Postcode: "SW1A 1AA", CredentialSlots: []string{"api_key"},
		Resources: []model.Resource{resource},
		Error:     &model.Failure{Code: "invalid_response", Message: "Provider response invalid", ContentHash: "private-hash"},
	}}})
	instances, err := source.Instances()
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 1 || instances[0].ID != "int-1" || len(instances[0].Resources) != 1 {
		t.Fatalf("instances = %+v", instances)
	}
	if instances[0].Error == nil || instances[0].Error.Code != "invalid_response" {
		t.Fatalf("failure = %+v", instances[0].Error)
	}
	providers, err := source.Providers()
	if err != nil || len(providers) != 1 || providers[0].Type != "weather" {
		t.Fatalf("providers = %+v err=%v", providers, err)
	}
}
