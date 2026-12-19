/**
 * Operator-facing range summary for one identity on a single receiver.
 *
 * This derives a coarse band and uncertainty interval from the backend's recent signal window; it
 * never invents a bearing or 2D position. Freshness, sample count and signal validity are checked
 * here so list rows and detail panels agree about when range is unknown.
 */
import type { ObservationCalibrationView, ObservationIdentityView } from '@/types/observations.type';
import {
  DEFAULT_PATH_LOSS_EXPONENT,
  DEFAULT_RX_OFFSET_DB,
  DEFAULT_TX_POWER_AT_1M,
  RANGE_UNCERTAINTY_K,
  effectiveRSSISigma,
  estimateDistanceMetres,
  estimateRangeIntervalMetres,
  isValidRSSI,
  type RangeInterval,
} from './range';

/** Readings older than this are stale for range purposes, in seconds. */
export const RANGE_FRESHNESS_SECONDS = 45;

/** Coarse distance bands used for list pills and filters. */
export type ObservationRangeBand = 'near' | 'mid' | 'far' | 'unknown';

/** All range-band filter values, with "any" as the unrestricted sentinel. */
export const ANY_RANGE_BAND = 'any';

export type ObservationRangeBandFilter = ObservationRangeBand | typeof ANY_RANGE_BAND;

/** Summary of one identity's single-receiver range state at a moment in time. */
export type ObservationRangeSummary = {
  band: ObservationRangeBand;
  /** Short label suitable for a row pill or detail heading. */
  label: string;
  /** Best-effort distance interval in metres, or null when range is unknown/stale. */
  interval: RangeInterval | null;
  /** Central distance estimate in metres, or null when unavailable. */
  centerMetres: number | null;
  /** Number of valid samples used in the signal window (zero when unreadable). */
  samples: number;
  /** True when the newest reading is older than the freshness horizon. */
  stale: boolean;
  /** True when a band and interval were produced from fresh valid samples. */
  usable: boolean;
  /** Human explanation for unknown/stale or the uncertainty hint when usable. */
  explanation: string;
};

/** Labels for the closed set of coarse range bands. */
export const RANGE_BAND_LABELS: Readonly<Record<ObservationRangeBand, string>> = {
  near: 'Near · < 2 m',
  mid: 'Mid · 2–6 m',
  far: 'Far · ≥ 6 m',
  unknown: 'Range unknown',
};

/**
 * Distance hysteresis factor around each band boundary. Keeping the incumbent band until the
 * smoothed distance clears its boundary by 15% prevents single jitter snapshots from flipping
 * labels while still allowing genuine movement to change bands promptly.
 */
export const RANGE_BAND_HYSTERESIS_RATIO = 1.15;

/** Source id whose offset applies to an identity; older payloads may expose one source only. */
export function primarySourceFor(identity: Pick<ObservationIdentityView, 'primarySource' | 'sources'>): string | null {
  if (identity.primarySource) return identity.primarySource;
  const sources = identity.sources ?? [];
  if (sources.length === 1) return sources[0]?.id ?? null;
  return null;
}

/** Effective calibration for one identity, including its primary source's receiver offset. */
export function calibrationForIdentity(
  identity: Pick<ObservationIdentityView, 'primarySource' | 'sources'>,
  calibration?: ObservationCalibrationView,
): { txPowerAt1m: number; pathLossExponent: number; rxOffsetDb: number } {
  const source = primarySourceFor(identity);
  const rxOffsetDb = source ? (calibration?.receiverOffsets?.[source] ?? DEFAULT_RX_OFFSET_DB) : DEFAULT_RX_OFFSET_DB;
  return {
    txPowerAt1m: calibration?.txPowerAt1m ?? DEFAULT_TX_POWER_AT_1M,
    pathLossExponent: calibration?.pathLossExponent ?? DEFAULT_PATH_LOSS_EXPONENT,
    rxOffsetDb,
  };
}

/**
 * Summarize one identity using persisted calibration and the source that describes it.
 *
 * This is the component/composable entry point; summarizeIdentityRange remains the shared
 * positional helper for direct calibration tests.
 */
export function rangeForIdentity(
  identity: Pick<
    ObservationIdentityView,
    'rssi' | 'rssiSmoothed' | 'signal' | 'lastSeen' | 'lastSignalAt' | 'primarySource' | 'sources'
  >,
  now: number,
  calibration?: ObservationCalibrationView,
): ObservationRangeSummary {
  const effective = calibrationForIdentity(identity, calibration);
  return summarizeIdentityRange(
    identity,
    now,
    effective.txPowerAt1m,
    effective.pathLossExponent,
    effective.rxOffsetDb,
  );
}

/** Parse an ISO timestamp into epoch milliseconds, or null when invalid. */
function parsedTime(value: string | undefined): number | null {
  if (!value) return null;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? null : parsed;
}

/** Standard median of sorted numeric values; average the middle pair for even counts. */
function median(values: readonly number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  const middle = Math.floor(sorted.length / 2);
  if (sorted.length % 2 === 1) return sorted[middle]!;
  return (sorted[middle - 1]! + sorted[middle]!) / 2;
}

/** 1.4826 × median absolute deviation from the median, in dB. */
function dispersionDb(values: readonly number[]): number {
  const center = median(values);
  const deviations = values.map((value) => Math.abs(value - center));
  return 1.4826 * median(deviations);
}

/** Map a central distance in metres to a coarse band. */
function bandForDistance(metres: number): ObservationRangeBand {
  if (metres < 2) return 'near';
  if (metres < 6) return 'mid';
  return 'far';
}

/**
 * Apply session band hysteresis to a usable summary. Unknown/stale summaries pass through so a
 * lost signal is reported immediately; a usable summary keeps its previous band until the
 * smoothed distance clears the relevant boundary by RANGE_BAND_HYSTERESIS_RATIO.
 */
export function applyRangeBandHysteresis(
  summary: ObservationRangeSummary,
  previousBand: ObservationRangeBand | undefined,
): ObservationRangeSummary {
  if (!summary.usable || summary.centerMetres === null || !previousBand || previousBand === 'unknown') {
    return summary;
  }
  if (previousBand === summary.band) return summary;
  const metres = summary.centerMetres;
  const nearLimit = 2;
  const farLimit = 6;
  let next: ObservationRangeBand;
  if (previousBand === 'near') {
    next = metres < nearLimit * RANGE_BAND_HYSTERESIS_RATIO ? 'near' : bandForDistance(metres);
  } else if (previousBand === 'mid') {
    if (metres <= nearLimit / RANGE_BAND_HYSTERESIS_RATIO) next = 'near';
    else if (metres >= farLimit * RANGE_BAND_HYSTERESIS_RATIO) next = 'far';
    else next = 'mid';
  } else {
    if (metres >= farLimit / RANGE_BAND_HYSTERESIS_RATIO) next = 'far';
    else if (metres <= nearLimit / RANGE_BAND_HYSTERESIS_RATIO) next = 'near';
    else next = 'mid';
  }
  if (next === summary.band) return summary;
  return {
    ...summary,
    band: next,
    label: RANGE_BAND_LABELS[next],
  };
}

/**
 * Summarize one identity's range state at `now`.
 *
 * Uses only valid RSSI values from the recent signal window, requires at least three fresh
 * samples, and returns unknown/stale rather than a fabricated number when data is insufficient.
 */
export function summarizeIdentityRange(
  identity: Pick<
    ObservationIdentityView,
    'rssi' | 'rssiSmoothed' | 'signal' | 'lastSeen' | 'lastSignalAt'
  >,
  now: number,
  txPowerAt1m: number = DEFAULT_TX_POWER_AT_1M,
  pathLossExponent: number = DEFAULT_PATH_LOSS_EXPONENT,
  rxOffsetDb: number = DEFAULT_RX_OFFSET_DB,
): ObservationRangeSummary {
  const sampleValues = (identity.signal ?? []).filter((value): value is number => isValidRSSI(value));
  const lastSignal = parsedTime(identity.lastSignalAt ?? undefined) ?? parsedTime(identity.lastSeen);
  const stale = lastSignal === null || now - lastSignal > RANGE_FRESHNESS_SECONDS * 1000;
  if (stale) {
    return {
      band: 'unknown',
      label: RANGE_BAND_LABELS.unknown,
      interval: null,
      centerMetres: null,
      samples: sampleValues.length,
      stale: true,
      usable: false,
      explanation: 'Stale reading; range is not current.',
    };
  }
  if (sampleValues.length < 3) {
    return {
      band: 'unknown',
      label: RANGE_BAND_LABELS.unknown,
      interval: null,
      centerMetres: null,
      samples: sampleValues.length,
      stale: false,
      usable: false,
      explanation: 'Needs at least 3 fresh readings for a range band.',
    };
  }
  const smoothed = isValidRSSI(identity.rssiSmoothed)
    ? identity.rssiSmoothed
    : median(sampleValues);
  const sigma = effectiveRSSISigma(dispersionDb(sampleValues), sampleValues.length);
  const interval = estimateRangeIntervalMetres(
    smoothed,
    sigma,
    RANGE_UNCERTAINTY_K,
    txPowerAt1m,
    pathLossExponent,
    rxOffsetDb,
  );
  const centerMetres = estimateDistanceMetres(smoothed, txPowerAt1m, pathLossExponent, rxOffsetDb);
  if (!interval || centerMetres === null) {
    return {
      band: 'unknown',
      label: RANGE_BAND_LABELS.unknown,
      interval: null,
      centerMetres: null,
      samples: sampleValues.length,
      stale: false,
      usable: false,
      explanation: 'Signal cannot produce a range estimate with the current calibration.',
    };
  }
  const band = bandForDistance(centerMetres);
  return {
    band,
    label: RANGE_BAND_LABELS[band],
    interval,
    centerMetres,
    samples: sampleValues.length,
    stale: false,
    usable: true,
    explanation: 'Single receiver estimates range from signal strength only — no direction or 2D position.',
  };
}

/** Whether an identity's current range summary belongs to a selected range-band filter. */
export function matchesRangeBand(
  summary: Pick<ObservationRangeSummary, 'band'>,
  filter: ObservationRangeBandFilter,
): boolean {
  return filter === ANY_RANGE_BAND || summary.band === filter;
}
