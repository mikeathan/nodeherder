import {
  HISTORY_PRESETS,
  historyRange,
  validHistoryRange,
  clampHistoryRange,
  panHistoryRange,
  zoomHistoryRange,
} from '@/domain/history/range';

const LONDON = 'Europe/London';
const NEW_YORK = 'America/New_York';

test('preset 3d selects a rolling 72 hour window', () => {
  expect(HISTORY_PRESETS.find((p) => p.value === '72')?.label).toBe('3d');
  expect(historyRange('72', 100000000, LONDON)).toEqual({ from: 100000000 - 72 * 3600000, to: 100000000 });
});

test('rolling windows retain elapsed time and invalid/custom windows are explicit', () => {
  expect(historyRange('24', 100000000, LONDON)).toEqual({ from: 13600000, to: 100000000 });
  expect(validHistoryRange(historyRange('custom', 0, LONDON, '', ''))).toBe(false);
  expect(validHistoryRange(historyRange('custom', 0, LONDON, '2026-10-17T10:00', '2026-10-17T14:00'))).toBe(true);
  expect(validHistoryRange({ from: 0, to: 32 * 86400000 })).toBe(false);
  expect(validHistoryRange({ from: 100, to: 0 })).toBe(false);
});

test('custom ranges are parsed as hub wall time, not browser time', () => {
  const range = historyRange('custom', 0, LONDON, '2026-07-01T09:00', '2026-07-01T11:00');
  expect(range.from).toBe(Date.parse('2026-07-01T08:00:00Z')); // BST +01:00
  expect(range.to).toBe(Date.parse('2026-07-01T10:00:00Z'));
});

test('a nonexistent hub wall time makes the custom range invalid', () => {
  const range = historyRange('custom', 0, LONDON, '2026-03-29T01:30', '2026-03-29T03:00');
  expect(validHistoryRange(range)).toBe(false);
});

test('calendar Today starts at hub midnight, not the browser midnight', () => {
  const now = Date.parse('2026-07-01T12:30:00Z');
  const start = new Date(historyRange('today', now, LONDON).from);
  expect(start.toISOString()).toBe('2026-06-30T23:00:00.000Z');

  const newYorkStart = new Date(historyRange('today', now, NEW_YORK).from);
  expect(newYorkStart.toISOString()).toBe('2026-07-01T04:00:00.000Z');
});

test('Yesterday uses consecutive hub midnights across a DST transition', () => {
  const now = Date.parse('2026-03-30T11:00:00Z');
  const range = historyRange('yesterday', now, LONDON);
  expect(range.from).toBe(Date.parse('2026-03-29T00:00:00Z'));
  expect(range.to).toBe(Date.parse('2026-03-29T23:00:00Z'));
});

test('zoom and pan clamp identically and narrow Today never escapes its query', () => {
  const bounds = { from: 0, to: 3600000 };
  expect(clampHistoryRange({ from: -100, to: 100 }, bounds)).toEqual({ from: 0, to: 300000 });
  expect(zoomHistoryRange(bounds, bounds, 0.5)).toEqual({ from: 900000, to: 2700000 });
  expect(panHistoryRange({ from: 0, to: 1000000 }, bounds, -1)).toEqual({ from: 0, to: 1000000 });
  const short = { from: 0, to: 60000 };
  expect(zoomHistoryRange(short, short, 0.5)).toEqual(short);
});
