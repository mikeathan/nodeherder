/**
 * Wireless viewer presentation helpers (spec 064, ADR-003).
 *
 * Range estimates are honest about uncertainty: RSSI yields a coarse range band with no direction,
 * so presentation never invents a bearing or 2D position.
 */
import {
  DEFAULT_PATH_LOSS_EXPONENT,
  DEFAULT_TX_POWER_AT_1M,
  estimateDistanceMetres,
  matchesIdentityQuery,
  seenLabel,
  signalTrace,
  sparklinePoints,
  identityTitle,
  deviceTypeLabel,
  identityDecisionKey,
  identityIdentifier,
  identityMetadataHints,
  appearanceLabel,
  appleContinuityLabel,
  serviceUUIDLabel,
  trendDeltaText,
  isRecentArrival,
  snapshotSummary,
  sourceIsSilent,
  sourceStatus,
  trendPresentation,
  vendorLabel,
  kindLabel,
  isUsefulFacet,
  CLASS_PRESENTATION,
  classPresentation,
  classificationEvidence,
  isProvisional,
  learningProgress,
  shownByDefault,
} from '@/domain/observations/presentation';
import type {
  ObservationClassification,
  ObservationIdentityView,
  ObservationSnapshot,
  ObservationSourceDescriptor,
} from '@/types/observations.type';
import { ObservationClasses } from '@/types/observations.type';

function identity(overrides: Partial<ObservationIdentityView> = {}): ObservationIdentityView {
  return {
    key: 'addr:aa:bb:cc:dd:ee:ff',
    kind: 'adv',
    stable: true,
    decision: 'unknown',
    firstSeen: '2026-11-11T09:59:00Z',
    lastSeen: '2026-11-11T10:00:00Z',
    packets: 3,
    rssi: -65,
    sources: [],
    ...overrides,
  };
}

describe('estimateDistanceMetres', () => {
  test('returns null when the reading is absent, never zero', () => {
    expect(estimateDistanceMetres(null)).toBeNull();
    expect(estimateDistanceMetres(undefined)).toBeNull();
    expect(estimateDistanceMetres(Number.NaN)).toBeNull();
  });

  test('returns roughly one metre at the calibrated power', () => {
    const metres = estimateDistanceMetres(DEFAULT_TX_POWER_AT_1M);
    expect(metres).not.toBeNull();
    expect(metres!).toBeCloseTo(1, 5);
  });

  test('grows with weaker signal', () => {
    const near = estimateDistanceMetres(-60)!;
    const far = estimateDistanceMetres(-80)!;
    expect(far).toBeGreaterThan(near);
  });

  test('a ten decibel loss is roughly a threefold distance increase indoors', () => {
    const base = estimateDistanceMetres(-60, DEFAULT_TX_POWER_AT_1M, DEFAULT_PATH_LOSS_EXPONENT)!;
    const weaker = estimateDistanceMetres(-70, DEFAULT_TX_POWER_AT_1M, DEFAULT_PATH_LOSS_EXPONENT)!;
    const ratio = weaker / base;
    expect(ratio).toBeGreaterThan(2);
    expect(ratio).toBeLessThan(4.5);
  });

  test('rejects a nonsensical path-loss exponent', () => {
    expect(estimateDistanceMetres(-60, DEFAULT_TX_POWER_AT_1M, 0)).toBeNull();
    expect(estimateDistanceMetres(-60, DEFAULT_TX_POWER_AT_1M, -1)).toBeNull();
  });
});

describe('identityTitle', () => {
  test('prefers the operator label', () => {
    expect(identityTitle(identity({ label: 'Front door tag', kind: 'ibeacon' }))).toBe('Front door tag');
  });

  test('falls back to the kind for a beacon', () => {
    expect(identityTitle(identity({ kind: 'ibeacon' }))).toBe('ibeacon');
  });

  test('formats vendor labels with friendly names and explicit unknown fallback', () => {
    expect(vendorLabel(identity({ vendor: 0x004c, vendorName: 'Apple' }))).toBe('Apple');
    expect(vendorLabel(identity({ vendor: 0x8803 }))).toBe('Vendor 0x8803');
    expect(vendorLabel(identity({ vendor: undefined }))).toBe('Unknown vendor');
  });

  test('uses vendor and device-type hints before a raw hash', () => {
    expect(
      identityTitle(identity({ key: 'fp:abc', vendorName: 'Apple', deviceType: 'phone' })),
    ).toBe('Apple · Phone / tablet');
    expect(identityTitle(identity({ key: 'fp:abc', deviceType: 'watch' }))).toBe('Watch');
    expect(identityTitle(identity({ key: 'fp:abc', deviceType: 'device' }))).toBe('Bluetooth device');
  });

  test('abbreviates a long key', () => {
    const long = 'addr:' + 'a'.repeat(80);
    const title = identityTitle(identity({ key: long }));
    expect(title.length).toBeLessThanOrEqual(25);
    expect(title).toContain('…');
  });

  test('decision key is always the stable identity key, never a legacy family key', () => {
    expect(identityDecisionKey(identity({ key: 'addr:01', summaryKey: 'fam:family1' }))).toBe('addr:01');
    expect(identityDecisionKey(identity({ key: 'addr:01' }))).toBe('addr:01');
  });

  test('device type labels are human-readable and unknown values pass through', () => {
    expect(deviceTypeLabel('phone')).toBe('Phone / tablet');
    expect(deviceTypeLabel('future-type')).toBe('future-type');
    expect(deviceTypeLabel(undefined)).toBe('');
  });

  test('trend delta text is signal-only and paired with direction', () => {
    expect(trendDeltaText('approaching', 5.5)).toBe('signal +5.5 dB');
    expect(trendDeltaText('receding', -4)).toBe('signal −4.0 dB');
    expect(trendDeltaText('steady', 1)).toBe('');
    expect(trendDeltaText('approaching', undefined)).toBe('');
  });
});

describe('identityIdentifier', () => {
  test('strips the addr prefix for Bluetooth addresses', () => {
    expect(identityIdentifier(identity({ key: 'addr:aa:bb:cc:dd:ee:01' }))).toEqual({
      label: 'Bluetooth address',
      value: 'aa:bb:cc:dd:ee:01',
    });
  });

  test('renders full iBeacon UUID, major and minor and shortens only compact rows', () => {
    const beacon = identity({
      kind: 'ibeacon',
      key: 'ibeacon:2f234454-cf6d-4a0f-adf2-f4911ba9ffa6:1:2',
    });
    expect(identityIdentifier(beacon)).toEqual({
      label: 'iBeacon ID',
      value: 'UUID 2f234454-cf6d-4a0f-adf2-f4911ba9ffa6 · major 1 · minor 2',
    });
    expect(identityIdentifier(beacon, { compact: true })).toEqual({
      label: 'iBeacon ID',
      value: 'UUID 2f234454…ffa6 · major 1 · minor 2',
    });
  });

  test('renders Eddystone namespace and instance with compact shortening', () => {
    const beacon = identity({
      kind: 'eddystone',
      key: 'eddystone:00112233445566778899:abcdabcdabcd',
    });
    expect(identityIdentifier(beacon)).toEqual({
      label: 'Eddystone ID',
      value: 'namespace 00112233445566778899 · instance abcdabcdabcd',
    });
    expect(identityIdentifier(beacon, { compact: true })).toEqual({
      label: 'Eddystone ID',
      value: 'namespace 00112233…8899 · instance abcd…abcd',
    });
  });

  test('falls back to the raw key for unknown shapes rather than inventing one', () => {
    expect(identityIdentifier(identity({ key: 'future:opaque-id' }))).toEqual({
      label: 'Device key',
      value: 'future:opaque-id',
    });
    expect(identityIdentifier(identity({ key: 'ibeacon:broken' }))).toEqual({
      label: 'Device key',
      value: 'ibeacon:broken',
    });
  });
});

describe('device metadata labels', () => {
  test('maps known GATT service UUIDs and keeps readable fallbacks', () => {
    expect(serviceUUIDLabel('180D')).toBe('Heart rate');
    expect(serviceUUIDLabel('180f')).toBe('Battery');
    expect(serviceUUIDLabel('0000180d-0000-1000-8000-00805f9b34fb')).toBe('Heart rate');
    expect(serviceUUIDLabel('0000180F')).toBe('Battery');
    expect(serviceUUIDLabel('FE2C')).toBe('Fast Pair');
    expect(serviceUUIDLabel('FEAA')).toBe('Eddystone');
    expect(serviceUUIDLabel('ABCD')).toBe('Service 0xABCD');
    expect(serviceUUIDLabel('12345678-1234-5678-1234-56789abcdef0')).toBe(
      '12345678-1234-5678-1234-56789ABCDEF0',
    );
    expect(serviceUUIDLabel('')).toBe('');
  });

  test('maps appearance values through exact names and category fallback', () => {
    expect(appearanceLabel(0x00c1)).toBe('Sports watch');
    expect(appearanceLabel(0x00c2)).toBe('Smartwatch');
    expect(appearanceLabel(0x03c1)).toBe('Keyboard');
    expect(appearanceLabel(0x0040)).toBe('Phone');
    expect(appearanceLabel(0x0083)).toBe('Laptop');
    expect(appearanceLabel(0x0540)).toBe('Sensor');
    expect(appearanceLabel(0x1234)).toBe('Appearance 0x1234');
    expect(appearanceLabel(0)).toBe('');
    expect(appearanceLabel(undefined)).toBe('');
  });

  test('maps Apple continuity message types to readable labels with hex fallback', () => {
    expect(appleContinuityLabel(0x07)).toBe('Proximity pairing');
    expect(appleContinuityLabel(0x0c)).toBe('Handoff');
    expect(appleContinuityLabel(0x10)).toBe('Nearby info');
    expect(appleContinuityLabel(0x12)).toBe('Find My');
    expect(appleContinuityLabel(0x7a)).toBe('Apple message 0x7A');
    expect(appleContinuityLabel(0)).toBe('');
    expect(appleContinuityLabel(undefined)).toBe('');
  });

  test('builds compact list hints only from present metadata', () => {
    expect(
      identityMetadataHints({
        kind: 'adv',
        serviceUUIDs: ['180D', '180F'],
        appearance: 0x00c1,
        appleType: 0x10,
      }),
    ).toEqual(['Nearby info', 'Sports watch', 'Heart rate, Battery']);
    expect(identityMetadataHints({ kind: 'ibeacon', serviceUUIDs: ['FEAA'], appleType: 0x02 })).toEqual([
      'Eddystone',
    ]);
    expect(identityMetadataHints({ kind: 'adv' })).toEqual([]);
  });
});

describe('source status diagnostics', () => {
  const base: ObservationSourceDescriptor = { id: 'a', name: 'Hall proxy', media: ['ble.adv'], facets: ['kind'] };

  test('reports scanning when advertisements arrive', () => {
    const status = sourceStatus({
      ...base,
      diagnostics: { advertisements: 12, decoded: 9, dropped: 0, lastAdvertisement: null },
    });
    expect(status).toContain('Scanning');
    expect(status).toContain('12 advertisements');
  });

  test('mentions drops when the queue saturated', () => {
    const status = sourceStatus({
      ...base,
      diagnostics: { advertisements: 12, decoded: 9, dropped: 4, lastAdvertisement: null },
    });
    expect(status).toContain('4 dropped');
  });

  test('explains silence as a likely configuration fault', () => {
    const silent = { ...base, diagnostics: { advertisements: 0, decoded: 0, dropped: 0, lastAdvertisement: null } };
    expect(sourceStatus(silent)).toContain('bluetooth_proxy');
    expect(sourceIsSilent(silent)).toBe(true);
  });

  test('does not call a delivering source silent', () => {
    const active = { ...base, diagnostics: { advertisements: 1, decoded: 1, dropped: 0, lastAdvertisement: null } };
    expect(sourceIsSilent(active)).toBe(false);
  });

  test('treats absent diagnostics as connected rather than silent', () => {
    expect(sourceStatus(base)).toBe('Connected');
    expect(sourceIsSilent(base)).toBe(false);
  });

  test('explains a rejected advertisement subscription distinctly', () => {
    const rejected = {
      ...base,
      diagnostics: {
        advertisements: 0,
        decoded: 0,
        dropped: 0,
        lastAdvertisement: null,
        diagnostic: 'subscription_rejected',
      },
    };
    const status = sourceStatus(rejected);
    expect(status).toContain('rejected the advertisement subscription');
    expect(status).toContain('bluetooth_proxy');
    expect(sourceStatus(rejected)).not.toContain('no advertisements received');
    expect(sourceIsSilent(rejected)).toBe(false);
  });
});

describe('isRecentArrival', () => {
  const now = Date.parse('2026-11-11T10:00:00Z');

  test('treats an identity first seen inside the window as new', () => {
    expect(isRecentArrival({ firstSeen: '2026-11-11T09:58:00Z' }, now)).toBe(true);
  });

  test('treats an older identity as not new', () => {
    expect(isRecentArrival({ firstSeen: '2026-11-11T09:00:00Z' }, now)).toBe(false);
  });

  test('ignores triage state entirely', () => {
    // The bug this replaces: novelty came from decision === unknown, so on a first run
    // everything matched and the "only new" control appeared broken.
    const untriagedButOld = { firstSeen: '2026-11-11T08:00:00Z', decision: 'unknown' as const };
    expect(isRecentArrival(untriagedButOld, now)).toBe(false);
  });

  test('does not treat an invalid or future timestamp as new', () => {
    expect(isRecentArrival({ firstSeen: 'not-a-date' }, now)).toBe(false);
    expect(isRecentArrival({ firstSeen: '2026-11-11T12:00:00Z' }, now)).toBe(false);
  });
});

describe('sparklinePoints', () => {
  test('draws the first reading at the left and the last at the right', () => {
    const points = sparklinePoints([-70, -60, -65], 40, 10).split(' ');
    expect(points).toHaveLength(3);
    expect(points[0]).toMatch(/^0\.0,/);
    expect(points[2]).toMatch(/^40\.0,/);
  });

  test('puts the strongest reading at the top of the box', () => {
    const points = sparklinePoints([-80, -60], 10, 10).split(' ');
    // -80 is the weakest, so it sits on the bottom edge; -60 at the top.
    expect(points[0]).toBe('0.0,10.0');
    expect(points[1]).toBe('10.0,0.0');
  });

  test('a flat reading draws a flat line rather than dividing by zero', () => {
    const points = sparklinePoints([-60, -60, -60], 20, 10).split(' ');
    expect(new Set(points.map((point) => point.split(',')[1]))).toEqual(new Set(['10.0']));
  });

  test('one reading or none draws nothing, because it is not a trend', () => {
    expect(sparklinePoints([-60], 20, 10)).toBe('');
    expect(sparklinePoints([], 20, 10)).toBe('');
    expect(sparklinePoints(undefined, 20, 10)).toBe('');
  });

  test('ignores non-finite readings', () => {
    expect(sparklinePoints([-60, Number.NaN, -70], 20, 10).split(' ')).toHaveLength(2);
  });
});

describe('signalTrace', () => {
  test('returns null when fewer than two finite readings or an invalid box exist', () => {
    expect(signalTrace([-60])).toBeNull();
    expect(signalTrace([])).toBeNull();
    expect(signalTrace(undefined)).toBeNull();
    expect(signalTrace([-60, -50], 0, 100)).toBeNull();
    expect(signalTrace([-60, -50], -10, 100)).toBeNull();
    expect(signalTrace([-60, -50], 100, 0)).toBeNull();
    expect(signalTrace([-60, -50], Number.NaN, 100)).toBeNull();
    expect(signalTrace([-60, -50], Number.POSITIVE_INFINITY, 100)).toBeNull();
    expect(signalTrace([-60, -50], 100, Number.NaN)).toBeNull();
  });

  test('places the weakest reading low and the strongest high inside the padded box', () => {
    const trace = signalTrace([-80, -60])!;
    expect(trace.min).toBe(-80);
    expect(trace.max).toBe(-60);
    expect(trace.line).toBe('M 1.50 88.00 L 98.50 12.00');
    expect(trace.lastX).toBeCloseTo(98.5, 5);
    expect(trace.lastY).toBeCloseTo(12, 5);
  });

  test('smooths multi-sample traces through the readings and closes the area fill', () => {
    const trace = signalTrace([-74, -72, -70, -68, -66, -64, -62])!;
    expect(trace.line.startsWith('M ')).toBe(true);
    expect(trace.line).toContain(' C ');
    expect(trace.line).not.toContain('NaN');
    expect(trace.area.startsWith(trace.line)).toBe(true);
    expect(trace.area.endsWith('L 98.50 100.00 L 1.50 100.00 Z')).toBe(true);
    expect(trace.lastY).toBeCloseTo(12, 5);
  });

  test('centres a flat reading instead of pinning it to an edge', () => {
    const trace = signalTrace([-60, -60, -60], 100, 100)!;
    expect(trace.lastY).toBeCloseTo(50, 5);
    expect(trace.line).not.toContain('NaN');
  });

  test('keeps smoothed control points inside the measured range', () => {
    const trace = signalTrace([-80, -60, -60], 100, 100)!;
    const numbers = (trace.line.match(/-?\d+(?:\.\d+)?/g) ?? []).map(Number);
    const ys = numbers.filter((_, index) => index % 2 === 1);
    expect(Math.min(...ys)).toBeGreaterThanOrEqual(12);
    expect(Math.max(...ys)).toBeLessThanOrEqual(88);
  });

  test('ignores non-finite and missing readings', () => {
    const trace = signalTrace([-60, Number.NaN, null, undefined, -70])!;
    expect(trace.line.startsWith('M ')).toBe(true);
    expect(trace.line).not.toContain('NaN');
  });
});

describe('matchesIdentityQuery', () => {
  test('matches the display title, raw key and vendor', () => {
    const tagged = identity({ key: 'ibeacon:2f234454:1:2', label: 'Front door tag' });
    expect(matchesIdentityQuery(tagged, 'front door')).toBe(true);
    expect(matchesIdentityQuery(tagged, '2F234454')).toBe(true);

    const vendor = identity({ key: 'fp:abc', vendor: 76 });
    expect(matchesIdentityQuery(vendor, '0x004c')).toBe(true);
  });

  test('is case-insensitive and ignores surrounding space', () => {
    expect(matchesIdentityQuery(identity({ key: 'fp:ABC' }), '  fp:abc  ')).toBe(true);
  });

  test('a blank query matches everything, so clearing restores the view', () => {
    expect(matchesIdentityQuery(identity(), '')).toBe(true);
    expect(matchesIdentityQuery(identity(), '   ')).toBe(true);
  });

  test('does not match an unrelated term', () => {
    expect(matchesIdentityQuery(identity({ key: 'fp:abc', label: 'Lamp' }), 'phone')).toBe(false);
  });
});

describe('seenLabel', () => {
  const now = Date.parse('2026-11-11T10:00:00Z');

  test('uses coarse buckets instead of rewriting every second', () => {
    expect(seenLabel('2026-11-11T09:59:30Z', now)).toBe('just now');
    expect(seenLabel('2026-11-11T09:55:00Z', now)).toBe('5 min ago');
    expect(seenLabel('2026-11-11T07:00:00Z', now)).toBe('3 h ago');
    expect(seenLabel('2026-11-09T10:00:00Z', now)).toBe('2 d ago');
  });

  test('the label only changes at a bucket boundary', () => {
    const base = Date.parse('2026-11-11T10:00:00Z');
    expect(seenLabel('2026-11-11T09:59:01Z', base)).toBe('just now');
    expect(seenLabel('2026-11-11T09:59:01Z', base + 1000)).toBe('1 min ago');
  });

  test('an invalid timestamp stays absent rather than claiming a time', () => {
    expect(seenLabel('not-a-date', now)).toBe('—');
  });
});

describe('kindLabel', () => {
  test('renders the wire values as words an operator reads', () => {
    // "adv" is jargon for what is simply Bluetooth, and it is on almost every row.
    expect(kindLabel('adv')).toBe('Bluetooth');
    expect(kindLabel('ibeacon')).toBe('iBeacon');
    expect(kindLabel('eddystone')).toBe('Eddystone');
  });

  test('passes an unknown kind through rather than hiding it', () => {
    // An unrecognised value means a newer backend; showing it keeps that visible.
    expect(kindLabel('wifi.probe')).toBe('wifi.probe');
    expect(kindLabel(undefined)).toBe('Unknown');
  });
});

describe('isUsefulFacet', () => {
  test('one value is not worth a control', () => {
    // With a single option both states match everything, so the filter cannot do anything. In an
    // ordinary household that is exactly the Kind facet, since every device is "adv".
    expect(isUsefulFacet(['adv'])).toBe(false);
    expect(isUsefulFacet([])).toBe(false);
  });

  test('two or more values are worth a control', () => {
    expect(isUsefulFacet(['adv', 'ibeacon'])).toBe(true);
  });
});

describe('trendPresentation', () => {
  test('pairs every arrow with a word', () => {
    for (const trend of ['approaching', 'receding', 'steady', 'unknown'] as const) {
      const presentation = trendPresentation(trend);
      expect(presentation.label.length).toBeGreaterThan(0);
    }
  });

  test('unknown carries no arrow, so it cannot be mistaken for steady', () => {
    expect(trendPresentation('unknown').arrow).toBe('');
    expect(trendPresentation(undefined)).toEqual(trendPresentation('unknown'));
  });

  test('direction arrows differ from the steady arrow', () => {
    expect(trendPresentation('approaching').arrow).not.toBe(trendPresentation('steady').arrow);
    expect(trendPresentation('receding').arrow).not.toBe(trendPresentation('approaching').arrow);
  });
});

describe('snapshotSummary', () => {
  const snapshot: ObservationSnapshot = {
    at: '2026-11-11T10:00:00Z',
    truncated: false,
    sources: [{ id: 'a', name: 'Hall', media: ['ble.adv'], facets: ['kind'] }],
    identities: [
      identity({ key: 'a', decision: 'unknown' }),
      identity({ key: 'b', decision: 'known' }),
      identity({ key: 'c', decision: 'unknown' }),
    ],
    arrivals: 2,
  };

  test('summarises counts and arrivals without inventing detail', () => {
    expect(snapshotSummary(snapshot)).toContain('3 devices');
    expect(snapshotSummary(snapshot)).toContain('1 source');
    expect(snapshotSummary(snapshot)).toContain('2 new');
  });

  test('reports an explicit empty state', () => {
    expect(snapshotSummary(null)).toBe('No observations yet');
  });
});

/**
 * Class presentation.
 *
 * These tests exist because the wording is the feature: a class the operator cannot read or check
 * is a class they will not trust, and "learning" must never be shown as if it were an answer.
 */
describe('class presentation', () => {
  function classification(overrides: Partial<ObservationClassification> = {}): ObservationClassification {
    return {
      class: 'infrastructure',
      showByDefault: false,
      confidence: 0.7,
      hoursObserved: 30,
      advisory: true,
      ...overrides,
    };
  }

  test('every class has plain-language wording', () => {
    // No class may render as a raw identifier, which is what the operator complained about.
    for (const value of Object.values(ObservationClasses)) {
      const presentation = classPresentation(classification({ class: value }));
      expect(presentation.label).toBeTruthy();
      expect(presentation.label).not.toBe(value);
      expect(presentation.hint).toBeTruthy();
    }
  });

  test('an absent classification reads as learning, not as a class', () => {
    const presentation = classPresentation(undefined);
    expect(presentation.tone).toBe('learning');
    expect(presentation.label).toBe('Learning');
  });

  test('an unknown class falls back to learning rather than blank', () => {
    const presentation = classPresentation(classification({ class: 'something-new' }));
    expect(presentation.tone).toBe('learning');
  });

  test('infrastructure and neighbour are the demoted classes', () => {
    // The operator's complaint was a wall of MAC addresses; these two are what should collapse.
    expect(CLASS_PRESENTATION[ObservationClasses.Infrastructure].tone).toBe('installed');
    expect(CLASS_PRESENTATION[ObservationClasses.Neighbour].tone).toBe('outside');
  });

  test('provisional is true when the backend says so', () => {
    expect(isProvisional(classification({ provisional: true }))).toBe(true);
  });

  test('provisional is true for the pre-filter classes even without the flag', () => {
    // These values only exist before any history does, so treating them as settled would claim a
    // day-one guess was a verdict.
    expect(isProvisional(classification({ class: ObservationClasses.ProvisionalMobile }))).toBe(true);
    expect(isProvisional(classification({ class: ObservationClasses.ProvisionalNeighbour }))).toBe(true);
  });

  test('a settled class is not provisional', () => {
    expect(isProvisional(classification({ class: 'personal' }))).toBe(false);
  });

  test('an absent classification is provisional, because nothing is known', () => {
    expect(isProvisional(undefined)).toBe(true);
  });

  test('evidence prefers the backend reason', () => {
    const classificationWithReason = classification({ reason: 'Present 23 of 24 hours.' });
    expect(classificationEvidence(classificationWithReason)).toBe('Present 23 of 24 hours.');
  });

  test('evidence explains learning with its progress', () => {
    // A learning class with no explanation looks like a failure; naming the progress makes it read
    // as work in progress.
    const learning = classification({ class: 'learning', hoursObserved: 6, reason: undefined });
    expect(classificationEvidence(learning)).toContain('6 of 24');
  });

  test('learning progress is reported only while learning', () => {
    expect(learningProgress(classification({ class: 'learning', hoursObserved: 6 }))).toBe('6 of 24 hours');
    expect(learningProgress(classification({ class: 'personal', hoursObserved: 30 }))).toBeNull();
    expect(learningProgress(undefined)).toBeNull();
  });

  test('learning progress is capped at a full day', () => {
    expect(learningProgress(classification({ class: 'learning', hoursObserved: 40 }))).toBe('24 of 24 hours');
  });

  test('an identity is shown unless the backend says otherwise', () => {
    // Absence means an older backend, and showing too much is the safe failure.
    const shown = identity({ classification: classification({ showByDefault: true }) });
    const hidden = identity({ classification: classification({ showByDefault: false }) });
    const unknown = identity();

    expect(shownByDefault(shown as never)).toBe(true);
    expect(shownByDefault(hidden as never)).toBe(false);
    expect(shownByDefault(unknown as never)).toBe(true);
  });

  test('the demotion predicate identifies exactly the hidden set', () => {
    // The count in the footer is derived by filtering on this predicate, so the predicate is the
    // thing worth pinning rather than a second helper that duplicated it.
    const identities = [
      identity({ key: 'addr:aa:bb:cc:dd:ee:01', classification: classification({ showByDefault: true }) }),
      identity({ key: 'addr:aa:bb:cc:dd:ee:02', classification: classification({ showByDefault: false }) }),
      identity({ key: 'addr:aa:bb:cc:dd:ee:03', classification: classification({ showByDefault: false }) }),
    ];

    expect(identities.filter((entry) => !shownByDefault(entry))).toHaveLength(2);
  });
});
