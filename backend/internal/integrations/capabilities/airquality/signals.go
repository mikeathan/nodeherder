package airquality

import model "node-herder/models/integrations"

// Signals describes the scalar air-quality and pollen signals exposed to automations.
func (Adapter) Signals() []model.SignalDescriptor {
	pollenUnit := "grains/m³"
	return []model.SignalDescriptor{
		{
			ID: "category", Label: "Air quality category", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{
				{Value: model.AirQualityCategoryUnknown, Label: "Unknown"},
				{Value: model.AirQualityCategoryGood, Label: "Good"},
				{Value: model.AirQualityCategoryFair, Label: "Fair"},
				{Value: model.AirQualityCategoryModerate, Label: "Moderate"},
				{Value: model.AirQualityCategoryPoor, Label: "Poor"},
				{Value: model.AirQualityCategoryVeryPoor, Label: "Very poor"},
				{Value: model.AirQualityCategoryExtremelyPoor, Label: "Extremely poor"},
				{Value: model.AirQualityCategoryUnhealthySensitive, Label: "Unhealthy for sensitive groups"},
				{Value: model.AirQualityCategoryUnhealthy, Label: "Unhealthy"},
				{Value: model.AirQualityCategoryVeryUnhealthy, Label: "Very unhealthy"},
				{Value: model.AirQualityCategoryHazardous, Label: "Hazardous"},
			},
		},
		{ID: "index", Label: "Air quality index", Kind: model.SignalKindNumber, Unit: "AQI"},
		{
			ID: "dominant", Label: "Dominant pollutant", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{
				{Value: "pm2_5", Label: "PM2.5"},
				{Value: "pm10", Label: "PM10"},
				{Value: "ozone", Label: "Ozone"},
				{Value: "nitrogen_dioxide", Label: "Nitrogen dioxide"},
				{Value: "sulphur_dioxide", Label: "Sulphur dioxide"},
				{Value: "carbon_monoxide", Label: "Carbon monoxide"},
			},
		},
		airQualityNumberSignal("pm2_5", "PM2.5", "µg/m³"),
		airQualityNumberSignal("pm10", "PM10", "µg/m³"),
		airQualityNumberSignal("ozone", "Ozone", "µg/m³"),
		airQualityNumberSignal("nitrogen_dioxide", "Nitrogen dioxide", "µg/m³"),
		airQualityNumberSignal("sulphur_dioxide", "Sulphur dioxide", "µg/m³"),
		airQualityNumberSignal("carbon_monoxide", "Carbon monoxide", "µg/m³"),
		airQualityNumberSignal("pollen.alder", "Alder pollen", pollenUnit),
		airQualityNumberSignal("pollen.birch", "Birch pollen", pollenUnit),
		airQualityNumberSignal("pollen.grass", "Grass pollen", pollenUnit),
		airQualityNumberSignal("pollen.mugwort", "Mugwort pollen", pollenUnit),
		airQualityNumberSignal("pollen.olive", "Olive pollen", pollenUnit),
		airQualityNumberSignal("pollen.ragweed", "Ragweed pollen", pollenUnit),
	}
}

func airQualityNumberSignal(id, label, unit string) model.SignalDescriptor {
	return model.SignalDescriptor{ID: id, Label: label, Kind: model.SignalKindNumber, Unit: unit}
}

// ReadSignal extracts one declared scalar from a validated projected air-quality resource.
// Missing current measurements and out-of-season pollen are absent, never zero.
func (Adapter) ReadSignal(resource model.Resource, signal string) (model.SignalValue, bool, error) {
	forecast, err := decodeForecast(resource)
	if err != nil {
		return model.SignalValue{}, false, err
	}
	switch signal {
	case "category":
		value, ok := model.EnumSignal(forecast.Category)
		return value, ok, nil
	case "index":
		value, ok := model.NumberSignal(forecast.Index)
		return value, ok, nil
	case "dominant":
		value, ok := model.EnumSignal(forecast.Dominant)
		return value, ok, nil
	case "pm2_5", "pm10", "ozone", "nitrogen_dioxide", "sulphur_dioxide", "carbon_monoxide":
		if forecast.Current == nil {
			return model.SignalValue{}, false, nil
		}
		var measurement *float64
		switch signal {
		case "pm2_5":
			measurement = forecast.Current.PM25
		case "pm10":
			measurement = forecast.Current.PM10
		case "ozone":
			measurement = forecast.Current.Ozone
		case "nitrogen_dioxide":
			measurement = forecast.Current.NitrogenDioxide
		case "sulphur_dioxide":
			measurement = forecast.Current.SulphurDioxide
		case "carbon_monoxide":
			measurement = forecast.Current.CarbonMonoxide
		}
		value, ok := model.NumberSignal(measurement)
		return value, ok, nil
	case "pollen.alder", "pollen.birch", "pollen.grass", "pollen.mugwort", "pollen.olive", "pollen.ragweed":
		var measurement *float64
		switch signal {
		case "pollen.alder":
			measurement = forecast.Pollen.Alder
		case "pollen.birch":
			measurement = forecast.Pollen.Birch
		case "pollen.grass":
			measurement = forecast.Pollen.Grass
		case "pollen.mugwort":
			measurement = forecast.Pollen.Mugwort
		case "pollen.olive":
			measurement = forecast.Pollen.Olive
		case "pollen.ragweed":
			measurement = forecast.Pollen.Ragweed
		}
		value, ok := model.NumberSignal(measurement)
		return value, ok, nil
	default:
		return model.SignalValue{}, false, model.Fail("unknown_signal", "This integration signal is not supported.")
	}
}
