import type { SpatialMapping, SpatialWorkspace } from './spatial';
import { KeyValuePair, TimeInterval, ValueOf } from './types.type';

export type AppConfig = {
  hub: HubConfigType;
  bridge: BridgeSettingsType;
  mqtt: MQTTConfigType;
};

export type DeviceConfigMap = KeyValuePair<DeviceConfig>;
export type DashboardGroups = KeyValuePair<DashboardGroup>;

/** Picked hub place (spec 104): label is shown; coordinates are the stored search result. */
export type HubLocationType = {
  label: string;
  latitude: number;
  longitude: number;
};

/** Outbound notification channel settings (spec 105); topic rides the authenticated settings surface only. */
export type NotifyConfigType = {
  enabled: boolean;
  serverUrl: string;
  topic: string;
  healthAlerts: boolean;
  /** Opt-in device offline/recovery alerts (spec 134); absent on older hubs means false. */
  deviceOfflineAlerts: boolean;
  /** Opt-in low-battery/recovery alerts (spec 134); absent on older hubs means false. */
  deviceBatteryAlerts: boolean;
};

export type HubConfigType = {
  devices: DeviceSettings;
  history: HistorySettingsType;
  logger: LoggerSettingsType;
  mcp: MCPSettingsType;
  assistant: AssistantSettingsType;
  dashboardGroups: DashboardGroups;
  /** IANA zone used for schedules and display; empty keeps the browser zone. */
  timezone?: string;
  /** Picked hub place for sun triggers; absent/null means none set. */
  location?: HubLocationType | null;
  /** Outbound notification settings; absent means hub defaults (disabled). */
  notify?: NotifyConfigType | null;
};

/** Persisted MQTT topology; the base topic takes effect after a hub restart. */
export type MQTTConfigType = {
  baseTopic: string;
};

/** Shared `saveHubSettings` request payload. Location omitted = unchanged; present with empty label = cleared (spec 104). */
export type HubSettingsType = {
  timezone: string;
  baseTopic: string;
  location?: HubLocationType | null;
};

export type HistorySettingsPropsType = keyof HistorySettingsType;

export type HistorySettingsType = {
  sleepTimeout: TimeInterval;
  expireAt: TimeInterval;
};

export type AssistantSettingsPropsType = keyof AssistantSettingsType;

export type LoggerSettingsTypePropsType = keyof LoggerSettingsType;

export type DeviceDebounce = KeyValuePair<TimeInterval>;
export type LoggerSettingsType = {
  enableRemoteLogger: boolean;
  level: string;
};

export type MCPSettingsType = {
  enabled: boolean;
};

export type AssistantSettingsType = {
  url: string;
};

export type BridgeSettingsType = {
  permitJoin: boolean;
  maxTimeAllowed: TimeInterval;
};

export type DeviceSettings = {
  defaults: DeviceConfig;
  overrides: DeviceConfigMap;
};

/** Per-device spatial view settings persisted with the hub configuration. */
export type SpatialSettings = {
  /** Optional visual room/zone layout; absent for legacy records. */
  workspace?: SpatialWorkspace;
  mappings: SpatialMapping[];
  /** Display range in millimetres. */
  scale: number;
  /** View rotation in degrees. */
  orientation: number;
};

export type DeviceConfig = {
  spatial?: SpatialSettings;
  liveIntervalByCategory?: DeviceDebounce;
  liveIntervalOverrides?: DeviceDebounce;
  reportingThresholds?: Record<string, number>;
  metricOverrides?: Record<string, boolean>;
  commandConfirmationTimeoutMs?: number;
  id: string;
  disabled: boolean;
  metricsEnabled: boolean;
  defaultDebounceByCategory: DeviceDebounce;
  debounceOverrides: DeviceDebounce;
};

export type DashboardGroup = {
  name: string;
  deviceGroup: KeyValuePair<DeviceGroup>;
  /** Display position (spec 007 FR-09). Absent on groups saved before ordering existed. */
  order?: number;
};

export type DeviceGroup = {
  deviceId: string;
  exposes: string[];
};

export type MCPStatusType = {
  running: boolean;
  enabled: boolean;
  name: string;
  version: string;
  connectedClients: number;
};

