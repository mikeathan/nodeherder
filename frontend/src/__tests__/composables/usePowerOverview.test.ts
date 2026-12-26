import { effectScope, nextTick, ref } from 'vue';
import { store } from '@/store';
import { acquireHistory } from '@/services/history.service';
import { usePowerOverview } from '@/composables/usePowerOverview';
import { safeStorage } from '@/utils/storage';
import { sensorKey, POWER_EXCLUDED_STORAGE_KEY } from '@/domain/power/sensors';
import type { HistoryRange } from '@/domain/history/range';
import type { HistoryRequest, HistorySeries } from '@/domain/history/types';
import type { Device, Expose } from '@/types/device';

jest.mock('@/services/history.service', () => ({
  acquireHistory: jest.fn(),
  resetHistoryRequests: jest.fn(),
}));
const acquire = acquireHistory as jest.MockedFunction<typeof acquireHistory>;

function expose(name: string, unit: string, data: unknown): Expose {
  return {
    name,
    description: '',
    unit,
    data,
    type: 'numeric',
    category: 'measurement',
    access_mode: 'read',
    attributes: null,
    values: null,
  } as Expose;
}

function device(id: string, exposes: Expose[], name = id): Device {
  return {
    id,
    friendly_name: name,
    description: '',
    connection_type: 'mqtt',
    power_source: 'mains (single phase)',
    last_seen: new Date().toISOString(),
    availability: 'online',
    exposes: Object.fromEntries(exposes.map((item) => [item.name, item])),
    properties: {},
  } as unknown as Device;
}

function energySeries(deviceId: string, values: number[], from: number, to: number): HistorySeries {
  return {
    name: 'energy',
    type: 'numeric',
    unit: 'kWh',
    from,
    to,
    partial: false,
    resolution: 'raw',
    data: values.map((value, index) => ({
      timestamp: from + ((to - from) * index) / (values.length - 1),
      value,
    })),
  };
}

function handle(series: HistorySeries[], reject?: Error) {
  const release = jest.fn();
  return {
    promise: reject ? Promise.reject(reject) : Promise.resolve(series),
    release,
  };
}

const flush = async () => {
  for (let i = 0; i < 6; i++) await Promise.resolve();
  await nextTick();
};

const range = (from: number, to: number) => ref<HistoryRange | null>({ from, to });

beforeEach(() => {
  jest.restoreAllMocks();
  jest.spyOn(safeStorage, 'getItem').mockReturnValue(null);
  jest.spyOn(safeStorage, 'setItem').mockImplementation(() => undefined);
  jest.spyOn(safeStorage, 'removeItem').mockImplementation(() => undefined);
  acquire.mockReset();
  store.commit('hub/setDevices', []);
  store.commit('ws/setConnectionStatus', 'connected');
});

afterEach(() => {
  for (const scope of scopes.splice(0)) scope.stop();
  jest.restoreAllMocks();
  store.commit('hub/setDevices', []);
  store.commit('ws/setConnectionStatus', 'disconnected');
});

const scopes: ReturnType<typeof effectScope>[] = [];
function openOverview(selected: ReturnType<typeof range>) {
  const scope = effectScope();
  scopes.push(scope);
  return scope.run(() => usePowerOverview(selected))!;
}

test('discovers generic electricity sensors, aggregates live gauges and persists sensor exclusions', async () => {
  const now = Date.now();
  const from = now - 3_600_000;
  const to = now;
  store.commit('hub/setDevices', [
    device('plug', [
      expose('power', 'kW', 1.2),
      expose('current', 'A', 5.2),
      expose('energy', 'kWh', 10),
      expose('energy_today', 'kWh', 0.5),
    ], 'Kitchen plug'),
  ]);
  acquire.mockReturnValue(handle([energySeries('plug', [10, 11, 12], from, to)]));
  const overview = openOverview(range(from, to));
  await flush();

  expect(overview.sensors.value.map((sensor) => [sensor.quantity, sensor.role])).toEqual([
    ['power', 'instant'],
    ['current', 'instant'],
    ['energy', 'counter'],
    ['energy', 'period'],
  ]);
  expect(overview.gauges.value).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ quantity: 'power', aggregateLabel: 'Total', value: 1200, reporting: 1, total: 1 }),
      expect.objectContaining({ quantity: 'current', aggregateLabel: 'Total', value: 5.2, reporting: 1, total: 1 }),
    ])
  );
  expect(acquire).toHaveBeenCalledTimes(1);
  const request = acquire.mock.calls[0][0] as HistoryRequest;
  expect(request).toMatchObject({ deviceId: 'plug', exposes: ['energy'], from, to });
  expect(overview.energy.value).toMatchObject({ totalKwh: 2, partial: false, totalCount: 1, pendingCount: 0, errorCount: 0 });
  expect(overview.chartBuckets.value).toHaveLength(12);
  expect(overview.contributions.value[0]).toMatchObject({ kwh: 2, share: 1 });

  const powerKey = sensorKey('plug', 'power');
  overview.toggleSensor(powerKey);
  expect(overview.excludedKeys.value.has(powerKey)).toBe(true);
  expect(safeStorage.setItem).toHaveBeenCalledWith(
    POWER_EXCLUDED_STORAGE_KEY,
    expect.stringContaining('"expose":"power"')
  );
  expect(overview.gauges.value.some((gauge) => gauge.quantity === 'power')).toBe(false);

  overview.includeAll();
  expect(overview.excludedKeys.value.size).toBe(0);
  expect(safeStorage.removeItem).toHaveBeenCalledWith(POWER_EXCLUDED_STORAGE_KEY);
  expect(overview.gauges.value.find((gauge) => gauge.quantity === 'power')).toBeDefined();
});

test('isolates per-counter failures, releases superseded range handles and ignores late replies', async () => {
  const now = Date.now();
  const firstRange = range(now - 3_600_000, now);
  store.commit('hub/setDevices', [
    device('a', [expose('energy', 'kWh', 1)], 'Meter A'),
    device('b', [expose('energy', 'kWh', 2)], 'Meter B'),
  ]);
  let resolveStale!: (value: HistorySeries[]) => void;
  const staleRelease = jest.fn();
  const failureRelease = jest.fn();
  acquire
    .mockReturnValueOnce({
      promise: new Promise<HistorySeries[]>((resolve) => { resolveStale = resolve; }),
      release: staleRelease,
    })
    .mockReturnValueOnce({ promise: Promise.reject(new Error('History is busy.')), release: failureRelease })
    .mockReturnValueOnce(handle([energySeries('a', [1, 3], now - 60_000, now)]))
    .mockReturnValueOnce(handle([energySeries('b', [2, 4], now - 60_000, now)]));
  const overview = openOverview(firstRange);
  await flush();
  expect(overview.energy.value).toMatchObject({ totalCount: 2, errorCount: 1, pendingCount: 1 });
  expect(overview.entries.value['["a","energy"]']?.status).toBe('loading');
  expect(overview.entries.value['["b","energy"]']?.error).toBe('History is busy.');

  firstRange.value = { from: now - 60_000, to: now };
  await nextTick();
  expect(staleRelease).toHaveBeenCalled();
  await flush();
  expect(overview.energy.value).toMatchObject({ totalKwh: 4, errorCount: 0, pendingCount: 0 });
  resolveStale([energySeries('a', [1, 99], firstRange.value.from, firstRange.value.to)]);
  await flush();
  expect(overview.energy.value.totalKwh).toBe(4);
});

test('retries one failed sensor and stays idle while offline before loading on reconnect', async () => {
  const now = Date.now();
  const selected = range(now - 3_600_000, now);
  store.commit('hub/setDevices', [device('a', [expose('energy', 'kWh', 1)], 'Meter A')]);
  store.commit('ws/setConnectionStatus', 'disconnected');
  acquire.mockReturnValue(handle([energySeries('a', [1, 2], selected.value!.from, selected.value!.to)]));
  const overview = openOverview(selected);
  await flush();
  expect(acquire).not.toHaveBeenCalled();
  expect(overview.energy.value.totalKwh).toBeNull();

  store.commit('ws/setConnectionStatus', 'connected');
  await flush();
  expect(acquire).toHaveBeenCalledTimes(1);
  expect(overview.energy.value.totalKwh).toBe(1);

  // Retry one sensor after a failure without discarding the other loaded result.
  acquire.mockReturnValueOnce({ promise: Promise.reject(new Error('Temporary failure')), release: jest.fn() });
  overview.refresh();
  await flush();
  expect(overview.energy.value.totalKwh).toBeNull();
  expect(overview.energy.value.errorCount).toBe(1);
  acquire.mockReturnValueOnce(handle([energySeries('a', [1, 3], selected.value!.from, selected.value!.to)]));
  await overview.retrySensor(overview.sensors.value[0].key);
  await flush();
  expect(overview.energy.value).toMatchObject({ totalKwh: 2, errorCount: 0 });
});
