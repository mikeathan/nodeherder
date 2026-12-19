package weather

import (
	"testing"
	"time"

	model "node-herder/models/integrations"
)

func weatherSignalResource(t *testing.T, current *model.WeatherPoint) model.Resource {
	t.Helper()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	forecast := model.WeatherForecast{
		ContractVersion: model.WeatherCapability,
		InstanceID:      "instance",
		ResourceID:      "resource",
		Revision:        1,
		Location:        "Sheffield",
		Timezone:        "Europe/London",
		Attribution:     "Synthetic forecast",
		CapturedAt:      now,
		LastCheckedAt:   now,
		EvaluatedAt:     now,
		Freshness:       model.WeatherFreshnessFresh,
		Current:         current,
		Hourly:          []model.WeatherPoint{{Time: now, Condition: model.WeatherConditionClear}},
	}
	resource, err := model.NewResource(forecast)
	if err != nil {
		t.Fatal(err)
	}
	return resource
}

func floatSignal(value float64) *float64 { return &value }

func TestWeatherSignalsDescribeAndReadCurrentValues(t *testing.T) {
	descriptors := (Adapter{}).Signals()
	if len(descriptors) != 10 {
		t.Fatalf("descriptor count = %d", len(descriptors))
	}
	ids := map[string]model.SignalDescriptor{}
	for _, descriptor := range descriptors {
		if descriptor.ID == "" || descriptor.Label == "" {
			t.Fatalf("incomplete descriptor: %+v", descriptor)
		}
		if _, duplicate := ids[descriptor.ID]; duplicate {
			t.Fatalf("duplicate descriptor %q", descriptor.ID)
		}
		ids[descriptor.ID] = descriptor
	}
	if ids["current.condition"].Kind != model.SignalKindEnum || ids["current.temperature"].Unit != "°C" || ids["current.wind"].Unit != "km/h" {
		t.Fatalf("unexpected descriptors: %+v", ids)
	}
	now := time.Date(2026, 12, 19, 11, 45, 0, 0, time.UTC)
	resource := weatherSignalResource(t, &model.WeatherPoint{
		Time: now, Condition: model.WeatherConditionRain,
		WeatherValues: model.WeatherValues{
			Temperature: floatSignal(12.5), Wind: nil, Humidity: floatSignal(81),
		},
	})
	values, ok, err := (Adapter{}).ReadSignal(resource, "current.condition")
	if err != nil || !ok || values.Kind != model.SignalKindEnum || values.Text != "rain" {
		t.Fatal("condition signal", values, err)
	}
	temperature, ok, err := (Adapter{}).ReadSignal(resource, "current.temperature")
	if err != nil || !ok || temperature.Number == nil || *temperature.Number != 12.5 {
		t.Fatal("temperature signal", temperature, err)
	}
	if _, ok, err := (Adapter{}).ReadSignal(resource, "current.wind"); err != nil || ok {
		t.Fatal("nil measurement became available", ok, err)
	}
	if _, _, err := (Adapter{}).ReadSignal(resource, "current.missing"); err == nil {
		t.Fatal("unknown signal accepted")
	}
	empty := weatherSignalResource(t, nil)
	if _, ok, err := (Adapter{}).ReadSignal(empty, "current.temperature"); err != nil || ok {
		t.Fatal("missing current point became available", ok, err)
	}
}
