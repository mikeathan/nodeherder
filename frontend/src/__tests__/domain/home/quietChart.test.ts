import type { HistorySeries } from '@/domain/history/types';
import { quietSparklinePoints } from '@/domain/home/quietChart';

const series = (data: unknown[], type: HistorySeries['type'] = 'numeric'): HistorySeries => ({
  name: 'temperature',
  type,
  unit: '°C',
  from: 0,
  to: 100,
  data: data as HistorySeries['data'],
  partial: false,
});

test('sparkline points use numeric history only and stay inside the padded view box', () => {
  const points = quietSparklinePoints(
    series([
      { timestamp: 0, value: 10 },
      { timestamp: 50, value: 20 },
      { timestamp: 100, value: 15 },
    ])
  )
    .split(' ')
    .map((point) => point.split(',').map(Number));
  expect(points).toHaveLength(3);
  expect(points[0]).toEqual([3, 45]);
  expect(points[1][1]).toBe(3);
  expect(points[2][0]).toBe(157);
  for (const [x, y] of points) {
    expect(x).toBeGreaterThanOrEqual(3);
    expect(x).toBeLessThanOrEqual(157);
    expect(y).toBeGreaterThanOrEqual(3);
    expect(y).toBeLessThanOrEqual(45);
  }
});

test('sparkline degrades to empty for missing, non-numeric or single-point series', () => {
  expect(quietSparklinePoints(undefined)).toBe('');
  expect(quietSparklinePoints(series([{ timestamp: 0, value: 10 }]))).toBe('');
  expect(quietSparklinePoints(series([{ timestamp: 0, value: 10 }, { timestamp: 10, value: null }, { timestamp: 20, value: 'x' }]))).toBe('');
  expect(quietSparklinePoints(series([{ timestamp: 0, value: true }, { timestamp: 10, value: false }], 'binary'))).toBe('');
  expect(
    quietSparklinePoints(series([{ timestamp: 0, value: 5 }, { timestamp: 50, value: 5 }]))
      .split(' ')
      .map((point) => Number(point.split(',')[1]))
  ).toEqual([24, 24]);
});
