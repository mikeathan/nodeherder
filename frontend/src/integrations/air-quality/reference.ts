/** Stable Home/Panel headline reference owned by the air-quality capability. */
export interface AirQualityHeadlineReference {
  kind: 'air_quality';
  instance_id: string;
  resource_id: string;
}

/** Stable identities for individual compact Home air-quality readings. */
export interface AirQualityReadingReference {
  kind: 'air_quality_pm25' | 'air_quality_pm10' | 'air_quality_pollen';
  instance_id: string;
  resource_id: string;
}

/** All air-quality placement kinds; the headline reference stays readable for old layouts. */
export type AirQualityReference = AirQualityHeadlineReference | AirQualityReadingReference;
