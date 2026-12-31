package airquality

// Exposes a validated air-quality forecast as Home placement sources.

import model "node-herder/models/integrations"

// Sources exposes the headline and individual pollutant/pollen references after domain
// validation. The headline source stays first for existing Home layouts; descendants let Home
// place each reading as its own compact tile without introducing a new persisted reference field.
func (Adapter) Sources(resource model.Resource) ([]model.SourceReference, error) {
	if _, err := decodeForecast(resource); err != nil {
		return nil, err
	}
	return []model.SourceReference{
		{Kind: "air_quality", ResourceID: resource.ResourceID},
		{Kind: "air_quality_pm25", ResourceID: resource.ResourceID},
		{Kind: "air_quality_pm10", ResourceID: resource.ResourceID},
		{Kind: "air_quality_pollen", ResourceID: resource.ResourceID},
	}, nil
}
