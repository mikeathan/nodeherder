package airquality

import (
	"testing"
	"time"

	model "node-herder/models/integrations"
)

func airQualitySignalResource(t *testing.T, current *model.AirQualityValues, pollen model.AirQualityPollen) model.Resource {
	t.Helper()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	index := 42.0
	forecast := model.AirQualityForecast{
		ContractVersion: model.AirQualityCapability,
		InstanceID:      "instance",
		ResourceID:      "resource",
		Revision:        1,
		Location:        "Sheffield",
		Timezone:        "Europe/London",
		IndexFamily:     model.AirQualityFamilyEuropean,
		Index:           &index,
		Category:        model.AirQualityCategoryModerate,
		Dominant:        "pm2_5",
		Current:         current,
		Pollen:          pollen,
		Attribution:     "Synthetic air quality",
		CapturedAt:      now,
		LastCheckedAt:   now,
		EvaluatedAt:     now,
		Freshness:       model.AirQualityFreshnessFresh,
	}
	if current == nil {
		forecast.Hourly = []model.AirQualityPoint{{Time: now, AirQualityValues: model.AirQualityValues{PM25: floatSignal(12)}}}
	}
	resource, err := model.NewResource(forecast)
	if err != nil {
		t.Fatal(err)
	}
	return resource
}

func floatSignal(value float64) *float64 { return &value }

func TestAirQualitySignalsReadCurrentAndPollenValues(t *testing.T) {
	descriptors := (Adapter{}).Signals()
	if len(descriptors) != 15 {
		t.Fatalf("descriptor count = %d", len(descriptors))
	}
	for _, descriptor := range descriptors {
		switch descriptor.ID {
		case "pollen.grass":
			if descriptor.Unit != "grains/m³" {
				t.Fatalf("pollen unit = %q, want grains/m³", descriptor.Unit)
			}
		case "pm2_5":
			if descriptor.Unit != "µg/m³" {
				t.Fatalf("pollutant unit = %q, want µg/m³", descriptor.Unit)
			}
		}
	}
	resource := airQualitySignalResource(t,
		&model.AirQualityValues{PM25: floatSignal(12.5), Ozone: nil},
		model.AirQualityPollen{Grass: floatSignal(4), Olive: nil},
	)
	category, ok, err := (Adapter{}).ReadSignal(resource, "category")
	if err != nil || !ok || category.Kind != model.SignalKindEnum || category.Text != model.AirQualityCategoryModerate {
		t.Fatal("category signal", category, err)
	}
	index, ok, err := (Adapter{}).ReadSignal(resource, "index")
	if err != nil || !ok || index.Number == nil || *index.Number != 42 {
		t.Fatal("index signal", index, err)
	}
	dominant, ok, err := (Adapter{}).ReadSignal(resource, "dominant")
	if err != nil || !ok || dominant.Text != "pm2_5" {
		t.Fatal("dominant signal", dominant, err)
	}
	pm25, ok, err := (Adapter{}).ReadSignal(resource, "pm2_5")
	if err != nil || !ok || pm25.Number == nil || *pm25.Number != 12.5 {
		t.Fatal("pm25 signal", pm25, err)
	}
	if _, ok, err := (Adapter{}).ReadSignal(resource, "ozone"); err != nil || ok {
		t.Fatal("nil pollutant became available", ok, err)
	}
	grass, ok, err := (Adapter{}).ReadSignal(resource, "pollen.grass")
	if err != nil || !ok || grass.Number == nil || *grass.Number != 4 {
		t.Fatal("grass pollen signal", grass, err)
	}
	if _, ok, err := (Adapter{}).ReadSignal(resource, "pollen.olive"); err != nil || ok {
		t.Fatal("out-of-season pollen became available", ok, err)
	}
	if _, _, err := (Adapter{}).ReadSignal(resource, "unknown"); err == nil {
		t.Fatal("unknown signal accepted")
	}
	empty := airQualitySignalResource(t, nil, model.AirQualityPollen{})
	if _, ok, err := (Adapter{}).ReadSignal(empty, "pm10"); err != nil || ok {
		t.Fatal("missing current values became available", ok, err)
	}
}
