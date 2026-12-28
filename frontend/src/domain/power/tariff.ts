/*
 * Electricity tariff validation, rate resolution and cost estimation for the Power lens
 * (spec 153). Rates are stored in major currency units per kWh/day. Costs read only
 * validated cumulative-counter history; missing, partial, reset and failed data stay
 * partial and are never converted to measured zero.
 */
import type { EnergyTariffBandType, EnergyTariffType } from '@/types/settings.type';
import { addDaysInZone, startOfDayInZone, toDateTimeLocalValue, wallTimeToInstant } from '@/domain/datetime/zone-calendar';
import { formatCurrency } from '@/utils/currency';
import { counterPointsKwh, type CounterSeries, type EnergySeriesInput } from '@/domain/power/overview';

/** Maximum off-peak bands accepted by the settings validator and backend. */
export const MAX_ENERGY_TARIFF_BANDS = 16;
/** Upper bound for a single rate in major currency units; mirrors settings validation. */
export const MAX_ENERGY_TARIFF_RATE = 100_000;
const MAX_SOURCE_LABEL_LENGTH = 120;
const MAX_SOURCE_FIELD_LENGTH = 64;
const MINUTES_PER_DAY = 24 * 60;
const DAY_MS = 86_400_000;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function validRate(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= MAX_ENERGY_TARIFF_RATE;
}

/** Parses strict 24-hour HH:MM into minutes after midnight, or null when invalid. */
function parseClockMinutes(value: string): number | null {
  const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(value);
  if (!match) return null;
  return Number(match[1]) * 60 + Number(match[2]);
}

/** True for a real YYYY-MM-DD calendar date (leap years included). */
function validIsoDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const [year, month, day] = value.split('-').map(Number);
  const date = new Date(Date.UTC(year, month - 1, day));
  return (
    date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
  );
}

type ParsedBand = { days: number[]; start: number; end: number; rate: number };

/** Parses and structurally checks one band; returns a reason string when invalid. */
function parseBand(value: unknown, index: number): ParsedBand | string {
  if (!isRecord(value)) return `Off-peak band ${index + 1} is incomplete.`;
  const days = value.days;
  if (!Array.isArray(days) || days.length === 0) return `Off-peak band ${index + 1} needs at least one day.`;
  const seen = new Set<number>();
  for (const day of days) {
    if (typeof day !== 'number' || !Number.isInteger(day) || day < 1 || day > 7 || seen.has(day)) {
      return `Off-peak band ${index + 1} has invalid or repeated days.`;
    }
    seen.add(day);
  }
  if (typeof value.start !== 'string' || typeof value.end !== 'string') {
    return `Off-peak band ${index + 1} needs start and end times.`;
  }
  const start = parseClockMinutes(value.start.trim());
  const end = parseClockMinutes(value.end.trim());
  if (start === null || end === null) return `Off-peak band ${index + 1} times must be HH:MM.`;
  if (start === end) return `Off-peak band ${index + 1} start and end must differ.`;
  if (!validRate(value.rate)) return `Off-peak band ${index + 1} needs a non-negative rate.`;
  return { days: [...days].sort((a, b) => a - b), start, end, rate: value.rate };
}

/**
 * Validates an unknown tariff value against the same rules as the backend, including
 * currency shape, non-negative bounded rates, strict times and non-overlapping bands
 * (with wrap-around into the next local day).
 *
 * @param value Raw candidate from a form, API response or app-config snapshot.
 * @returns A user-facing problem string, or null when the tariff is valid.
 */
export function energyTariffError(value: unknown): string | null {
  if (!isRecord(value)) return 'Enter an energy tariff.';
  if (typeof value.currency !== 'string' || !/^[A-Za-z]{3}$/.test(value.currency.trim())) {
    return 'Use a three-letter currency code such as GBP.';
  }
  if (!validRate(value.unitRate)) return 'Enter a non-negative standard unit rate.';
  if (!validRate(value.standingChargePerDay)) return 'Enter a non-negative standing charge.';
  if (value.bands !== undefined && !Array.isArray(value.bands)) return 'Off-peak bands must be a list.';
  const bands = (value.bands as unknown[] | undefined) ?? [];
  if (bands.length > MAX_ENERGY_TARIFF_BANDS) return `Use at most ${MAX_ENERGY_TARIFF_BANDS} off-peak bands.`;

  // Minute-resolution occupancy per ISO weekday catches same-day and midnight-wrapping
  // overlaps before pricing can become ambiguous.
  const segments: Array<[number, number]>[] = Array.from({ length: 8 }, () => []);
  for (let index = 0; index < bands.length; index += 1) {
    const parsed = parseBand(bands[index], index);
    if (typeof parsed === 'string') return parsed;
    for (const day of parsed.days) {
      if (parsed.end > parsed.start) {
        segments[day].push([parsed.start, parsed.end]);
      } else {
        segments[day].push([parsed.start, MINUTES_PER_DAY]);
        if (parsed.end > 0) segments[day === 7 ? 1 : day + 1].push([0, parsed.end]);
      }
    }
  }
  for (let day = 1; day <= 7; day += 1) {
    const ordered = [...segments[day]].sort((left, right) => left[0] - right[0]);
    for (let index = 1; index < ordered.length; index += 1) {
      if (ordered[index][0] < ordered[index - 1][1]) return 'Off-peak bands must not overlap.';
    }
  }

  const source = value.source;
  if (!isRecord(source)) return 'Choose a tariff source.';
  if (source.kind !== 'manual' && source.kind !== 'uk-price-cap') {
    return 'Choose a valid tariff source.';
  }
  if (typeof source.label !== 'string' || source.label.trim() === '' || source.label.trim().length > MAX_SOURCE_LABEL_LENGTH) {
    return 'Enter a tariff source label up to 120 characters.';
  }
  for (const field of [source.region, source.paymentMethod]) {
    if (field !== undefined && (typeof field !== 'string' || field.trim().length > MAX_SOURCE_FIELD_LENGTH)) {
      return 'Tariff source fields are too long.';
    }
  }
  for (const field of [source.effectiveFrom, source.effectiveTo]) {
    if (field !== undefined && (typeof field !== 'string' || (field !== '' && !validIsoDate(field)))) {
      return 'Tariff source dates must be valid YYYY-MM-DD dates.';
    }
  }
  if (source.kind === 'uk-price-cap') {
    if (
      typeof source.region !== 'string' || !source.region.trim() ||
      typeof source.paymentMethod !== 'string' || !source.paymentMethod.trim() ||
      typeof source.effectiveFrom !== 'string' || !validIsoDate(source.effectiveFrom) ||
      typeof source.effectiveTo !== 'string' || !validIsoDate(source.effectiveTo)
    ) {
      return 'A UK price cap source needs a region, payment method and effective dates.';
    }
    if (source.effectiveTo < source.effectiveFrom) {
      return 'The effective end date must not precede the start date.';
    }
  }
  return null;
}

/**
 * Returns an owned, normalized tariff copy (trimmed strings, uppercased currency, sorted
 * band days) when the candidate is valid, otherwise null. Runtime validation keeps
 * malformed app-config or API payloads out of store state.
 *
 * @param value Raw candidate tariff.
 * @returns Normalized deep copy, or null when invalid.
 */
export function parseEnergyTariff(value: unknown): EnergyTariffType | null {
  if (energyTariffError(value) !== null) return null;
  const record = value as Record<string, unknown>;
  const source = record.source as Record<string, unknown>;
  const bands = ((record.bands as EnergyTariffBandType[] | undefined) ?? []).map((band) => ({
    days: [...band.days].sort((a, b) => a - b),
    start: band.start.trim(),
    end: band.end.trim(),
    rate: band.rate,
  }));
  const parsed: EnergyTariffType = {
    currency: (record.currency as string).trim().toUpperCase(),
    unitRate: record.unitRate as number,
    standingChargePerDay: record.standingChargePerDay as number,
    source: {
      kind: source.kind as EnergyTariffType['source']['kind'],
      label: (source.label as string).trim(),
    },
  };
  if (bands.length) parsed.bands = bands;
  for (const field of ['region', 'paymentMethod', 'effectiveFrom', 'effectiveTo'] as const) {
    if (typeof source[field] === 'string' && (source[field] as string).trim() !== '') {
      parsed.source[field] = (source[field] as string).trim();
    }
  }
  return parsed;
}

type WallDate = { year: number; month: number; day: number; weekday: number };

/** Local calendar date and ISO weekday for an instant in the hub zone. */
function wallDate(instant: number, zone: string): WallDate {
  const local = toDateTimeLocalValue(instant, zone);
  const [year, month, day] = local.slice(0, 10).split('-').map(Number);
  const jsDay = new Date(Date.UTC(year, month - 1, day)).getUTCDay();
  return { year, month, day, weekday: jsDay === 0 ? 7 : jsDay };
}

/** UTC instant for a hub-local wall time, or undefined when DST skips that minute. */
function wallInstant(date: WallDate, minutes: number, zone: string): number | undefined {
  return wallTimeToInstant(
    {
      year: date.year,
      month: date.month,
      day: date.day,
      hour: Math.floor(minutes / 60),
      minute: minutes % 60,
      second: 0,
      millisecond: 0,
    },
    zone
  );
}

type RateSegment = { start: number; end: number; rate: number };

/**
 * Builds contiguous rate segments covering [from, to] in the hub zone. Band edits are
 * validated before reaching here; this still fills every gap with the standard rate so
 * pricing never drops an interval.
 */
function rateSegments(tariff: EnergyTariffType, from: number, to: number, zone: string): RateSegment[] {
  const bands = tariff.bands ?? [];
  if (!bands.length || to <= from) return [{ start: from, end: to, rate: tariff.unitRate }];
  const parsed = bands.map((band) => ({
    days: new Set(band.days),
    start: parseClockMinutes(band.start) ?? 0,
    end: parseClockMinutes(band.end) ?? 0,
    rate: band.rate,
  }));
  const overlapping: RateSegment[] = [];
  let cursor = startOfDayInZone(from, zone);
  while (cursor < to) {
    const nextCursor = addDaysInZone(cursor, 1, zone);
    if (nextCursor <= cursor) break;
    const date = wallDate(cursor, zone);
    const nextDate = wallDate(nextCursor, zone);
    for (const band of parsed) {
      if (!band.days.has(date.weekday)) continue;
      const start = wallInstant(date, band.start, zone);
      // End <= start wraps into the next local day; 00:00 as end means that day's midnight.
      const end = band.end > band.start ? wallInstant(date, band.end, zone) : wallInstant(nextDate, band.end, zone);
      if (start === undefined || end === undefined || end <= start) continue;
      const clippedStart = Math.max(start, from);
      const clippedEnd = Math.min(end, to);
      if (clippedEnd > clippedStart) overlapping.push({ start: clippedStart, end: clippedEnd, rate: band.rate });
    }
    cursor = nextCursor;
  }
  overlapping.sort((left, right) => left.start - right.start);
  const segments: RateSegment[] = [];
  let position = from;
  for (const segment of overlapping) {
    if (segment.end <= position) continue;
    if (segment.start > position) segments.push({ start: position, end: segment.start, rate: tariff.unitRate });
    const start = Math.max(segment.start, position);
    if (segment.end > start) {
      segments.push({ start, end: segment.end, rate: segment.rate });
      position = segment.end;
    }
    if (position >= to) break;
  }
  if (position < to) segments.push({ start: position, end: to, rate: tariff.unitRate });
  return segments;
}

/**
 * Duration-weighted rate for consumption between two timestamps on the hub-local tariff.
 * Returns whether more than one rate covered the interval so callers can disclose that
 * the split assumes consumption was uniform over the interval.
 */
function intervalRate(
  tariff: EnergyTariffType,
  start: number,
  end: number,
  zone: string
): { rate: number; mixed: boolean } {
  if (!tariff.bands?.length || end <= start) return { rate: tariff.unitRate, mixed: false };
  const segments = rateSegments(tariff, start, end, zone);
  if (!segments.length) return { rate: tariff.unitRate, mixed: false };
  let weighted = 0;
  let firstRate = segments[0].rate;
  let mixed = false;
  for (const segment of segments) {
    const duration = segment.end - segment.start;
    weighted += duration * segment.rate;
    if (Math.abs(segment.rate - firstRate) > 1e-12) mixed = true;
  }
  const total = segments.reduce((sum, segment) => sum + (segment.end - segment.start), 0);
  if (total <= 0) return { rate: tariff.unitRate, mixed: false };
  return { rate: weighted / total, mixed };
}

/** Estimated cost and coverage flags for one cumulative counter. */
export type CounterCost = {
  /** Estimated energy cost in major currency units, or null when no valid delta exists. */
  cost: number | null;
  /** True when the series is partial or any delta/gap/reset was unusable. */
  partial: boolean;
  /** True when at least one delta spanned a tariff rate change and was split by duration. */
  mixed: boolean;
};

const MISSING_COST: CounterCost = { cost: null, partial: true, mixed: false };

/**
 * Estimates energy cost for one cumulative counter over its series range.
 *
 * Only deltas between consecutive finite non-resetting readings inside [series.from,
 * series.to] contribute. Missing boundary points, null gaps, resets, unsupported units
 * and backend partial flags set `partial`; a flat complete series yields 0 cost.
 *
 * @param series Validated cumulative counter history in its original unit.
 * @param tariff Validated saved tariff.
 * @param zone Hub IANA timezone used for band wall times.
 * @returns Cost, partial flag and mixed-price flag.
 */
export function counterCost(series: CounterSeries, tariff: EnergyTariffType, zone: string): CounterCost {
  const points = counterPointsKwh(series)?.filter(
    (point) => point.timestamp >= series.from && point.timestamp <= series.to
  );
  if (!points || points.length === 0) return MISSING_COST;
  let partial = Boolean(series.partial);
  const boundary = points[0].timestamp === series.from && points[points.length - 1].timestamp === series.to;
  if (!boundary) partial = true;
  let cost = 0;
  let validDeltas = 0;
  let mixed = false;
  for (let index = 1; index < points.length; index += 1) {
    const previous = points[index - 1];
    const current = points[index];
    if (typeof previous.value !== 'number' || typeof current.value !== 'number' || current.value < previous.value) {
      partial = true;
      continue;
    }
    validDeltas += 1;
    const delta = current.value - previous.value;
    if (delta === 0) continue;
    const priced = intervalRate(tariff, previous.timestamp, current.timestamp, zone);
    cost += delta * priced.rate;
    if (priced.mixed) mixed = true;
  }
  if (validDeltas === 0) return { cost: null, partial: true, mixed: false };
  return { cost, partial, mixed };
}

/** Period cost summary across included counters plus the standing charge. */
export type TariffCostSummary = {
  /** Sum of counter energy costs, or null when no valid counter delta exists. */
  energyCost: number | null;
  /** Standing charge for the selected range's elapsed days. */
  standingCharge: number;
  /** Energy cost plus standing charge, or null when energy cost is unavailable. */
  totalCost: number | null;
  /** True when any counter was pending, failed, partial or missing. */
  partial: boolean;
  /** True when any counter delta spanned a tariff rate change. */
  mixed: boolean;
  /** Elapsed days in the range (duration / 24h), used for the standing charge. */
  days: number;
  /** Per-sensor-key cost results for included counters. */
  results: Map<string, CounterCost>;
};

/**
 * Summarizes estimated energy cost and standing charge for the selected period.
 *
 * Standing charge uses elapsed 24-hour days across the range and is always reported
 * separately; the total is null when no observed energy cost exists so a missing
 * reading never becomes a zero bill. Per-sensor results mirror `EnergySeriesInput`.
 *
 * @param inputs Included counters and their current history state.
 * @param tariff Validated saved tariff.
 * @param range Selected history range in epoch milliseconds.
 * @param zone Hub IANA timezone used for band wall times.
 * @returns Energy cost, standing charge, total and per-sensor coverage flags.
 */
export function summarizeTariffCost(
  inputs: readonly EnergySeriesInput[],
  tariff: EnergyTariffType,
  range: { from: number; to: number },
  zone: string
): TariffCostSummary {
  const results = new Map<string, CounterCost>();
  let total = 0;
  let hasCost = false;
  let partial = false;
  let mixed = false;
  for (const input of inputs) {
    if (input.loading || input.failed || !input.series) {
      results.set(input.sensor.key, { cost: null, partial: true, mixed: false });
      partial = true;
      continue;
    }
    const result = counterCost(input.series, tariff, zone);
    results.set(input.sensor.key, result);
    if (result.cost === null) partial = true;
    else {
      total += result.cost;
      hasCost = true;
    }
    if (result.partial) partial = true;
    if (result.mixed) mixed = true;
  }
  if (!hasCost) partial = true;
  const days = Math.max(0, (range.to - range.from) / DAY_MS);
  const standingCharge = tariff.standingChargePerDay * days;
  const energyCost = hasCost ? total : null;
  return {
    energyCost,
    standingCharge,
    totalCost: energyCost === null ? null : energyCost + standingCharge,
    partial,
    mixed,
    days,
    results,
  };
}

/**
 * Formats a per-kWh rate for display. GBP uses the familiar pence convention; other
 * currencies use localized major-unit currency text with up to four decimals.
 */
export function formatRatePerKwh(rate: number | null | undefined, currency: string): string {
  if (rate == null || !Number.isFinite(rate)) return '—';
  const code = currency.trim().toUpperCase();
  if (code === 'GBP') return `${(rate * 100).toFixed(2)}p/kWh`;
  return `${formatCurrency(rate, code, { digits: 4 })}/kWh`;
}

/** Formats a per-day standing charge; GBP uses pence, other currencies show major units. */
export function formatStandingCharge(rate: number | null | undefined, currency: string): string {
  if (rate == null || !Number.isFinite(rate)) return '—';
  const code = currency.trim().toUpperCase();
  if (code === 'GBP') return `${(rate * 100).toFixed(2)}p/day`;
  return `${formatCurrency(rate, code, { digits: 4 })}/day`;
}

/** Formats an estimated cost in major currency units; missing values render as an em dash. */
export function formatEnergyCost(value: number | null | undefined, currency: string): string {
  return formatCurrency(value, currency);
}

const WEEKDAY_LABELS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const;

/** Compact label for a set of ISO weekdays, e.g. `Every day`, `Mon–Fri` or `Mon, Wed`. */
export function tariffDaysLabel(days: readonly number[]): string {
  const unique = [...new Set(days)].filter((day) => day >= 1 && day <= 7).sort((a, b) => a - b);
  if (unique.length === 7) return 'Every day';
  if (unique.join(',') === '1,2,3,4,5') return 'Mon–Fri';
  if (unique.join(',') === '6,7') return 'Weekend';
  return unique.map((day) => WEEKDAY_LABELS[day - 1]).join(', ');
}

/** Human-readable one-line summary of a saved tariff's rates and standing charge. */
export function tariffRatesSummary(tariff: EnergyTariffType): string {
  const standing = `standing charge ${formatStandingCharge(tariff.standingChargePerDay, tariff.currency)}`;
  if (!tariff.bands?.length) {
    return `${formatRatePerKwh(tariff.unitRate, tariff.currency)} · ${standing}`;
  }
  const bands = tariff.bands
    .map((band) => `${formatRatePerKwh(band.rate, tariff.currency)} ${tariffDaysLabel(band.days)} ${band.start}–${band.end}`)
    .join(', ');
  return `Standard ${formatRatePerKwh(tariff.unitRate, tariff.currency)} · Off-peak ${bands} · ${standing}`;
}

/** Provenance text shown beside cost estimates; falls back to the source kind label. */
export function tariffSourceLabel(source: EnergyTariffType['source']): string {
  const label = source.label.trim();
  if (label) return label;
  return source.kind === 'uk-price-cap' ? 'UK price cap estimate' : 'Manual';
}

/**
 * Converts a stored major-unit rate into the text a settings rate input displays.
 * GBP inputs use pence to match UK bills; other currencies use major units.
 */
export function formatRateInput(rate: number, currency: string): string {
  if (!Number.isFinite(rate)) return '';
  if (currency.trim().toUpperCase() === 'GBP') {
    return String(Number((rate * 100).toFixed(4)));
  }
  return String(Number(rate.toFixed(6)));
}

/**
 * Parses a settings rate input back to stored major currency units. GBP input is pence;
 * other currencies are major units. Empty, non-numeric, negative or too-large values
 * return null so the form can show a validation problem without saving.
 */
export function parseRateInput(text: string | number, currency: string): number | null {
  const trimmed = String(text ?? '').trim();
  if (!trimmed) return null;
  const value = Number(trimmed);
  if (!Number.isFinite(value) || value < 0) return null;
  const major = currency.trim().toUpperCase() === 'GBP' ? value / 100 : value;
  if (!Number.isFinite(major) || major > MAX_ENERGY_TARIFF_RATE) return null;
  return major;
}

/** Label for a rate input, using pence for GBP and major units otherwise. */
export function rateInputLabel(currency: string, per: 'kWh' | 'day'): string {
  const code = currency.trim().toUpperCase() || 'GBP';
  if (code === 'GBP') return per === 'kWh' ? 'p/kWh' : 'p/day';
  return `${code}/${per}`;
}

/** Plain object shape returned by form editors for one band before validation/parsing. */
export type EnergyTariffBandDraft = {
  days: number[];
  start: string;
  end: string;
  rate: string;
};
