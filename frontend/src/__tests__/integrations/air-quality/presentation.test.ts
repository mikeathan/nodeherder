import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { airQualityPresenter } from '@/integrations/air-quality/presentation';
import type { AirQualityForecast } from '@/types/integrations/air-quality';
import type { ConnectionInstance } from '@/types/integrations';

const example: AirQualityForecast = JSON.parse(
  readFileSync(resolve(__dirname, '../../fixtures/integrations/airquality.json'), 'utf8')
);

function instance(overrides: Partial<ConnectionInstance> = {}): ConnectionInstance {
  return {
    credential_slots: [],
    runs: [],
    id: 'instance',
    name: 'Air quality',
    provider_key: 'air_quality/open_meteo',
    revision: 1,
    etag: 'etag',
    enabled: true,
    status: 'ready',
    postcode: '',
    credential_configured: false,
    resources: [],
    schedule: null,
    last_error: null,
    updated_at: '2026-11-03T12:00:00Z',
    ...overrides,
  };
}

test('the compact card exposes category, index and icon-led pollutant rows', () => {
  const source = airQualityPresenter.sources(instance(), example)[0];
  expect(source.value).toBe('Fair · European AQI 25');
  expect(source.origin).toBe('Sheffield');
  expect(source.rows.map((row) => row.title)).toEqual(['PM2.5', 'PM10', 'Pollen']);
  expect(source.rows[0].value).toBe('12 µg/m³');
  expect(source.rows[1].value).toBe('20 µg/m³');
  expect(source.rows[2].value).toBe('Grass 3 grains/m³');
  expect(source.rows.every((row) => row.icon)).toBe(true);
});

test('the compact card reports stale data and omits missing values', () => {
  const stale: AirQualityForecast = structuredClone(example);
  stale.freshness = 'stale';
  stale.current = null;
  stale.hourly[0].pm2_5 = null;
  stale.hourly[0].pm10 = null;
  stale.pollen = {
    alder: null,
    birch: null,
    grass: null,
    mugwort: null,
    olive: null,
    ragweed: null,
  };
  const sources = airQualityPresenter.sources(instance(), stale);
  const source = sources[0];
  expect(source.status).toBe('Needs refreshing');
  expect(source.warning).toBe(true);
  expect(source.rows).toEqual([]);
  expect(sources[1].tile).toMatchObject({ label: 'PM2.5', value: '—' });
  expect(sources[2].tile).toMatchObject({ label: 'PM10', value: '—' });
  expect(sources[3].tile).toMatchObject({ label: 'Pollen', value: '—' });
});

test('individual air-quality readings expose compact tiles', () => {
  const sources = airQualityPresenter.sources(instance(), example);
  expect(sources.map((source) => source.reference.kind)).toEqual([
    'air_quality',
    'air_quality_pm25',
    'air_quality_pm10',
    'air_quality_pollen',
  ]);
  expect(sources[0].tile).toMatchObject({
    label: 'Air quality',
    value: '25',
    unit: 'European AQI',
    tag: { label: 'Fair', tone: 'info' },
    accent: 'air',
  });
  expect(sources[1].tile).toMatchObject({ label: 'PM2.5', value: '12 µg/m³', accent: 'air' });
  expect(sources[2].tile).toMatchObject({ label: 'PM10', value: '20 µg/m³', accent: 'air' });
  expect(sources[3].tile).toMatchObject({ label: 'Pollen', value: 'Grass', unit: '3 grains/m³', accent: 'energy' });
  for (const source of sources.slice(1)) expect(source.rows).toEqual([]);
});
