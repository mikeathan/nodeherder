/**
 * Bounded session activity for the BLE viewer: which visible devices were in which
 * range band over time. This is a range-band heatmap, not a 2D spatial map: one proxy
 * measures signal strength only, so bearing/position is not invented. A future
 * multi-anchor locator can replace the range band with a position grid without changing
 * the component contract.
 */
import type { ObservationIdentityView, ObservationSnapshot } from '@/types/observations.type';
import { DISTANCE_RANGES, distanceRSSI, estimateDistanceMetres } from './presentation';

/** Maximum frames retained in memory by the viewer. At ~5 s cadence this is ~10 min. */
export const ACTIVITY_MAX_FRAMES = 120;
/** Minimum interval between session heatmap samples. */
export const ACTIVITY_SAMPLE_INTERVAL_MS = 5000;

const MEASURED_RANGES = DISTANCE_RANGES.filter((range) => range.min !== null || range.max !== null);

export type ObservationActivityEntry = {
  key: string;
  family?: string;
  bandId: string;
};

/** One timestamped sample of the visible identities' range bands. */
export type ObservationActivityFrame = {
  at: number;
  entries: readonly ObservationActivityEntry[];
};

/** One range band row of the heatmap. */
export type ObservationActivityRow = {
  bandId: string;
  label: string;
  cells: readonly number[];
};

/** Aggregated range activity grid ready for rendering. */
export type ObservationActivityGrid = {
  rows: readonly ObservationActivityRow[];
  columns: number;
  max: number;
  start: number;
  end: number;
  frameCount: number;
};

function bandForDistance(metres: number | null): string | null {
  if (metres === null || !Number.isFinite(metres)) return null;
  for (const range of MEASURED_RANGES) {
    if (range.min !== null && metres < range.min) continue;
    if (range.max !== null && metres >= range.max) continue;
    return range.id;
  }
  return null;
}

/**
 * Range-band id for one identity, or null when it has no usable signal reading.
 * Missing readings are not placed into a band, matching the distance filter rule.
 */
export function activityBandForIdentity(identity: ObservationIdentityView): string | null {
  return bandForDistance(estimateDistanceMetres(distanceRSSI(identity)));
}

/**
 * Build one activity sample from a snapshot. Entries without a measurable band are
 * omitted rather than assigned a fabricated near/far value.
 */
export function captureActivityFrame(
  snapshot: ObservationSnapshot,
  at: number = Date.now(),
): ObservationActivityFrame {
  const entries: ObservationActivityEntry[] = [];
  for (const identity of snapshot.identities) {
    const bandId = activityBandForIdentity(identity);
    if (!bandId) continue;
    entries.push({ key: identity.key, family: identity.family, bandId });
  }
  return { at, entries };
}

function matchesSelection(
  entry: ObservationActivityEntry,
  selection: { key?: string; family?: string },
): boolean {
  if (selection.key && entry.key === selection.key) return true;
  return Boolean(selection.family && entry.family === selection.family);
}

/**
 * Aggregate frames into a time × range-band grid.
 *
 * Columns are evenly divided across the retained time span; a cell is the number of
 * matching identities observed in that range band during that bucket. With no matching
 * frames the grid has no rows/columns, so callers render an honest empty state.
 */
export function buildActivityGrid(
  frames: readonly ObservationActivityFrame[],
  options: {
    columns?: number;
    key?: string;
    family?: string;
    includeKeys?: ReadonlySet<string>;
    includeFamilies?: ReadonlySet<string>;
  } = {},
): ObservationActivityGrid {
  const requestedColumns = Math.max(1, Math.min(120, Math.floor(options.columns ?? 48)));
  if (frames.length === 0) {
    return { rows: [], columns: 0, max: 0, start: 0, end: 0, frameCount: 0 };
  }
  const ordered = [...frames].sort((left, right) => left.at - right.at);
  const start = ordered[0].at;
  const end = ordered[ordered.length - 1].at;
  const span = Math.max(1, end - start);
  const columns = Math.min(requestedColumns, Math.max(1, ordered.length));
  const selection = { key: options.key, family: options.family };
  const counts = new Map<string, number[]>();
  for (const range of MEASURED_RANGES) {
    counts.set(range.id, Array.from({ length: columns }, () => 0));
  }

  const hasInclude = Boolean(options.includeKeys || options.includeFamilies);
  for (const frame of ordered) {
    const column = Math.min(columns - 1, Math.floor(((frame.at - start) / span) * columns));
    for (const entry of frame.entries) {
      if ((selection.key || selection.family) && !matchesSelection(entry, selection)) continue;
      if (hasInclude) {
        const keyAllowed = options.includeKeys?.has(entry.key) ?? false;
        const familyAllowed = Boolean(entry.family && options.includeFamilies?.has(entry.family));
        if (!keyAllowed && !familyAllowed) continue;
      }
      const row = counts.get(entry.bandId);
      if (row) row[column] += 1;
    }
  }

  let max = 0;
  const rows: ObservationActivityRow[] = MEASURED_RANGES.map((range) => {
    const cells = counts.get(range.id) ?? [];
    for (const value of cells) max = Math.max(max, value);
    return { bandId: range.id, label: range.label, cells };
  });
  return { rows, columns, max, start, end, frameCount: ordered.length };
}
