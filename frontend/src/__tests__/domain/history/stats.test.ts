import { dailyHistoryStats, statisticsDisplaySeries } from '@/domain/history/stats';
import type { Expose } from '@/types/device';
import { decimate, numericStats } from '@/domain/history/numeric';
import type { HistorySeries } from '@/domain/history/types';

const LONDON = 'Europe/London';
const base: HistorySeries = { name: 'temperature', type: 'numeric', unit: '°C', from: 0, to: 1, partial: false, data: [] };

test('hub days own midnight once and empty/all-null buckets remain missing', () => {
  const from = Date.parse('2026-01-01T12:00:00Z');
  const midnight = Date.parse('2026-01-02T00:00:00Z');
  const series = {
    ...base,
    from,
    to: Date.parse('2026-01-03T12:00:00Z'),
    data: [{ timestamp: from, value: 0 }, { timestamp: midnight, value: 10 }, { timestamp: midnight + 1, value: null }],
  };
  const buckets = dailyHistoryStats(series, LONDON);
  expect(buckets.map((b) => b.count)).toEqual([1, 1, 0]);
  expect(buckets[0]).toMatchObject({ min: 0, avg: 0, partial: true });
  expect(buckets[1]).toMatchObject({ min: 10, last: 10, partial: false });
  expect(buckets[2]).toMatchObject({ min: null, avg: null, partial: true });
  expect(dailyHistoryStats({ ...series, data: [{ timestamp: from, value: null }] }, LONDON)[0].avg).toBeNull();
});

test('raw sample basis differs from extrema decimation and truncated tails stay empty', () => {
  const from = Date.parse('2026-01-01T00:00:00Z');
  const data = Array.from({ length: 3000 }, (_, i) => ({ timestamp: from + i * 1000, value: i === 500 ? 100 : 1 }));
  const series = { ...base, from, to: from + 2 * 86400000, data, partial: true };
  const buckets = dailyHistoryStats(series, LONDON);
  expect(buckets[0]).toMatchObject({ min: 1, max: 100, count: 3000, partial: true });
  expect(buckets[0].avg).not.toBe(dailyHistoryStats({ ...series, data: decimate(data) }, LONDON)[0].avg);
  expect(buckets[1]).toMatchObject({ avg: null, count: 0, partial: true });
});

test('enumerates every hub date over spring DST without a fixed cap', () => {
  const from = Date.parse('2026-03-01T23:30:00Z'), to = from + 31 * 86400000;
  const buckets = dailyHistoryStats({ ...base, from, to }, LONDON);
  expect(buckets).toHaveLength(33);
  expect(buckets.some((b) => b.end - b.start === 23 * 3600000)).toBe(true);
  expect(buckets.at(-1)?.end).toBeGreaterThan(to);
  expect(buckets[0].partial).toBe(true);
});

test('nonlinear unit conversion precedes statistics and does not mutate stored samples', () => {
  const series = { ...base, name: 'color_temp', unit: 'mired', data: [{ timestamp: 0, value: 500 }, { timestamp: 1, value: 250 }] };
  const displayed = statisticsDisplaySeries(series, { name: 'color_temp', unit: 'mired' } as Expose);
  expect(displayed.unit).toBe('K');
  expect(dailyHistoryStats(displayed, LONDON)[0]).toMatchObject({ min: 2000, avg: 3000, max: 4000, count: 2 });
  expect(series.data[0].value).toBe(500);
});

test('autumn DST keeps the full 25-hour hub day', () => {
  const from = Date.parse('2026-10-24T23:00:00Z'), to = Date.parse('2026-10-26T00:00:00Z');
  const buckets = dailyHistoryStats({ ...base, from, to }, LONDON);
  expect(buckets).toHaveLength(1);
  expect(buckets[0].end - buckets[0].start).toBe(25 * 3600000);
  expect(buckets[0].partial).toBe(false);
});

test('midnight end creates no phantom day but retains real inclusive-end reports', () => {
  const from = Date.parse('2026-01-01T00:00:00Z'), to = Date.parse('2026-01-02T00:00:00Z');
  const sample = { timestamp: from + 3600000, value: 5 };
  const series = { ...base, from, to, data: [sample] };
  expect(dailyHistoryStats(series, LONDON)).toHaveLength(1);
  expect(dailyHistoryStats({ ...series, data: [] }, LONDON)).toHaveLength(1);
  for (const value of [0, 7, null]) {
    const buckets = dailyHistoryStats({ ...series, data: [sample, { timestamp: to, value }] }, LONDON);
    expect(buckets).toHaveLength(2);
    expect(buckets[1]).toMatchObject({ start: to, last: value, count: value === null ? 0 : 1, partial: true });
    expect(buckets.reduce((sum, b) => sum + b.count, 0)).toBe(value === null ? 1 : 2);
  }
});

test('statistics keep count-weighted means for aggregated buckets', () => {
  const from = Date.parse('2026-01-01T00:00:00Z');
  const series = {
    ...base,
    from,
    to: from + 86400000,
    resolution: '1m' as const,
    data: [
      { timestamp: from + 60000, value: 10, min: 5, max: 15, last: 15, count: 3 },
      { timestamp: from + 120000, value: 30, min: 30, max: 30, last: 30, count: 1 },
    ],
  };
  expect(dailyHistoryStats(series, LONDON)[0]).toMatchObject({ min: 5, max: 30, avg: 15, last: 30, count: 4 });
});

test('aggregated nonlinear extrema stay ordered and the bucket last sample is preserved', () => {
  const series = {
    ...base,
    name: 'color_temp',
    unit: 'mired',
    resolution: '1m' as const,
    data: [{ timestamp: 0, value: 300, min: 250, max: 500, last: 500, count: 2 }],
  };
  const displayed = statisticsDisplaySeries(series, { name: 'color_temp', unit: 'mired' } as Expose);
  expect(displayed.data[0]).toMatchObject({ min: 2000, max: 4000, last: 2000 });
  expect(numericStats(displayed.data)?.last).toBe(2000);
});

test('aggregated coverage includes the final bucket width for day boundaries', () => {
  const from = Date.parse('2026-01-01T00:00:00Z'), to = Date.parse('2026-01-02T00:00:00Z');
  const series = {
    ...base,
    from,
    to,
    resolution: '1h' as const,
    data: [{ timestamp: to - 3600000, value: 10, min: 5, max: 15, last: 15, count: 2 }],
  };
  expect(dailyHistoryStats(series, LONDON)[0]).toMatchObject({ partial: false });
});

test('an aggregated bucket overlapping the range start belongs to the first day', () => {
  const from = Date.parse('2026-01-01T00:30:00Z'), to = Date.parse('2026-01-01T03:00:00Z');
  const series = {
    ...base,
    from,
    to,
    resolution: '1h' as const,
    data: [
      { timestamp: Date.parse('2026-01-01T00:00:00Z'), value: 10, min: 5, max: 15, last: 15, count: 2 },
      { timestamp: Date.parse('2026-01-01T01:00:00Z'), value: 20, min: 20, max: 20, last: 20, count: 1 },
    ],
  };
  const buckets = dailyHistoryStats(series, LONDON);
  expect(buckets[0]).toMatchObject({ min: 5, max: 20, count: 3 });
});

test('a one-hour bucket crossing hub midnight marks the affected day partial', () => {
  // Local midnight in India is 18:30Z; this bucket runs 18:00–19:00Z and crosses it.
  const from = Date.parse('2026-06-01T18:30:00Z'), to = Date.parse('2026-06-02T18:30:00Z');
  const series = {
    ...base,
    from,
    to,
    resolution: '1h' as const,
    data: [{ timestamp: Date.parse('2026-06-02T18:00:00Z'), value: 10, min: 5, max: 15, last: 15, count: 2 }],
  };
  expect(dailyHistoryStats(series, 'Asia/Kolkata')[0].partial).toBe(true);
});
