/*
 * Power-related sensor discovery and live presentation.
 *
 * Classification is driven by expose metadata (numeric measurement + recognised unit,
 * with a name hint only for ambiguous unitless/percent power-factor readings), never by
 * a device model. Values are normalised to one canonical unit per quantity so different
 * providers and Zigbee2MQTT units can be compared without per-device branches.
 */
import type { Device, Expose } from '@/types/device';
import { ExposeCategories, ExposeTypes } from '@/types/device.type';
import { exposeDisplayLabel } from '@/domain/exposes';
import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
import { presentationStatus, type DevicePresentationStatus } from '@/domain/devices/presentation';

/** Supported electricity quantities; names match the shared `utils/units` quantity kinds. */
export type PowerQuantity =
  | 'power'
  | 'energy'
  | 'current'
  | 'voltage'
  | 'frequency'
  | 'apparent_power'
  | 'reactive_power'
  | 'power_factor';

/** Stable display order for gauges and discovery. */
export const POWER_QUANTITIES: readonly PowerQuantity[] = [
  'power',
  'current',
  'voltage',
  'frequency',
  'power_factor',
  'apparent_power',
  'reactive_power',
  'energy',
];

type QuantityDefinition = {
  label: string;
  canonicalUnit: string;
  /** Additive measurements sum across sensors; the rest show an explicit average. */
  aggregate: 'sum' | 'average';
  /** Known input unit → canonical-value multiplier. Exact case matters for m/M units. */
  units: Readonly<Record<string, number>>;
  /** Some units are only safe to classify when the expose name carries this meaning. */
  namePattern?: RegExp;
  gaugeDefault: number;
};

const QUANTITY_DEFINITIONS: Readonly<Record<PowerQuantity, QuantityDefinition>> = {
  power: {
    label: 'Power',
    canonicalUnit: 'W',
    aggregate: 'sum',
    units: { mW: 1e-3, W: 1, w: 1, kW: 1e3, kw: 1e3, MW: 1e6 },
    gaugeDefault: 1000,
  },
  energy: {
    label: 'Energy',
    canonicalUnit: 'kWh',
    aggregate: 'sum',
    units: { Wh: 1e-3, wh: 1e-3, kWh: 1, kwh: 1, MWh: 1e3, GWh: 1e6 },
    gaugeDefault: 1,
  },
  current: {
    label: 'Current',
    canonicalUnit: 'A',
    aggregate: 'sum',
    units: { mA: 1e-3, A: 1, a: 1, kA: 1e3 },
    gaugeDefault: 10,
  },
  voltage: {
    label: 'Voltage',
    canonicalUnit: 'V',
    aggregate: 'average',
    units: { mV: 1e-3, V: 1, v: 1, kV: 1e3 },
    gaugeDefault: 250,
  },
  frequency: {
    label: 'Frequency',
    canonicalUnit: 'Hz',
    aggregate: 'average',
    units: { Hz: 1, hz: 1, kHz: 1e3 },
    gaugeDefault: 60,
  },
  apparent_power: {
    label: 'Apparent power',
    canonicalUnit: 'VA',
    aggregate: 'sum',
    units: { VA: 1, va: 1, kVA: 1e3, kva: 1e3, MVA: 1e6 },
    gaugeDefault: 1000,
  },
  reactive_power: {
    label: 'Reactive power',
    canonicalUnit: 'var',
    aggregate: 'sum',
    units: { var: 1, kvar: 1e3, Mvar: 1e6 },
    gaugeDefault: 1000,
  },
  power_factor: {
    label: 'Power factor',
    canonicalUnit: '%',
    aggregate: 'average',
    // A unitless ratio or percent is only a power factor when the name says so.
    units: { '': 100, '%': 1, PF: 100, pf: 100, ratio: 100 },
    namePattern: /(^|[^a-z])(power[_ -]?factor|pf)([^a-z]|$)/i,
    gaugeDefault: 100,
  },
};

/** One classified electricity sensor attached to a device. */
export type PowerSensor = {
  key: string;
  deviceId: string;
  deviceName: string;
  exposeName: string;
  expose: Expose;
  label: string;
  quantity: PowerQuantity;
  /** `counter` sums cumulative energy deltas; `period` is a resetting reading; `instant` is live. */
  role: 'counter' | 'period' | 'instant';
  originalUnit: string;
  /** Multiplier from the expose's declared unit to the canonical quantity unit. */
  factor: number;
};

type PowerExposeClassification = { quantity: PowerQuantity; unit: string; factor: number };

/** Stable, unambiguous key for one device/expose pair; internal and storage-safe. */
export function sensorKey(deviceId: string, exposeName: string): string {
  return JSON.stringify([deviceId, exposeName]);
}

/**
 * Human label for a supported electricity quantity.
 *
 * @param quantity Classified electricity quantity.
 * @returns Display wording for gauges, headings and legends.
 */
export function powerQuantityLabel(quantity: PowerQuantity): string {
  return QUANTITY_DEFINITIONS[quantity].label;
}

/**
 * Multiplier from an input unit to a quantity's canonical unit.
 *
 * @param quantity Target quantity.
 * @param unit Unit as reported by an expose or history series; case-sensitive.
 * @returns Multiplier, or `null` when the unit is unsupported or ambiguous.
 */
export function powerUnitFactor(quantity: PowerQuantity, unit: string | null | undefined): number | null {
  const normalized = (unit ?? '').trim();
  const factor = QUANTITY_DEFINITIONS[quantity].units[normalized];
  return typeof factor === 'number' ? factor : null;
}

/**
 * Classifies one expose as a supported electricity sensor.
 *
 * Only numeric measurement exposes with a recognised unit are eligible. Config exposes
 * such as calibration coefficients, and ambiguous units such as bare `%`, are rejected.
 *
 * @param expose Expose metadata from a device snapshot.
 * @returns Quantity, original unit and normalisation factor, or `null` when unsupported.
 */
export function classifyPowerExpose(expose: Expose): PowerExposeClassification | null {
  if (expose.type !== ExposeTypes.Numeric || expose.category !== ExposeCategories.Measurement) return null;
  const unit = (expose.unit ?? '').trim();
  for (const quantity of POWER_QUANTITIES) {
    const definition = QUANTITY_DEFINITIONS[quantity];
    if (definition.namePattern && !definition.namePattern.test(expose.name)) continue;
    const factor = definition.units[unit];
    if (typeof factor === 'number') return { quantity, unit, factor };
  }
  return null;
}

/**
 * Energy exposes whose names mark a resetting period value (`energy_today`,
 * `energy_month`, `daily_energy`, ...). They remain readable but are not cumulative
 * counters and must never be summed as period consumption totals.
 */
export function isPeriodEnergyName(name: string): boolean {
  const normalized = name
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .toLowerCase();
  return /(^|[^a-z])(today|yesterday|month|monthly|year|yearly|week|weekly|day|daily|period)([^a-z]|$)/.test(
    normalized
  );
}

/**
 * Finds every enabled device's supported electricity sensors in deterministic order.
 *
 * @param devices Current device snapshots.
 * @param isDisabled Local device-disable predicate; disabled devices are ignored.
 * @returns New sensor descriptors sorted by device name, quantity order, label and key.
 */
export function discoverPowerSensors(
  devices: readonly Device[],
  isDisabled: (deviceId: string) => boolean
): PowerSensor[] {
  const sensors: PowerSensor[] = [];
  for (const device of devices) {
    if (isDisabled(device.id)) continue;
    for (const expose of Object.values(device.exposes ?? {})) {
      const classified = classifyPowerExpose(expose);
      if (!classified) continue;
      const role: PowerSensor['role'] =
        classified.quantity === 'energy'
          ? isPeriodEnergyName(expose.name)
            ? 'period'
            : 'counter'
          : 'instant';
      sensors.push({
        key: sensorKey(device.id, expose.name),
        deviceId: device.id,
        deviceName: device.friendly_name || device.id,
        exposeName: expose.name,
        expose,
        label: exposeDisplayLabel(expose),
        quantity: classified.quantity,
        role,
        originalUnit: classified.unit,
        factor: classified.factor,
      });
    }
  }
  const order = new Map(POWER_QUANTITIES.map((quantity, index) => [quantity, index]));
  return sensors.sort(
    (left, right) =>
      left.deviceName.localeCompare(right.deviceName, undefined, { sensitivity: 'base' }) ||
      (order.get(left.quantity) ?? 99) - (order.get(right.quantity) ?? 99) ||
      left.label.localeCompare(right.label, undefined, { sensitivity: 'base' }) ||
      left.key.localeCompare(right.key)
  );
}

/** Reading freshness/presence states; only `live` participates in current aggregates. */
export type SensorState =
  | 'live'
  | 'quiet'
  | 'stale'
  | 'offline'
  | 'disabled'
  | 'starting'
  | 'not-reporting'
  | 'unknown'
  | 'missing'
  | 'invalid';

export type SensorReading = {
  sensor: PowerSensor;
  /** Canonical-unit value when a finite numeric reading exists, otherwise `null`. */
  value: number | null;
  live: boolean;
  state: SensorState;
};

const STATE_LABELS: Readonly<Record<SensorState, string>> = {
  live: 'Live',
  quiet: 'Last known · quiet',
  stale: 'Last known · stale',
  offline: 'Last known · offline',
  disabled: 'Disabled',
  starting: 'Starting',
  'not-reporting': 'Not reporting',
  unknown: 'Unknown',
  missing: 'No reading',
  invalid: 'Invalid reading',
};

/** Human-readable qualifier for a sensor's live/current state. */
export function sensorStateLabel(state: SensorState): string {
  return STATE_LABELS[state];
}

function numericRaw(value: unknown): number | null {
  if (typeof value === 'number') return Number.isFinite(value) ? value : null;
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : null;
  }
  return null;
}

function normalizeReading(sensor: PowerSensor, raw: unknown): { value: number | null; missing: boolean } {
  if (raw === null || raw === undefined || (typeof raw === 'string' && raw.trim() === '')) {
    return { value: null, missing: true };
  }
  const value = numericRaw(raw);
  if (value === null) return { value: null, missing: false };
  return { value: value * sensor.factor, missing: false };
}

/**
 * Evaluates one sensor's current reading from the device snapshot.
 *
 * A reading is `live` only when the device is enabled, online, reporting recently
 * under the existing freshness policy, and has a finite numeric value. Offline/stale
 * or non-finite readings still expose their last finite value where available, but
 * never count toward "current" aggregates.
 *
 * @param sensor Classified sensor.
 * @param device Current device snapshot (may be missing if it left the inventory).
 * @param disabled Whether local settings disable that device.
 * @param now Epoch milliseconds used for freshness.
 * @returns Normalised value, liveness and state.
 */
export function evaluateSensorReading(
  sensor: PowerSensor,
  device: Device | undefined,
  disabled: boolean,
  now: number
): SensorReading {
  const current = device?.exposes?.[sensor.exposeName] ?? sensor.expose;
  const { value, missing } = normalizeReading(sensor, current?.data);
  if (!device) return { sensor, value, live: false, state: 'unknown' };
  const status: DevicePresentationStatus = presentationStatus(device, disabled, now);
  if (status !== 'online') {
    // Missing/invalid values stay visible as such; the device status still explains why
    // a value cannot be treated as a current reading.
    if (value === null) return { sensor, value: null, live: false, state: missing ? 'missing' : 'invalid' };
    return { sensor, value, live: false, state: status };
  }
  if (value === null) return { sensor, value: null, live: false, state: missing ? 'missing' : 'invalid' };
  const freshness = reportFreshness(device.last_seen, now, freshnessPolicy(device));
  if (freshness === 'fresh') return { sensor, value, live: true, state: 'live' };
  return { sensor, value, live: false, state: freshness === 'unknown' ? 'unknown' : freshness };
}

/** Evaluates every supplied sensor against a device map; result is keyed by `sensor.key`. */
export function evaluateSensorReadings(
  sensors: readonly PowerSensor[],
  devices: ReadonlyMap<string, Device>,
  isDisabled: (deviceId: string) => boolean,
  now: number
): Map<string, SensorReading> {
  const readings = new Map<string, SensorReading>();
  for (const sensor of sensors) {
    const device = devices.get(sensor.deviceId);
    readings.set(sensor.key, evaluateSensorReading(sensor, device, isDisabled(sensor.deviceId), now));
  }
  return readings;
}

/** One included sensor's identity and live state within a quantity summary. */
export type LiveQuantitySource = {
  key: string;
  /** Combined `deviceName · expose label` for visible source attribution. */
  label: string;
  live: boolean;
};

export type LiveQuantitySummary = {
  quantity: PowerQuantity;
  label: string;
  aggregate: 'sum' | 'average';
  aggregateLabel: 'Total' | 'Average';
  /** Canonical aggregated value from live readings only; `null` when none are live. */
  value: number | null;
  /** Gauge lower bound; negative for signed quantities whose live aggregate is negative. */
  min: number;
  max: number;
  reporting: number;
  total: number;
  /** Included sensors in discovery order, with their evaluated live state. */
  sources: LiveQuantitySource[];
};

/** Smallest readable ceiling for a non-negative gauge; rounds up to 1/2/5×10ⁿ. */
export function niceGaugeCeiling(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 1;
  const target = value * 1.25;
  const magnitude = 10 ** Math.floor(Math.log10(target));
  const normalized = target / magnitude;
  const step = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10;
  return step * magnitude;
}

/** Gauge range for a quantity: fixed 0–100% for power factor, else a nice ceiling. */
export function gaugeCeiling(quantity: PowerQuantity, value: number | null): number {
  if (quantity === 'power_factor') return 100;
  if (value !== null && Number.isFinite(value) && value > 0) return niceGaugeCeiling(value);
  return QUANTITY_DEFINITIONS[quantity].gaugeDefault;
}

/**
 * Aggregates live readings into one summary per present non-energy quantity.
 *
 * Additive quantities sum their fresh included readings; voltage, frequency and power
 * factor show a labelled average. Non-live/excluded sensor counts and source names
 * remain visible so a partial total is never mistaken for every sensor reporting.
 *
 * @param includedSensors Included sensors in display order.
 * @param readings Evaluated readings keyed by sensor key.
 * @returns Summaries in POWER_QUANTITIES order for each quantity present, including
 *   each included sensor's combined device/expose label and live state.
 */
export function summarizeLiveQuantities(
  includedSensors: readonly PowerSensor[],
  readings: ReadonlyMap<string, SensorReading>
): LiveQuantitySummary[] {
  type Accumulator = { total: number; reporting: number; sum: number; sources: LiveQuantitySource[] };
  const byQuantity = new Map<PowerQuantity, Accumulator>();
  for (const sensor of includedSensors) {
    if (sensor.quantity === 'energy') continue;
    const accumulator = byQuantity.get(sensor.quantity) ?? { total: 0, reporting: 0, sum: 0, sources: [] };
    accumulator.total += 1;
    const reading = readings.get(sensor.key);
    const liveValue =
      reading?.live === true && reading.value !== null && Number.isFinite(reading.value)
        ? reading.value
        : null;
    accumulator.sources.push({
      key: sensor.key,
      label: `${sensor.deviceName} · ${sensor.label}`,
      live: liveValue !== null,
    });
    if (liveValue !== null) {
      accumulator.reporting += 1;
      accumulator.sum += liveValue;
    }
    byQuantity.set(sensor.quantity, accumulator);
  }
  return POWER_QUANTITIES.filter((quantity) => byQuantity.has(quantity)).map((quantity) => {
    const definition = QUANTITY_DEFINITIONS[quantity];
    const accumulator = byQuantity.get(quantity)!;
    const value =
      accumulator.reporting === 0
        ? null
        : definition.aggregate === 'sum'
          ? accumulator.sum
          : accumulator.sum / accumulator.reporting;
    const signed = quantity !== 'power_factor' && value !== null && value < 0;
    const span = gaugeCeiling(quantity, value === null ? null : Math.abs(value));
    return {
      quantity,
      label: definition.label,
      aggregate: definition.aggregate,
      aggregateLabel: definition.aggregate === 'sum' ? 'Total' : 'Average',
      value,
      min: signed ? -span : 0,
      max: quantity === 'power_factor' ? 100 : span,
      reporting: accumulator.reporting,
      total: accumulator.total,
      sources: accumulator.sources,
    };
  });
}

/** Browser-local preference storing excluded `(deviceId, expose)` pairs only. */
export const POWER_EXCLUDED_STORAGE_KEY = 'nodeherder_power_excluded';
const MAX_EXCLUDED_SENSORS = 512;
const MAX_ID_LENGTH = 256;

export type StoredPowerExclusion = { deviceId: string; expose: string };
export type PowerExclusionPreference = { v: 1; excluded: StoredPowerExclusion[] };

function boundedId(value: unknown): value is string {
  return typeof value === 'string' && value.length > 0 && value.length <= MAX_ID_LENGTH;
}

/**
 * Parses a stored exclusion preference into sensor keys.
 *
 * Accepts a raw JSON string or an object, ignores malformed entries, and always returns
 * a new set; no values, timestamps or units are involved. When `sensors` is supplied,
 * unknown/removed sensors are dropped; omitting it keeps valid stored keys so a
 * preference read before the hub inventory arrives is not lost.
 *
 * @param raw Stored JSON string or parsed object from browser storage.
 * @param sensors Known discovered sensors; optional during early hydration.
 * @returns Excluded sensor keys, optionally limited to the supplied inventory.
 */
export function parseExcludedSensorKeys(raw: unknown, sensors?: readonly PowerSensor[]): Set<string> {
  let value = raw;
  if (typeof value === 'string') {
    try {
      value = JSON.parse(value);
    } catch {
      return new Set();
    }
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return new Set();
  const record = value as { v?: unknown; excluded?: unknown };
  if (record.v !== 1 || !Array.isArray(record.excluded)) return new Set();
  const known = sensors ? new Set(sensors.map((sensor) => sensor.key)) : null;
  const result = new Set<string>();
  for (const entry of record.excluded.slice(0, MAX_EXCLUDED_SENSORS)) {
    if (!entry || typeof entry !== 'object' || Array.isArray(entry)) continue;
    const candidate = entry as { deviceId?: unknown; expose?: unknown };
    if (!boundedId(candidate.deviceId) || !boundedId(candidate.expose)) continue;
    const key = sensorKey(candidate.deviceId, candidate.expose);
    if (known && !known.has(key)) continue;
    result.add(key);
  }
  return result;
}

/**
 * Serialises known excluded keys as the versioned preference payload.
 *
 * @param sensors Current discovered sensors.
 * @param excluded Excluded sensor key set.
 * @returns Versioned payload containing only currently known `(deviceId, expose)` pairs.
 */
export function serializeExcludedSensorKeys(
  sensors: readonly PowerSensor[],
  excluded: ReadonlySet<string>
): PowerExclusionPreference {
  const seen = new Set<string>();
  const entries: StoredPowerExclusion[] = [];
  for (const sensor of sensors) {
    if (!excluded.has(sensor.key) || seen.has(sensor.key)) continue;
    seen.add(sensor.key);
    entries.push({ deviceId: sensor.deviceId, expose: sensor.exposeName });
    if (entries.length >= MAX_EXCLUDED_SENSORS) break;
  }
  return { v: 1, excluded: entries };
}
