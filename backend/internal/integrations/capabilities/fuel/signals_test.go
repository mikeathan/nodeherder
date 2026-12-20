package fuel

import (
	"testing"
	"time"

	model "node-herder/models/integrations"
)

func fuelSignalResource(t *testing.T) model.Resource {
	t.Helper()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	prices := model.FuelPrices{
		ContractVersion: model.FuelPricesCapability,
		InstanceID:      "instance",
		ResourceID:      "resource",
		Revision:        1,
		Origin:          model.FuelOrigin{Label: "Sheffield", Latitude: 53.38, Longitude: -1.47},
		RadiusMetres:    5000,
		Currency:        model.FuelCurrencyGBP,
		Stations: []model.FuelStation{
			{
				StationID: "a", Name: "Station A",
				Prices: []model.FuelPrice{
					{Grade: model.FuelGradeE10, Label: "E10", PencePerLitre: 143},
					{Grade: model.FuelGradeB7, Label: "B7", PencePerLitre: 150},
				},
			},
			{
				StationID: "b", Name: "Station B",
				Prices: []model.FuelPrice{
					{Grade: model.FuelGradeE10, Label: "E10", PencePerLitre: 141},
				},
			},
			{StationID: "c", Name: "Station C"},
		},
		CapturedAt:    now,
		LastCheckedAt: now,
		EvaluatedAt:   now,
		Freshness:     model.FuelFreshnessFresh,
		Attribution:   "Synthetic fuel prices",
	}
	resource, err := model.NewResource(prices)
	if err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestFuelSignalsReadStationCountAndCheapestPerGrade(t *testing.T) {
	descriptors := (Adapter{}).Signals()
	if len(descriptors) != 7 {
		t.Fatalf("descriptor count = %d", len(descriptors))
	}
	resource := fuelSignalResource(t)
	count, ok, err := (Adapter{}).ReadSignal(resource, "station_count")
	if err != nil || !ok || count.Number == nil || *count.Number != 3 {
		t.Fatal("station count", count, err)
	}
	e10, ok, err := (Adapter{}).ReadSignal(resource, "cheapest.e10")
	if err != nil || !ok || e10.Number == nil || *e10.Number != 141 {
		t.Fatal("cheapest e10", e10, err)
	}
	b7, ok, err := (Adapter{}).ReadSignal(resource, "cheapest.b7")
	if err != nil || !ok || b7.Number == nil || *b7.Number != 150 {
		t.Fatal("cheapest b7", b7, err)
	}
	if _, ok, err := (Adapter{}).ReadSignal(resource, "cheapest.e5"); err != nil || ok {
		t.Fatal("absent grade became available", ok, err)
	}
	if _, _, err := (Adapter{}).ReadSignal(resource, "cheapest.diesel"); err == nil {
		t.Fatal("unknown signal accepted")
	}
}
