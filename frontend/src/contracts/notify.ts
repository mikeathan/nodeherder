import type { NotifyConfigType } from '@/types/settings.type';

/** Default outbound notification configuration: disabled, health alerts armed, device alerts opt-in. */
export const DEFAULT_NOTIFY_CONFIG: Readonly<NotifyConfigType> = {
  enabled: false,
  serverUrl: 'https://ntfy.sh',
  topic: '',
  healthAlerts: true,
  deviceOfflineAlerts: false,
  deviceBatteryAlerts: false,
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isOptionalBoolean(value: unknown): boolean {
  return value === undefined || typeof value === 'boolean';
}

/**
 * Validates one notification configuration payload from the hub and normalizes
 * additive device-alert booleans missing on older hubs to false (spec 134).
 * Returns null for malformed or wrong-typed values so ingress can reject them.
 */
export function parseNotifyConfig(value: unknown): NotifyConfigType | null {
  if (
    !isRecord(value) ||
    typeof value.enabled !== 'boolean' ||
    typeof value.serverUrl !== 'string' ||
    typeof value.topic !== 'string' ||
    typeof value.healthAlerts !== 'boolean' ||
    !isOptionalBoolean(value.deviceOfflineAlerts) ||
    !isOptionalBoolean(value.deviceBatteryAlerts)
  ) {
    return null;
  }
  return {
    enabled: value.enabled,
    serverUrl: value.serverUrl,
    topic: value.topic,
    healthAlerts: value.healthAlerts,
    deviceOfflineAlerts: value.deviceOfflineAlerts === true,
    deviceBatteryAlerts: value.deviceBatteryAlerts === true,
  };
}
