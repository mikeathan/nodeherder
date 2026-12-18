/**
 * Pure BLE signal/range math for one anchored receiver.
 *
 * The formulas and validation bounds mirror
 * `specs/127-wireless-ble-positioning/contracts/range-vectors.json` and the Go implementation in
 * `backend/internal/observations/range.go`. RSSI is a noisy range proxy, never a bearing; callers
 * must keep uncertainty/staleness wording with any value derived here.
 */

/** Default calibrated RSSI at one metre, in dBm. */
export const DEFAULT_TX_POWER_AT_1M = -59;

/** Default indoor path-loss exponent (dimensionless). */
export const DEFAULT_PATH_LOSS_EXPONENT = 2.5;

/** Default additive per-receiver RSSI correction, in dB. */
export const DEFAULT_RX_OFFSET_DB = 0;

/** Smallest accepted RSSI reading, in dBm. Zero is reserved for "not measured". */
export const MIN_VALID_RSSI = -120;

/** Largest accepted RSSI reading, in dBm. */
export const MAX_VALID_RSSI = -1;

/** Supported bounds for configurable transmit power at one metre, in dBm. */
export const MIN_TX_POWER_AT_1M = -90;
export const MAX_TX_POWER_AT_1M = -30;

/** Supported bounds for the configurable path-loss exponent. */
export const MIN_PATH_LOSS_EXPONENT = 1.5;
export const MAX_PATH_LOSS_EXPONENT = 5;

/** Supported bounds for a per-receiver offset, in dB. */
export const MIN_RX_OFFSET_DB = -30;
export const MAX_RX_OFFSET_DB = 30;

/** Minimum/maximum effective RSSI uncertainty, in dB, and the interval multiplier. */
export const RSSI_JITTER_FLOOR_DB = 3;
export const RSSI_MAX_EFFECTIVE_SIGMA_DB = 20;
export const RANGE_UNCERTAINTY_K = 1.5;

/** Result of converting a reading and uncertainty to a distance interval, in metres. */
export type RangeInterval = {
  minMetres: number;
  maxMetres: number;
};

/** Whether value is a finite, measurable RSSI in dBm (excluding the zero sentinel). */
export function isValidRSSI(value: number | null | undefined): value is number {
  return (
    typeof value === 'number' &&
    Number.isFinite(value) &&
    value >= MIN_VALID_RSSI &&
    value <= MAX_VALID_RSSI &&
    value !== 0
  );
}

/** Whether a calibration triple is finite and inside the shared supported bounds. */
export function isValidRangeCalibration(
  txPowerAt1m: number,
  pathLossExponent: number,
  rxOffsetDb: number,
): boolean {
  return (
    Number.isFinite(txPowerAt1m) &&
    txPowerAt1m >= MIN_TX_POWER_AT_1M &&
    txPowerAt1m <= MAX_TX_POWER_AT_1M &&
    Number.isFinite(pathLossExponent) &&
    pathLossExponent >= MIN_PATH_LOSS_EXPONENT &&
    pathLossExponent <= MAX_PATH_LOSS_EXPONENT &&
    Number.isFinite(rxOffsetDb) &&
    rxOffsetDb >= MIN_RX_OFFSET_DB &&
    rxOffsetDb <= MAX_RX_OFFSET_DB
  );
}

/**
 * Estimate distance in metres from an RSSI reading using calibrated log-distance path loss.
 *
 * `rxOffsetDb` is added to the reading (positive corrects a receiver that reads weak). Returns
 * null for a missing/invalid reading, incoherent calibration or non-finite result; never zero.
 */
export function estimateDistanceMetres(
  rssi: number | null | undefined,
  txPowerAt1m: number = DEFAULT_TX_POWER_AT_1M,
  pathLossExponent: number = DEFAULT_PATH_LOSS_EXPONENT,
  rxOffsetDb: number = DEFAULT_RX_OFFSET_DB,
): number | null {
  if (!isValidRSSI(rssi) || !isValidRangeCalibration(txPowerAt1m, pathLossExponent, rxOffsetDb)) return null;
  return distanceFromNormalized(rssi + rxOffsetDb, txPowerAt1m, pathLossExponent);
}

/**
 * Convert one normalized RSSI to distance in metres; the caller validated inputs.
 * Returns null when the exponent overflows or the result is not a positive finite number.
 */
function distanceFromNormalized(normalizedRssi: number, txPowerAt1m: number, pathLossExponent: number): number | null {
  const exponent = (txPowerAt1m - normalizedRssi) / (10 * pathLossExponent);
  if (!Number.isFinite(exponent)) return null;
  const distance = 10 ** exponent;
  return Number.isFinite(distance) && distance > 0 ? distance : null;
}

/**
 * Estimate a distance interval in metres for `rssi ± k*sigmaDb`.
 *
 * A stronger signal maps to the nearer bound, so `minMetres` uses the stronger end and
 * `maxMetres` the weaker end. `sigmaDb` must be finite/non-negative and `k` positive; invalid
 * readings/calibration or non-finite bounds return null.
 */
export function estimateRangeIntervalMetres(
  rssi: number | null | undefined,
  sigmaDb: number,
  k: number,
  txPowerAt1m: number = DEFAULT_TX_POWER_AT_1M,
  pathLossExponent: number = DEFAULT_PATH_LOSS_EXPONENT,
  rxOffsetDb: number = DEFAULT_RX_OFFSET_DB,
): RangeInterval | null {
  if (
    !isValidRSSI(rssi) ||
    !isValidRangeCalibration(txPowerAt1m, pathLossExponent, rxOffsetDb) ||
    !Number.isFinite(sigmaDb) ||
    sigmaDb < 0 ||
    !Number.isFinite(k) ||
    k <= 0
  ) {
    return null;
  }
  const normalized = rssi + rxOffsetDb;
  const minMetres = distanceFromNormalized(normalized + k * sigmaDb, txPowerAt1m, pathLossExponent);
  const maxMetres = distanceFromNormalized(normalized - k * sigmaDb, txPowerAt1m, pathLossExponent);
  if (minMetres === null || maxMetres === null || minMetres > maxMetres) return null;
  return { minMetres, maxMetres };
}

/**
 * Combine observed RSSI dispersion with sample count, clamped between the jitter floor and
 * RSSI_MAX_EFFECTIVE_SIGMA_DB.
 *
 * Non-positive sample counts or invalid dispersion use the floor; finite dispersion is divided
 * by `sqrt(samples)` and clamped to the shared bounds.
 */
export function effectiveRSSISigma(dispersionDb: number, samples: number): number {
  if (samples < 1 || !Number.isFinite(dispersionDb) || dispersionDb <= 0) return RSSI_JITTER_FLOOR_DB;
  const sampleSigma = dispersionDb / Math.sqrt(samples);
  if (!Number.isFinite(sampleSigma) || sampleSigma < RSSI_JITTER_FLOOR_DB) return RSSI_JITTER_FLOOR_DB;
  if (sampleSigma > RSSI_MAX_EFFECTIVE_SIGMA_DB) return RSSI_MAX_EFFECTIVE_SIGMA_DB;
  return sampleSigma;
}

/**
 * Derive path-loss exponent from median RSSI at 1 m and a second known distance in metres.
 *
 * The second distance must be strictly greater than 1 m and its RSSI weaker than the 1 m
 * reading; the result must lie inside the supported exponent bounds. Returns null otherwise.
 */
export function derivePathLossExponent(
  rssiAt1m: number | null | undefined,
  rssiAtSecond: number | null | undefined,
  secondDistanceMetres: number,
): number | null {
  if (
    !isValidRSSI(rssiAt1m) ||
    !isValidRSSI(rssiAtSecond) ||
    !Number.isFinite(secondDistanceMetres) ||
    secondDistanceMetres <= 1 ||
    rssiAtSecond >= rssiAt1m
  ) {
    return null;
  }
  const denominator = 10 * Math.log10(secondDistanceMetres);
  if (!Number.isFinite(denominator) || denominator <= 0) return null;
  const exponent = (rssiAt1m - rssiAtSecond) / denominator;
  if (
    !Number.isFinite(exponent) ||
    exponent < MIN_PATH_LOSS_EXPONENT ||
    exponent > MAX_PATH_LOSS_EXPONENT
  ) {
    return null;
  }
  return exponent;
}

/**
 * Derive a receiver's additive RSSI correction from a reference receiver's reading at the same
 * distance. Positive means this receiver reads weak and needs a positive correction; returns
 * null for invalid readings or an out-of-range offset.
 */
export function deriveReceiverOffsetDb(
  referenceRssi: number | null | undefined,
  receiverRssi: number | null | undefined,
): number | null {
  if (!isValidRSSI(referenceRssi) || !isValidRSSI(receiverRssi)) return null;
  const offsetDb = referenceRssi - receiverRssi;
  if (!Number.isFinite(offsetDb) || offsetDb < MIN_RX_OFFSET_DB || offsetDb > MAX_RX_OFFSET_DB) return null;
  return offsetDb;
}
