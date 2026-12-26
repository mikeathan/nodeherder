import type { HistorySeries } from '@/domain/history/types';
import type { PowerSensor } from '@/domain/power/sensors';
import {
  contributionSlices,
  counterConsumption,
  overviewChartBuckets,
  summarizeEnergyCounters,
  type EnergySeriesInput,
} from '@/domain/power/overview';

function sensor(id: string, label = 'Energy'): PowerSensor {
  return {
    key: JSON.stringify([id, 'energy']),
    deviceId: id,
    deviceName: id,
    exposeName: 'energy',
    expose: { name: 'energy' } as never,
    label,
    quantity: 'energy',
    role: 'counter',
    originalUnit: 'kWh',
    factor: 1,
  };
}

function series(
  deviceId: string,
  points: Array<{ timestamp: number; value: number | null; last?: number }>,
  unit = 'kWh',
  from = 0,
  to = 100,
  partial = false
): HistorySeries {
  return {
    name: 'energy',
    type: 'numeric',
    unit,
    from,
    to,
    partial,
    resolution: 'raw',
    data: points.map((point) => ({ ...point, value: point.value })),
  };
}

function input(deviceId: string, data: HistorySeries | null, extra: Partial<EnergySeriesInput> = {}): EnergySeriesInput {
  return { sensor: sensor(deviceId), series: data, ...extra };
}

test('counter consumption sums same-range deltas and preserves missing, reset and zero semantics', () => {
  expect(counterConsumption(series('a', [{ timestamp: 0, value: 10 }, { timestamp: 50, value: 12 }, { timestamp: 100, value: 15 }]))).toEqual({
    observedKwh: 5,
    partial: false,
    hasData: true,
  });
  expect(counterConsumption(series('a', [{ timestamp: 10, value: 10 }, { timestamp: 90, value: 15 }]))).toMatchObject({
    observedKwh: 5,
    partial: true,
  });
  expect(counterConsumption(series('a', [{ timestamp: 0, value: 10 }, { timestamp: 50, value: 1 }, { timestamp: 100, value: 2 }]))).toMatchObject({
    observedKwh: 1,
    partial: true,
  });
  expect(counterConsumption(series('a', [{ timestamp: 0, value: 10 }, { timestamp: 50, value: null }, { timestamp: 100, value: 12 }]))).toMatchObject({
    observedKwh: null,
    partial: true,
    hasData: true,
  });
  expect(counterConsumption(series('a', [{ timestamp: 0, value: 10 }, { timestamp: 50, value: 10 }, { timestamp: 100, value: 10 }]))).toEqual({
    observedKwh: 0,
    partial: false,
    hasData: true,
  });
});

test('counter consumption converts Wh and uses the last reading of aggregated buckets', () => {
  const wh = series('a', [{ timestamp: 0, value: 1000 }, { timestamp: 50, value: 1250 }, { timestamp: 100, value: 1500 }], 'Wh');
  expect(counterConsumption(wh)).toMatchObject({ observedKwh: 0.5, partial: false });
  const aggregated = series('a', [
    { timestamp: 0, value: 10, last: 20 },
    { timestamp: 100, value: 12, last: 26 },
  ]);
  expect(counterConsumption(aggregated)).toEqual({ observedKwh: 6, partial: false, hasData: true });
  expect(counterConsumption(series('a', [{ timestamp: 0, value: 0 }, { timestamp: 100, value: 1 }], 'J'))).toEqual({
    observedKwh: null,
    partial: true,
    hasData: false,
  });
});

test('energy summary combines observed total with pending, error and partial coverage', () => {
  const ready = input('a', series('a', [{ timestamp: 0, value: 10 }, { timestamp: 100, value: 14 }]));
  const incomplete = input('b', series('b', [{ timestamp: 10, value: 5 }, { timestamp: 90, value: 8 }]));
  const pending = input('c', null, { loading: true });
  const failed = input('d', null, { failed: true });
  const summary = summarizeEnergyCounters([ready, incomplete, pending, failed]);
  expect(summary).toMatchObject({
    totalKwh: 7,
    partial: true,
    readyCount: 2,
    pendingCount: 1,
    errorCount: 1,
    totalCount: 4,
  });
  expect(summary.results.get(ready.sensor.key)?.observedKwh).toBe(4);
  expect(summarizeEnergyCounters([pending])).toMatchObject({ totalKwh: null, partial: true });
});

test('overview buckets sum observed values and mark incomplete buckets without fake zero', () => {
  const first = input('a', series('a', [
    { timestamp: 0, value: 0 }, { timestamp: 50, value: 2 }, { timestamp: 100, value: 4 },
  ], 'kWh', 0, 100));
  const second = input('b', series('b', [
    { timestamp: 0, value: 10 }, { timestamp: 50, value: 11 }, { timestamp: 100, value: 12 },
  ], 'kWh', 0, 100));
  const buckets = overviewChartBuckets([first, second], 0, 100, 2);
  expect(buckets).toHaveLength(2);
  expect(buckets[0]).toMatchObject({ index: 0, valueKwh: 3, partial: false, reported: 2, total: 2 });
  expect(buckets[1]).toMatchObject({ valueKwh: 3, partial: false, reported: 2, total: 2 });

  const half = overviewChartBuckets([first, input('c', null, { failed: true })], 0, 100, 2);
  expect(half[0]).toMatchObject({ valueKwh: 2, partial: true, reported: 1, total: 2 });
  expect(half[1]).toMatchObject({ valueKwh: 2, partial: true, reported: 1, total: 2 });
  expect(overviewChartBuckets([input('x', null)], 0, 100, 2).every((bucket) => bucket.valueKwh === null && bucket.partial)).toBe(true);
  expect(overviewChartBuckets([], 0, 100, 2).every((bucket) => bucket.total === 0 && bucket.valueKwh === null)).toBe(true);
  expect(overviewChartBuckets([first], 100, 100, 2)).toEqual([]);
  const retainedPartial = input('p', {
    ...series('p', [{ timestamp: 0, value: 0 }, { timestamp: 50, value: 2 }, { timestamp: 100, value: 4 }]),
    partial: true,
  });
  expect(overviewChartBuckets([retainedPartial], 0, 100, 2).every((bucket) => bucket.partial && bucket.valueKwh === 2)).toBe(true);
});

test('contribution slices rank positive meters, share total and combine the tail', () => {
  const entries = ['a', 'b', 'c', 'd'].map((id, index) =>
    input(id, series(id, [{ timestamp: 0, value: 0 }, { timestamp: 100, value: (index + 1) * 10 }]))
  );
  // zero-delivery meters never produce a slice
  entries.push(input('e', series('e', [{ timestamp: 0, value: 5 }, { timestamp: 100, value: 5 }])));
  const slices = contributionSlices(entries, 2);
  expect(slices).toHaveLength(3);
  expect(slices.map((slice) => slice.label)).toEqual(['d · Energy', 'c · Energy', 'Other (2 sensors)']);
  expect(slices[0].share).toBeCloseTo(40 / 100);
  expect(slices[2]).toMatchObject({ kwh: 30, share: 0.3, partial: false, count: 2 });
  expect(slices[0].kwh + slices[1].kwh + slices[2].kwh).toBe(100);
  expect(contributionSlices([input('e', series('e', [{ timestamp: 0, value: 5 }, { timestamp: 100, value: 5 }]))])).toEqual([]);
});
