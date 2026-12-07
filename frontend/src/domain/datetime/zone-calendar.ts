/**
 * Calendar arithmetic in an IANA timezone.
 *
 * History ranges use the household's day, not the browser's. `Date#setHours` and
 * `getTimezoneOffset` cannot do that: they follow the browser offset and treat every
 * day as 24 hours. These helpers use `Intl` wall-clock parts and candidate offsets,
 * so DST gaps/overlaps and non-hour offsets are handled explicitly.
 */

type WallParts = {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
};

type WallInput = WallParts & { millisecond: number };

const formatterCache = new Map<string, Intl.DateTimeFormat>();

function zoneFormatter(zone: string): Intl.DateTimeFormat {
  const cached = formatterCache.get(zone);
  if (cached) return cached;
  const formatter = new Intl.DateTimeFormat('en-GB', {
    timeZone: zone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
  formatterCache.set(zone, formatter);
  return formatter;
}

function wallPartsAt(instant: number, zone: string): WallParts {
  const values: Record<string, string> = {};
  for (const part of zoneFormatter(zone).formatToParts(new Date(instant))) {
    if (part.type !== 'literal') values[part.type] = part.value;
  }
  return {
    year: Number(values.year),
    month: Number(values.month),
    day: Number(values.day),
    hour: Number(values.hour),
    minute: Number(values.minute),
    second: Number(values.second),
  };
}

/** Offset in milliseconds at one instant. Offsets are whole seconds. */
function offsetAt(instant: number, zone: string): number {
  const parts = wallPartsAt(instant, zone);
  const wallAsUTC = Date.UTC(
    parts.year,
    parts.month - 1,
    parts.day,
    parts.hour,
    parts.minute,
    parts.second
  );
  return wallAsUTC - Math.floor(instant / 1000) * 1000;
}

function sameWall(a: WallParts, b: WallParts): boolean {
  return (
    a.year === b.year &&
    a.month === b.month &&
    a.day === b.day &&
    a.hour === b.hour &&
    a.minute === b.minute &&
    a.second === b.second
  );
}

/**
 * Resolve a wall-clock value in a zone to an instant.
 *
 * Candidate offsets from the surrounding day are tested; the earliest matching
 * instant wins when the clock repeats. An empty result means the wall time does not
 * exist (the spring-forward gap).
 */
export function wallTimeToInstant(input: WallInput, zone: string): number | undefined {
  const utcGuess = Date.UTC(
    input.year,
    input.month - 1,
    input.day,
    input.hour,
    input.minute,
    input.second,
    input.millisecond
  );
  const candidates = new Set<number>();
  for (const probe of [utcGuess - 86_400_000, utcGuess, utcGuess + 86_400_000]) {
    candidates.add(utcGuess - offsetAt(probe, zone));
  }
  const matching = [...candidates].filter((instant) => sameWall(wallPartsAt(instant, zone), input));
  return matching.length ? Math.min(...matching) : undefined;
}

/** First existing minute of a date in the zone, or undefined when the date never existed. */
function firstExistingMinute(year: number, month: number, day: number, zone: string): number | undefined {
  const midnight = wallTimeToInstant({ year, month, day, hour: 0, minute: 0, second: 0, millisecond: 0 }, zone);
  if (midnight !== undefined) return midnight;

  // Some zones skip midnight at a DST transition, so the day's start is the first
  // valid minute of the date rather than the wall-clock midnight.
  for (let offset = 1; offset < 1440; offset++) {
    const candidate = wallTimeToInstant(
      {
        year,
        month,
        day,
        hour: Math.floor(offset / 60),
        minute: offset % 60,
        second: 0,
        millisecond: 0,
      },
      zone
    );
    if (candidate !== undefined) return candidate;
  }
  return undefined;
}

function startOfDate(year: number, month: number, day: number, zone: string): number {
  const start = firstExistingMinute(year, month, day, zone);
  if (start !== undefined) return start;

  // A zone change skipped the whole date (Samoa 2011-12-30), so no instant belongs to
  // it; that day begins where the next existing date begins.
  const next = new Date(Date.UTC(year, month - 1, day + 1));
  return (
    firstExistingMinute(next.getUTCFullYear(), next.getUTCMonth() + 1, next.getUTCDate(), zone) ??
    Date.UTC(year, month - 1, day)
  );
}

/**
 * The first instant of the hub calendar day containing `instant`.
 *
 * @param instant Epoch milliseconds.
 * @param zone IANA zone.
 */
export function startOfDayInZone(instant: number, zone: string): number {
  const parts = wallPartsAt(instant, zone);
  return startOfDate(parts.year, parts.month, parts.day, zone);
}

/**
 * Add calendar days in a zone. A DST day is 23 or 25 hours, never forced to 24.
 *
 * @param instant Epoch milliseconds.
 * @param days Whole calendar days; negative moves backwards.
 * @param zone IANA zone.
 */
export function addDaysInZone(instant: number, days: number, zone: string): number {
  const parts = wallPartsAt(instant, zone);
  const date = new Date(Date.UTC(parts.year, parts.month - 1, parts.day + days));
  return startOfDate(date.getUTCFullYear(), date.getUTCMonth() + 1, date.getUTCDate(), zone);
}

/** Zero-padded `YYYY-MM-DDTHH:mm:ss.SSS` for a `datetime-local` control in the zone. */
export function toDateTimeLocalValue(instant: number, zone: string): string {
  const parts = wallPartsAt(instant, zone);
  const millisecond = new Date(instant).getUTCMilliseconds();
  const pad = (value: number, width = 2) => String(value).padStart(width, '0');
  return `${pad(parts.year, 4)}-${pad(parts.month)}-${pad(parts.day)}T${pad(parts.hour)}:${pad(parts.minute)}:${pad(parts.second)}.${pad(millisecond, 3)}`;
}

/**
 * Parse a `datetime-local` value as hub wall time.
 *
 * Returns undefined for malformed values and for a wall time skipped by a DST
 * transition, so the caller can show a validation error instead of querying a
 * different instant.
 */
export function fromDateTimeLocalValue(value: string, zone: string): number | undefined {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?$/.exec(value.trim());
  if (!match) return undefined;
  const [, year, month, day, hour, minute, second = '0', fraction = '0'] = match;
  const input: WallInput = {
    year: Number(year),
    month: Number(month),
    day: Number(day),
    hour: Number(hour),
    minute: Number(minute),
    second: Number(second),
    millisecond: Number(fraction.padEnd(3, '0')),
  };
  if (
    input.month < 1 ||
    input.month > 12 ||
    input.day < 1 ||
    input.day > 31 ||
    input.hour > 23 ||
    input.minute > 59 ||
    input.second > 59
  ) {
    return undefined;
  }
  return wallTimeToInstant(input, zone);
}
