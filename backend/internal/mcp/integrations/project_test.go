package integrations

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	model "node-herder/models/integrations"
)

func TestProjectWasteReturnsNextDays(t *testing.T) {
	resource, err := model.NewResource(model.WasteSchedule{
		ContractVersion: model.WasteCapability, ResourceID: "waste-1", Revision: 1, Timezone: model.WasteTimezone,
		Services: []model.WasteService{{Name: "Refuse", WasteType: "refuse", Dates: []string{"2099-01-02", "2099-01-09"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	data := projectResource(resource)
	if data.Kind != "waste_collection" {
		t.Fatalf("kind = %q", data.Kind)
	}
	waste, ok := data.Values.(WasteData)
	if !ok || len(waste.Services) != 1 || waste.Services[0].NextDate != "2099-01-02" || len(waste.Upcoming) == 0 {
		t.Fatalf("waste = %+v", data.Values)
	}
}

func TestProjectAlertsAndFuel(t *testing.T) {
	now := time.Now().UTC()
	alerts, err := model.NewResource(model.WeatherAlerts{
		ContractVersion: model.WeatherAlertsCapability, InstanceID: "i1", ResourceID: "alerts-1", Revision: 1,
		Status: model.AlertStatusNone, Attribution: "Provider", CapturedAt: now, LastCheckedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	alertData := projectResource(alerts)
	if alertData.Kind != "weather_alerts" || alertData.Values.(AlertsData).Status != "none" {
		t.Fatalf("alerts = %+v", alertData)
	}

	fuel, err := model.NewResource(model.FuelPrices{
		ContractVersion: model.FuelPricesCapability, InstanceID: "i1", ResourceID: "fuel-1", Revision: 1,
		Origin:       model.FuelOrigin{Label: "Home", Latitude: 51.5, Longitude: -0.1},
		RadiusMetres: 1000, Currency: model.FuelCurrencyGBP, Attribution: "Provider",
		CapturedAt: now, LastCheckedAt: now,
		Stations: []model.FuelStation{{
			StationID: "s1", Name: "Test Garage", Brand: "Test", Address: "1 High Street", Postcode: "AB1 2CD",
			Prices: []model.FuelPrice{{Grade: model.FuelGradeE10, Label: "E10", PencePerLitre: 149}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fuelData := projectResource(fuel)
	if fuelData.Kind != "fuel_prices" {
		t.Fatalf("fuel kind = %+v", fuelData)
	}
	stations := fuelData.Values.(FuelData).Stations
	if len(stations) != 1 || stations[0].Name != "Test Garage" || stations[0].Prices[0].PencePerLitre != 149 {
		t.Fatalf("fuel = %+v", fuelData.Values)
	}
}

func TestProjectUnknownKeepsPayload(t *testing.T) {
	resource, err := model.NewResource(map[string]any{"contract_version": "future/v1", "resource_id": "future-1", "revision": 1, "value": "x"})
	if err != nil {
		t.Fatal(err)
	}
	data := projectResource(resource)
	if data.Kind != "unknown" || !strings.Contains(string(data.Values.(json.RawMessage)), "future") {
		t.Fatalf("unknown = %+v", data)
	}
}
