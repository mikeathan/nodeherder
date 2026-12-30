/*
 * Presentation-only device state. `deviceStatus`/`isOnline` remain the command-gating
 * truth; this module answers “what should the UI call this device right now?”.
 *
 * Spec 102 restores snapshots with availability `unknown` and a preserved `last_seen`.
 * A restored value is useful, but it is not current. A short restore grace separates
 * “waiting for the first report” from “not reporting”; confirmed `offline` remains a
 * stronger backend state.
 */
import type { Device } from '@/types/device';
import { DeviceAvailabilityTypes } from '@/types/device.type';
import { isBatteryPowered } from './index';
import { reportAgeMs } from './freshness';

/** Mains-powered restore grace before a restored value becomes “Not reporting”. */
export const MAINS_STARTING_GRACE_MS = 5 * 60 * 1000;
/** Battery-powered restore grace; battery devices may legitimately be silent for longer. */
export const BATTERY_STARTING_GRACE_MS = 60 * 60 * 1000;

export type DevicePresentationStatus =
  | 'online'
  | 'offline'
  | 'disabled'
  | 'unknown'
  | 'starting'
  | 'not-reporting';

/** Text label for each presentation state; colour is never the only signal. */
export const PRESENTATION_LABEL: Readonly<Record<DevicePresentationStatus, string>> = {
  online: 'Online',
  offline: 'Offline',
  disabled: 'Disabled',
  unknown: 'Unknown',
  starting: 'Starting',
  'not-reporting': 'Not reporting',
};

/** Tone names shared with UiChip. */
export const PRESENTATION_TONE: Readonly<Record<DevicePresentationStatus, 'ok' | 'danger' | 'warn' | 'info' | 'muted'>> = {
  online: 'ok',
  offline: 'danger',
  disabled: 'muted',
  unknown: 'muted',
  starting: 'muted',
  'not-reporting': 'warn',
};

/** Short explanatory copy shared by tiles, cards and panel surfaces. */
export const PRESENTATION_DETAIL: Readonly<Record<DevicePresentationStatus, string>> = {
  online: '',
  offline: 'Last seen',
  disabled: '',
  unknown: 'No updates yet',
  starting: 'Waiting for first report',
  'not-reporting': 'Last known',
};

/**
 * Compact visible detail for a tile's one-line meta row. States that show a relative
 * timestamp (`not-reporting`, `offline`) leave this empty; `online` keeps its existing
 * freshness label. The full wording remains in {@link PRESENTATION_DETAIL} for
 * dialogs, cards and screen readers.
 */
export const PRESENTATION_SHORT_DETAIL: Readonly<Record<DevicePresentationStatus, string>> = {
  online: '',
  offline: '',
  disabled: '',
  unknown: 'no updates',
  starting: 'waiting',
  'not-reporting': '',
};

/** Restored/offline values are last-known, never a fresh reading. */
export function isLastKnownStatus(status: DevicePresentationStatus): boolean {
  return status === 'starting' || status === 'not-reporting' || status === 'offline';
}

/**
 * Derives the presentation state. `disabled` wins; confirmed offline/online win next;
 * otherwise `last_seen` and the restore grace decide between waiting and not reporting.
 */
export function presentationStatus(device: Device, disabled: boolean, now: number): DevicePresentationStatus {
  if (disabled) return 'disabled';
  if (device.availability === DeviceAvailabilityTypes.Offline) return 'offline';
  if (device.availability === DeviceAvailabilityTypes.Online) return 'online';
  const age = reportAgeMs(device.last_seen, now);
  if (age === null) return 'unknown';
  const grace = isBatteryPowered(device) ? BATTERY_STARTING_GRACE_MS : MAINS_STARTING_GRACE_MS;
  return age <= grace ? 'starting' : 'not-reporting';
}
