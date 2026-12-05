package integrations_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	mcpint "node-herder/internal/mcp/integrations"
	model "node-herder/models/integrations"
)

type fakeSource struct {
	instances []mcpint.Instance
	providers []mcpint.Provider
	err       error
}

func (f *fakeSource) Instances() ([]mcpint.Instance, error) { return f.instances, f.err }
func (f *fakeSource) Providers() ([]mcpint.Provider, error) { return f.providers, f.err }

func resource(t *testing.T) model.Resource {
	t.Helper()
	r, err := model.NewResource(map[string]any{
		"contract_version": "waste/v1",
		"resource_id":      "resource-1",
		"revision":         1,
		"collections":      []any{map[string]any{"name": "Paper"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fixture(t *testing.T) *fakeSource {
	t.Helper()
	return &fakeSource{
		providers: []mcpint.Provider{{Key: "weather/open_meteo", Name: "Open-Meteo", Type: "weather"}},
		instances: []mcpint.Instance{
			{
				ID: "int-weather", Name: "Home weather", ProviderKey: "weather/open_meteo",
				Status: "ready", Enabled: true, UpdatedAt: timeFixture(),
				Resources: []model.Resource{resource(t)},
			},
			{
				ID: "int-bins", Name: "Kerbside bins", ProviderKey: "waste_collection/whenisbins",
				Status: "ready", Enabled: true, UpdatedAt: timeFixture(),
				Resources: []model.Resource{resource(t)},
			},
		},
	}
}

func timeFixture() time.Time {
	return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
}

func TestListFiltersAndSummarizes(t *testing.T) {
	source := fixture(t)
	service := mcpint.New(source)

	all, err := service.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Name != "Home weather" || all[1].Name != "Kerbside bins" {
		t.Fatalf("all = %+v", all)
	}
	if all[0].Type != "weather" || all[0].Provider != "Open-Meteo" {
		t.Fatalf("provider mapping = %+v", all[0])
	}
	filtered, err := service.List("waste_collection")
	if err != nil || len(filtered) != 1 || filtered[0].ID != "int-bins" {
		t.Fatalf("filtered = %+v err=%v", filtered, err)
	}
}

func TestQueryReturnsSanitizedResources(t *testing.T) {
	service := mcpint.New(fixture(t))

	result, err := service.Query("home weather")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "success" {
		t.Fatalf("result = %+v", result)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(string(data))
	for _, forbidden := range []string{"sw1a", "credential", "private run", "postcode"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("response leaks %q: %s", forbidden, text)
		}
	}
	if !strings.Contains(text, "resource-1") {
		t.Fatalf("response omitted resources: %s", text)
	}
}

func TestQueryAmbiguousAndNotFound(t *testing.T) {
	source := fixture(t)
	source.instances = append(source.instances,
		mcpint.Instance{ID: "int-air", Name: "Home air", ProviderKey: "air_quality/open_meteo", Status: "ready", Enabled: true},
	)
	service := mcpint.New(source)

	result, err := service.Query("home")
	if err != nil || result.Status != "ambiguous" || len(result.Candidates) < 2 {
		t.Fatalf("ambiguous result = %+v err=%v", result, err)
	}
	missing, err := service.Query("does not exist")
	if err != nil || missing.Status != "error" || missing.Error.Code != "not_found" {
		t.Fatalf("missing result = %+v err=%v", missing, err)
	}
}

func TestSourceFailureIsReturned(t *testing.T) {
	service := mcpint.New(&fakeSource{err: errors.New("unavailable")})
	if _, err := service.List(""); err == nil {
		t.Fatal("List swallowed source error")
	}
	if _, err := service.Query("weather"); err == nil {
		t.Fatal("Query swallowed source error")
	}
}
