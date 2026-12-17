/**
 * Session range-activity heatmap helpers. Tests pin that the grid is time × range band,
 * ignores unmeasured readings, and can narrow to one identity/family.
 */
import { describe, expect, test } from '@jest/globals';
import type { ObservationIdentityView, ObservationSnapshot } from '@/types/observations.type';
import {
  activityBandForIdentity,
  buildActivityGrid,
  captureActivityFrame,
  type ObservationActivityFrame,
} from '@/domain/observations/activity';

function identity(overrides: Partial<ObservationIdentityView> = {}): ObservationIdentityView {
  return {
    key: 'addr:aa:bb:cc:dd:ee:ff',
    kind: 'adv',
    stable: true,
    decision: 'unknown',
    firstSeen: '2026-11-11T09:59:00Z',
    lastSeen: '2026-11-11T10:00:00Z',
    packets: 3,
    // ~2 m under the default path-loss model, i.e. the 2–5 m band.
    rssi: -70,
    sources: [],
    ...overrides,
  };
}

function frame(at: number, entries: ObservationActivityFrame['entries']): ObservationActivityFrame {
  return { at, entries };
}

describe('activityBandForIdentity', () => {
  test('uses the same measured bands as the distance filter', () => {
    expect(activityBandForIdentity(identity({ rssi: -50 }))).toBe('under05');
    expect(activityBandForIdentity(identity({ rssi: -70 }))).toBe('2to5');
    expect(activityBandForIdentity(identity({ rssi: -95 }))).toBe('over10');
  });

  test('returns null for an absent reading rather than placing it near', () => {
    expect(activityBandForIdentity(identity({ rssi: null }))).toBeNull();
  });
});

describe('captureActivityFrame', () => {
  test('captures only measured identities with key, family and band', () => {
    const snapshot = {
      at: '2026-11-11T10:00:00Z',
      truncated: false,
      arrivals: 0,
      sources: [],
      identities: [
        identity({ key: 'fp:1', family: 'fam-a', rssi: -58 }),
        identity({ key: 'fp:2', family: 'fam-a', rssi: null }),
      ],
    } as ObservationSnapshot;
    const captured = captureActivityFrame(snapshot, 1000);
    expect(captured.at).toBe(1000);
    expect(captured.entries).toEqual([{ key: 'fp:1', family: 'fam-a', bandId: '05to1' }]);
  });
});

describe('buildActivityGrid', () => {
  test('returns an honest empty grid before samples exist', () => {
    const grid = buildActivityGrid([]);
    expect(grid.frameCount).toBe(0);
    expect(grid.columns).toBe(0);
    expect(grid.rows).toEqual([]);
  });

  test('counts devices per range band over time buckets', () => {
    const frames = [
      frame(0, [{ key: 'a', bandId: 'over10' }]),
      frame(5000, [{ key: 'a', bandId: '1to2' }]),
      frame(10000, [
        { key: 'a', bandId: '05to1' },
        { key: 'b', bandId: '05to1' },
      ]),
    ];
    const grid = buildActivityGrid(frames, { columns: 3 });
    expect(grid.frameCount).toBe(3);
    expect(grid.columns).toBe(3);
    const band = (id: string) => grid.rows.find((row) => row.bandId === id)!;
    expect(band('over10').cells).toEqual([1, 0, 0]);
    expect(band('1to2').cells).toEqual([0, 1, 0]);
    expect(band('05to1').cells).toEqual([0, 0, 2]);
    expect(grid.max).toBe(2);
    expect(grid.start).toBe(0);
    expect(grid.end).toBe(10000);
  });

  test('narrows to one family so rotating addresses do not fragment activity', () => {
    const frames = [
      frame(0, [
        { key: 'fp:a', family: 'fam-a', bandId: '2to5' },
        { key: 'fp:b', family: 'fam-b', bandId: 'over10' },
      ]),
      frame(5000, [{ key: 'fp:c', family: 'fam-a', bandId: '05to1' }]),
    ];
    const grid = buildActivityGrid(frames, { columns: 2, family: 'fam-a' });
    expect(grid.rows.find((row) => row.bandId === '2to5')?.cells).toEqual([1, 0]);
    expect(grid.rows.find((row) => row.bandId === '05to1')?.cells).toEqual([0, 1]);
    expect(grid.rows.find((row) => row.bandId === 'over10')?.cells).toEqual([0, 0]);
  });

  test('selection by key matches only that identity', () => {
    const frames = [
      frame(0, [
        { key: 'addr:a', bandId: '2to5' },
        { key: 'addr:b', bandId: '2to5' },
      ]),
    ];
    const grid = buildActivityGrid(frames, { key: 'addr:a' });
    expect(grid.rows.find((row) => row.bandId === '2to5')?.cells).toEqual([1]);
  });

  test('includes only identities or families in the visible set', () => {
    const frames = [
      frame(0, [
        { key: 'addr:visible', bandId: '2to5' },
        { key: 'fp:hidden-member', family: 'fam-hidden', bandId: 'over10' },
        { key: 'fp:visible-rotation', family: 'fam-visible', bandId: '05to1' },
      ]),
    ];
    const grid = buildActivityGrid(frames, {
      includeKeys: new Set(['addr:visible']),
      includeFamilies: new Set(['fam-visible']),
    });
    expect(grid.rows.find((row) => row.bandId === '2to5')?.cells).toEqual([1]);
    expect(grid.rows.find((row) => row.bandId === '05to1')?.cells).toEqual([1]);
    expect(grid.rows.find((row) => row.bandId === 'over10')?.cells).toEqual([0]);
  });
});
