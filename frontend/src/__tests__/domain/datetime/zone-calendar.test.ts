import {
  addDaysInZone,
  fromDateTimeLocalValue,
  startOfDayInZone,
  toDateTimeLocalValue,
  wallTimeToInstant,
} from '@/domain/datetime/zone-calendar';

const HOUR = 3_600_000;

test('start of day and calendar-day addition follow the hub zone', () => {
  const summer = Date.parse('2026-07-01T12:00:00Z');
  expect(startOfDayInZone(summer, 'Europe/London')).toBe(Date.parse('2026-06-30T23:00:00Z'));

  // Spring forward: 2026-03-29 is a 23-hour London day.
  const spring = Date.parse('2026-03-29T12:00:00Z');
  const springStart = startOfDayInZone(spring, 'Europe/London');
  const springNext = addDaysInZone(springStart, 1, 'Europe/London');
  expect(springNext - springStart).toBe(23 * HOUR);

  // Fall back: 2026-10-25 is a 25-hour London day.
  const autumn = Date.parse('2026-10-25T12:00:00Z');
  const autumnStart = startOfDayInZone(autumn, 'Europe/London');
  const autumnNext = addDaysInZone(autumnStart, 1, 'Europe/London');
  expect(autumnNext - autumnStart).toBe(25 * HOUR);
});

test('a zone that skips midnight starts the day at the first valid minute', () => {
  const instant = Date.parse('2018-11-04T12:00:00Z');
  expect(startOfDayInZone(instant, 'America/Sao_Paulo')).toBe(Date.parse('2018-11-04T03:00:00Z'));
});

test('datetime-local values round-trip in the hub zone', () => {
  const instant = Date.parse('2026-07-01T09:00:00Z');
  expect(toDateTimeLocalValue(instant, 'Europe/London')).toBe('2026-07-01T10:00:00.000');
  expect(fromDateTimeLocalValue('2026-07-01T10:00:00.000', 'Europe/London')).toBe(instant);

  expect(toDateTimeLocalValue(instant, 'Asia/Kathmandu')).toBe('2026-07-01T14:45:00.000');
  expect(fromDateTimeLocalValue('2026-07-01T14:45:00.000', 'Asia/Kathmandu')).toBe(instant);
});

test('a spring-forward gap is rejected instead of silently shifted', () => {
  expect(fromDateTimeLocalValue('2026-03-29T01:30:00', 'Europe/London')).toBeUndefined();
});

test('a fall-back overlap chooses the earlier instant', () => {
  expect(fromDateTimeLocalValue('2026-10-25T01:30:00', 'Europe/London')).toBe(
    Date.parse('2026-10-25T00:30:00Z')
  );
});

test('the Unix epoch is a valid value, not a missing one', () => {
  expect(fromDateTimeLocalValue('1970-01-01T00:00:00.000', 'UTC')).toBe(0);
});

test('malformed values are rejected', () => {
  for (const value of ['', 'not-a-date', '2026-13-01T10:00', '2026-02-31T10:00', '2026-01-01T25:00']) {
    expect(fromDateTimeLocalValue(value, 'Europe/London')).toBeUndefined();
  }
  expect(wallTimeToInstant({ year: 2026, month: 1, day: 1, hour: 10, minute: 0, second: 0, millisecond: 0 }, 'Europe/London')).toBeDefined();
});

test('a date a zone skipped entirely begins at the next existing date', () => {
  // Pacific/Apia skipped 2011-12-30 when it crossed the date line, so no instant has
  // that wall date; the day after 29 December starts at 31 December local midnight.
  const dec29 = startOfDayInZone(Date.parse('2011-12-29T12:00:00Z'), 'Pacific/Apia');
  expect(addDaysInZone(dec29, 1, 'Pacific/Apia')).toBe(Date.parse('2011-12-30T10:00:00Z'));
});
