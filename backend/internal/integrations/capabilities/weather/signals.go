package weather

import model "node-herder/models/integrations"

// Signals describes the stable scalar signals the weather forecast contract exposes to
// automations. Only current projected values are offered; time-relative/daily rollover signals
// require their own evaluation model.
func (Adapter) Signals() []model.SignalDescriptor {
	return []model.SignalDescriptor{
		{
			ID: "current.condition", Label: "Current condition", Kind: model.SignalKindEnum,
			Options: []model.SignalOption{
				{Value: model.WeatherConditionUnknown, Label: "Unknown"},
				{Value: model.WeatherConditionClear, Label: "Clear"},
				{Value: model.WeatherConditionPartlyCloudy, Label: "Partly cloudy"},
				{Value: model.WeatherConditionCloudy, Label: "Cloudy"},
				{Value: model.WeatherConditionFog, Label: "Fog"},
				{Value: model.WeatherConditionDrizzle, Label: "Drizzle"},
				{Value: model.WeatherConditionRain, Label: "Rain"},
				{Value: model.WeatherConditionSnow, Label: "Snow"},
				{Value: model.WeatherConditionShowers, Label: "Showers"},
				{Value: model.WeatherConditionThunderstorm, Label: "Thunderstorm"},
			},
		},
		weatherNumberSignal("current.temperature", "Current temperature", "°C"),
		weatherNumberSignal("current.feels_like", "Feels-like temperature", "°C"),
		weatherNumberSignal("current.humidity", "Current humidity", "%"),
		weatherNumberSignal("current.wind", "Current wind speed", "km/h"),
		weatherNumberSignal("current.gust", "Current wind gust", "km/h"),
		weatherNumberSignal("current.direction", "Current wind direction", "°"),
		weatherNumberSignal("current.precipitation_probability", "Current precipitation probability", "%"),
		weatherNumberSignal("current.precipitation", "Current precipitation", "mm"),
		weatherNumberSignal("current.uv", "Current UV index", ""),
	}
}

func weatherNumberSignal(id, label, unit string) model.SignalDescriptor {
	return model.SignalDescriptor{ID: id, Label: label, Kind: model.SignalKindNumber, Unit: unit}
}

// ReadSignal extracts one declared metric from a validated projected forecast. A nil current
// point or nil optional measurement is absent, never zero.
func (Adapter) ReadSignal(resource model.Resource, signal string) (model.SignalValue, bool, error) {
	forecast, err := decodeForecast(resource)
	if err != nil {
		return model.SignalValue{}, false, err
	}
	switch signal {
	case "current.condition", "current.temperature", "current.feels_like", "current.humidity",
		"current.wind", "current.gust", "current.direction", "current.precipitation_probability",
		"current.precipitation", "current.uv":
	default:
		return model.SignalValue{}, false, model.Fail("unknown_signal", "This integration signal is not supported.")
	}
	if forecast.Current == nil {
		return model.SignalValue{}, false, nil
	}
	if signal == "current.condition" {
		value, ok := model.EnumSignal(forecast.Current.Condition)
		return value, ok, nil
	}
	var measurement *float64
	switch signal {
	case "current.temperature":
		measurement = forecast.Current.Temperature
	case "current.feels_like":
		measurement = forecast.Current.FeelsLike
	case "current.humidity":
		measurement = forecast.Current.Humidity
	case "current.wind":
		measurement = forecast.Current.Wind
	case "current.gust":
		measurement = forecast.Current.Gust
	case "current.direction":
		measurement = forecast.Current.Direction
	case "current.precipitation_probability":
		measurement = forecast.Current.PrecipitationProbability
	case "current.precipitation":
		measurement = forecast.Current.Precipitation
	case "current.uv":
		measurement = forecast.Current.UV
	}
	value, ok := model.NumberSignal(measurement)
	return value, ok, nil
}
