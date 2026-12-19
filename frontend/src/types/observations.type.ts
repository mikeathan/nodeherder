/**
 * Wireless observation payload types (spec 064).
 *
 * These mirror `backend/models/observations`, which is transport-agnostic: the same shapes
 * carry Bluetooth, WiFi-probe or any future medium. Facets and media are declared by the
 * source, so the viewer never hardcodes knowledge of a provider.
 */

/** Physical medium an observation arrived over. */
export const ObservationMedia = {
  BleAdvertisement: 'ble.adv',
  WiFiProbe: 'wifi.probe',
} as const;

export type ObservationMedium = (typeof ObservationMedia)[keyof typeof ObservationMedia];

/** Operator triage state for one identity. */
export const ObservationDecisions = {
  Unknown: 'unknown',
  Known: 'known',
  Ignored: 'ignored',
} as const;

export type ObservationDecision = (typeof ObservationDecisions)[keyof typeof ObservationDecisions];

/**
 * Delivery counters for one source. They exist to distinguish "connected but silent" from
 * "never configured", so an empty viewer is diagnosable. Process-lifetime only, never history.
 */
export type ObservationSourceDiagnostics = {
  advertisements: number;
  decoded: number;
  /** Observations admitted into the bounded coalescing ingest buffer. Optional for older hubs. */
  accepted?: number;
  /** Accepted observations merged into an existing pending identity/source slot. */
  coalesced?: number;
  dropped: number;
  /** Absent when the source has never delivered an advertisement. */
  lastAdvertisement?: string | null;
  /** Safe transport state code, e.g. subscription_rejected; never a raw error. */
  diagnostic?: string;
};

/** Persisted single-receiver range calibration. */
export type ObservationCalibrationView = {
  txPowerAt1m: number;
  pathLossExponent: number;
  /** Optional additive per-source correction in dB; positive means that receiver reads weak. */
  receiverOffsets?: Record<string, number>;
};

/** One coarse group of anonymous nearby rotating advertisers. */
export type ObservationUnidentifiedGroup = {
  vendor?: number;
  vendorName?: string;
  deviceType?: string;
  count: number;
};

/** Bounded anonymous nearby rotating-advertiser summary (no identity keys/history). */
export type ObservationUnidentifiedSummary = {
  count: number;
  groups: ObservationUnidentifiedGroup[];
};

/** One observing device and the filter dimensions it can populate. */
export type ObservationSourceDescriptor = {
  id: string;
  name: string;
  media: ObservationMedium[];
  facets: string[];
  diagnostics?: ObservationSourceDiagnostics;
};

/** One source's reading of an identity. An absent RSSI means "not observed", not zero. */
export type ObservationSourceReading = {
  id: string;
  rssi?: number | null;
};

/** Direction of change in signal strength. A proximity proxy, never a velocity. */
export const ObservationTrends = {
  Unknown: 'unknown',
  Steady: 'steady',
  Approaching: 'approaching',
  Receding: 'receding',
} as const;

export type ObservationTrend = (typeof ObservationTrends)[keyof typeof ObservationTrends];

/** Aggregated, renderable state of one observed identity. */
export type ObservationIdentityView = {
  key: string;
  kind: string;
  vendor?: number;
  /** Human vendor name inferred from manufacturer data/company ID, e.g. Apple. */
  vendorName?: string;
  /** Coarse device type hint, e.g. beacon, phone, watch, audio, tracker. */
  deviceType?: string;
  /** Canonical GATT service UUIDs advertised by the device, advisory and bounded. */
  serviceUUIDs?: string[];
  /** Advertised GATT appearance value (16-bit), or absent/zero when unknown. */
  appearance?: number;
  /** Apple Continuity message type byte, or absent/zero when not an Apple advert. */
  appleType?: number;
  /** Retired legacy family token; new hubs leave it absent (spec 127 ADR-001). */
  family?: string;
  /** Backend evidence key for this stable identity (its own key). */
  summaryKey?: string;
  stable: boolean;
  label?: string;
  decision: ObservationDecision;
  /** When this process first heard the identity; distinguishes "appeared" from "untriaged". */
  firstSeen: string;
  lastSeen: string;
  packets: number;
  rssi?: number | null;
  /** Median of the recent window; distance must be derived from this, not the newest packet. */
  rssiSmoothed?: number | null;
  /** Newest valid signal timestamp; absent on older backends where lastSeen is the fallback. */
  lastSignalAt?: string | null;
  /** Source whose reading/window currently describes this identity, used for receiver offset. */
  primarySource?: string;
  sources: ObservationSourceReading[];
  /** Direction of change over the recent window; unknown is never shown as steady. */
  trend?: ObservationTrend;
  /** Smoothed change in dB across the window; positive means the signal strengthened. */
  trendDeltaDb?: number;
  /** Recent signal strengths in dBm, oldest first, for a sparkline. */
  signal?: number[];
  /**
   * Advisory behavioural class, computed from stored evidence.
   *
   * Absent means the backend did not classify this identity at all, which is different from a
   * class of "learning". Omitted rather than defaulted so the UI can tell those apart.
   */
  classification?: ObservationClassification;
};

/** The behavioural classes a device can be assigned. */
export const ObservationClasses = {
  /** Present almost all day and barely moving: installed equipment. */
  Infrastructure: 'infrastructure',
  /** Present part of the day and moving: a device someone carries. */
  Personal: 'personal',
  /** Consistently weaker than devices in the room, so probably beyond it. */
  Neighbour: 'neighbour',
  /** Barely heard across several days: a passer-by. */
  Transient: 'transient',
  /** Not enough evidence yet. A real state, never an error. */
  Learning: 'learning',
  /** Rotating address: someone's device, shown before any history exists. */
  ProvisionalMobile: 'mobile-unidentifiable',
  /** Never heard strongly: probably outside, hidden before any history exists. */
  ProvisionalNeighbour: 'likely-neighbour',
} as const;

export type ObservationClass = (typeof ObservationClasses)[keyof typeof ObservationClasses];

/**
 * An advisory class plus the evidence behind it.
 *
 * The evidence travels with the class because a bare label cannot be argued with: an operator who
 * disagrees with "infrastructure" needs "present 23 of 24 hours, never moved" to judge whether the
 * system or their expectation is wrong.
 */
export type ObservationClassification = {
  class: ObservationClass | string;
  /** True when the class is a first-packet guess and must not be presented as settled. */
  provisional?: boolean;
  /** Whether the identity belongs in the default view. Decided by the backend, not re-derived. */
  showByDefault: boolean;
  /** A class the evidence favours that hysteresis has held back, and whether one is pending. */
  candidate?: string;
  changePending?: boolean;
  /** Margin over the runner-up class, 0-1. */
  confidence: number;
  /** How much evidence exists, so the UI can say how far learning has to go. */
  hoursObserved: number;
  daysConsidered?: number;
  /** Human-readable justification behind the class. */
  reason?: string;
  /** Always true for a computed class: an operator triage decision outranks it. */
  advisory?: boolean;
};

/**
 * How far the evidence needed for classification has got.
 *
 * A first day of observation and a broken classifier look identical: both show every row as
 * "learning". This is the field that tells them apart, so the waiting state can say what it is
 * waiting for instead of appearing dead.
 */
export type ObservationClassificationProgress = {
  /** Identities currently tracked by this process. */
  identities: number;
  /** Identities with at least one stored day of evidence. */
  daysStored: number;
  /** Best single identity's evidence, in observed hours. */
  hoursObserved: number;
  /** True once at least one identity has enough evidence to be classified. */
  ready: boolean;
  /** Sentence explaining the waiting state, composed by the backend. */
  note?: string;
};

/** One complete broadcast snapshot. Never a delta: a missed snapshot reconverges on the next. */
export type ObservationSnapshot = {
  at: string;
  truncated: boolean;
  sources: ObservationSourceDescriptor[];
  identities: ObservationIdentityView[];
  arrivals: number;
  /**
   * Whether any integration currently wants this data. Optional so a snapshot from an older
   * backend still parses; absent is treated as observing, which is what that backend meant.
   */
  observing?: boolean;
  /** Optional so a snapshot from an older backend still parses. */
  classification?: ObservationClassificationProgress;
  /** Optional anonymous rotating-advertiser summary; older backends list identities instead. */
  unidentified?: ObservationUnidentifiedSummary;
  /** Active range calibration; absent means shared defaults (older backend). */
  calibration?: ObservationCalibrationView;
};

/** Facet identifiers the viewer understands. Unknown facets are ignored, not rejected. */
export const ObservationFacets = {
  Kind: 'kind',
  Vendor: 'vendor',
  AddressType: 'addressType',
} as const;
