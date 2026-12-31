package weather

// Exposes a validated forecast as Home placement sources.

import model "node-herder/models/integrations"

// Sources exposes the forecast and its individual reading references after domain validation.
// The current-condition source stays first for existing Home layouts; the three metric kinds let
// Home place each reading as its own compact tile. Missing values remain representable and are
// rendered explicitly by the UI rather than being replaced with zero.
func (Adapter) Sources(resource model.Resource) ([]model.SourceReference, error) {
	if _, err := decodeForecast(resource); err != nil {
		return nil, err
	}
	return []model.SourceReference{
		{Kind: "weather", ResourceID: resource.ResourceID},
		{Kind: "weather_high_low", ResourceID: resource.ResourceID},
		{Kind: "weather_rain", ResourceID: resource.ResourceID},
		{Kind: "weather_uv", ResourceID: resource.ResourceID},
	}, nil
}
