/** Stable weather source identity; values remain in the integration resource. */
export interface WeatherCurrentReference {
  kind: 'weather';
  instance_id: string;
  resource_id: string;
}

/** Stable identities for the separate compact Home readings derived from the forecast. */
export interface WeatherMetricReference {
  kind: 'weather_high_low' | 'weather_rain' | 'weather_uv';
  instance_id: string;
  resource_id: string;
}

/** All weather placement kinds; existing `weather` layouts stay readable. */
export type WeatherReference = WeatherCurrentReference | WeatherMetricReference;
