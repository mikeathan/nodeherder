import type {
  BridgeState,
  MQTTConnectionState,
  SystemHealth,
  SystemHealthIntegrations,
  SystemHealthLanes,
  SystemHealthMQTT,
  SystemHealthNotifications,
  SystemHealthState,
  SystemHealthStorage,
  SystemHealthStorageEntry,
  SystemHealthWebSocket,
  SystemHealthZigbee,
} from '@/types/system-health';

const HEALTH_STATES: readonly SystemHealthState[] = ['ok', 'degraded', 'unknown'];
const ROLLUP_STATES = ['disabled', 'backfilling', 'ready', 'failed'] as const;
const MQTT_STATES: readonly MQTTConnectionState[] = ['connected', 'disconnected', 'unknown'];
const BRIDGE_STATES: readonly BridgeState[] = ['online', 'offline', 'unknown'];
const MAX_TEXT = 256;
const MAX_STORAGE_ENTRIES = 32;

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function oneOf<T extends string>(value: unknown, allowed: readonly T[]): T | null {
  return typeof value === 'string' && (allowed as readonly string[]).includes(value) ? (value as T) : null;
}

function text(value: unknown, max = MAX_TEXT): string | null {
  return typeof value === 'string' && value.length > 0 && value.length <= max ? value : null;
}

/** Optional backend text is bounded by truncation; an overlong error must not blank the snapshot. */
function optionalText(value: unknown, max = MAX_TEXT): string | null {
  return typeof value === 'string' ? value.slice(0, max) : null;
}

function counter(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : null;
}

function timestamp(value: unknown): string | null {
  if (typeof value !== 'string' || value.length === 0) return null;
  return Number.isNaN(Date.parse(value)) ? null : value;
}

function parseMQTT(value: unknown): SystemHealthMQTT | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, MQTT_STATES);
  const connected = source.connected;
  const reconnects = counter(source.reconnects);
  if (!status || typeof connected !== 'boolean' || reconnects === null) return null;
  return {
    status,
    connected,
    reconnects,
    lastConnectedAt: timestamp(source.lastConnectedAt),
    lastErrorAt: timestamp(source.lastErrorAt),
    lastError: optionalText(source.lastError),
    lastMessageAt: timestamp(source.lastMessageAt),
  };
}

function parseZigbee(value: unknown): SystemHealthZigbee | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, HEALTH_STATES);
  const state = oneOf(source.state, BRIDGE_STATES);
  if (!status || !state) return null;
  return {
    status,
    state,
    stateAt: timestamp(source.stateAt),
    lastDevicesAt: timestamp(source.lastDevicesAt),
  };
}

function parseStorageEntry(value: unknown): SystemHealthStorageEntry | null {
  const source = record(value);
  if (!source) return null;
  const id = text(source.id, 64);
  const label = text(source.label);
  const bytes = counter(source.bytes);
  if (!id || !label || bytes === null) return null;
  const retention = source.retentionDays === undefined ? null : counter(source.retentionDays);
  return { id, label, bytes, retentionDays: retention };
}

function parseStorage(value: unknown): SystemHealthStorage | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, HEALTH_STATES);
  const entriesValue = source.entries;
  if (!status || !Array.isArray(entriesValue) || entriesValue.length > MAX_STORAGE_ENTRIES) return null;
  const entries: SystemHealthStorageEntry[] = [];
  for (const entry of entriesValue) {
    const parsed = parseStorageEntry(entry);
    if (!parsed) return null;
    entries.push(parsed);
  }
  const fields = {
    dataDirBytes: counter(source.dataDirBytes),
    diskFreeBytes: counter(source.diskFreeBytes),
    diskTotalBytes: counter(source.diskTotalBytes),
    metricsRetentionDays: counter(source.metricsRetentionDays),
    positionsRetentionDays: counter(source.positionsRetentionDays),
  };
  if (Object.values(fields).some((field) => field === null) || typeof source.lowDisk !== 'boolean') return null;
  return {
    status,
    entries,
    ...(fields as Record<keyof typeof fields, number>),
    lowDisk: source.lowDisk,
    lastMetricsPruneAt: timestamp(source.lastMetricsPruneAt),
    lastMetricsPruneError: optionalText(source.lastMetricsPruneError),
    metricsRollupState: oneOf(source.metricsRollupState, ROLLUP_STATES),
    metricsRollupThrough: timestamp(source.metricsRollupThrough),
    metricsRollupFailures: counter(source.metricsRollupFailures) ?? 0,
    metricsRollupError: optionalText(source.metricsRollupError),
  };
}

function parseLanes(value: unknown): SystemHealthLanes | null {
  const source = record(value);
  if (!source) return null;
  const busy = counter(source.busy);
  const queued = counter(source.queued);
  const capacity = counter(source.capacity);
  const rejected = counter(source.rejected);
  if (busy === null || queued === null || capacity === null || rejected === null) return null;
  return { busy, queued, capacity, rejected };
}

function parseWebSocket(value: unknown): SystemHealthWebSocket | null {
  const source = record(value);
  if (!source) return null;
  const sessionErrors = counter(source.sessionErrors);
  const clientDrops = counter(source.clientDrops);
  const droppedFrames = counter(source.droppedFrames);
  const oversizedFrames = counter(source.oversizedFrames);
  if (sessionErrors === null || clientDrops === null || droppedFrames === null || oversizedFrames === null) return null;
  return { sessionErrors, clientDrops, droppedFrames, oversizedFrames };
}

function parseIntegrations(value: unknown): SystemHealthIntegrations | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, HEALTH_STATES);
  const queueDepth = counter(source.queueDepth);
  const running = counter(source.running);
  const capacity = counter(source.capacity);
  if (!status || typeof source.available !== 'boolean' || queueDepth === null || running === null || capacity === null) {
    return null;
  }
  return {
    status,
    available: source.available,
    queueDepth,
    running,
    capacity,
    error: optionalText(source.error),
  };
}

/** Optional notifications section (spec 105): absent/invalid stays absent, never blanks the snapshot. */
function parseNotifications(value: unknown): SystemHealthNotifications | undefined {
  const source = record(value);
  if (!source || typeof source.configured !== 'boolean') return undefined;
  return {
    configured: source.configured,
    lastError: optionalText(source.lastError),
    lastSentAt: timestamp(source.lastSentAt),
    sentCount: counter(source.sentCount) ?? 0,
    suppressedCount: counter(source.suppressedCount) ?? 0,
  };
}

/**
 * Validates an untrusted WS/HTTP health payload before it reaches view state.
 * Returns null for a malformed snapshot; optional timestamps and errors become
 * null, and unknown fields are ignored. The returned value belongs to the caller.
 */
export function parseSystemHealth(value: unknown): SystemHealth | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, HEALTH_STATES);
  const generatedAt = timestamp(source.generatedAt);
  const uptimeSeconds = counter(source.uptimeSeconds);
  const version = text(source.version, 128);
  const mqtt = parseMQTT(source.mqtt);
  const zigbee2mqtt = parseZigbee(source.zigbee2mqtt);
  const storage = parseStorage(source.storage);
  const lanes = parseLanes(source.lanes);
  const websocket = parseWebSocket(source.websocket);
  const integrations = parseIntegrations(source.integrations);
  if (!status || !generatedAt || uptimeSeconds === null || !version || !mqtt || !zigbee2mqtt || !storage || !lanes || !websocket || !integrations) {
    return null;
  }
  return {
    status,
    generatedAt,
    uptimeSeconds,
    version,
    mqtt,
    zigbee2mqtt,
    storage,
    lanes,
    websocket,
    integrations,
    notifications: parseNotifications(source.notifications),
  };
}
