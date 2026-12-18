/**
 * Presentation helpers for the one-proxy wireless observation viewer.
 *
 * This view reports a coarse range band and uncertainty from a single receiver: no direction or
 * 2D position is claimed, and these helpers never invent geometry.
 */
import type {
  ObservationClassification,
  ObservationIdentityView,
  ObservationSnapshot,
  ObservationSourceDescriptor,
  ObservationTrend,
} from '@/types/observations.type';
import { ObservationClasses, ObservationTrends } from '@/types/observations.type';
import {
  DEFAULT_PATH_LOSS_EXPONENT,
  DEFAULT_TX_POWER_AT_1M,
  estimateDistanceMetres,
} from './range';

export { DEFAULT_PATH_LOSS_EXPONENT, DEFAULT_TX_POWER_AT_1M, estimateDistanceMetres };

/**
 * Whether an identity matches a free-text query.
 *
 * Matches the words the operator sees (title), the raw key, and the vendor hex. A blank query
 * matches everything, so clearing the field restores the view without a second filter step.
 */
export function matchesIdentityQuery(identity: ObservationIdentityView, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return [
    identityTitle(identity),
    identity.key,
    vendorHex(identity.vendor),
    identity.vendorName ?? '',
    deviceTypeLabel(identity.deviceType),
  ].some((value) => value.toLowerCase().includes(needle));
}

/**
 * Relative "seen" time in coarse buckets.
 *
 * Buckets rather than seconds: a live list that rewrites "0s ago" on every snapshot churns the
 * row for no information. The buckets are wide enough that a row changes at most once a minute.
 */
export function seenLabel(value: string, now: number = Date.now()): string {
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return '—';
  const seconds = Math.max(0, Math.round((now - parsed) / 1000));
  if (seconds < 60) return 'just now';
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  return `${Math.floor(hours / 24)} d ago`;
}

/**
 * Points for a compact signal sparkline, in a `width` by `height` box.
 *
 * Returns an empty string when there are fewer than two finite readings: a single point is not a
 * trend, and drawing it as a line would invent one. The weakest reading sits at the bottom, which
 * matches how a signal graph reads.
 */
export function sparklinePoints(
  signal: readonly number[] | undefined,
  width: number,
  height: number,
): string {
  const values = (signal ?? []).filter(
    (value) => typeof value === 'number' && Number.isFinite(value),
  );
  if (values.length < 2 || width <= 0 || height <= 0) return '';

  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min || 1;
  return values
    .map((value, index) => {
      const x = (index / (values.length - 1)) * width;
      const y = height - ((value - min) / span) * height;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
}

/**
 * Geometry for the detail-view RSSI trace, in a `width` by `height` view box.
 *
 * Coordinates keep a vertical inset so peaks and troughs are not clipped, and a flat series
 * sits on the centre line instead of the bottom edge. `line` and `area` are SVG path data;
 * `lastX`/`lastY` are percentages of the box for an HTML end marker that does not stretch
 * with the viewBox. Values remain dBm readings; no sample is invented or interpolated as data.
 */
export interface SignalTrace {
  /** Smoothed SVG path through every finite reading. */
  line: string;
  /** Closed path under `line` down to the bottom edge, for a soft area fill. */
  area: string;
  /** Weakest finite reading in dBm. */
  min: number;
  /** Strongest finite reading in dBm. */
  max: number;
  /** End point's horizontal position as a percentage of the view box (0–100). */
  lastX: number;
  /** End point's vertical position as a percentage of the view box (0–100). */
  lastY: number;
}

const TRACE_INSET_X = 0.015;
const TRACE_INSET_Y = 0.12;

function formatTraceCoordinate(value: number): string {
  return value.toFixed(2);
}

function smoothTracePath(points: ReadonlyArray<{ x: number; y: number }>): string {
  const first = points[0];
  if (points.length === 2) {
    const last = points[1];
    return `M ${formatTraceCoordinate(first.x)} ${formatTraceCoordinate(first.y)} L ${formatTraceCoordinate(last.x)} ${formatTraceCoordinate(last.y)}`;
  }

  let path = `M ${formatTraceCoordinate(first.x)} ${formatTraceCoordinate(first.y)}`;
  for (let index = 0; index < points.length - 1; index += 1) {
    const previous = points[Math.max(0, index - 1)];
    const current = points[index];
    const next = points[index + 1];
    const afterNext = points[Math.min(points.length - 1, index + 2)];
    // Catmull-Rom control points keep the curve through each sample; clamping to the segment's
    // endpoint range prevents smoothing from implying a stronger or weaker reading than measured.
    const minSegmentY = Math.min(current.y, next.y);
    const maxSegmentY = Math.max(current.y, next.y);
    const clampSegmentY = (value: number) => Math.min(maxSegmentY, Math.max(minSegmentY, value));
    const control1X = current.x + (next.x - previous.x) / 6;
    const control1Y = clampSegmentY(current.y + (next.y - previous.y) / 6);
    const control2X = next.x - (afterNext.x - current.x) / 6;
    const control2Y = clampSegmentY(next.y - (afterNext.y - current.y) / 6);
    path += ` C ${formatTraceCoordinate(control1X)} ${formatTraceCoordinate(control1Y)}, ${formatTraceCoordinate(control2X)} ${formatTraceCoordinate(control2Y)}, ${formatTraceCoordinate(next.x)} ${formatTraceCoordinate(next.y)}`;
  }
  return path;
}

/**
 * Build the SVG trace for the detail signal chart from finite RSSI readings in dBm.
 *
 * Returns null when fewer than two finite readings exist or the view box is non-positive:
 * a single reading is not a trend. The weakest reading sits low and the strongest high with a
 * vertical inset on both ends; a flat series stays centred rather than pinned to an edge.
 */
export function signalTrace(
  signal: readonly (number | null | undefined)[] | undefined,
  width: number = 100,
  height: number = 100,
): SignalTrace | null {
  const values = (signal ?? []).filter(
    (value): value is number => typeof value === 'number' && Number.isFinite(value),
  );
  if (
    values.length < 2 ||
    !Number.isFinite(width) ||
    !Number.isFinite(height) ||
    width <= 0 ||
    height <= 0
  ) {
    return null;
  }

  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min;
  const insetX = width * TRACE_INSET_X;
  const insetY = height * TRACE_INSET_Y;
  const usableWidth = width - insetX * 2;
  const usableHeight = height - insetY * 2;

  const points = values.map((value, index) => {
    const x = insetX + (index / (values.length - 1)) * usableWidth;
    const ratio = span === 0 ? 0.5 : (value - min) / span;
    const y = insetY + (1 - ratio) * usableHeight;
    return { x, y };
  });

  const line = smoothTracePath(points);
  const first = points[0];
  const last = points[points.length - 1];
  const area = `${line} L ${formatTraceCoordinate(last.x)} ${formatTraceCoordinate(height)} L ${formatTraceCoordinate(first.x)} ${formatTraceCoordinate(height)} Z`;
  return {
    line,
    area,
    min,
    max,
    lastX: (last.x / width) * 100,
    lastY: (last.y / height) * 100,
  };
}

/**
 * Render a BLE company identifier the way people recognise it, e.g. `0x004C` for Apple.
 * Returns an empty string when the identity carries no vendor, so the facet never invents one.
 */
export function vendorHex(vendor: number | undefined): string {
  if (typeof vendor !== 'number' || !Number.isFinite(vendor)) return '';
  return `0x${vendor.toString(16).toUpperCase().padStart(4, '0')}`;
}

/**
 * Friendly vendor label for a filter/detail surface: prefer the backend-resolved company name,
 * then the numeric identifier with an explicit "Vendor" prefix, never a bare raw hex.
 */
export function vendorLabel(identity: Pick<ObservationIdentityView, 'vendor' | 'vendorName'>): string {
  const name = identity.vendorName?.trim();
  if (name) return name;
  const hex = vendorHex(identity.vendor);
  return hex ? `Vendor ${hex}` : 'Unknown vendor';
}

/**
 * Readable label for an observation kind.
 *
 * The wire values are `adv`, `ibeacon` and `eddystone`. Only the last two are meaningful jargon —
 * `adv` means nothing to an operator and is uninformative anyway, since it is what every ordinary
 * device sends. It is therefore rendered as "Bluetooth", which says what the medium is rather than
 * naming a packet type the operator did not ask about.
 *
 * An unknown kind is returned as-is rather than hidden: a value this build does not recognise is a
 * newer backend, and showing it keeps that visible.
 */
export function kindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'adv':
      return 'Bluetooth';
    case 'ibeacon':
      return 'iBeacon';
    case 'eddystone':
      return 'Eddystone';
    default:
      return kind ?? 'Unknown';
  }
}

/**
 * Whether a facet is worth rendering as a control.
 *
 * A filter with one value is a control that cannot do anything: it either matches everything
 * (off) or matches everything (on). `adv` alone is exactly that state for an ordinary household,
 * which is why the Kind facet was an inert row of buttons.
 *
 * The facet is not removed from the model, only from the UI: the day a real beacon appears there
 * are two values and the control becomes useful. This is a presentation decision, not a change to
 * what the backend declares.
 */
export function isUsefulFacet(values: readonly string[]): boolean {
  return values.length > 1;
}

/** Operator-readable labels for coarse device types inferred by the backend. */
const DEVICE_TYPE_LABELS: Readonly<Record<string, string>> = {
  device: 'Bluetooth device',
  beacon: 'Beacon',
  phone: 'Phone / tablet',
  computer: 'Computer',
  watch: 'Watch',
  audio: 'Audio',
  wearable: 'Wearable',
  tracker: 'Tracker',
  sensor: 'Sensor',
  accessory: 'Accessory',
};

/** Human label for a coarse device type, or an empty string when absent/unknown. */
export function deviceTypeLabel(deviceType: string | undefined): string {
  if (!deviceType) return '';
  return DEVICE_TYPE_LABELS[deviceType] ?? deviceType;
}

/** Display name for an identity, preferring labels, then metadata, then the kind/key. */
export function identityTitle(identity: ObservationIdentityView): string {
  if (identity.label) return identity.label;
  if (identity.kind && identity.kind !== 'adv') return identity.kind;
  const vendor = identity.vendorName?.trim();
  const type = deviceTypeLabel(identity.deviceType);
  if (vendor && type) return `${vendor} · ${type}`;
  if (vendor) return vendor;
  if (type) return type;
  return identity.key.length > 24 ? `${identity.key.slice(0, 24)}…` : identity.key;
}

/** Human-readable identifier derived from an identity key. */
export type IdentityIdentifier = {
  /** Short noun describing the identifier kind, e.g. "Bluetooth address". */
  label: string;
  /** Display value without the storage-only key prefix. */
  value: string;
};

/** Shorten a long hex identifier in the middle while keeping both ends recognisable. */
function middleEllipsis(value: string, head: number, tail: number): string {
  if (value.length <= head + tail + 1) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}

/**
 * Render the stable identifier embedded in an identity key for display.
 *
 * Stable devices keep their address or beacon payload identifier in the key; showing it beside
 * the title lets the operator tell same-vendor/same-type devices apart. Compact mode shortens
 * long beacon UUIDs/namespaces for dense list rows while the detail view shows the full value.
 * Unknown key shapes fall back to the raw key rather than hiding identity information.
 */
export function identityIdentifier(
  identity: Pick<ObservationIdentityView, 'key'>,
  options: { compact?: boolean } = {},
): IdentityIdentifier {
  const key = identity.key;
  if (key.startsWith('addr:')) {
    return { label: 'Bluetooth address', value: key.slice('addr:'.length) };
  }
  if (key.startsWith('ibeacon:')) {
    const [uuid, major, minor] = key.slice('ibeacon:'.length).split(':');
    if (uuid && major !== undefined && minor !== undefined) {
      const shown = options.compact ? middleEllipsis(uuid, 8, 4) : uuid;
      return { label: 'iBeacon ID', value: `UUID ${shown} · major ${major} · minor ${minor}` };
    }
  }
  if (key.startsWith('eddystone:')) {
    const [namespace, instance] = key.slice('eddystone:'.length).split(':');
    if (namespace && instance) {
      const shownNamespace = options.compact ? middleEllipsis(namespace, 8, 4) : namespace;
      const shownInstance = options.compact ? middleEllipsis(instance, 4, 4) : instance;
      return { label: 'Eddystone ID', value: `namespace ${shownNamespace} · instance ${shownInstance}` };
    }
  }
  return { label: 'Device key', value: key };
}

/** Bluetooth SIG GATT service UUIDs mapped to operator-readable service names. */
const SERVICE_UUID_LABELS: Readonly<Record<string, string>> = {
  '1800': 'Generic access',
  '1801': 'Generic attribute',
  '1802': 'Immediate alert',
  '1803': 'Link loss',
  '1804': 'Tx power',
  '1805': 'Current time',
  '1806': 'Reference time',
  '1807': 'Next DST change',
  '1808': 'Glucose',
  '1809': 'Health thermometer',
  '180A': 'Device information',
  '180D': 'Heart rate',
  '180E': 'Phone alert status',
  '180F': 'Battery',
  '1810': 'Blood pressure',
  '1811': 'Alert notification',
  '1812': 'Human interface device',
  '1813': 'Scan parameters',
  '1814': 'Running speed & cadence',
  '1815': 'Automation IO',
  '1816': 'Cycling speed & cadence',
  '1818': 'Cycling power',
  '1819': 'Location & navigation',
  '181A': 'Environmental sensing',
  '181B': 'Body composition',
  '181C': 'User data',
  '181D': 'Weight scale',
  '181E': 'Bond management',
  '181F': 'Continuous glucose monitoring',
  '1820': 'IP support',
  '1821': 'Indoor positioning',
  '1822': 'Pulse oximeter',
  '1823': 'HTTP proxy',
  '1824': 'Transport discovery',
  '1825': 'Object transfer',
  '1826': 'Fitness machine',
  '1827': 'Mesh provisioning',
  '1828': 'Mesh proxy',
  '1829': 'Reconnection configuration',
  '183A': 'Insulin delivery',
  '183B': 'Binary sensor',
  '183C': 'Emergency configuration',
  '183D': 'Authorization control',
  '183E': 'Physical activity monitor',
  '183F': 'Elapsed time',
  '1840': 'Health sensor',
  '1843': 'Audio input control',
  '1844': 'Volume control',
  '1845': 'Volume offset control',
  '1846': 'Coordinated set',
  '1847': 'Device time',
  '1848': 'Media control',
  '1849': 'Generic media control',
  '184A': 'Constant tone extension',
  '184B': 'Telephone bearer',
  '184C': 'Generic telephone bearer',
  '184D': 'Microphone control',
  '184E': 'Audio stream control',
  '184F': 'Broadcast audio scan',
  '1850': 'Published audio capabilities',
  '1851': 'Basic audio announcement',
  '1852': 'Broadcast audio announcement',
  '1853': 'Common audio',
  '1854': 'Hearing access',
  '1855': 'Telephony & media audio',
  '1856': 'Public broadcast announcement',
  '1857': 'Electronic shelf label',
  '1858': 'Gaming audio',
  '1859': 'Mesh proxy solicitation',
  '185A': 'Industrial measurement',
  '185B': 'Ranging',
  '185C': 'HID ISO',
  '185D': 'Cookware',
  '185E': 'Voice assistant',
  '185F': 'Generic voice assistant',
  '1860': 'Tire pressure monitoring',
  'FE2C': 'Fast Pair',
  'FEAA': 'Eddystone',
};

/**
 * Human-readable label for one advertised service UUID.
 *
 * Known SIG services and common beacon/service UUIDs get friendly names; unknown values fall back
 * to an explicit hex service label or the canonical 128-bit UUID, never an empty string.
 */
export function serviceUUIDLabel(uuid: string | undefined): string {
  const normalized = (uuid ?? '').trim().toUpperCase();
  if (!normalized) return '';
  const known = SERVICE_UUID_LABELS[normalized];
  if (known) return known;
  const standard128 = /^0000([0-9A-F]{4})-0000-1000-8000-00805F9B34FB$/.exec(normalized);
  if (standard128) return SERVICE_UUID_LABELS[standard128[1]!] ?? `Service 0x${standard128[1]}`;
  const standard32 = /^0000([0-9A-F]{4})$/.exec(normalized);
  if (standard32) return SERVICE_UUID_LABELS[standard32[1]!] ?? `Service 0x${standard32[1]}`;
  if (/^[0-9A-F]{4}([0-9A-F]{4})?$/.test(normalized)) return `Service 0x${normalized}`;
  return normalized;
}

/** Full GATT appearance values with familiar names before category fallback. */
const APPEARANCE_VALUE_LABELS: Readonly<Record<number, string>> = {
  0x0083: 'Laptop',
  0x0087: 'Tablet',
  0x00c1: 'Sports watch',
  0x00c2: 'Smartwatch',
  0x03c1: 'Keyboard',
  0x03c2: 'Mouse',
  0x03c4: 'Gamepad',
  0x0546: 'Smoke sensor',
};

/** Bluetooth SIG GATT appearance categories (bits 15..6 of the appearance value). */
const APPEARANCE_CATEGORY_LABELS: Readonly<Record<number, string>> = {
  0x001: 'Phone',
  0x002: 'Computer',
  0x003: 'Watch',
  0x004: 'Clock',
  0x005: 'Display',
  0x006: 'Remote control',
  0x007: 'Glasses',
  0x008: 'Tag',
  0x009: 'Keyring',
  0x00a: 'Media player',
  0x00b: 'Barcode scanner',
  0x00c: 'Thermometer',
  0x00d: 'Heart rate sensor',
  0x00e: 'Blood pressure monitor',
  0x00f: 'Human interface device',
  0x010: 'Glucose meter',
  0x011: 'Running / walking sensor',
  0x012: 'Cycling',
  0x013: 'Control device',
  0x014: 'Network device',
  0x015: 'Sensor',
  0x016: 'Light fixture',
  0x017: 'Fan',
  0x018: 'HVAC',
  0x019: 'Air conditioning',
  0x01a: 'Humidifier',
  0x01b: 'Heating',
  0x01c: 'Access control',
  0x01d: 'Motorized device',
  0x01e: 'Power device',
  0x01f: 'Light source',
  0x020: 'Window covering',
  0x021: 'Audio sink',
  0x022: 'Audio source',
  0x023: 'Motorized vehicle',
  0x024: 'Domestic appliance',
  0x025: 'Wearable audio',
  0x026: 'Aircraft',
  0x027: 'AV equipment',
  0x028: 'Display equipment',
  0x029: 'Hearing aid',
  0x02a: 'Gaming',
  0x02b: 'Signage',
  0x031: 'Pulse oximeter',
  0x032: 'Weight scale',
  0x033: 'Personal mobility',
  0x034: 'Glucose monitor',
  0x035: 'Insulin pump',
  0x036: 'Medication delivery',
  0x037: 'Spirometer',
  0x051: 'Outdoor sports',
  0x052: 'Industrial measurement',
  0x053: 'Industrial tools',
  0x054: 'Cookware',
};

/**
 * Human-readable label for an advertised GATT appearance value.
 *
 * Returns an empty string when absent/unknown (zero); unknown non-zero values fall back to a
 * readable category or raw hex value rather than disappearing.
 */
export function appearanceLabel(appearance: number | undefined): string {
  if (typeof appearance !== 'number' || !Number.isInteger(appearance) || appearance <= 0) return '';
  const exact = APPEARANCE_VALUE_LABELS[appearance];
  if (exact) return exact;
  const category = APPEARANCE_CATEGORY_LABELS[appearance >> 6];
  if (category) return category;
  return `Appearance 0x${appearance.toString(16).toUpperCase().padStart(4, '0')}`;
}

/** Apple Continuity message types (Type-Length-Value type byte) mapped to readable names. */
const APPLE_TYPE_LABELS: Readonly<Record<number, string>> = {
  0x02: 'iBeacon',
  0x03: 'AirPrint',
  0x05: 'AirDrop',
  0x06: 'HomeKit',
  0x07: 'Proximity pairing',
  0x08: 'Hey Siri',
  0x09: 'AirPlay',
  0x0b: 'Watch proximity',
  0x0c: 'Handoff',
  0x0d: 'Tethering target',
  0x0e: 'Tethering source',
  0x0f: 'Nearby action',
  0x10: 'Nearby info',
  0x12: 'Find My',
};

/**
 * Human-readable label for an Apple Continuity message type byte.
 *
 * These are reverse-engineered, advisory hints; unknown non-zero types remain visible as a hex
 * label instead of being hidden or guessed. Zero/absent returns an empty string.
 */
export function appleContinuityLabel(appleType: number | undefined): string {
  if (typeof appleType !== 'number' || !Number.isInteger(appleType) || appleType <= 0) return '';
  return APPLE_TYPE_LABELS[appleType] ?? `Apple message 0x${appleType.toString(16).toUpperCase().padStart(2, '0')}`;
}

/**
 * Compact readable metadata hints for one identity's list row.
 *
 * Only present values are included; details carry the full labels. Apple's continuity type is
 * skipped for beacon payload identities because their kind already names the payload format.
 */
export function identityMetadataHints(
  identity: Pick<ObservationIdentityView, 'kind' | 'serviceUUIDs' | 'appearance' | 'appleType'>,
): string[] {
  const hints: string[] = [];
  if (identity.kind !== 'ibeacon' && identity.kind !== 'eddystone') {
    const apple = appleContinuityLabel(identity.appleType);
    if (apple) hints.push(apple);
  }
  const appearance = appearanceLabel(identity.appearance);
  if (appearance) hints.push(appearance);
  const services = (identity.serviceUUIDs ?? []).map(serviceUUIDLabel).filter(Boolean);
  if (services.length > 0) hints.push(services.join(', '));
  return hints;
}

/**
 * Key used for triage decisions. Rotating identities share a family summary key so a
 * known/ignored decision survives address rotation; stable identities use their own key.
 */
export function identityDecisionKey(identity: Pick<ObservationIdentityView, 'key' | 'summaryKey'>): string {
  return identity.summaryKey || identity.key;
}

/** Safe transport diagnostic code reported by a source, or an empty string. */
export function sourceDiagnostic(source: ObservationSourceDescriptor): string {
  return source.diagnostics?.diagnostic ?? '';
}

export function sourceStatus(source: ObservationSourceDescriptor): string {
  const diagnostics = source.diagnostics;
  if (!diagnostics) return 'Connected';
  if (diagnostics.diagnostic === 'subscription_rejected') {
    return 'Connected, but ESPHome rejected the advertisement subscription. Check bluetooth_proxy and firmware.';
  }
  if (diagnostics.advertisements > 0) {
    const dropped = diagnostics.dropped > 0 ? `, ${diagnostics.dropped} dropped` : '';
    return `Scanning · ${diagnostics.advertisements} advertisements${dropped}`;
  }
  return 'Connected, but no advertisements received. Check that this device runs bluetooth_proxy.';
}

/** Whether a source is connected yet has never delivered a packet, which signals a fault. */
export function sourceIsSilent(source: ObservationSourceDescriptor): boolean {
  const diagnostics = source.diagnostics;
  return !!diagnostics && diagnostics.advertisements === 0 && !diagnostics.diagnostic;
}

/**
 * Window in which an identity counts as "recently appeared".
 *
 * Novelty must come from arrival time, not from the triage decision. On a first run every
 * identity is untriaged, so filtering on `decision === 'unknown'` matches everything and the
 * control appears broken.
 */
const RECENT_ARRIVAL_MS = 5 * 60 * 1000;

/**
 * Tolerated clock skew between the hub and the browser, in milliseconds.
 *
 * A reading slightly ahead of local time is normal; one far ahead is bad data and must not be
 * presented as a fresh arrival.
 */
const ARRIVAL_SKEW_TOLERANCE_MS = 60 * 1000;

/** Whether an identity first appeared within the recent window, relative to now. */
export function isRecentArrival(
  identity: Pick<ObservationIdentityView, 'firstSeen'>,
  now: number = Date.now(),
  windowMs: number = RECENT_ARRIVAL_MS,
): boolean {
  const seen = Date.parse(identity.firstSeen);
  if (Number.isNaN(seen)) return false;
  const elapsed = now - seen;
  // Reject data from beyond the skew tolerance rather than showing an impossible arrival.
  if (elapsed < -ARRIVAL_SKEW_TOLERANCE_MS) return false;
  return elapsed <= windowMs;
}

/**
 * Direction indicator for a trend.
 *
 * The arrow is paired with a word everywhere it renders: an arrow alone would be ambiguous, and
 * pointing up for "approaching" reads as "signal up" only to someone who already knows.
 */
const TREND_PRESENTATION: Readonly<
  Record<ObservationTrend, { arrow: string; label: string }>
> = {
  approaching: { arrow: '↓', label: 'Approaching' },
  receding: { arrow: '↑', label: 'Receding' },
  steady: { arrow: '→', label: 'Steady' },
  unknown: { arrow: '', label: 'No trend yet' },
};

/** Presentation for a trend value, defaulting to unknown for an absent field. */
export function trendPresentation(trend: ObservationTrend | undefined) {
  return TREND_PRESENTATION[trend ?? ObservationTrends.Unknown] ?? TREND_PRESENTATION.unknown;
}

/**
 * Signal-only explanation of a trend delta. Positive dB means the signal strengthened;
 * this is a proximity hint from one anchor, not a position or velocity claim.
 */
export function trendDeltaText(trend: ObservationTrend | undefined, deltaDb: number | undefined): string {
  if (trend !== ObservationTrends.Approaching && trend !== ObservationTrends.Receding) return '';
  if (typeof deltaDb !== 'number' || !Number.isFinite(deltaDb)) return '';
  const magnitude = Math.abs(deltaDb);
  if (magnitude < 0.1) return '';
  return `${trend === ObservationTrends.Approaching ? 'signal +' : 'signal −'}${magnitude.toFixed(1)} dB`;
}

/** Human summary of a snapshot for the header, avoiding invented precision. */
export function snapshotSummary(snapshot: ObservationSnapshot | null): string {
  if (!snapshot) return 'No observations yet';
  const identities = snapshot.identities.length;
  const sources = snapshot.sources.length;
  const arrivals = snapshot.arrivals;
  const base = `${identities} ${identities === 1 ? 'device' : 'devices'} from ${sources} ${sources === 1 ? 'source' : 'sources'}`;
  if (arrivals > 0) return `${base} · ${arrivals} new`;
  return base;
}

/**
 * Plain-language presentation for each class.
 *
 * The words matter more than the badge colour. "Infrastructure" is jargon an operator has to
 * translate; "Installed" says the same thing in the vocabulary of their house. The hint carries the
 * reasoning, because a class the operator cannot check is a class they cannot trust.
 *
 * Every entry also states whether the class is hidden by default, so the "N hidden" footer can
 * explain itself without repeating the rule.
 */
export const CLASS_PRESENTATION: Readonly<
  Record<string, { label: string; hint: string; tone: 'installed' | 'yours' | 'outside' | 'passing' | 'learning' }>
> = {
  [ObservationClasses.Infrastructure]: {
    label: 'Installed',
    hint: 'Always here and never moves, like a hub or a TV on standby.',
    tone: 'installed',
  },
  [ObservationClasses.Personal]: {
    label: 'Yours',
    hint: 'Comes and goes and its signal changes, like a phone or a watch.',
    tone: 'yours',
  },
  [ObservationClasses.Neighbour]: {
    label: 'Outside',
    hint: 'Always much weaker than your own devices, so probably a neighbour.',
    tone: 'outside',
  },
  [ObservationClasses.Transient]: {
    label: 'Passing',
    hint: 'Only heard briefly, so probably someone walking or driving past.',
    tone: 'passing',
  },
  [ObservationClasses.Learning]: {
    label: 'Learning',
    hint: 'Not enough history yet to say what this is.',
    tone: 'learning',
  },
  [ObservationClasses.ProvisionalMobile]: {
    label: 'Someone’s device',
    hint: 'Its address rotates, so it belongs to a person rather than the building.',
    tone: 'yours',
  },
  [ObservationClasses.ProvisionalNeighbour]: {
    label: 'Probably outside',
    hint: 'Never heard strongly, so probably beyond the room.',
    tone: 'outside',
  },
};

/** Operator-facing label for a class value, falling back to learning. */
export function classLabel(classValue: string | undefined): string {
  return (
    CLASS_PRESENTATION[classValue ?? '']?.label ??
    CLASS_PRESENTATION[ObservationClasses.Learning].label
  );
}

/** Presentation for a class, falling back to learning rather than showing nothing. */
export function classPresentation(classification: ObservationClassification | undefined) {
  if (!classification) return CLASS_PRESENTATION[ObservationClasses.Learning];
  return CLASS_PRESENTATION[classification.class] ?? CLASS_PRESENTATION[ObservationClasses.Learning];
}

/**
 * Whether a class is a guess rather than a verdict.
 *
 * Two things make a class provisional: the backend says so, or the class is one of the pre-filter
 * values, which only ever exist before any history does. Both are rendered differently, because a
 * guess presented as a fact is how an operator learns to distrust the whole feature.
 */
export function isProvisional(classification: ObservationClassification | undefined): boolean {
  if (!classification) return true;
  if (classification.provisional === true) return true;
  return (
    classification.class === ObservationClasses.ProvisionalMobile ||
    classification.class === ObservationClasses.ProvisionalNeighbour
  );
}

/**
 * One line describing the evidence behind a class.
 *
 * It prefers the backend's own wording, because that reason was written with the numbers in hand.
 * A locally composed fallback exists so a class from an older backend is still explainable.
 */
export function classificationEvidence(classification: ObservationClassification | undefined): string {
  if (!classification) return '';
  if (classification.reason) return classification.reason;
  if (classification.class === ObservationClasses.Learning) {
    return `Learning — ${classification.hoursObserved} of 24 hours observed.`;
  }
  return '';
}

/**
 * The learning progress line, shown instead of a bare class while evidence accumulates.
 *
 * A slow classifier that shows nothing looks broken; showing how far it has to go is the difference
 * between "still working" and "gave up".
 */
export function learningProgress(classification: ObservationClassification | undefined): string | null {
  if (!classification) return null;
  if (classification.class !== ObservationClasses.Learning) return null;
  return `${Math.min(classification.hoursObserved, 24)} of 24 hours`;
}

/**
 * Whether an identity belongs in the default view.
 *
 * The backend decides this and sends it, so the rule lives in one place. When the field is absent —
 * an older backend — everything is shown rather than guessed at, because hiding a device the
 * operator wants is the worse failure.
 */
export function shownByDefault(identity: ObservationIdentityView): boolean {
  return identity.classification?.showByDefault !== false;
}

