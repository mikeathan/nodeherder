/** Aggregate hub health shared by `GET /api/system/health` and the `systemHealth` WS event. */
export type SystemHealthState = 'ok' | 'degraded' | 'unknown';
export type MQTTConnectionState = 'connected' | 'disconnected' | 'unknown';
export type BridgeState = 'online' | 'offline' | 'unknown';

export interface SystemHealthStorageEntry {
  id: string;
  label: string;
  bytes: number;
  /** Null when the entry has no history retention (for example logs). */
  retentionDays: number | null;
}

export interface SystemHealthMQTT {
  status: MQTTConnectionState;
  connected: boolean;
  /** Connections after the first one since hub start. */
  reconnects: number;
  lastConnectedAt: string | null;
  lastErrorAt: string | null;
  /** Bounded category such as `connection_lost`; never raw broker text. */
  lastError: string | null;
  lastMessageAt: string | null;
}

export interface SystemHealthZigbee {
  status: SystemHealthState;
  state: BridgeState;
  stateAt: string | null;
  lastDevicesAt: string | null;
}

export interface SystemHealthStorage {
  status: SystemHealthState;
  entries: SystemHealthStorageEntry[];
  dataDirBytes: number;
  diskFreeBytes: number;
  diskTotalBytes: number;
  metricsRetentionDays: number;
  positionsRetentionDays: number;
  /** Below 5% free space; informational unless the aggregate is degraded. */
  lowDisk: boolean;
  lastMetricsPruneAt: string | null;
  /** Bounded category such as `prune_failed`; never raw storage text. */
  lastMetricsPruneError: string | null;
  /** Rollup generation state; absent on older hubs. */
  metricsRollupState?: 'disabled' | 'backfilling' | 'ready' | 'failed' | null;
  metricsRollupThrough?: string | null;
  metricsRollupFailures?: number;
  /** Bounded category such as `rollup_failed`; never raw storage text. */
  metricsRollupError?: string | null;
}

export interface SystemHealthLanes {
  busy: number;
  queued: number;
  capacity: number;
  /** Tasks rejected since hub start; informational. */
  rejected: number;
}

export interface SystemHealthWebSocket {
  sessionErrors: number;
  clientDrops: number;
  droppedFrames: number;
  oversizedFrames: number;
}

export interface SystemHealthIntegrations {
  status: SystemHealthState;
  available: boolean;
  queueDepth: number;
  running: number;
  capacity: number;
  /** Sanitized catalog message; never connection inputs or secrets. */
  error: string | null;
}

/** Outbound notification delivery (spec 105); absent on hubs without a dispatcher. */
export interface SystemHealthNotifications {
  configured: boolean;
  /** Bounded category such as `send_failed`; never provider text. */
  lastError: string | null;
  lastSentAt: string | null;
  /** Sends attempted since hub start (spec 105 AC-10). */
  sentCount: number;
  /** Identical messages suppressed by the dedupe window. */
  suppressedCount: number;
}

export interface SystemHealth {
  status: SystemHealthState;
  generatedAt: string;
  uptimeSeconds: number;
  version: string;
  mqtt: SystemHealthMQTT;
  zigbee2mqtt: SystemHealthZigbee;
  storage: SystemHealthStorage;
  lanes: SystemHealthLanes;
  websocket: SystemHealthWebSocket;
  integrations: SystemHealthIntegrations;
  notifications?: SystemHealthNotifications;
}
