import type { Expose } from '@/types/device';
import { exposeRange, rangePercent } from '@/domain/controls';
import { reportAgeMs, type ReportFreshness } from '@/domain/devices/freshness';
import type { DevicePresentationStatus } from '@/domain/devices/presentation';
import { SAFETY_BINARY_SEMANTICS, exposeSemanticName, formatExposeValue } from '@/domain/exposes';
import type { QuietReadingFacts } from './quiet';

/** Numeric readings that earn a compact 24-hour sparkline; other readings stay live-only. */
export const QUIET_SPARKLINE_EXPOSES: ReadonlySet<string> = new Set([
  'power',
  'temperature',
  'local_temperature',
  'device_temperature',
  'humidity',
  'co2',
]);

/** Live percentage reading that renders a ring gauge; Humidity uses the standard icon + chart. */
export const QUIET_RING_EXPOSES: ReadonlySet<string> = new Set(['brightness']);

/** Sparkline history window; longer-stale cards cannot have data in the requested 24 h range. */
export const QUIET_TREND_WINDOW_MS = 24 * 60 * 60 * 1000;

/** Semantic state tone for a live binary reading's status dot and tint. */
export type QuietBinaryStateTone = 'ok' | 'warn' | 'danger' | 'muted';

/** Split numerical display text at its unit suffix; non-numeric copy stays whole. */
export interface QuietValueParts {
  value: string;
  unit: string;
}

/**
 * Reading facts for Quiet Grid role resolution from the existing expose metadata.
 *
 * @param expose Accepted device expose.
 * @returns Binary/safety flags, icon kind and whether the formatted value fits the narrow tall tile.
 */
export function quietReadingFacts(expose: Expose): QuietReadingFacts {
  const value = formatExposeValue(expose);
  const semantic = exposeSemanticName(expose);
  return {
    binary: expose.type === 'binary',
    safety: SAFETY_BINARY_SEMANTICS.has(semantic),
    // Tall is a short numeric tile (e.g. `83 %`, `179 lx`, `16.6 °C`); enum/text/binary and the
    // missing placeholder never qualify.
    shortValue: expose.type === 'numeric' && value !== '—' && value.length <= 7,
  };
}

/**
 * Whether a reading warrants the bounded 24-hour sparkline request. Numeric Power, Temperature
 * (including local/device temperature), Humidity and CO₂ readings qualify so a Home visit makes a
 * small, predictable number of queries.
 *
 * @param expose Accepted device expose.
 * @returns True when the card may request and draw a sparkline.
 */
export function quietSparklineEligible(expose: Expose): boolean {
  return expose.type === 'numeric' && QUIET_SPARKLINE_EXPOSES.has(exposeSemanticName(expose));
}

/**
 * Whether a card's presentation still has a meaningful historical trend to request. Fresh online
 * cards and last-known starting/not-reporting cards may chart; offline/disabled/unknown/missing
 * cards stay value-only and make no history request.
 *
 * @param presentation Device presentation state, or `missing` when the device is removed.
 * @param expose Accepted numeric expose.
 * @returns True when the card can request and draw its bounded sparkline.
 */
export function quietSparklineAllowed(
  presentation: DevicePresentationStatus | 'missing',
  expose: Expose
): boolean {
  if (presentation !== 'online' && presentation !== 'starting' && presentation !== 'not-reporting') {
    return false;
  }
  return quietSparklineEligible(expose);
}

/**
 * Whether a device reported recently enough for a 24-hour history request to contain its trend.
 * Missing/invalid timestamps stay eligible; known reports older than the window are skipped so
 * long-stale cards do not repeat an empty read every 15 minutes.
 *
 * @param lastSeen Device last-report timestamp.
 * @param now Current epoch milliseconds.
 * @returns True when a 24-hour trend request can contain the last-known reading.
 */
export function quietSparklineRecent(lastSeen: string | null | undefined, now: number): boolean {
  const age = reportAgeMs(lastSeen, now);
  return age === null || age <= QUIET_TREND_WINDOW_MS;
}

/**
 * Map a live Brightness reading to a 0–100 ring percentage. Returns null for other readings or
 * missing/non-finite values so no ring is drawn from unknown data.
 *
 * @param expose Accepted device expose with its current live data.
 * @returns Rounded integer 0–100, or null when this reading has no live ring.
 */
export function quietRingPercent(expose: Expose): number | null {
  const semantic = exposeSemanticName(expose);
  if (expose.type !== 'numeric' || !QUIET_RING_EXPOSES.has(semantic)) return null;
  const raw = expose.data;
  if (typeof raw !== 'number' || !Number.isFinite(raw)) return null;
  // Provider exposes may be mapped to Brightness by device_class while keeping an opaque name;
  // convert using the native range just like the canonical Brightness formatter.
  const percent = (raw / (exposeRange(expose)?.max || 254)) * 100;
  return Math.round(rangePercent(percent, 0, 100));
}

/**
 * Split a numeric formatted reading into its value and unit spans. Formatting and placeholders
 * remain owned by `formatExposeValue`; only the last space before the unit suffix is removed.
 *
 * @param displayValue Text returned by the expose formatter or a status replacement.
 * @param numeric True only for live numeric readings whose text carries a formatted unit.
 * @returns Value/unit strings; units are empty when the reading has no numeric suffix.
 */
export function quietValueParts(displayValue: string, numeric: boolean): QuietValueParts {
  if (!numeric) return { value: displayValue, unit: '' };
  const separator = displayValue.lastIndexOf(' ');
  if (separator <= 0) return { value: displayValue, unit: '' };
  return { value: displayValue.slice(0, separator), unit: displayValue.slice(separator + 1) };
}

/**
 * Compact age label for a stale card footer: minutes under an hour, hours under a day, days after.
 * Unknown or malformed timestamps return an empty string so no fake age is shown.
 *
 * @param lastSeen Accepted device last-report timestamp.
 * @param now Current epoch milliseconds.
 * @returns Compact label such as `22 min`, `5 h` or `2 d`, or an empty string when unknown.
 */
export function quietAgeLabel(lastSeen: string | null | undefined, now: number): string {
  const age = reportAgeMs(lastSeen, now);
  if (age === null) return '';
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  const minutes = Math.round(age / minute);
  if (minutes < 60) return `${Math.max(1, minutes)} min`;
  const hours = Math.round(age / hour);
  if (hours < 24) return `${hours} h`;
  return `${Math.round(age / day)} d`;
}

/**
 * Whether a card/section reading is stale: it is no longer reporting, or an online device's
 * last report passed its freshness stale threshold. Stronger offline/disabled/unknown states
 * keep their own presentation instead of being folded into stale.
 *
 * @param presentation Device presentation state derived from availability/last_seen.
 * @param freshness Reporting freshness band for the same timestamp.
 * @returns True when the Quiet card should show its stale age treatment.
 */
export function quietIsStale(
  presentation: DevicePresentationStatus,
  freshness: ReportFreshness
): boolean {
  return presentation === 'not-reporting' || (presentation === 'online' && freshness === 'stale');
}

/**
 * Semantic tone for a live binary reading's state dot. Life-safety alarms take danger first,
 * open contacts warn, normal active states read ok and idle states stay muted.
 *
 * @param semantic Semantic expose name (for example `contact`, `presence`, `smoke`).
 * @param active Whether the binary reading is currently in its on state.
 * @returns Token-tone name for the state dot and surface emphasis.
 */
export function quietBinaryStateTone(semantic: string, active: boolean): QuietBinaryStateTone {
  if (SAFETY_BINARY_SEMANTICS.has(semantic)) return active ? 'danger' : 'ok';
  if (semantic === 'contact') return active ? 'warn' : 'ok';
  return active ? 'ok' : 'muted';
}
