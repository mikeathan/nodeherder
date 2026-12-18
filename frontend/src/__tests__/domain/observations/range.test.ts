/**
 * Shared range math tests (spec 127, US-06). The same JSON vectors are asserted by the Go
 * backend tests so browser and backend calculations cannot drift apart.
 */
import { readFileSync } from 'fs';
import { resolve } from 'path';
import {
  DEFAULT_PATH_LOSS_EXPONENT,
  DEFAULT_RX_OFFSET_DB,
  DEFAULT_TX_POWER_AT_1M,
  MAX_PATH_LOSS_EXPONENT,
  MAX_RX_OFFSET_DB,
  MAX_TX_POWER_AT_1M,
  MAX_VALID_RSSI,
  MIN_PATH_LOSS_EXPONENT,
  MIN_RX_OFFSET_DB,
  MIN_TX_POWER_AT_1M,
  MIN_VALID_RSSI,
  RANGE_UNCERTAINTY_K,
  RSSI_JITTER_FLOOR_DB,
  RSSI_MAX_EFFECTIVE_SIGMA_DB,
  derivePathLossExponent,
  deriveReceiverOffsetDb,
  effectiveRSSISigma,
  estimateDistanceMetres,
  estimateRangeIntervalMetres,
  isValidRSSI,
  isValidRangeCalibration,
} from '@/domain/observations/range';

type RangeVectors = {
  limits: {
    minRssi: number;
    maxRssi: number;
    minTxPowerAt1m: number;
    maxTxPowerAt1m: number;
    minPathLossExponent: number;
    maxPathLossExponent: number;
    minRxOffsetDb: number;
    maxRxOffsetDb: number;
    jitterFloorDb: number;
    maxEffectiveSigmaDb: number;
    uncertaintyK: number;
  };
  defaults: { txPowerAt1m: number; pathLossExponent: number; rxOffsetDb: number };
  distanceCases: {
    name: string;
    rssi: number;
    txPowerAt1m: number;
    pathLossExponent: number;
    rxOffsetDb: number;
    distanceMetres: number;
  }[];
  boundaryCases: {
    name: string;
    rssi: number;
    txPowerAt1m: number;
    pathLossExponent: number;
    rxOffsetDb: number;
    distanceMetres: number;
  }[];
  invalidCases: {
    name: string;
    rssi?: number;
    txPowerAt1m?: number;
    pathLossExponent?: number;
    rxOffsetDb?: number;
  }[];
  intervalCases: {
    name: string;
    rssi: number;
    sigmaDb: number;
    k: number;
    txPowerAt1m: number;
    pathLossExponent: number;
    rxOffsetDb: number;
    minMetres: number;
    maxMetres: number;
  }[];
  sigmaCases: { dispersionDb: number; samples: number; effectiveSigmaDb: number }[];
  calibrationCases: {
    name: string;
    rssiAt1m: number;
    rssiAtSecond: number;
    secondDistanceMetres: number;
    valid: boolean;
    pathLossExponent?: number;
  }[];
  offsetCases: { referenceRssi: number; receiverRssi: number; offsetDb: number }[];
};

function loadVectors(): RangeVectors {
  const file = resolve(
    __dirname,
    '../../../../../specs/127-wireless-ble-positioning/contracts/range-vectors.json',
  );
  return JSON.parse(readFileSync(file, 'utf8')) as RangeVectors;
}

function expectClose(actual: number, expected: number): void {
  expect(Math.abs(actual - expected)).toBeLessThanOrEqual(1e-9 * Math.max(1, Math.abs(expected)));
}

describe('shared range calibration defaults', () => {
  test('match the reference vectors and are valid', () => {
    const vectors = loadVectors();
    expect(DEFAULT_TX_POWER_AT_1M).toBe(vectors.defaults.txPowerAt1m);
    expect(DEFAULT_PATH_LOSS_EXPONENT).toBe(vectors.defaults.pathLossExponent);
    expect(DEFAULT_RX_OFFSET_DB).toBe(vectors.defaults.rxOffsetDb);
    expect(
      isValidRangeCalibration(DEFAULT_TX_POWER_AT_1M, DEFAULT_PATH_LOSS_EXPONENT, DEFAULT_RX_OFFSET_DB),
    ).toBe(true);
  });
});

describe('shared range calibration limits', () => {
  test('constants match the shared vector limits', () => {
    const { limits } = loadVectors();
    expect(MIN_VALID_RSSI).toBe(limits.minRssi);
    expect(MAX_VALID_RSSI).toBe(limits.maxRssi);
    expect(MIN_TX_POWER_AT_1M).toBe(limits.minTxPowerAt1m);
    expect(MAX_TX_POWER_AT_1M).toBe(limits.maxTxPowerAt1m);
    expect(MIN_PATH_LOSS_EXPONENT).toBe(limits.minPathLossExponent);
    expect(MAX_PATH_LOSS_EXPONENT).toBe(limits.maxPathLossExponent);
    expect(MIN_RX_OFFSET_DB).toBe(limits.minRxOffsetDb);
    expect(MAX_RX_OFFSET_DB).toBe(limits.maxRxOffsetDb);
    expect(RSSI_JITTER_FLOOR_DB).toBe(limits.jitterFloorDb);
    expect(RSSI_MAX_EFFECTIVE_SIGMA_DB).toBe(limits.maxEffectiveSigmaDb);
    expect(RANGE_UNCERTAINTY_K).toBe(limits.uncertaintyK);
  });
});

describe('estimateDistanceMetres shared vectors', () => {
  const vectors = loadVectors();
  test.each([...vectors.distanceCases, ...vectors.boundaryCases])('$name', (testCase) => {
    const distance = estimateDistanceMetres(
      testCase.rssi,
      testCase.txPowerAt1m,
      testCase.pathLossExponent,
      testCase.rxOffsetDb,
    );
    expect(distance).not.toBeNull();
    expectClose(distance!, testCase.distanceMetres);
  });

  test.each(vectors.invalidCases)('rejects $name', (testCase) => {
    const rssi = testCase.rssi ?? vectors.defaults.txPowerAt1m;
    const txPower = testCase.txPowerAt1m ?? vectors.defaults.txPowerAt1m;
    const pathLoss = testCase.pathLossExponent ?? vectors.defaults.pathLossExponent;
    const rxOffset = testCase.rxOffsetDb ?? vectors.defaults.rxOffsetDb;
    expect(estimateDistanceMetres(rssi, txPower, pathLoss, rxOffset)).toBeNull();
  });
});

describe('estimateRangeIntervalMetres shared vectors', () => {
  const vectors = loadVectors();
  test.each(vectors.intervalCases)('$name', (testCase) => {
    const interval = estimateRangeIntervalMetres(
      testCase.rssi,
      testCase.sigmaDb,
      testCase.k,
      testCase.txPowerAt1m,
      testCase.pathLossExponent,
      testCase.rxOffsetDb,
    );
    expect(interval).not.toBeNull();
    expectClose(interval!.minMetres, testCase.minMetres);
    expectClose(interval!.maxMetres, testCase.maxMetres);
  });
});

describe('effectiveRSSISigma shared vectors', () => {
  const vectors = loadVectors();
  test.each(vectors.sigmaCases)(
    'dispersion $dispersionDb with $samples samples',
    (testCase) => {
      expectClose(
        effectiveRSSISigma(testCase.dispersionDb, testCase.samples),
        testCase.effectiveSigmaDb,
      );
    },
  );
});

describe('derivePathLossExponent shared vectors', () => {
  const vectors = loadVectors();
  test.each(vectors.calibrationCases)('$name', (testCase) => {
    const exponent = derivePathLossExponent(
      testCase.rssiAt1m,
      testCase.rssiAtSecond,
      testCase.secondDistanceMetres,
    );
    if (!testCase.valid) {
      expect(exponent).toBeNull();
      return;
    }
    expect(exponent).not.toBeNull();
    expectClose(exponent!, testCase.pathLossExponent!);
  });
});

describe('deriveReceiverOffsetDb shared vectors', () => {
  const vectors = loadVectors();
  test.each(vectors.offsetCases)(
    'reference $referenceRssi receiver $receiverRssi',
    (testCase) => {
      const offset = deriveReceiverOffsetDb(testCase.referenceRssi, testCase.receiverRssi);
      expect(offset).not.toBeNull();
      expectClose(offset!, testCase.offsetDb);
    },
  );
});

describe('range math guards', () => {
  test('rejects missing/invalid readings and non-finite values', () => {
    expect(isValidRSSI(null)).toBe(false);
    expect(isValidRSSI(undefined)).toBe(false);
    expect(isValidRSSI(Number.NaN)).toBe(false);
    expect(isValidRSSI(0)).toBe(false);
    expect(isValidRSSI(-127)).toBe(false);
    expect(isValidRSSI(-120)).toBe(true);
    expect(isValidRSSI(-1)).toBe(true);
    expect(estimateDistanceMetres(null)).toBeNull();
    expect(estimateRangeIntervalMetres(-69, Number.NaN, 1.5)).toBeNull();
    expect(derivePathLossExponent(-59, -79, 1)).toBeNull();
    expect(deriveReceiverOffsetDb(-65, -70)).toBe(5);
  });
});
