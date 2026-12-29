/*
 * Runtime validation for Zigbee firmware summaries (spec 156). Payloads cross
 * WebSocket and hub-state HTTP boundaries; malformed firmware is rejected or
 * degraded without corrupting the rest of the device.
 */
import type {
  FirmwareCheck,
  FirmwareCheckError,
  FirmwareCheckStatus,
  FirmwareState,
  FirmwareSummary,
  FirmwareUpdateAction,
  FirmwareUpdateRequest,
  FirmwareUpdateRequestState,
} from '@/types/device';

const FIRMWARE_STATES: readonly FirmwareState[] = ['idle', 'available', 'scheduled', 'updating', 'unknown'];
const CHECK_STATUSES: readonly FirmwareCheckStatus[] = ['idle', 'checking', 'failed'];
const CHECK_ERRORS: readonly FirmwareCheckError[] = ['timeout', 'device_error', 'invalid_response'];
const UPDATE_REQUEST_STATES: readonly FirmwareUpdateRequestState[] = ['requesting', 'aborting', 'failed'];
const UPDATE_REQUEST_ACTIONS: readonly FirmwareUpdateAction[] = ['update', 'abort'];
const MAX_VERSION = 64;
const MAX_SOURCE = 2048;
const MAX_NOTES = 4000;
const MAX_METADATA = 120;
const MAX_REMAINING = 604800;

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function runeLength(value: string): number {
  return Array.from(value).length;
}

function hasDisallowedControl(value: string): boolean {
  return /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(value);
}

/** Returns a bounded string, or undefined when the value is missing or invalid. */
function text(value: unknown, max: number, allowNewlines = false): string | undefined {
  if (typeof value !== 'string') return undefined;
  const trimmed = value.trim();
  if (!trimmed || runeLength(trimmed) > max) return undefined;
  if (allowNewlines ? hasDisallowedControl(trimmed) : /[\u0000-\u001f\u007f]/.test(trimmed)) return undefined;
  return trimmed;
}

function timestamp(value: unknown): string | undefined {
  if (typeof value !== 'string' || !value.trim() || !Number.isFinite(Date.parse(value))) return undefined;
  return value;
}

function boundedNumber(value: unknown, min: number, max: number): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) && value >= min && value <= max ? value : undefined;
}

function optionalBoolean(value: unknown): boolean | undefined {
  return typeof value === 'boolean' ? value : undefined;
}

function parseCheck(value: unknown): FirmwareCheck | undefined {
  const source = record(value);
  if (!source) return undefined;
  if (typeof source.status !== 'string' || !(CHECK_STATUSES as readonly string[]).includes(source.status)) {
    return undefined;
  }
  const status = source.status as FirmwareCheckStatus;
  const check: FirmwareCheck = { status };
  const checkedAt = timestamp(source.checkedAt);
  if (checkedAt) check.checkedAt = checkedAt;
  if (status === 'checking') return check;
  if (status === 'failed') {
    if (typeof source.error === 'string' && (CHECK_ERRORS as readonly string[]).includes(source.error)) {
      check.error = source.error as FirmwareCheckError;
    }
    return check;
  }
  const updateAvailable = optionalBoolean(source.updateAvailable);
  if (updateAvailable !== undefined) check.updateAvailable = updateAvailable;
  const downgrade = optionalBoolean(source.downgrade);
  if (downgrade !== undefined) check.downgrade = downgrade;
  const checkSource = text(source.source, MAX_SOURCE);
  if (checkSource) check.source = checkSource;
  const notes = text(source.releaseNotes, MAX_NOTES, true);
  if (notes) check.releaseNotes = notes;
  return check;
}

/**
 * Parses an untrusted firmware summary from device ingress. Returns undefined
 * when the required shape is invalid so callers drop the firmware field while
 * keeping the surrounding device usable. Optional invalid fields are omitted.
 */
export function parseFirmwareSummary(value: unknown): FirmwareSummary | undefined {
  const source = record(value);
  if (!source) return undefined;
  if (source.version !== 1 || typeof source.otaSupported !== 'boolean') return undefined;
  const state =
    typeof source.state === 'string' && (FIRMWARE_STATES as readonly string[]).includes(source.state)
      ? (source.state as FirmwareState)
      : 'unknown';
  const summary: FirmwareSummary = {
    version: 1,
    otaSupported: source.otaSupported,
    state,
  };
  const manufacturer = text(source.manufacturer, MAX_METADATA);
  if (manufacturer) summary.manufacturer = manufacturer;
  const model = text(source.model, MAX_METADATA);
  if (model) summary.model = model;
  const installed = text(source.installedVersion, MAX_VERSION);
  if (installed) summary.installedVersion = installed;
  const latest = text(source.latestVersion, MAX_VERSION);
  if (latest) summary.latestVersion = latest;
  const reportReceivedAt = timestamp(source.reportReceivedAt);
  if (reportReceivedAt) summary.reportReceivedAt = reportReceivedAt;
  if (state === 'updating') {
    const progress = boundedNumber(source.progress, 0, 100);
    if (progress !== undefined) summary.progress = progress;
    const remaining = boundedNumber(source.remainingSeconds, 0, MAX_REMAINING);
    if (remaining !== undefined) summary.remainingSeconds = Math.round(remaining);
  }
  const check = parseCheck(source.check);
  if (check) summary.check = check;
  const updateRequest = parseUpdateRequest(source.updateRequest);
  if (updateRequest) summary.updateRequest = updateRequest;
  return summary;
}

function parseUpdateRequest(value: unknown): FirmwareUpdateRequest | undefined {
  const source = record(value);
  if (!source) return undefined;
  if (typeof source.state !== 'string' || !(UPDATE_REQUEST_STATES as readonly string[]).includes(source.state)) {
    return undefined;
  }
  const request: FirmwareUpdateRequest = { state: source.state as FirmwareUpdateRequestState };
  if (typeof source.action === 'string' && (UPDATE_REQUEST_ACTIONS as readonly string[]).includes(source.action)) {
    request.action = source.action as FirmwareUpdateAction;
  }
  if (typeof source.error === 'string' && (CHECK_ERRORS as readonly string[]).includes(source.error)) {
    request.error = source.error as FirmwareCheckError;
  }
  return request;
}
