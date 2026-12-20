package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
	"time"

	defaults "node-herder/configs/integrations"
	"node-herder/internal/integrations/capabilities"
	"node-herder/internal/integrations/capabilities/airquality"
	"node-herder/internal/integrations/capabilities/alerts"
	"node-herder/internal/integrations/capabilities/fuel"
	"node-herder/internal/integrations/capabilities/observation"
	"node-herder/internal/integrations/capabilities/waste"
	"node-herder/internal/integrations/capabilities/weather"
	"node-herder/internal/integrations/definitions"
	"node-herder/mocks"
	model "node-herder/models/integrations"
	"node-herder/repository"
)

func signalFixture(t *testing.T, now *time.Time) *Service {
	t.Helper()
	repo, err := repository.OpenIntegrationRepository(t.TempDir(), repository.IntegrationKeyring{
		ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))},
	})
	if err != nil {
		t.Fatal(err)
	}
	files, err := repository.OpenIntegrationDefinitions(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	registry, err := capabilities.NewRegistry(
		weather.Adapter{}, airquality.Adapter{}, alerts.Adapter{}, fuel.Adapter{},
		waste.Adapter{}, observation.Adapter{},
	)
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return *now })
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		shipped: defaults.Files, capabilities: registry, compiler: definitions.NewCompiler(registry),
		repo: repo, files: files, clock: clock, ctx: ctx, cancel: cancel,
		queue: make(chan string, 64), running: map[string]context.CancelFunc{},
		providerDeadlines: map[string]time.Time{},
	}
	s.http = providerFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("signal reads must not contact providers")
		return nil, nil
	})
	if err := s.loadDefinitions(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = repo.Close() })
	return s
}

func seedWeatherInstance(t *testing.T, s *Service, now time.Time, id string, enabled bool) {
	t.Helper()
	position := 14.5
	current := &model.WeatherPoint{
		Time: now, Condition: model.WeatherConditionRain,
		WeatherValues: model.WeatherValues{Temperature: &position},
	}
	forecast := model.WeatherForecast{
		ContractVersion: model.WeatherCapability, InstanceID: id, ResourceID: "resource-" + id,
		Revision: 1, Location: "Sheffield", Timezone: "Europe/London", Attribution: "Synthetic forecast",
		CapturedAt: now, LastCheckedAt: now, EvaluatedAt: now, Freshness: model.WeatherFreshnessFresh,
		Current: current, Hourly: []model.WeatherPoint{{Time: now, Condition: model.WeatherConditionClear}},
	}
	resource, err := model.NewResource(forecast)
	if err != nil {
		t.Fatal(err)
	}
	instance := model.Instance{
		ID: id, Name: "Home weather", DefinitionKey: "weather/open_meteo", Revision: 2, Generation: 1,
		Enabled: enabled, Snapshot: &resource, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Update(func(tx *repository.IntegrationTx) error {
		return tx.Put("instances", id, instance)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSignalCatalogAndReadRequireFreshEnabledInstance(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	s := signalFixture(t, &now)
	seedWeatherInstance(t, s, now, "weather-1", true)

	catalog, err := s.SignalCatalog()
	if err != nil || len(catalog.Instances) != 1 {
		t.Fatal("catalog", catalog, err)
	}
	entry := catalog.Instances[0]
	if entry.ID != "weather-1" || entry.Name != "Home weather" || entry.ProviderKey != "weather/open_meteo" ||
		entry.Capability != model.WeatherCapability || !entry.Enabled || entry.Status != "ready" || entry.Freshness != "fresh" {
		t.Fatalf("entry header: %+v", entry)
	}
	if len(entry.Signals) != 10 {
		t.Fatalf("signal count = %d", len(entry.Signals))
	}
	signals := map[string]SignalDTO{}
	for _, signal := range entry.Signals {
		signals[signal.ID] = signal
	}
	if temperature := signals["current.temperature"]; !temperature.Available || temperature.Value == nil ||
		temperature.Value.Number == nil || *temperature.Value.Number != 14.5 || temperature.Unit != "°C" {
		t.Fatalf("temperature catalog signal: %+v", temperature)
	}
	if wind := signals["current.wind"]; wind.Available || wind.Value != nil {
		t.Fatalf("nil wind reported available: %+v", wind)
	}

	value, ok, err := s.ReadSignal("weather-1", "current.temperature")
	if err != nil || !ok || value.Number == nil || *value.Number != 14.5 {
		t.Fatal("fresh signal read", value, ok, err)
	}
	if _, ok, err = s.ReadSignal("weather-1", "current.wind"); err != nil || ok {
		t.Fatal("missing weather value must report unavailable", ok, err)
	}
	if _, _, err = s.ReadSignal("weather-1", "unknown"); err == nil || failureCode(err) != "unknown_signal" {
		t.Fatalf("unknown signal error = %v", err)
	}
	if _, _, err = s.ReadSignal("missing", "current.temperature"); err == nil || failureCode(err) != "not_found" {
		t.Fatalf("missing instance error = %v", err)
	}
	descriptors, err := s.SignalDescriptors("weather-1")
	if err != nil || len(descriptors) != 10 || descriptors[0].ID != "current.condition" {
		t.Fatal("descriptors", descriptors, err)
	}

	now = now.Add(2 * time.Hour)
	if _, _, err = s.ReadSignal("weather-1", "current.temperature"); err == nil || failureCode(err) != "stale" {
		t.Fatalf("stale read error = %v", err)
	}
	catalog, err = s.SignalCatalog()
	if err != nil || len(catalog.Instances) != 1 || catalog.Instances[0].Freshness != "stale" {
		t.Fatal("stale catalog", catalog, err)
	}
	for _, signal := range catalog.Instances[0].Signals {
		if signal.Available || signal.Value != nil {
			t.Fatalf("stale signal reported available: %+v", signal)
		}
	}
}

func TestSignalCatalogAndReadRespectDisabledAndResourceFreshness(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	s := signalFixture(t, &now)
	seedWeatherInstance(t, s, now, "disabled-weather", false)
	catalog, err := s.SignalCatalog()
	if err != nil || len(catalog.Instances) != 1 || catalog.Instances[0].Enabled || catalog.Instances[0].Status != "disabled" {
		t.Fatal("disabled catalog", catalog, err)
	}
	for _, signal := range catalog.Instances[0].Signals {
		if signal.Available || signal.Value != nil {
			t.Fatalf("disabled signal reported available: %+v", signal)
		}
	}
	if _, _, err = s.ReadSignal("disabled-weather", "current.temperature"); err == nil || failureCode(err) != "disabled" {
		t.Fatalf("disabled read error = %v", err)
	}

	seedWeatherInstance(t, s, now, "weather-live", true)
	position := 9.0
	forecast := model.WeatherForecast{
		ContractVersion: model.WeatherCapability, InstanceID: "weather-live", ResourceID: "r", Revision: 1,
		Location: "Sheffield", Timezone: "Europe/London", Attribution: "Synthetic forecast",
		CapturedAt: now, LastCheckedAt: now, EvaluatedAt: now, Freshness: model.WeatherFreshnessStale,
		Current: &model.WeatherPoint{Time: now, Condition: model.WeatherConditionClear, WeatherValues: model.WeatherValues{Temperature: &position}},
		Hourly:  []model.WeatherPoint{{Time: now, Condition: model.WeatherConditionClear}},
	}
	old := now.Add(-2 * time.Hour)
	staleBase := forecast
	staleBase.CapturedAt = old
	staleBase.LastCheckedAt = old
	staleBase.Current = &model.WeatherPoint{
		Time: old, Condition: model.WeatherConditionClear,
		WeatherValues: model.WeatherValues{Temperature: &position},
	}
	staleBase.Hourly = []model.WeatherPoint{{Time: old, Condition: model.WeatherConditionClear}}
	stale := staleBase.Project(now)
	resource, err := model.NewResource(stale)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReadResourceSignal("weather-live", resource, "current.temperature"); err == nil || failureCode(err) != "stale" {
		t.Fatalf("stale resource read error = %v", err)
	}
	fresh := forecast.Project(now)
	freshResource, err := model.NewResource(fresh)
	if err != nil {
		t.Fatal(err)
	}
	value, ok, err := s.ReadResourceSignal("weather-live", freshResource, "current.temperature")
	if err != nil || !ok || value.Number == nil || *value.Number != 9 {
		t.Fatal("fresh overlay read", value, ok, err)
	}

	// Queued publications are revalidated at evaluation time: a snapshot that was fresh when
	// published goes stale if evaluation is delayed.
	now = now.Add(2 * time.Hour)
	if _, _, err = s.ReadResourceSignal("weather-live", freshResource, "current.temperature"); err == nil || failureCode(err) != "stale" {
		t.Fatalf("delayed overlay read error = %v", err)
	}

	// A volatile publication-failure diagnostic hides last-good data from both read paths.
	if err = s.repo.Update(func(tx *repository.IntegrationTx) error {
		var i model.Instance
		if ok, err := tx.Get("instances", "weather-live", &i); err != nil || !ok {
			return err
		}
		i.OperationID = "op-failed"
		return tx.Put("instances", i.ID, i)
	}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.publicationFailures = map[string]publicationFailure{"op-failed": {
		Generation: 1, Error: model.Fail("storage_error", "Previous data was kept."),
	}}
	s.mu.Unlock()
	if _, _, err = s.ReadSignal("weather-live", "current.temperature"); err == nil || failureCode(err) != "unavailable" {
		t.Fatalf("failed publication live read error = %v", err)
	}
	if _, _, err = s.ReadResourceSignal("weather-live", freshResource, "current.temperature"); err == nil || failureCode(err) != "unavailable" {
		t.Fatalf("failed publication overlay read error = %v", err)
	}
	s.mu.Lock()
	s.publicationFailures = nil
	s.mu.Unlock()

	// Disabling or deleting the instance after commit prevents a queued overlay evaluation.
	live, err := s.Instance("weather-live")
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := s.UpdateInstance(live.ID, live.Name, false, live.ETag)
	if err != nil {
		t.Fatal(err)
	}
	freshResource, err = model.NewResource(forecast.Project(now))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReadResourceSignal("weather-live", freshResource, "current.temperature"); err == nil || failureCode(err) != "disabled" {
		t.Fatalf("disabled overlay read error = %v", err)
	}
	if err = s.DeleteInstance(disabled.ID, disabled.ETag); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReadResourceSignal("weather-live", freshResource, "current.temperature"); err == nil || failureCode(err) != "not_found" {
		t.Fatalf("deleted overlay read error = %v", err)
	}
}

func failureCode(err error) string {
	var failure *model.Failure
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}

func TestSignalConfigObserverReportsInstanceAndDefinitionChanges(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	s := signalFixture(t, &now)
	seedWeatherInstance(t, s, now, "weather-1", true)
	var changes []SignalConfigChange
	s.SetSignalConfigObserver(func(change SignalConfigChange) { changes = append(changes, change) })

	live, err := s.Instance("weather-1")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.UpdateInstance(live.ID, "Home weather", false, live.ETag)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0] != (SignalConfigChange{InstanceID: "weather-1"}) {
		t.Fatalf("update observer changes = %+v", changes)
	}
	if err := s.DeleteInstance(updated.ID, updated.ETag); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[1] != (SignalConfigChange{InstanceID: "weather-1", Removed: true}) {
		t.Fatalf("delete observer changes = %+v", changes)
	}

	// Definition reload/recovery reports a catalog-wide change.
	def, err := s.Definition("weather/open_meteo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDefinition(def.Key, def.YAML, def.ETag, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 3 || changes[2] != (SignalConfigChange{}) {
		t.Fatalf("definition observer changes = %+v", changes)
	}

	// Clearing the observer is safe and leaves future mutations inert.
	s.SetSignalConfigObserver(nil)
	s.emitSignalConfigChange(SignalConfigChange{InstanceID: "cleared"})
	if len(changes) != 3 {
		t.Fatalf("cleared observer still received a change: %+v", changes)
	}
}
