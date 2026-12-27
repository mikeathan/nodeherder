import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import {
  connectionAttentionSummary,
  connectionEntryState,
  connectionEntryStatus,
  connectionIdentity,
  connectionMatchesQuery,
  connectionWidget,
  groupBoardInstances,
  moveBoardEntry,
  reconcileBoard,
} from '@/domain/integrations/connection-board';
import type { ConnectionBoardEntry, ConnectionCatalog, ConnectionInstance, WasteSchedule } from '@/types/integrations';
const examples = JSON.parse(
  readFileSync(
    resolve(__dirname, '../../../../../specs/032-external-integrations/contracts/waste_schedule.v1.examples.json'),
    'utf8'
  )
);
function instance(): Omit<ConnectionInstance, 'resources'> & { resources: WasteSchedule[] } {
  return {
    id: 'one',
    name: 'Bins',
    provider_key: 'waste_collection/whenisbins',
    revision: 1,
    etag: 'etag',
    enabled: true,
    status: 'ready',
    postcode: 'XX1 1XX',
    credential_slots: [],
    credential_configured: false,
    runs: [],
    schedule: null,
    resources: [structuredClone(examples.exact)],
    last_error: null,
    updated_at: '2026-10-23T12:00:00Z',
  };
}
test('reconciles missing/deleted/duplicate members without changing the accepted input', () => {
  const entries = [
    { instance_id: 'b', hidden: true },
    { instance_id: 'gone', hidden: false },
    { instance_id: 'b', hidden: false },
  ];
  expect(reconcileBoard(entries, ['a', 'b'])).toEqual([
    { instance_id: 'b', hidden: true },
    { instance_id: 'a', hidden: false },
  ]);
  expect(entries).toHaveLength(3);
});
test('movement uses visible order and preserves hidden placements', () => {
  const entries = [
    { instance_id: 'a', hidden: false },
    { instance_id: 'hidden', hidden: true },
    { instance_id: 'b', hidden: false },
  ];
  expect(moveBoardEntry(entries, 'a', 1).map((entry) => entry.instance_id)).toEqual(['b', 'hidden', 'a']);
  expect(moveBoardEntry(entries, 'a', -1)).toEqual(entries);
  expect(entries[0].instance_id).toBe('a');
});

test('group-aware movement skips other integration types', () => {
  const entries = [
    { instance_id: 'a', hidden: false },
    { instance_id: 'b', hidden: false },
    { instance_id: 'c', hidden: false },
  ];
  const types: Record<string, string> = { a: 'weather', b: 'waste_collection', c: 'weather' };
  expect(moveBoardEntry(entries, 'c', -1, (id) => types[id]).map((entry) => entry.instance_id)).toEqual([
    'c',
    'a',
    'b',
  ]);
  expect(moveBoardEntry(entries, 'a', 1, (id) => types[id]).map((entry) => entry.instance_id)).toEqual([
    'b',
    'c',
    'a',
  ]);
});
test('summary uses UK projected dates and distinguishes empty, exhausted and unavailable', () => {
  const item = instance();
  const resource = item.resources[0];
  resource.evaluated_at = '2026-10-24T23:30:00Z';
  resource.services[0].dates = ['2026-10-24', '2026-10-25'];
  expect(connectionWidget(item).rows[0].date).toBe('Sun 25 Oct');
  resource.services[0].dates = ['2026-10-24'];
  expect(connectionWidget(item).rows[0].date).toBe('No upcoming date');
  resource.services[0].date_state = 'confirmed_empty';
  resource.services[0].dates = [];
  expect(connectionWidget(item).rows[0].date).toBe('None scheduled');
  resource.services[0].date_state = 'unavailable';
  expect(connectionWidget(item).rows[0].date).toBe('Dates unavailable');
});
test('errors, disabled and pending are distinct, and unknown types have generic fallback', () => {
  const item = instance();
  item.resources = [];
  expect(connectionWidget(item).status).toBe('Waiting for collection dates');
  item.operation_id = 'operation';
  expect(connectionWidget(item).status).toBe('Checking for updates');
  item.last_error = { code: 'offline', message: 'Provider unavailable' };
  expect(connectionWidget(item).status).toBe('Provider unavailable');
  item.enabled = false;
  expect(connectionWidget(item).status).toBe('Disabled');
  item.enabled = true;
  item.operation_id = undefined;
  item.last_error = null;
  item.provider_key = 'future/example';
  expect(connectionWidget(item)).toMatchObject({ status: 'Waiting for information', rows: [] });
});

test('widget orders all resources chronologically before limiting to three services', () => {
  const item = instance();
  const resource = item.resources[0];
  resource.evaluated_at = '2026-10-26T12:00:00Z';
  const original = resource.services[0];
  resource.services = [
    { ...original, service_id: 'blue', dates: ['2026-11-17'] },
    { ...original, service_id: 'undated', date_state: 'unavailable', dates: [] },
    { ...original, service_id: 'black', dates: ['2026-10-27'] },
  ];
  item.resources.push({
    ...structuredClone(resource),
    resource_id: 'other-resource',
    services: [
      { ...original, service_id: 'brown', dates: ['2026-11-03'] },
      { ...original, service_id: 'later', dates: ['2027-01-01'] },
    ],
  });
  const before = structuredClone(item);
  const summary = connectionWidget(item);
  expect(summary.rows.map((row) => row.id.split('/').pop())).toEqual(['black', 'brown', 'blue']);
  expect(summary.remaining).toBe(2);
  expect(item).toEqual(before);
});

test('board filters distinguish ready, attention and disabled, and search summary values', () => {
  const item = instance();
  expect(connectionEntryState(item)).toBe('ready');
  expect(connectionEntryStatus(item)).toBe('ready');
  expect(connectionMatchesQuery(item, 'bins', null)).toBe(true);
  expect(connectionMatchesQuery(item, 'nothing', null)).toBe(false);
  item.resources[0].freshness = 'stale';
  expect(connectionEntryState(item)).toBe('stale');
  expect(connectionEntryStatus(item)).toBe('attention');
  item.last_error = { code: 'offline', message: 'Provider unavailable' };
  expect(connectionEntryState(item)).toBe('error');
  expect(connectionEntryStatus(item)).toBe('attention');
  item.enabled = false;
  expect(connectionEntryState(item)).toBe('disabled');
  expect(connectionEntryStatus(item)).toBe('disabled');
});

test('pending, stale, error and disabled states keep explicit precedence', () => {
  const item = instance();
  item.operation_id = 'operation';
  expect(connectionEntryState(item)).toBe('pending');
  expect(connectionEntryStatus(item)).toBe('ready');
  item.operation_id = undefined;
  item.resources[0].freshness = 'stale';
  expect(connectionEntryState(item)).toBe('stale');
  item.last_error = { code: 'offline', message: 'Provider unavailable' };
  expect(connectionEntryState(item)).toBe('error');
  item.enabled = false;
  expect(connectionEntryState(item)).toBe('disabled');
});

test('search matches catalog provider display names and attention summary stays bounded', () => {
  const item = instance();
  const catalog: ConnectionCatalog = {
    available: true,
    availability_error: null,
    types: [],
    providers: [
      {
        key: 'waste_collection/whenisbins',
        id: 'whenisbins',
        name: 'Hall Bins',
        integration_type: 'waste_collection',
        origin: 'https://example.test',
        available: true,
      },
    ],
  };
  expect(connectionMatchesQuery(item, 'WhenIsBins', null)).toBe(true);
  expect(connectionMatchesQuery(item, 'Hall Bins', catalog)).toBe(true);
  expect(connectionMatchesQuery(item, 'Hall Bins', null)).toBe(false);
  expect(connectionMatchesQuery(item, 'XX1 1XX', catalog)).toBe(true);

  const errored = { ...instance(), id: 'two', name: 'Alerts', last_error: { code: 'offline', message: 'Timeout' } };
  const stale = { ...instance(), id: 'three', name: 'Weather', resources: [{ ...structuredClone(examples.exact), freshness: 'stale' as const }] };
  expect(connectionAttentionSummary([item, errored, stale])).toContain('Alerts: Timeout');
  expect(connectionAttentionSummary([item])).toBe('');
  const extra = { ...errored, id: 'four', name: 'Fuel', last_error: { code: 'offline', message: 'Down' } };
  expect(connectionAttentionSummary([errored, stale, extra])).toContain('1 more');
});

test('identity uses provider as title for default names and keeps custom names primary', () => {
  expect(connectionIdentity({ name: 'Bin collections' }, 'Bin collections', 'WhenIsBins')).toEqual({
    title: 'WhenIsBins',
    typeLabel: 'Bin collections',
    providerLabel: '',
  });
  expect(connectionIdentity({ name: 'Bin collections' }, 'Bin collections', '')).toEqual({
    title: 'Bin collections',
    typeLabel: '',
    providerLabel: '',
  });
  expect(connectionIdentity({ name: 'My collection dates' }, 'Bin collections', 'WhenIsBins')).toEqual({
    title: 'My collection dates',
    typeLabel: 'Bin collections',
    providerLabel: 'WhenIsBins',
  });
  expect(connectionIdentity({ name: 'WhenIsBins' }, 'Bin collections', 'WhenIsBins')).toEqual({
    title: 'WhenIsBins',
    typeLabel: 'Bin collections',
    providerLabel: '',
  });
});

test('groups keep multiple same-type entries adjacent without changing entry order', () => {
  const waste = {
    ...instance(),
    id: 'waste',
    name: 'Bin collections',
    provider_key: 'waste_collection/whenisbins',
  };
  const weatherA = { ...instance(), id: 'weather-a', name: 'Weather', provider_key: 'weather/met_office' };
  const weatherB = { ...instance(), id: 'weather-b', name: 'Weather', provider_key: 'weather/open_meteo' };
  const entries: ConnectionBoardEntry[] = [
    { instance_id: 'waste', hidden: false },
    { instance_id: 'weather-a', hidden: false },
    { instance_id: 'weather-b', hidden: false },
    { instance_id: 'missing', hidden: false },
  ];
  const groups = groupBoardInstances(
    entries,
    new Map([
      [waste.id, waste],
      [weatherA.id, weatherA],
      [weatherB.id, weatherB],
    ]),
    null
  );
  expect(groups.map((group) => group.id)).toEqual(['weather', 'waste_collection']);
  expect(groups[0].items.map((item) => item.id)).toEqual(['weather-a', 'weather-b']);
  expect(groups[1].items.map((item) => item.id)).toEqual(['waste']);
});
