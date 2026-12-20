/*
 * Synthetic integration signal catalog for browser automation editor tests (spec 131).
 * Mirrors the sanitized backend DTO; no household/provider data or credentials.
 */
export function getAutomationSignalCatalog() {
  return {
    instances: [
      {
        id: 'mock-air-quality',
        name: 'Home air quality',
        provider_key: 'air_quality/open_meteo',
        capability: 'air_quality/v1',
        enabled: true,
        status: 'ready',
        freshness: 'fresh',
        updated_at: '2026-12-19T12:00:00Z',
        signals: [
          {
            id: 'category',
            label: 'Air quality category',
            kind: 'enum',
            options: [
              { value: 'good', label: 'Good' },
              { value: 'fair', label: 'Fair' },
              { value: 'moderate', label: 'Moderate' },
              { value: 'poor', label: 'Poor' },
            ],
            available: true,
            value: { kind: 'enum', text: 'poor' },
          },
          {
            id: 'index',
            label: 'Air quality index',
            kind: 'number',
            unit: 'AQI',
            available: true,
            value: { kind: 'number', number: 72 },
          },
        ],
      },
      {
        id: 'mock-weather',
        name: 'Home weather',
        provider_key: 'weather/open_meteo',
        capability: 'weather_forecast/v1',
        enabled: true,
        status: 'ready',
        freshness: 'fresh',
        updated_at: '2026-12-19T12:00:00Z',
        signals: [
          {
            id: 'current.condition',
            label: 'Current condition',
            kind: 'enum',
            options: [
              { value: 'clear', label: 'Clear' },
              { value: 'cloudy', label: 'Cloudy' },
              { value: 'rain', label: 'Rain' },
              { value: 'snow', label: 'Snow' },
            ],
            available: true,
            value: { kind: 'enum', text: 'rain' },
          },
          {
            id: 'current.temperature',
            label: 'Current temperature',
            kind: 'number',
            unit: '°C',
            available: true,
            value: { kind: 'number', number: 12.5 },
          },
        ],
      },
      {
        id: 'mock-alerts',
        name: 'Weather warnings',
        provider_key: 'alerts/met_office',
        capability: 'weather_alerts/v1',
        enabled: true,
        status: 'ready',
        freshness: 'fresh',
        updated_at: '2026-12-19T12:00:00Z',
        signals: [
          {
            id: 'status',
            label: 'Alert status',
            kind: 'enum',
            options: [
              { value: 'active', label: 'Active' },
              { value: 'none', label: 'None' },
            ],
            available: true,
            value: { kind: 'enum', text: 'active' },
          },
          {
            id: 'highest_severity',
            label: 'Highest alert severity',
            kind: 'enum',
            ordered: true,
            options: [
              { value: 'none', label: 'None', rank: 0 },
              { value: 'minor', label: 'Minor', rank: 1 },
              { value: 'moderate', label: 'Moderate', rank: 2 },
              { value: 'severe', label: 'Severe', rank: 3 },
              { value: 'extreme', label: 'Extreme', rank: 4 },
              { value: 'unknown', label: 'Unknown' },
            ],
            available: true,
            value: { kind: 'enum', text: 'severe' },
          },
        ],
      },
      {
        id: 'mock-stale-fuel',
        name: 'Stale fuel prices',
        provider_key: 'fuel_prices/fuel_finder',
        capability: 'fuel_prices/v1',
        enabled: false,
        status: 'disabled',
        freshness: 'stale',
        updated_at: '2026-12-18T09:00:00Z',
        signals: [
          {
            id: 'cheapest.e10',
            label: 'Cheapest E10',
            kind: 'number',
            unit: 'p/L',
            available: false,
          },
        ],
      },
    ],
  };
}
