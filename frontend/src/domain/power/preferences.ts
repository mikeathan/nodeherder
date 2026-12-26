/*
 * Browser-local period preference for the Power lens. Stores only the selected preset
 * (and validated custom wall-time bounds when Custom is used); readings, totals and
 * device identifiers are never persisted here.
 */
import { HISTORY_PRESETS, validHistoryRange } from '@/domain/history/range';
import { fromDateTimeLocalValue } from '@/domain/datetime/zone-calendar';

export const POWER_PERIOD_STORAGE_KEY = 'nodeherder_power_period';
export const DEFAULT_POWER_PERIOD = Object.freeze({ preset: '24', customFrom: '', customTo: '' });

/** Validated presentation state restored into the Power lens period controls. */
export type PowerPeriodPreference = {
  preset: string;
  customFrom: string;
  customTo: string;
};

type PeriodStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

function knownPreset(value: unknown): value is string {
  return typeof value === 'string' && HISTORY_PRESETS.some((preset) => preset.value === value);
}

function validCustomRange(from: string, to: string, zone: string): boolean {
  const fromInstant = fromDateTimeLocalValue(from, zone);
  const toInstant = fromDateTimeLocalValue(to, zone);
  return fromInstant !== undefined && toInstant !== undefined && validHistoryRange({ from: fromInstant, to: toInstant });
}

/**
 * Reads the saved Power lens period preference, falling back to 24 hours.
 *
 * Malformed storage, unknown presets, invalid custom wall times and ranges over the
 * history limit are ignored. Custom bounds are interpreted in the supplied hub zone.
 *
 * @param storage Safe browser storage view.
 * @param zone Hub IANA timezone used to validate custom wall-time bounds.
 * @returns Restored preset and custom inputs; always returns a usable default on failure.
 */
export function readPowerPeriodPreference(
  storage: Pick<PeriodStorage, 'getItem'>,
  zone: string
): PowerPeriodPreference {
  const fallback: PowerPeriodPreference = { ...DEFAULT_POWER_PERIOD };
  try {
    const parsed: unknown = JSON.parse(storage.getItem(POWER_PERIOD_STORAGE_KEY) ?? 'null');
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return fallback;
    const value = parsed as Record<string, unknown>;
    if (value.v !== 1 || !knownPreset(value.preset)) return fallback;
    if (value.preset !== 'custom') return { preset: value.preset, customFrom: '', customTo: '' };
    const custom = value.custom;
    if (!custom || typeof custom !== 'object' || Array.isArray(custom)) return fallback;
    const { from, to } = custom as Record<string, unknown>;
    if (typeof from !== 'string' || typeof to !== 'string' || !validCustomRange(from, to, zone)) return fallback;
    return { preset: 'custom', customFrom: from, customTo: to };
  } catch {
    return fallback;
  }
}

/**
 * Persists the selected Power lens period when it is valid.
 *
 * Non-custom presets store only their id. Custom stores its two wall-time strings only
 * when both parse in the hub zone and satisfy the history range bounds; invalid custom
 * input leaves the previous valid preference untouched. Storage failures are ignored.
 *
 * @param storage Safe browser storage view.
 * @param preference Current controls state; custom strings are hub-local wall times.
 * @param zone Hub IANA timezone used to validate custom bounds.
 */
export function writePowerPeriodPreference(
  storage: Pick<PeriodStorage, 'setItem'>,
  preference: PowerPeriodPreference,
  zone: string
): void {
  if (!knownPreset(preference.preset)) return;
  let payload: { v: 1; preset: string; custom?: { from: string; to: string } };
  if (preference.preset === 'custom') {
    if (!validCustomRange(preference.customFrom, preference.customTo, zone)) return;
    payload = { v: 1, preset: 'custom', custom: { from: preference.customFrom, to: preference.customTo } };
  } else {
    payload = { v: 1, preset: preference.preset };
  }
  try {
    storage.setItem(POWER_PERIOD_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    /* Preference is optional; keep the in-memory selection for this session. */
  }
}
