import type { LogMessageType } from '@/types/console.type';

/** Default number of matching log rows rendered in one page. */
export const LOG_RENDER_PAGE = 300;

/** Canonical severity groups used by the log viewer filters and counts. */
export const LOG_LEVELS = ['trace', 'debug', 'info', 'warn', 'error', 'fatal'] as const;

/** One canonical viewer severity. */
export type LogSeverityGroup = (typeof LOG_LEVELS)[number];

/** Counts per canonical level plus the total message count. */
export type LogLevelCounts = Record<'all' | LogSeverityGroup, number>;

/** Filter state for the live log viewer; `query` is matched case-insensitively. */
export type LogFilter = {
  level: 'all' | LogSeverityGroup;
  problemsOnly: boolean;
  query: string;
};

/** Newest slice of `items` and how many older items remain outside it. */
export type LogWindow<T> = {
  visible: T[];
  hidden: number;
};

const LEVEL_ALIASES: Readonly<Record<string, LogSeverityGroup>> = {
  trace: 'trace',
  debug: 'debug',
  info: 'info',
  warn: 'warn',
  warning: 'warn',
  error: 'error',
  fatal: 'fatal',
  critical: 'fatal',
};

/**
 * Normalises a hub log level into one of the viewer's six severity groups.
 * `warning` maps to `warn` and `critical` maps to `fatal`; unknown levels return null
 * so they are not silently misclassified.
 */
export function canonicalLogLevel(level: string): LogSeverityGroup | null {
  return LEVEL_ALIASES[level.trim().toLowerCase()] ?? null;
}

/** Reports whether a log level belongs to the warn/error/fatal problem set. */
export function isProblemLogLevel(level: string): boolean {
  const canonical = canonicalLogLevel(level);
  return canonical === 'warn' || canonical === 'error' || canonical === 'fatal';
}

/** Counts every message once in `all`, and known levels once in their canonical group. */
export function countLogLevels(messages: readonly LogMessageType[]): LogLevelCounts {
  const counts: LogLevelCounts = { all: messages.length, trace: 0, debug: 0, info: 0, warn: 0, error: 0, fatal: 0 };
  for (const message of messages) {
    const canonical = canonicalLogLevel(message.level);
    if (canonical) counts[canonical] += 1;
  }
  return counts;
}

/**
 * Filters messages by canonical level, problem set and free-text search. The original
 * order is preserved so the newest matching entries remain at the end for tailing.
 */
export function filterLogMessages(messages: readonly LogMessageType[], filter: LogFilter): LogMessageType[] {
  const search = filter.query.trim().toLowerCase();
  return messages.filter((message) => {
    if (filter.level !== 'all' && canonicalLogLevel(message.level) !== filter.level) return false;
    if (filter.problemsOnly && !isProblemLogLevel(message.level)) return false;
    return !search || `${message.message} ${message.level}`.toLowerCase().includes(search);
  });
}

/**
 * Returns the newest `limit` items without mutating the input and reports how many older
 * items are hidden. A non-positive limit returns an empty visible list.
 */
export function logWindow<T>(items: readonly T[], limit: number): LogWindow<T> {
  const safeLimit = Math.max(0, Math.floor(limit));
  const start = Math.max(0, items.length - safeLimit);
  return { visible: items.slice(start), hidden: start };
}
