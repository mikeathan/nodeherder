import { numericStats } from './numeric';
import { historyResolutionWidth, type HistoryPoint, type HistorySeries } from './types';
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

/** Convert values and bucket extrema into display units; nonlinear means are approximate. */
export function statisticsDisplaySeries(series: HistorySeries, expose: Expose): HistorySeries {
  const convert = (value: number | undefined) =>
    value === undefined ? undefined : displayNumber(expose, value);
  return {
    ...series,
    unit: historyDisplayUnit(series, expose),
    data: series.data.map((point) => {
      const min = convert(point.min);
      const max = convert(point.max);
      return {
        ...point,
        // Some display conversions are inverse (mired → kelvin). Convert both extrema,
        // then order them so the minimum never exceeds the maximum.
        value: typeof point.value === 'number' ? displayNumber(expose, point.value) : point.value,
        min: min === undefined || max === undefined ? min : Math.min(min, max),
        max: min === undefined || max === undefined ? max : Math.max(min, max),
        last: convert(point.last),
      };
    }),
  };
}

export type DailyHistoryBucket = {
  start: number; end: number; min: number | null; avg: number | null;
  max: number | null; last: number | null; count: number; partial: boolean;
};
export function coveredHistoryWindow(series: HistorySeries) {
  if (!series.data.length) return null;
  return {
    from: series.data[0].timestamp,
    // Aggregated buckets cover their full width; raw samples cover only their instant.
    to: series.data[series.data.length - 1].timestamp + historyResolutionWidth(series),
  };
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
  const width = historyResolutionWidth(series);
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
      const windowStart = Math.max(start, series.from);
      const overlaps = width > 0 ? point.timestamp + width > windowStart : point.timestamp >= windowStart;
      if (overlaps && point.timestamp <= series.to) points.push(point);
    }
    const stats = numericStats(points);
    const count = points.reduce((total, p) => total + (typeof p.value === 'number' && Number.isFinite(p.value) ? p.count ?? 1 : 0), 0);
    // A bucket can cross a hub midnight (notably UTC-aligned 1h buckets in half-hour zones);
    // the day cannot claim exact aggregates then, so surface it as partial.
    const spills = width > 0 && points.some((p) => p.timestamp < start || p.timestamp + width > end);
    result.push({ start, end, min: stats?.min ?? null, avg: stats?.avg ?? null, max: stats?.max ?? null,
      last: stats?.last ?? null, count,
      partial: start < series.from || end > series.to || spills ||
        (series.partial && (!covered || end > covered.to)) });
  }
  return result;
}
