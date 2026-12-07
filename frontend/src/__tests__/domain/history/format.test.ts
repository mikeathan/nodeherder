import {
  formatHistoryAxisLabel,
  formatHistoryClock,
  formatHistoryCoverage,
  formatHistoryMinutes,
  formatHistoryMoment,
  formatHistoryRange,
  formatHistoryPreciseDuration,
  formatHistorySharePercent,
  formatHistorySpan,
} from '@/domain/history/format';
import { setDisplayTimeZone } from '@/utils/display-time';

test('minute formatting rounds, never shows zero and splits at the hour', () => {
  expect(formatHistoryMinutes(0)).toBe('1 min');
  expect(formatHistoryMinutes(1_000)).toBe('1 min');
  expect(formatHistoryMinutes(4 * 60_000)).toBe('4 min');
  expect(formatHistoryMinutes(59.4 * 60_000)).toBe('59 min');
  expect(formatHistoryMinutes(60 * 60_000)).toBe('1 h');
  expect(formatHistoryMinutes(65 * 60_000)).toBe('1 h 5 min');
  expect(formatHistoryMinutes(23 * 60 * 60_000 + 55 * 60_000)).toBe('23 h 55 min');
});

test('precise formatting keeps seconds for very short intervals only', () => {
  expect(formatHistoryPreciseDuration(400)).toBe('under 1 s');
  expect(formatHistoryPreciseDuration(35_000)).toBe('35 s');
  expect(formatHistoryPreciseDuration(60_000)).toBe('1 min');
  expect(formatHistoryPreciseDuration(90_000)).toBe('2 min');
});

test('span formatting treats a positive sub-minute span as "under 1 min"', () => {
  expect(formatHistorySpan(0)).toBe('under 1 min');
  expect(formatHistorySpan(45_000)).toBe('under 1 min');
  expect(formatHistorySpan(5 * 60_000)).toBe('5 min');
  expect(formatHistorySpan(90 * 60_000)).toBe('1 h 30 min');
});

test('coverage distinguishes tiny, zero and missing coverage', () => {
  expect(formatHistoryCoverage(0, 0)).toBe('Unknown');
  expect(formatHistoryCoverage(0, 1000)).toBe('0%');
  expect(formatHistoryCoverage(1, 1000)).toBe('<1%');
  expect(formatHistoryCoverage(131, 1000)).toBe('13%');
  expect(formatHistoryCoverage(1000, 1000)).toBe('100%');
});

test('share percentages round and keep an unknown bin distinct', () => {
  expect(formatHistorySharePercent(null)).toBeNull();
  expect(formatHistorySharePercent(0)).toBe('0%');
  expect(formatHistorySharePercent(41.6)).toBe('42%');
  expect(formatHistorySharePercent(100)).toBe('100%');
});

test('moments and clock labels stay locale-driven while the axis picks clock or date', () => {
  const stamp = new Date(2026, 9, 24, 18, 20, 0).getTime();
  const clock = formatHistoryClock(stamp);
  // Locale-safe: CI runs en-US (06:20 PM) while dev machines often run en-GB (18:20).
  expect(clock).toMatch(/^\d{1,2}:\d{2}(\s?[AP]M)?$/i);
  const moment = formatHistoryMoment(stamp);
  expect(moment).toContain('24');
  expect(moment).toContain(clock);
  expect(moment).not.toBe(clock);

  const shortLabel = formatHistoryAxisLabel(stamp, 3_600_000, false);
  expect(shortLabel).toBe(clock);
  const dayEndpoint = formatHistoryAxisLabel(stamp, 24 * 3_600_000, true);
  expect(dayEndpoint).toContain('24');
  expect(dayEndpoint).not.toContain(clock);
  const multiDay = formatHistoryAxisLabel(stamp, 3 * 24 * 3_600_000, false);
  expect(multiDay).toContain('24');
  expect(multiDay).not.toContain(clock);
});

test('history clock follows the display zone while keeping the viewer locale', () => {
  const instant = Date.parse('2026-07-01T09:00:00Z');
  setDisplayTimeZone('Europe/Berlin');
  expect(formatHistoryClock(instant)).toMatch(/^11:00$/);
  setDisplayTimeZone('America/New_York');
  expect(formatHistoryClock(instant)).toMatch(/^05:00$/);
  setDisplayTimeZone(undefined);
});

test('history clock and range accept an explicit hub zone', () => {
  const instant = Date.parse('2026-07-01T09:00:00Z');
  expect(formatHistoryClock(instant, 'Europe/London')).toMatch(/^10:00$/);
  expect(formatHistoryClock(instant, 'America/New_York')).toMatch(/^05:00$/);
  expect(formatHistoryRange(instant, instant, 'Europe/London')).toContain('10:00');
});
