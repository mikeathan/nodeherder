/*
 * Pure presentation rules for the Zigbee firmware overview (spec 156). Device
 * reported state, check results and availability stay distinct; nothing here
 * derives "update available" from comparing version strings.
 */
import { ConnectionTypes } from '@/types/device.type';
import { formatQuantity } from '@/utils/units';
import type { Device, FirmwareSummary, FirmwareUpdateRequest } from '@/types/device';

/** Primary list classification; each visible device has exactly one category. */
export type FirmwareCategory =
  | 'offline'
  | 'unsupported'
  | 'checking'
  | 'updating'
  | 'available'
  | 'scheduled'
  | 'up-to-date'
  | 'unknown';

/** Filter ids available in the Firmware settings section. */
export type FirmwareFilterId = 'all' | 'available' | 'updating' | 'unknown' | 'unsupported' | 'offline';

/** One filter option presented by the Firmware settings section. */
export type FirmwareFilter = {
  id: FirmwareFilterId;
  label: string;
};

/** Label map for list categories and status text. */
export const FIRMWARE_CATEGORY_LABELS: Readonly<Record<FirmwareCategory, string>> = {
  offline: 'Offline',
  unsupported: 'Not supported',
  checking: 'Checking',
  updating: 'Updating',
  available: 'Update available',
  scheduled: 'Update scheduled',
  'up-to-date': 'Up to date',
  unknown: 'Unknown',
};

/** Filter options in display order; "All" is always first. */
export const FIRMWARE_FILTERS: readonly FirmwareFilter[] = [
  { id: 'all', label: 'All devices' },
  { id: 'available', label: 'Updates available' },
  { id: 'updating', label: 'Updating or checking' },
  { id: 'unknown', label: 'Unknown' },
  { id: 'unsupported', label: 'Not supported' },
  { id: 'offline', label: 'Offline' },
];

/** Counts used by the section summary; every listed device contributes once. */
export type FirmwareCounts = {
  total: number;
  available: number;
  updating: number;
  checking: number;
  scheduled: number;
  upToDate: number;
  unknown: number;
  unsupported: number;
  offline: number;
  failedChecks: number;
};

/** True for non-provider Zigbee2MQTT devices shown in the overview. */
export function isZigbeeFirmwareDevice(device: Device | undefined): boolean {
  return (
    device !== undefined &&
    device.connection_type === ConnectionTypes.Mqtt &&
    (device.provider === undefined || device.provider === '')
  );
}

/**
 * Classifies one device for filtering and counts. Offline is checked first so
 * a persisted "available" value is never presented as actionable while the
 * device cannot be contacted; active checks/updates take precedence over it.
 */
export function firmwareCategory(device: Device): FirmwareCategory {
  if (device.availability === 'offline') return 'offline';
  const firmware = device.firmware;
  if (!firmware) return 'unknown';
  if (!firmware.otaSupported) return 'unsupported';
  if (firmware.check?.status === 'checking') return 'checking';
  if (firmware.state === 'updating') return 'updating';
  if (firmware.state === 'available') return 'available';
  if (firmware.state === 'scheduled') return 'scheduled';
  if (firmware.state === 'idle') return 'up-to-date';
  return 'unknown';
}

/** Human label for a device's primary firmware category. */
export function firmwareCategoryLabel(category: FirmwareCategory): string {
  return FIRMWARE_CATEGORY_LABELS[category];
}

const FIRMWARE_STATE_LABELS: Readonly<Record<string, string>> = {
  idle: 'No update available',
  available: 'Update available',
  scheduled: 'Update scheduled',
  updating: 'Updating',
  unknown: 'Unknown',
};

/** Human label for the device-reported Z2M update state. */
export function firmwareStateLabel(state: string | undefined): string {
  return (state && FIRMWARE_STATE_LABELS[state]) || 'Unknown';
}

function matchesFilter(category: FirmwareCategory, filter: FirmwareFilterId): boolean {
  switch (filter) {
    case 'all':
      return true;
    case 'available':
      return category === 'available';
    case 'updating':
      return category === 'updating' || category === 'checking';
    case 'unknown':
      return category === 'unknown';
    case 'unsupported':
      return category === 'unsupported';
    case 'offline':
      return category === 'offline';
  }
}

/** Counts every Zigbee device exactly once, including failed check attempts. */
export function summarizeFirmware(devices: readonly Device[]): FirmwareCounts {
  const counts: FirmwareCounts = {
    total: 0,
    available: 0,
    updating: 0,
    checking: 0,
    scheduled: 0,
    upToDate: 0,
    unknown: 0,
    unsupported: 0,
    offline: 0,
    failedChecks: 0,
  };
  for (const device of devices) {
    if (!isZigbeeFirmwareDevice(device)) continue;
    counts.total += 1;
    const category = firmwareCategory(device);
    if (category === 'up-to-date') counts.upToDate += 1;
    else counts[category] += 1;
    if (device.firmware?.check?.status === 'failed') counts.failedChecks += 1;
  }
  return counts;
}

/**
 * Returns Zigbee devices matching the name query and category filter, sorted
 * by friendly name then id so order is stable across live updates.
 */
export function filterFirmwareDevices(
  devices: readonly Device[],
  options: { query?: string; filter?: FirmwareFilterId } = {}
): Device[] {
  const query = (options.query ?? '').trim().toLowerCase();
  const filter = options.filter ?? 'all';
  return devices
    .filter((device) => isZigbeeFirmwareDevice(device))
    .filter((device) => matchesFilter(firmwareCategory(device), filter))
    .filter((device) => {
      if (!query) return true;
      const name = device.friendly_name.toLowerCase();
      const id = device.id.toLowerCase();
      const model = (device.firmware?.model ?? '').toLowerCase();
      return name.includes(query) || id.includes(query) || model.includes(query);
    })
    .sort(
      (left, right) =>
        left.friendly_name.localeCompare(right.friendly_name, undefined, { sensitivity: 'base' }) ||
        left.id.localeCompare(right.id)
    );
}

/**
 * Whether the Check action can be offered, with the reason when disabled.
 * Connection state is supplied by the caller so this stays a pure rule.
 */
export function firmwareCheckAvailability(
  device: Device,
  connected: boolean
): { allowed: boolean; reason?: string } {
  if (!connected) return { allowed: false, reason: 'Connect to the hub to check for updates.' };
  if (!isZigbeeFirmwareDevice(device)) {
    return { allowed: false, reason: 'Firmware checks apply only to Zigbee2MQTT devices.' };
  }
  const firmware = device.firmware;
  if (!firmware || !firmware.otaSupported) {
    return { allowed: false, reason: 'Zigbee2MQTT has not reported OTA support for this device.' };
  }
  if (device.availability === 'offline') {
    return { allowed: false, reason: 'The device is offline. Wake it and try again when it is online.' };
  }
  if (device.availability !== 'online') {
    return { allowed: false, reason: 'Waiting for this device to report before checking for updates.' };
  }
  if (firmware.state === 'updating') {
    return { allowed: false, reason: 'An update is already in progress for this device.' };
  }
  if (firmware.check?.status === 'checking') {
    return { allowed: false, reason: 'A firmware check is already running for this device.' };
  }
  if (firmware.updateRequest?.state === 'requesting' || firmware.updateRequest?.state === 'aborting') {
    return { allowed: false, reason: 'A firmware update request is in progress for this device.' };
  }
  return { allowed: true };
}

/** Minimum battery percentage required before installing on a battery-powered device. */
export const FIRMWARE_MIN_BATTERY_PERCENT = 70;

/** Reads the device battery percentage from the same exposes as the hub (0–100), if valid. */
export function firmwareBatteryPercent(device: Device): number | undefined {
  for (const name of ['battery', 'battpercentage']) {
    const value = device.exposes?.[name]?.data;
    if (typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= 100) return value;
  }
  return undefined;
}

/** True when the hub reports this device as battery powered. */
export function isBatteryPoweredFirmwareDevice(device: Device): boolean {
  return (device.power_source ?? '').toLowerCase().includes('battery');
}

/**
 * Whether Install update can be offered, with a user-facing reason when not.
 * Battery-powered devices require a known level of at least 70%; unknown battery
 * blocks because an unprepared battery can fail mid-update.
 */
export function firmwareUpdateAvailability(
  device: Device,
  connected: boolean
): { allowed: boolean; reason?: string } {
  if (!connected) return { allowed: false, reason: 'Connect to the hub to install firmware updates.' };
  if (!isZigbeeFirmwareDevice(device)) {
    return { allowed: false, reason: 'Firmware updates apply only to Zigbee2MQTT devices.' };
  }
  const firmware = device.firmware;
  if (!firmware || !firmware.otaSupported) {
    return { allowed: false, reason: 'Zigbee2MQTT has not reported OTA support for this device.' };
  }
  if (device.availability === 'offline') {
    return { allowed: false, reason: 'The device is offline. Wake it and try again when it is online.' };
  }
  if (device.availability !== 'online') {
    return { allowed: false, reason: 'Waiting for this device to report before installing an update.' };
  }
  if (firmware.state === 'updating') {
    return { allowed: false, reason: 'An update is already in progress for this device.' };
  }
  if (firmware.state !== 'available') {
    return { allowed: false, reason: 'No firmware update is currently available for this device.' };
  }
  if (firmware.check?.status === 'checking') {
    return { allowed: false, reason: 'Wait for the firmware check to finish before installing.' };
  }
  if (firmware.updateRequest?.state === 'requesting' || firmware.updateRequest?.state === 'aborting') {
    return { allowed: false, reason: 'A firmware update request is already in progress for this device.' };
  }
  if (isBatteryPoweredFirmwareDevice(device)) {
    const percent = firmwareBatteryPercent(device);
    if (percent === undefined) {
      return {
        allowed: false,
        reason: 'Battery-powered device: battery level is unknown. Wake it and ensure at least 70% charge before updating.',
      };
    }
    if (percent < FIRMWARE_MIN_BATTERY_PERCENT) {
      return {
        allowed: false,
        reason: `Battery level is ${Math.round(percent)}%. Charge or replace the battery to at least 70% before updating.`,
      };
    }
  }
  return { allowed: true };
}

/** Whether Abort update can be offered for an actively updating device. */
export function firmwareAbortAvailability(
  device: Device,
  connected: boolean
): { allowed: boolean; reason?: string } {
  if (!connected) return { allowed: false, reason: 'Connect to the hub to abort the firmware update.' };
  if (!isZigbeeFirmwareDevice(device)) {
    return { allowed: false, reason: 'Firmware updates apply only to Zigbee2MQTT devices.' };
  }
  const firmware = device.firmware;
  if (!firmware || !firmware.otaSupported) {
    return { allowed: false, reason: 'Zigbee2MQTT has not reported OTA support for this device.' };
  }
  if (firmware.state !== 'updating') {
    return { allowed: false, reason: 'No firmware update is currently in progress for this device.' };
  }
  if (device.availability === 'offline') {
    return { allowed: false, reason: 'The device is offline. Aborting requires a responsive device.' };
  }
  if (device.availability !== 'online') {
    return { allowed: false, reason: 'Waiting for this device to report before aborting the update.' };
  }
  if (firmware.updateRequest?.state === 'aborting') {
    return { allowed: false, reason: 'An abort request is already in progress for this device.' };
  }
  return { allowed: true };
}

/** Text for the transient install/abort request overlay, or null when absent. */
export function firmwareUpdateRequestText(request: FirmwareUpdateRequest | undefined): string | null {
  if (!request) return null;
  switch (request.state) {
    case 'requesting':
      return 'Requesting firmware update…';
    case 'aborting':
      return 'Aborting firmware update…';
    case 'failed': {
      const detail = firmwareCheckErrorText(request.error);
      return request.action === 'abort' ? `Abort request failed: ${detail}` : `Update request failed: ${detail}`;
    }
  }
}

/** Formats update progress as a percentage, or null when not updating. */
export function firmwareProgressLabel(firmware: FirmwareSummary | undefined): string | null {
  if (!firmware || firmware.state !== 'updating' || firmware.progress === undefined) return null;
  return formatQuantity(firmware.progress, 'percent', { digits: 0 });
}

/** Formats an estimated remaining time without claiming precision. */
export function firmwareRemainingLabel(seconds: number | undefined): string | null {
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return null;
  if (seconds < 60) return 'less than a minute left';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `about ${minutes} min left`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest ? `about ${hours} h ${rest} min left` : `about ${hours} h left`;
}

/** Formats installed/latest versions as opaque text; never compares them. */
export function firmwareVersionsLabel(firmware: FirmwareSummary | undefined): string {
  if (!firmware) return 'Unknown';
  const installed = firmware.installedVersion;
  const latest = firmware.latestVersion;
  if (installed && latest && installed !== latest) return `${installed} → ${latest}`;
  if (installed) return installed;
  if (latest) return `Latest ${latest}`;
  return 'Unknown';
}

/**
 * Returns a safe link target for a check response source, or null when the
 * value is a local path or non-http(s) URL. Callers show null values as text.
 */
export function safeFirmwareSourceUrl(source: string | undefined): string | null {
  if (!source) return null;
  const trimmed = source.trim();
  if (!trimmed || /[\u0000-\u0020\u007f]/.test(trimmed)) return null;
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? trimmed : null;
  } catch {
    return null;
  }
}

const CHECK_ERROR_TEXT: Readonly<Record<string, string>> = {
  timeout: 'The device did not answer in time. Wake it and try again.',
  device_error: 'Zigbee2MQTT reported a check error for this device.',
  invalid_response: 'Zigbee2MQTT returned an unreadable check result.',
};

/** Text for the persisted failure category on the last check attempt. */
export function firmwareCheckErrorText(error: string | undefined): string {
  return (error && CHECK_ERROR_TEXT[error]) || 'The last check did not complete.';
}
