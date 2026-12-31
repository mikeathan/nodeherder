import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { homeCardTitle, homeIntegrationCard, homeIntegrationSources } from '@/domain/home/cards';
import { homeSourceKey } from '@/domain/home/layout';
import { homePickerChoices } from '@/domain/home/picker';
import type { ConnectionInstance, WasteSchedule } from '@/types/integrations';
import type { HomeCard } from '@/types/home';

const example = JSON.parse(
  readFileSync(
    resolve(__dirname, '../../../../../specs/032-external-integrations/contracts/waste_schedule.v1.examples.json'),
    'utf8'
  )
).exact;
const instance = (): Omit<ConnectionInstance, 'resources'> & { resources: WasteSchedule[] } => ({
  id: 'one',
  name: 'Bins',
  provider_key: 'waste_collection/whenisbins',
  revision: 1,
  etag: 'one',
  enabled: true,
  status: 'ready',
  postcode: 'XX1 1XX',
  credential_slots: [],
  credential_configured: false,
  runs: [],
  schedule: null,
  resources: [structuredClone(example)],
  last_error: null,
  updated_at: '2026-10-26T08:00:00Z',
});

test('all services and summary share accepted projection with stable source identity', () => {
  const item = instance();
  const before = structuredClone(item);
  const catalog = homeIntegrationSources([item]);
  expect(catalog.size).toBe(item.resources[0].services.length + 1);
  const entry = [...catalog.values()].find((item) => item.reference.kind === 'waste_service')!;
  const key = homeSourceKey(entry.reference);
  item.resources[0].services.reverse();
  expect(homeIntegrationSources([item]).get(key)?.title).toBe(entry.title);
  expect(before.resources[0].services).toHaveLength(item.resources[0].services.length);
});

test('missing/empty/unavailable states cannot silently become another service or guessed date', () => {
  const item = instance();
  const service = item.resources[0].services[0];
  service.date_state = 'unavailable';
  service.dates = [];
  const reference: HomeCard = {
    id: 'placement',
    kind: 'waste_service',
    panel: true,
    instance_id: item.id,
    resource_id: item.resources[0].resource_id,
    service_id: service.service_id,
  };
  expect(homeIntegrationCard(reference, homeIntegrationSources([item])).value).toBe('Dates unavailable');
  service.date_state = 'confirmed_empty';
  expect(homeIntegrationCard(reference, homeIntegrationSources([item])).value).toBe('None scheduled');
  const missing = { ...reference, service_id: 'removed' };
  expect(homeIntegrationCard(missing, homeIntegrationSources([item]))).toMatchObject({
    value: 'Unavailable',
    warning: true,
  });
  item.enabled = false;
  expect(homeIntegrationCard(reference, homeIntegrationSources([item])).status).toBe('Disabled');
});

test('weather sources keep resource identity and explicit unavailable placements', () => {
  const weather = JSON.parse(
    readFileSync(resolve(__dirname, '../../fixtures/integrations/weather.json'), 'utf8')
  );
  const bins = instance();
  const item: ConnectionInstance = { ...bins, provider_key: 'weather/open_meteo', resources: [weather] };
  const sources = homeIntegrationSources([item]);
  expect(sources.size).toBe(4);
  const entries = [...sources.values()];
  const entry = entries[0];
  expect(entries.map((source) => source.reference.kind)).toEqual([
    'weather',
    'weather_high_low',
    'weather_rain',
    'weather_uv',
  ]);
  expect(entry.reference.kind).toBe('weather');
  expect(entry.value).toContain('14°');
  expect(entry.icon?.props.condition).toBe(weather.current.condition);
  expect(entry.tile).toMatchObject({ label: 'Weather', value: '14°', note: 'Partly cloudy', accent: 'info' });
  expect(entries[1].tile).toMatchObject({ label: 'High / Low', value: '16°', unit: '/ 9°' });
  expect(entries[2].tile).toMatchObject({ label: 'Rain chance', value: '20%' });
  expect(entries[3].tile).toMatchObject({ label: 'UV max', value: '—' });
  expect(homePickerChoices('integrations', [], sources, []).map((choice) => choice.reference.kind)).toEqual([
    'weather',
    'weather_high_low',
    'weather_rain',
    'weather_uv',
  ]);
  const card: HomeCard = { ...entry.reference, id: 'weather-card', panel: true };
  expect(homeIntegrationCard(card, new Map())).toMatchObject({
    value: 'Unavailable',
    tile: { label: 'Weather', value: 'Unavailable', tone: 'warn' },
  });
  item.last_error = { code: 'credential_required', message: 'This provider requires a credential.' };
  expect([...homeIntegrationSources([item]).values()][0]).toMatchObject({
    error: true,
    status: 'This provider requires a credential.',
  });
});


test('bin picker offers each service while existing summary and service cards remain available', () => {
  const sources = homeIntegrationSources([instance()]);
  const choices = homePickerChoices('integrations', [], sources, []);
  expect(choices.map((choice) => choice.reference.kind)).toEqual(
    instance().resources[0].services.map(() => 'waste_service')
  );
  expect(choices.every((choice) => choice.reference.kind === 'waste_service' && 'service_id' in choice.reference)).toBe(true);
  const summary = [...sources.values()].find((source) => source.reference.kind === 'waste_summary')!;
  expect(summary.selectable).toBe(false);
  expect(summary.tile).toMatchObject({ label: 'Bins', note: summary.tile?.note, accent: 'info' });
  const service = [...sources.values()].find((source) => source.reference.kind === 'waste_service')!;
  expect(service.tile).toMatchObject({ label: service.title, value: service.value, accent: 'info' });
  expect(service.tile?.tag?.label).toBe('Next');
  const card: HomeCard = { ...service.reference, id: 'existing', panel: true };
  expect(homeIntegrationCard(card, sources).title).toBe(service.title);
  const summaryCard: HomeCard = { ...summary.reference, id: 'old-summary', panel: true };
  expect(homeIntegrationCard(summaryCard, sources).tile?.value).toBeTruthy();
});

test('presence cards have a stable title without a source presentation', () => {
  expect(homeCardTitle({ id: 'p', kind: 'presence', device_id: 'radar', panel: true }, new Map())).toBe('Presence');
});
