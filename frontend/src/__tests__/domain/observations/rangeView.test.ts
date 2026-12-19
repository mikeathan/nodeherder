import { describe, expect, test } from '@jest/globals';
import {
  ANY_RANGE_BAND,
  RANGE_BAND_HYSTERESIS_RATIO,
  RANGE_BAND_LABELS,
  RANGE_FRESHNESS_SECONDS,
  applyRangeBandHysteresis,
  matchesRangeBand,
  rangeForIdentity,
  summarizeIdentityRange,
} from '@/domain/observations/rangeView';
import type { ObservationIdentityView } from '@/types/observations.type';

function sample(overrides: Partial<ObservationIdentityView> = {}): ObservationIdentityView {
  return {
    key: 'addr:test',
    kind: 'adv',
    stable: true,
    decision: 'unknown',
    firstSeen: '2026-12-18T10:00:00Z',
    lastSeen: '2026-12-18T10:00:00Z',
    packets: 5,
    rssi: -63,
    rssiSmoothed: -63,
    signal: [-63, -63, -63],
    sources: [],
    ...overrides,
  };
}

const now = Date.parse('2026-12-18T10:00:05Z');

describe('summarizeIdentityRange', () => {
  test('produces a near band and uncertainty interval for fresh readings', () => {
    const summary = summarizeIdentityRange(sample(), now);
    expect(summary.usable).toBe(true);
    expect(summary.stale).toBe(false);
    expect(summary.band).toBe('near');
    expect(summary.label).toBe(RANGE_BAND_LABELS.near);
    expect(summary.samples).toBe(3);
    expect(summary.centerMetres).toBeCloseTo(1.4454, 3);
    expect(summary.interval?.minMetres).toBeLessThan(summary.centerMetres!);
    expect(summary.interval?.maxMetres).toBeGreaterThan(summary.centerMetres!);
    expect(summary.explanation).toMatch(/no direction or 2D position/i);
  });

  test('returns unknown when fewer than three valid readings exist', () => {
    const summary = summarizeIdentityRange(sample({ signal: [-69, 0, -127] }), now);
    expect(summary.usable).toBe(false);
    expect(summary.band).toBe('unknown');
    expect(summary.samples).toBe(1);
    expect(summary.interval).toBeNull();
    expect(summary.explanation).toMatch(/3 fresh readings/);
  });

  test('returns stale unknown after the freshness horizon', () => {
    const summary = summarizeIdentityRange(
      sample(),
      now + (RANGE_FRESHNESS_SECONDS + 1) * 1000,
    );
    expect(summary.usable).toBe(false);
    expect(summary.stale).toBe(true);
    expect(summary.band).toBe('unknown');
    expect(summary.explanation).toMatch(/Stale/);
  });

  test('maps mid and far bands by central estimate', () => {
    const mid = summarizeIdentityRange(sample({ rssiSmoothed: -73, signal: [-73, -73, -73] }), now);
    expect(mid.band).toBe('mid');
    const far = summarizeIdentityRange(sample({ rssiSmoothed: -83, signal: [-83, -83, -83] }), now);
    expect(far.band).toBe('far');
  });

  test('falls back to the median window over raw RSSI when smoothed value is absent', () => {
    const summary = summarizeIdentityRange(
      sample({ rssi: -30, rssiSmoothed: null, signal: [-60, -70, -80] }),
      now,
    );
    expect(summary.usable).toBe(true);
    // Median -70 is 2.754 m; the raw -30 outlier is ignored.
    expect(summary.centerMetres).toBeCloseTo(2.7542, 3);
  });

  test('uses lastSignalAt instead of lastSeen for freshness', () => {
    const summary = summarizeIdentityRange(
      sample({
        lastSeen: '2026-12-18T10:00:04Z',
        lastSignalAt: '2026-12-18T10:00:00Z',
      }),
      Date.parse('2026-12-18T10:01:00Z'),
    );
    expect(summary.stale).toBe(true);
    expect(summary.usable).toBe(false);
  });

  test('matches range band filter including any', () => {
    expect(matchesRangeBand({ band: 'near' }, 'near')).toBe(true);
    expect(matchesRangeBand({ band: 'near' }, 'mid')).toBe(false);
    expect(matchesRangeBand({ band: 'unknown' }, ANY_RANGE_BAND)).toBe(true);
  });
});

describe('rangeForIdentity calibration', () => {
  test('uses the saved tx power/exponent and the primary source offset', () => {
    const identity = sample({
      primarySource: 'hall',
      sources: [{ id: 'hall', rssi: -63 }, { id: 'landing', rssi: -80 }],
      rssiSmoothed: -68,
      signal: [-68, -68, -68],
    });
    const calibrated = rangeForIdentity(identity, now, {
      txPowerAt1m: -59,
      pathLossExponent: 2.5,
      receiverOffsets: { hall: 5 },
    });
    // -68 + 5 = -63 normalized, one metre from -59 at n=2.5 gives ~1.445 m.
    expect(calibrated.centerMetres).toBeCloseTo(1.4454, 3);
  });

  test('falls back to defaults when calibration is absent', () => {
    const summary = rangeForIdentity(sample(), now);
    expect(summary.band).toBe(summarizeIdentityRange(sample(), now).band);
  });
});

describe('applyRangeBandHysteresis', () => {
  test('holds the incumbent band inside the boundary margin', () => {
    // -68 dBm at defaults is ~2.04 m, just over the 2 m near boundary but inside the 15% margin.
    const raw = summarizeIdentityRange(sample({ rssiSmoothed: -68, signal: [-68, -68, -68] }), now);
    expect(raw.band).toBe('mid');
    const held = applyRangeBandHysteresis(raw, 'near');
    expect(held.band).toBe('near');
    expect(held.label).toBe(RANGE_BAND_LABELS.near);
  });

  test('switches once the distance clears the boundary margin', () => {
    const raw = summarizeIdentityRange(sample({ rssiSmoothed: -72, signal: [-72, -72, -72] }), now);
    const switched = applyRangeBandHysteresis(raw, 'near');
    expect(raw.centerMetres!).toBeGreaterThan(2 * RANGE_BAND_HYSTERESIS_RATIO);
    expect(switched.band).toBe('mid');
  });

  test('passes unknown/stale summaries through immediately', () => {
    const stale = summarizeIdentityRange(sample(), now + (RANGE_FRESHNESS_SECONDS + 1) * 1000);
    expect(applyRangeBandHysteresis(stale, 'near').band).toBe('unknown');
  });
});
