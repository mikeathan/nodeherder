import { numericStats } from './numeric';
import type { HistoryPoint, HistorySeries } from './types';
import type { Expose } from '@/types/device';
import { displayNumber } from '@/domain/controls';
import { addDaysInZone, startOfDayInZone } from '@/domain/datetime/zone-calendar';

/**
 * The unit a numeric series should be presented in.
 *
 * Some exposes report a raw value whose meaningful unit differs from the wire unit: brightness is
 * a percentage and colour temperature arrives as mired but reads as kelvin. This is the single
 * owner of that mapping; components must not repeat the ternary.
 */
export function historyDisplayUnit(series: HistorySeries, expose: Expose): string {
  if (expose.name === 'brightness') return '%';
  if (expose.name === 'color_temp') return 'K';
  return series.unit;
}

/** Convert every raw sample before aggregation, including nonlinear mired → kelvin. */
export function statisticsDisplaySeries(series: HistorySeries, expose: Expose): HistorySeries {
  return {
    ...series,
    unit: historyDisplayUnit(series, expose),
    data: series.data.map((point) => ({
      ...point,
      value: typeof point.value === 'number' ? displayNumber(expose, point.value) : point.value,
    })),
  };
}

export type DailyHistoryBucket = {
  start: number; end: number; min: number | null; avg: number | null;
  max: number | null; last: number | null; count: number; partial: boolean;
};
export function coveredHistoryWindow(series: HistorySeries) {
  return series.data.length ? { from: series.data[0].timestamp, to: series.data[series.data.length - 1].timestamp } : null;
}

/**
 * Samples belong to [hub midnight, next hub midnight); the query itself includes its
 * end. Calendar days are 23 or 25 hours across DST because they are computed in the
 * hub zone, not by adding 24 hours.
 */
export function dailyHistoryStats(series: HistorySeries, zone: string): DailyHistoryBucket[] {
  if (series.type !== 'numeric') return [];
  let day = startOfDayInZone(series.from, zone);
  const result: DailyHistoryBucket[] = [];
  const covered = coveredHistoryWindow(series);
  let index = 0;
  // Inclusive query endpoints still own their calendar day, even for a null report.
  const hasEndReport = series.data.at(-1)?.timestamp === series.to;
  while (day < series.to || (day === series.to && hasEndReport)) {
    const start = day;
    day = addDaysInZone(day, 1, zone);
    const end = day;
    const points: HistoryPoint[] = [];
    while (index < series.data.length && series.data[index].timestamp < end) {
      const point = series.data[index++];
      if (point.timestamp >= Math.max(start, series.from) && point.timestamp <= series.to) points.push(point);
    }
    const stats = numericStats(points);
    const count = points.filter((p) => typeof p.value === 'number' && Number.isFinite(p.value)).length;
    result.push({ start, end, min: stats?.min ?? null, avg: stats?.avg ?? null, max: stats?.max ?? null,
      last: stats?.last ?? null, count,
      partial: start < series.from || end > series.to || (series.partial && (!covered || end > covered.to)) });
  }
  return result;
}
