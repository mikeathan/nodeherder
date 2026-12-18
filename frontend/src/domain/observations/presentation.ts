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

