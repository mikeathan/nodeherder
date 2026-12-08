export type HistoryResolution = 'raw' | '1m' | '1h';
/**
 * One plotted history point. Aggregated numeric points also carry the bucket's true
 * extrema, contributing sample count and last sample; `value` is the bucket mean.
 */
export type HistoryPoint = {
  timestamp: number;
  value: number | string | boolean | null;
  min?: number;
  max?: number;
  count?: number;
  last?: number;
};
export type HistorySeries = {
  name: string;
  type: 'numeric' | 'binary' | 'enum';
  unit: string;
  from: number;
  to: number;
  data: HistoryPoint[];
  partial: boolean;
  /** Bucket width used by the backend; absent responses are treated as raw. */
  resolution?: HistoryResolution;
};
export type HistoryRequest = {
  deviceId: string;
  exposes: string[];
  from: number;
  to: number;
  /** Omitted means `auto`; the backend picks the finest bounded resolution. */
  resolution?: HistoryResolution | 'auto';
};
export type HistoryEntry = { status: 'loading' | 'ready' | 'error'; series: HistorySeries[]; error: string };
export const HISTORY_LIMIT = 10000;
export const RENDER_LIMIT = 1000;
export const historyKey = (r: HistoryRequest) =>
  JSON.stringify([r.deviceId, [...new Set(r.exposes)].sort(), r.from, r.to, r.resolution ?? 'auto']);

/** Bucket width in milliseconds for a resolution; raw or absent is zero. */
export function resolutionWidth(resolution?: HistoryResolution): number {
  if (resolution === '1m') return 60000;
  if (resolution === '1h') return 3600000;
  return 0;
}

/** Bucket width in milliseconds for a series; raw and legacy responses use zero. */
export function historyResolutionWidth(series: HistorySeries): number {
  return resolutionWidth(series.resolution);
}

/** Human label for an aggregated resolution; raw returns an empty string. */
export function historyResolutionLabel(resolution?: HistoryResolution): string {
  if (resolution === '1m') return '1-minute buckets';
  if (resolution === '1h') return '1-hour buckets';
  return '';
}

/** True when the series is a persisted aggregate rather than raw samples. */
export function isAggregatedHistory(series: HistorySeries): boolean {
  return historyResolutionWidth(series) > 0;
}
