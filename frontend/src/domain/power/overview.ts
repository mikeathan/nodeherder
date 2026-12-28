/*
 * Household electricity aggregation over the existing per-device history contract.
 *
 * These helpers only read validated `HistorySeries` responses. Missing samples,
 * counter resets, partial coverage and unsupported units stay visible as such; they
 * are never converted to measured zero and counter deltas never cross bucket edges.
 */
import type { HistoryPoint } from '@/domain/history/types';
import { energyBuckets } from '@/domain/history/energy';
import { powerUnitFactor, type PowerSensor } from './sensors';

/** Observed consumption of one cumulative counter over a period or bucket. */
export type CounterConsumption = {
  /** Observed kWh delta, or `null` when no valid delta exists. */
  observedKwh: number | null;
  /** True when endpoints, gaps, resets or the backend marked coverage incomplete. */
  partial: boolean;
  /** True when at least one finite counter reading was present. */
  hasData: boolean;
};

export type CounterSeries = {
  data: readonly HistoryPoint[];
  from: number;
  to: number;
  unit: string;
  partial?: boolean;
};

export type EnergySeriesInput = {
  sensor: PowerSensor;
  series: CounterSeries | null;
  /** True while the history request is still pending. */
  loading?: boolean;
  /** True when the history request failed or was unavailable. */
  failed?: boolean;
};

export type PowerEnergySummary = {
  /** Sum of observed counter deltas, or `null` when no counter has a valid delta. */
  totalKwh: number | null;
  /** True when any included counter is partial, pending or failed. */
  partial: boolean;
  readyCount: number;
  pendingCount: number;
  errorCount: number;
  totalCount: number;
  results: Map<string, CounterConsumption>;
};

export type PowerChartBucket = {
  index: number;
  start: number;
  end: number;
  /** Observed consumption from available counters; `null` when none contributed. */
  valueKwh: number | null;
  /** True when any counter is missing/partial for this bucket. */
  partial: boolean;
  /** Counters contributing a non-null bucket value. */
  reported: number;
  total: number;
};

export type ContributionSlice = {
  key: string;
  label: string;
  kwh: number;
  /** Fraction of the observed positive total, 0–1. */
  share: number;
  partial: boolean;
  /** Number of meters combined into this slice (more than one for `Other`). */
  count: number;
};

const MISSING_CONSUMPTION: CounterConsumption = { observedKwh: null, partial: true, hasData: false };

/**
 * Normalises an energy history series to cumulative kWh points.
 *
 * Aggregated rollups carry the last counter reading in `last`; the bucket mean is
 * meaningless for cumulative counters. Missing/non-numeric points stay `null`.
 *
 * @param series History response for one cumulative counter.
 * @param factor Unit multiplier to kWh.
 * @returns Time-sorted points whose value is kWh or `null`.
 */
function normalizedCounterPoints(series: CounterSeries, factor: number): CounterPoint[] {
  return series.data
    .map((point) => {
      const raw = point.last !== undefined ? point.last : point.value;
      return {
        timestamp: point.timestamp,
        value: typeof raw === 'number' && Number.isFinite(raw) ? raw * factor : null,
      };
    })
    .sort((left, right) => left.timestamp - right.timestamp);
}

/** One cumulative-counter point sorted by time; `value` is kWh or null for a gap. */
export type CounterPoint = { timestamp: number; value: number | null };

/**
 * Normalizes a cumulative-counter series to sorted kWh points.
 *
 * Aggregated rollups use the bucket's last reading (`last`); missing or non-numeric
 * readings stay null. Returns null when the series unit is not a supported energy unit.
 *
 * @param series Validated history series for a cumulative energy counter.
 * @returns Sorted kWh points, or null when the unit is unsupported.
 */
export function counterPointsKwh(series: CounterSeries): CounterPoint[] | null {
  const factor = powerUnitFactor('energy', series.unit);
  if (factor === null) return null;
  return normalizedCounterPoints(series, factor);
}

/**
 * Computes observed consumption of one cumulative counter over the series range.
 *
 * Observed deltas are summed across all valid consecutive points in range; decreasing
 * values are treated as resets (skipped and marked partial), null gaps and series
 * boundary/backend partial flags are preserved, and a flat complete counter yields 0.
 *
 * @param series Validated numeric history series for a cumulative energy counter.
 * @returns Observed kWh, partial flag and whether any reading existed.
 */
export function counterConsumption(series: CounterSeries): CounterConsumption {
  const factor = powerUnitFactor('energy', series.unit);
  if (factor === null) return MISSING_CONSUMPTION;
  const points = normalizedCounterPoints(series, factor);
  const bucket = energyBuckets(points, series.from, series.to, 1)[0];
  return {
    observedKwh: bucket?.value ?? null,
    partial: Boolean(bucket?.partial) || Boolean(series.partial),
    hasData: points.some((point) => point.value !== null),
  };
}

/**
 * Combines included cumulative counters for the period summary.
 *
 * Pending, failed, partial and missing meter results keep the aggregate marked
 * partial while still summing the observed values that are available.
 *
 * @param inputs Included counters with their current history state.
 * @returns Total observed kWh, coverage counts and per-sensor results.
 */
export function summarizeEnergyCounters(inputs: readonly EnergySeriesInput[]): PowerEnergySummary {
  const results = new Map<string, CounterConsumption>();
  let totalKwh: number | null = null;
  let pendingCount = 0;
  let errorCount = 0;
  let readyCount = 0;
  let partial = false;
  for (const input of inputs) {
    if (input.loading) pendingCount += 1;
    if (input.failed) errorCount += 1;
    const result = input.series ? counterConsumption(input.series) : MISSING_CONSUMPTION;
    results.set(input.sensor.key, result);
    if (input.series) readyCount += 1;
    if (result.observedKwh !== null) totalKwh = (totalKwh ?? 0) + result.observedKwh;
    if (result.partial) partial = true;
  }
  return {
    totalKwh,
    partial: partial || pendingCount > 0 || errorCount > 0,
    readyCount,
    pendingCount,
    errorCount,
    totalCount: inputs.length,
    results,
  };
}

/**
 * Builds fixed-width consumption buckets across the selected range.
 *
 * Each counter is bucketed independently with the existing energy-bucket rules, so a
 * delta is only assigned when both readings belong to the same bucket. A bucket sums
 * available counter values and marks itself partial whenever any included counter is
 * unavailable or incomplete; no bucket is filled with a fabricated zero.
 *
 * @param inputs Included counters and their current history state.
 * @param from Range start epoch milliseconds.
 * @param to Range end epoch milliseconds.
 * @param count Number of equal buckets (default 12).
 * @returns Buckets with observed kWh and coverage metadata.
 */
export function overviewChartBuckets(
  inputs: readonly EnergySeriesInput[],
  from: number,
  to: number,
  count = 12
): PowerChartBucket[] {
  if (!Number.isFinite(from) || !Number.isFinite(to) || to <= from || count <= 0) return [];
  const perCounter = inputs.map((input) => {
    if (!input.series) return null;
    const factor = powerUnitFactor('energy', input.series.unit);
    if (factor === null) return null;
    const points = normalizedCounterPoints(input.series, factor);
    return { buckets: energyBuckets(points, from, to, count), partial: input.series.partial === true };
  });
  const width = (to - from) / count;
  return Array.from({ length: count }, (_, index) => {
    const start = from + index * width;
    const end = start + width;
    let sum = 0;
    let reported = 0;
    let partial = inputs.length === 0 || perCounter.some((entry) => !entry);
    for (const entry of perCounter) {
      const bucket = entry?.buckets[index];
      if (!entry || !bucket || bucket.value === null) {
        partial = true;
        continue;
      }
      if (bucket.partial || entry.partial) partial = true;
      sum += bucket.value;
      reported += 1;
    }
    return {
      index,
      start,
      end,
      valueKwh: reported > 0 ? sum : null,
      partial: partial || reported < inputs.length,
      reported,
      total: inputs.length,
    };
  });
}

/**
 * Builds doughnut-chart contribution slices from per-counter observed consumption.
 *
 * Only positive observed deltas contribute; partial meters remain in their own slice
 * or the combined `Other` slice with their partial flag preserved.
 *
 * @param inputs Included counters and their current history state.
 * @param top Maximum named slices before combining the remainder into `Other`.
 * @returns Contribution slices sorted by descending observed kWh.
 */
export function contributionSlices(inputs: readonly EnergySeriesInput[], top = 6): ContributionSlice[] {
  const positive = inputs
    .map((input) => {
      const result = input.series ? counterConsumption(input.series) : MISSING_CONSUMPTION;
      return { input, result };
    })
    .filter((entry) => entry.result.observedKwh !== null && entry.result.observedKwh > 0)
    .map((entry) => ({
      key: entry.input.sensor.key,
      label: `${entry.input.sensor.deviceName} · ${entry.input.sensor.label}`,
      kwh: entry.result.observedKwh as number,
      partial: entry.result.partial,
      count: 1,
    }))
    .sort(
      (left, right) =>
        right.kwh - left.kwh ||
        left.label.localeCompare(right.label, undefined, { sensitivity: 'base' }) ||
        left.key.localeCompare(right.key)
    );
  const total = positive.reduce((sum, slice) => sum + slice.kwh, 0);
  if (total <= 0) return [];
  const named = positive.slice(0, Math.max(0, top));
  const remainder = positive.slice(Math.max(0, top));
  if (remainder.length) {
    named.push({
      key: '__other',
      label: `Other (${remainder.length} sensor${remainder.length === 1 ? '' : 's'})`,
      kwh: remainder.reduce((sum, slice) => sum + slice.kwh, 0),
      partial: remainder.some((slice) => slice.partial),
      count: remainder.reduce((sum, slice) => sum + slice.count, 0),
    });
  }
  return named.map((slice) => ({ ...slice, share: slice.kwh / total }));
}
