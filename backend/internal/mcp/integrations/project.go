package integrations

import (
	"encoding/json"
	"sort"
	"time"

	model "node-herder/models/integrations"
)

// Data is one MCP-friendly projection of a saved capability resource. Values is a
// capability-specific view for known contracts and the original JSON payload for unknown
// contracts, so a new provider stays readable without teaching MCP its domain.
type Data struct {
	Kind            string `json:"kind"`
	ContractVersion string `json:"contract_version"`
	ResourceID      string `json:"resource_id"`
	Revision        uint64 `json:"revision"`
	Values          any    `json:"values"`
}

// WasteData answers the common "when is bin day?" question directly.
type WasteData struct {
	Timezone  string             `json:"timezone"`
	Freshness string             `json:"freshness"`
	Services  []WasteServiceData `json:"services"`
	Upcoming  []WasteDateData    `json:"upcoming"`
}

// WasteServiceData is one collection stream and its next date.
type WasteServiceData struct {
	Name      string   `json:"name"`
	WasteType string   `json:"waste_type"`
	BinColour string   `json:"bin_colour,omitempty"`
	Container string   `json:"container,omitempty"`
	NextDate  string   `json:"next_date,omitempty"`
	Dates     []string `json:"dates"`
}

// WasteDateData is one upcoming collection date.
type WasteDateData struct {
	Date      string `json:"date"`
	Name      string `json:"name"`
	WasteType string `json:"waste_type"`
}

// AlertsData is the severe-weather view without geometry payloads.
type AlertsData struct {
	Status    string      `json:"status"`
	Freshness string      `json:"freshness"`
	Warnings  []AlertData `json:"warnings"`
}

// AlertData is one current warning.
type AlertData struct {
	Severity    string    `json:"severity"`
	Level       string    `json:"level"`
	Type        string    `json:"type"`
	Headline    string    `json:"headline"`
	Description string    `json:"description"`
	Instruction string    `json:"instruction,omitempty"`
	Areas       []string  `json:"areas,omitempty"`
	ValidFrom   time.Time `json:"valid_from"`
	ValidTo     time.Time `json:"valid_to"`
}

// FuelData is the petrol-station view.
type FuelData struct {
	Currency  string            `json:"currency"`
	Freshness string            `json:"freshness"`
	Stations  []FuelStationData `json:"stations"`
}

// FuelStationData is one forecourt and its prices.
type FuelStationData struct {
	Name           string          `json:"name"`
	Brand          string          `json:"brand"`
	Address        string          `json:"address"`
	Postcode       string          `json:"postcode"`
	DistanceMetres *int            `json:"distance_metres,omitempty"`
	Prices         []FuelPriceData `json:"prices"`
}

// FuelPriceData is one grade price in pence per litre.
type FuelPriceData struct {
	Grade         string `json:"grade"`
	Label         string `json:"label"`
	PencePerLitre int    `json:"pence_per_litre"`
}

// WeatherData is the forecast view, bounded to current and daily values.
type WeatherData struct {
	Location  string            `json:"location,omitempty"`
	Timezone  string            `json:"timezone"`
	Freshness string            `json:"freshness"`
	Current   *WeatherPointData `json:"current,omitempty"`
	Daily     []WeatherDayData  `json:"daily,omitempty"`
}

// WeatherPointData is one current forecast point.
type WeatherPointData struct {
	Time                     time.Time `json:"time"`
	Condition                string    `json:"condition"`
	Temperature              *float64  `json:"temperature,omitempty"`
	FeelsLike                *float64  `json:"feels_like,omitempty"`
	Humidity                 *float64  `json:"humidity,omitempty"`
	Wind                     *float64  `json:"wind,omitempty"`
	PrecipitationProbability *float64  `json:"precipitation_probability,omitempty"`
}

// WeatherDayData is one daily forecast summary.
type WeatherDayData struct {
	Date                     string   `json:"date"`
	Condition                string   `json:"condition"`
	High                     *float64 `json:"high,omitempty"`
	Low                      *float64 `json:"low,omitempty"`
	PrecipitationProbability *float64 `json:"precipitation_probability,omitempty"`
	Sunrise                  *string  `json:"sunrise,omitempty"`
	Sunset                   *string  `json:"sunset,omitempty"`
}

// AirQualityData is the current air-quality view.
type AirQualityData struct {
	Location  string                  `json:"location,omitempty"`
	Index     *float64                `json:"index,omitempty"`
	Category  string                  `json:"category"`
	Dominant  string                  `json:"dominant,omitempty"`
	Freshness string                  `json:"freshness"`
	Current   *model.AirQualityValues `json:"current,omitempty"`
	Pollen    model.AirQualityPollen  `json:"pollen"`
}

// projectResources maps known capability contracts to useful views and leaves an unknown
// future contract readable as its original JSON payload.
func projectResources(resources []model.Resource) []Data {
	out := make([]Data, 0, len(resources))
	for _, resource := range resources {
		out = append(out, projectResource(resource))
	}
	return out
}

func projectResource(resource model.Resource) Data {
	base := Data{ContractVersion: resource.ContractVersion, ResourceID: resource.ResourceID, Revision: resource.Revision}
	var schedule model.WasteSchedule
	if resource.Decode(&schedule) == nil && schedule.ContractVersion == model.WasteCapability && schedule.Revision > 0 {
		base.Kind = "waste_collection"
		base.Values = buildWasteData(schedule, time.Now())
		return base
	}
	var alerts model.WeatherAlerts
	if resource.Decode(&alerts) == nil && alerts.Validate() == nil {
		base.Kind = "weather_alerts"
		base.Values = buildAlertsData(alerts)
		return base
	}
	var fuel model.FuelPrices
	if resource.Decode(&fuel) == nil && fuel.Validate() == nil {
		base.Kind = "fuel_prices"
		base.Values = buildFuelData(fuel)
		return base
	}
	var weather model.WeatherForecast
	if resource.Decode(&weather) == nil && weather.Validate() == nil {
		base.Kind = "weather_forecast"
		base.Values = buildWeatherData(weather)
		return base
	}
	var air model.AirQualityForecast
	if resource.Decode(&air) == nil && air.Validate() == nil {
		base.Kind = "air_quality"
		base.Values = AirQualityData{
			Location: air.Location, Index: air.Index, Category: air.Category,
			Dominant: air.Dominant, Freshness: air.Freshness, Current: air.Current, Pollen: air.Pollen,
		}
		return base
	}
	base.Kind = "unknown"
	if data, err := resource.MarshalJSON(); err == nil {
		base.Values = json.RawMessage(data)
	}
	return base
}

func buildWasteData(schedule model.WasteSchedule, now time.Time) WasteData {
	schedule = schedule.Project(now)
	today, _ := model.WasteCalendarDate(now)
	out := WasteData{Timezone: schedule.Timezone, Freshness: schedule.Freshness, Services: make([]WasteServiceData, 0, len(schedule.Services)), Upcoming: []WasteDateData{}}
	for _, service := range schedule.Services {
		serviceData := WasteServiceData{
			Name: service.Name, WasteType: service.WasteType, BinColour: stringValue(service.BinColour),
			Container: stringValue(service.Container), Dates: append([]string(nil), service.Dates...),
		}
		if serviceData.Dates == nil {
			serviceData.Dates = []string{}
		}
		for _, date := range service.Dates {
			if date < today {
				continue
			}
			if serviceData.NextDate == "" {
				serviceData.NextDate = date
			}
			out.Upcoming = append(out.Upcoming, WasteDateData{Date: date, Name: service.Name, WasteType: service.WasteType})
		}
		out.Services = append(out.Services, serviceData)
	}
	sort.SliceStable(out.Upcoming, func(i, j int) bool {
		if out.Upcoming[i].Date == out.Upcoming[j].Date {
			return out.Upcoming[i].Name < out.Upcoming[j].Name
		}
		return out.Upcoming[i].Date < out.Upcoming[j].Date
	})
	return out
}

func buildAlertsData(alerts model.WeatherAlerts) AlertsData {
	out := AlertsData{Status: string(alerts.Status), Freshness: string(alerts.Freshness), Warnings: make([]AlertData, 0, len(alerts.Warnings))}
	for _, warning := range alerts.Warnings {
		out.Warnings = append(out.Warnings, AlertData{
			Severity: string(warning.Severity), Level: string(warning.Level), Type: warning.Type,
			Headline: warning.Headline, Description: warning.Description, Instruction: warning.Instruction,
			Areas: append([]string(nil), warning.Areas...), ValidFrom: warning.ValidFrom, ValidTo: warning.ValidTo,
		})
	}
	return out
}

func buildFuelData(fuel model.FuelPrices) FuelData {
	out := FuelData{Currency: fuel.Currency, Freshness: fuel.Freshness, Stations: make([]FuelStationData, 0, len(fuel.Stations))}
	for _, station := range fuel.Stations {
		stationData := FuelStationData{
			Name: station.Name, Brand: station.Brand, Address: station.Address, Postcode: station.Postcode,
			DistanceMetres: station.DistanceMetres, Prices: make([]FuelPriceData, 0, len(station.Prices)),
		}
		for _, price := range station.Prices {
			stationData.Prices = append(stationData.Prices, FuelPriceData{Grade: string(price.Grade), Label: price.Label, PencePerLitre: price.PencePerLitre})
		}
		out.Stations = append(out.Stations, stationData)
	}
	return out
}

func buildWeatherData(weather model.WeatherForecast) WeatherData {
	out := WeatherData{Location: weather.Location, Timezone: weather.Timezone, Freshness: weather.Freshness, Daily: make([]WeatherDayData, 0, len(weather.Daily))}
	if weather.Current != nil {
		out.Current = &WeatherPointData{
			Time: weather.Current.Time, Condition: weather.Current.Condition,
			Temperature: weather.Current.Temperature, FeelsLike: weather.Current.FeelsLike,
			Humidity: weather.Current.Humidity, Wind: weather.Current.Wind,
			PrecipitationProbability: weather.Current.PrecipitationProbability,
		}
	}
	for _, day := range weather.Daily {
		out.Daily = append(out.Daily, WeatherDayData{
			Date: day.Date, Condition: day.Condition, High: day.High, Low: day.Low,
			PrecipitationProbability: day.PrecipitationProbability, Sunrise: day.Sunrise, Sunset: day.Sunset,
		})
	}
	return out
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
