import { displayFormatter, getDisplayTimeZone, zonedFormatter } from './display-time';

export const toUTC = (date: Date): Date => {
  // Create a new Date object to avoid modifying the original
  const utcDate = new Date(date.getTime());

  // Adjust for local time offset
  utcDate.setMinutes(utcDate.getMinutes() - utcDate.getTimezoneOffset());

  return utcDate;
};

export const utcToUnixTimestamp = (date: Date): number => {
  // Create a Date object from the UTC string
  // Convert to UTC milliseconds
  const utcMilliseconds = Date.UTC(
    date.getFullYear(),
    date.getMonth(),
    date.getDate(),
    date.getHours(),
    date.getMinutes(),
    date.getSeconds()
  );
  const unixTimestamp = Math.floor(utcMilliseconds / 1000);
  return unixTimestamp;
};
export const toUnix = (date: Date): number => Math.floor(date.getTime() / 1000);

export const getDateRange = (hours: number): { from: Date; to: Date } => {
  const now = new Date();
  const from = new Date(now.getTime() + hours * 60 * 60 * 1000);
  return { from, to: now };
};
// Returns the range from local midnight today to now
export const getTodayRange = (): { from: Date; to: Date } => {
  const now = new Date();
  const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0, 0);
  return { from: midnight, to: now };
};

// Returns the range for yesterday: local midnight of previous day to local midnight of today
export const getYesterdayRange = (): { from: Date; to: Date } => {
  const now = new Date();
  const todayMidnight = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0, 0);
  const yesterdayMidnight = new Date(todayMidnight.getTime() - 24 * 60 * 60 * 1000);
  return { from: yesterdayMidnight, to: todayMidnight };
};

export const getWeekStartEndDate = (): {
  from: Date;
  to: Date;
} => {
  const today = new Date();
  const dayOfWeek = today.getDay();
  const weekStart = new Date(today);
  weekStart.setDate(today.getDate() - dayOfWeek + 1);
  // normalize to local midnight
  const from = new Date(weekStart.getFullYear(), weekStart.getMonth(), weekStart.getDate(), 0, 0, 0, 0);
  // end of week = Sunday 23:59:59.999
  const weekEnd = new Date(from);
  weekEnd.setDate(weekEnd.getDate() + 6);
  const to = new Date(weekEnd.getFullYear(), weekEnd.getMonth(), weekEnd.getDate(), 23, 59, 59, 999);
  return { from, to };
};

export const getLastWeekStartEndDate = (): {
  from: Date;
  to: Date;
} => {
  const today = new Date();
  const dayOfWeek = today.getDay();
  const thisWeekStart = new Date(today);
  thisWeekStart.setDate(today.getDate() - dayOfWeek + 1);
  const lastWeekStart = new Date(thisWeekStart);
  lastWeekStart.setDate(lastWeekStart.getDate() - 7);
  const from = new Date(lastWeekStart.getFullYear(), lastWeekStart.getMonth(), lastWeekStart.getDate(), 0, 0, 0, 0);
  const lastWeekEnd = new Date(from);
  lastWeekEnd.setDate(lastWeekEnd.getDate() + 6);
  const to = new Date(lastWeekEnd.getFullYear(), lastWeekEnd.getMonth(), lastWeekEnd.getDate(), 23, 59, 59, 999);
  return { from, to };
};

/**
 * Full timestamp with milliseconds for log rows.
 *
 * @param timestamp Epoch milliseconds.
 * @param zone Optional IANA zone; omitted uses the committed display zone.
 */
export const formatTimestamp = (timestamp: number, zone?: string): string => {
  try {
    const date = new Date(timestamp);
    const ms = String(date.getMilliseconds()).padStart(3, '0');
    const options: Intl.DateTimeFormatOptions = {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    };
    const formatter = zone ? zonedFormatter(zone, options, 'en-GB') : displayFormatter(options, 'en-GB');
    return `${formatter.format(date)}.${ms}`;
  } catch {
    return 'Invalid Date';
  }
};

export function formatDuration(durationMs: number): string {
  const minutes = Math.floor(durationMs / 60000);
  const hours = Math.floor(minutes / 60);
  const remainingMins = minutes % 60;

  if (hours > 0) {
    return `${hours}h ${remainingMins}m`;
  }
  return `${minutes}m`;
}

/**
 * Clock time for a moment.
 *
 * @param timestamp Epoch milliseconds.
 * @param zone Optional IANA zone; omitted uses the committed display zone.
 */
export function formatTime(timestamp: number, zone?: string): string {
  const options: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit' };
  return (zone ? zonedFormatter(zone, options, 'en-GB') : displayFormatter(options, 'en-GB')).format(
    new Date(timestamp)
  );
}

export function parseTimestamp(value: string | number | undefined, fallback: number): number {
  if (!value) return fallback;
  return typeof value === 'string' ? new Date(value).getTime() : value;
}

let calendarFormatter: { timezone: string; value: Intl.DateTimeFormat } | undefined;

/** Resolve an instant to a Gregorian calendar date in the specified IANA timezone. */
export function calendarDateInZone(instant: string, timezone: string): string {
  if (calendarFormatter?.timezone !== timezone) {
    calendarFormatter = {
      timezone,
      value: new Intl.DateTimeFormat('en-CA', {
        timeZone: timezone, calendar: 'gregory', numberingSystem: 'latn',
        year: 'numeric', month: '2-digit', day: '2-digit',
      }),
    };
  }
  const parts = Object.fromEntries(calendarFormatter.value.formatToParts(new Date(instant)).map((part) => [part.type, part.value]));
  return `${parts.year}-${parts.month}-${parts.day}`;
}

/** Create a clock formatter for UTC instants displayed in the selected timezone. */
export function createZonedTimeFormatter(timezone: string): Intl.DateTimeFormat {
  return new Intl.DateTimeFormat('en-GB', { timeZone: timezone, hour: '2-digit', minute: '2-digit' });
}

const shortCalendarFormatter = new Intl.DateTimeFormat('en-GB', {
  timeZone: 'UTC', weekday: 'short', day: 'numeric', month: 'short',
});

/** Format a YYYY-MM-DD calendar date without shifting it into the browser timezone. */
export function formatShortCalendarDate(date: string): string {
  return shortCalendarFormatter.format(new Date(`${date}T12:00:00Z`));
}

/**
 * Format a saved instant using the display zone.
 *
 * Runs on the household 24-hour clock: `hour12: false` would render midnight as 24:00 in
 * some locales, so the cycle is fixed to h23.
 *
 * @param instant ISO timestamp from the hub.
 * @param zone Optional IANA zone; omitted uses the committed display zone.
 */
export function formatLocalDateTime(instant: string, zone?: string): string {
  const target = zone ?? getDisplayTimeZone();
  return new Date(instant).toLocaleString(undefined, {
    ...(target ? { timeZone: target } : {}),
    hourCycle: 'h23',
  });
}

/** Format an instant with a caller-owned formatter for the desired timezone. */
export function formatInstant(instant: string, formatter: Intl.DateTimeFormat): string {
  return formatter.format(new Date(instant));
}
