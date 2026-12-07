import 'jest';
import { describe, expect, it } from '@jest/globals';
import {
  calendarDateInZone,
  createZonedTimeFormatter,
  formatLocalDateTime,
  formatShortCalendarDate,
  formatTime,
  formatTimestamp as formatUnixTimestamp,
} from '../../utils/date.utils';
import { setDisplayTimeZone } from '../../utils/display-time';

it('expect formatTimestamp to return correct formatted date', () => {
  const timestamp = 1729335171422;
  const date = formatUnixTimestamp(timestamp);

  // Create a Date object to calculate expected values based on local timezone
  const testDate = new Date(timestamp);
  const expectedDay = String(testDate.getDate()).padStart(2, '0');
  const expectedMonth = String(testDate.getMonth() + 1).padStart(2, '0');
  const expectedYear = testDate.getFullYear();
  const expectedHours = String(testDate.getHours()).padStart(2, '0');
  const expectedMinutes = String(testDate.getMinutes()).padStart(2, '0');
  const expectedSeconds = String(testDate.getSeconds()).padStart(2, '0');
  const expectedMs = String(testDate.getMilliseconds()).padStart(3, '0');

  // The function uses toLocaleString('en-GB') which formats as DD/MM/YYYY, HH:mm:ss
  // We need to check both with and without comma since toLocaleString behavior varies
  const expectedDatePart = `${expectedDay}/${expectedMonth}/${expectedYear}`;
  const expectedTimePart = `${expectedHours}:${expectedMinutes}:${expectedSeconds}.${expectedMs}`;

  // Check that the date contains both parts
  expect(date).toContain(expectedDatePart);
  expect(date).toContain(expectedTimePart);

  // Also verify the format is correct (DD/MM/YYYY, HH:mm:ss.sss)
  // The comma might or might not be present depending on environment
  const dateRegex = new RegExp(
    `^${expectedDay}/${expectedMonth}/${expectedYear},?\\s*${expectedHours}:${expectedMinutes}:${expectedSeconds}\\.${expectedMs}$`
  );
  expect(date).toMatch(dateRegex);
});

test('calendar formatting preserves the requested timezone and date-only values across midnight', () => {
  expect(calendarDateInZone('2026-03-29T23:30:00Z', 'Europe/London')).toBe('2026-03-30');
  expect(createZonedTimeFormatter('Europe/London').format(new Date('2026-03-29T23:30:00Z'))).toBe('00:30');
  expect(formatShortCalendarDate('2026-03-29')).toMatch(/^Sun,? 29 Mar$/);
});

test('formatTime uses the display zone', () => {
  setDisplayTimeZone('Europe/Berlin');
  expect(formatTime(Date.parse('2026-07-01T09:00:00Z'))).toBe('11:00');
  setDisplayTimeZone('America/New_York');
  expect(formatTime(Date.parse('2026-07-01T09:00:00Z'))).toBe('05:00');
  setDisplayTimeZone(undefined);
});

test('explicit zones override the committed display zone', () => {
  const instant = Date.parse('2026-07-01T09:00:00Z');
  expect(formatTime(instant, 'Europe/London')).toBe('10:00');
  expect(formatTime(instant, 'America/New_York')).toBe('05:00');
  expect(formatUnixTimestamp(instant, 'America/New_York')).toContain('05:00:00');
});

test('saved instants keep the household 24-hour clock', () => {
  // Midnight must read 00:00, not 24:00 or 12:00 AM, whatever the viewer locale is.
  const midnight = '2026-07-01T00:00:00Z';
  expect(formatLocalDateTime(midnight, 'UTC')).toContain('00:00:00');
  expect(formatLocalDateTime(midnight, 'UTC')).not.toMatch(/AM|PM/);
});
