/*
 * Overview selectors (spec 007 FR-05, AC-09) and device-list filtering/sorting.
 * Pure functions of the device list; `isDisabled` is injected so this module never reads the store.
 */
import { Device } from '@/types/device';
import { batteryLevel, compareByName, hasLowBattery, hasWeakLink, isBatteryPowered, linkQuality } from './devices';
import { freshnessPolicy, reportFreshness } from './devices/freshness';
import { presentationStatus } from './devices/presentation';

export type NetworkSummary = {
  total: number;
  online: number;
  offline: number;
  notReporting: number;
  starting: number;
  unknown: number;
  disabled: number;
  zigbeeRouters: number;
  zigbeeEndDevices: number;
  otherProtocols: number;
  weakLink: number;
  lowBattery: number;
};

export function summarizeNetwork(
  devices: Device[],
  isDisabled: (d: Device) => boolean = () => false,
  now: number = Date.now()
): NetworkSummary {
  const zigbee = devices.filter((d) => d.connection_type === 'mqtt');
  const counts = { online: 0, offline: 0, notReporting: 0, starting: 0, unknown: 0, disabled: 0 };
  for (const device of devices) {
    switch (presentationStatus(device, isDisabled(device), now)) {
      case 'online':
        counts.online += 1;
        break;
      case 'offline':
        counts.offline += 1;
        break;
      case 'not-reporting':
        counts.notReporting += 1;
        break;
      case 'starting':
        counts.starting += 1;
        break;
      case 'disabled':
        counts.disabled += 1;
        break;
      default:
        counts.unknown += 1;
    }
  }
  return {
    total: devices.length,
    ...counts,
    zigbeeRouters: zigbee.filter((d) => !isBatteryPowered(d)).length,
    zigbeeEndDevices: zigbee.filter(isBatteryPowered).length,
    otherProtocols: devices.length - zigbee.length,
    weakLink: devices.filter(hasWeakLink).length,
    lowBattery: devices.filter(hasLowBattery).length,
  };
}

export type AttentionReason = 'offline' | 'not-reporting' | 'disabled' | 'low-battery' | 'weak-link';
export type AttentionItem = { device: Device; reason: AttentionReason };

const REASON_RANK: Record<AttentionReason, number> = { offline: 0, 'not-reporting': 1, 'low-battery': 2, 'weak-link': 3, disabled: 4 };

/** One entry per device, most severe reason first, then by name. */
export function needsAttention(devices: Device[], isDisabled: (d: Device) => boolean, now: number = Date.now()): AttentionItem[] {
  const items: AttentionItem[] = [];
  for (const d of devices) {
    const status = presentationStatus(d, isDisabled(d), now);
    const reason: AttentionReason | null =
      status === 'offline' ? 'offline' : status === 'not-reporting' ? 'not-reporting' : status === 'disabled' ? 'disabled' : hasLowBattery(d) ? 'low-battery' : hasWeakLink(d) ? 'weak-link' : null;
    if (reason) items.push({ device: d, reason });
  }
  return items.sort((a, b) => REASON_RANK[a.reason] - REASON_RANK[b.reason] || compareByName(a.device, b.device));
}

export type DeviceFilters = {
  query: string;
  protocol: 'all' | string;
  power: 'all' | 'battery' | 'mains';
  /** Canonical group ID, `'all'`, or `'ungrouped'`. */
  group: string;
  status:
    | 'all'
    | 'online'
    | 'quiet'
    | 'stale'
    | 'offline'
    | 'not-reporting'
    | 'starting'
    | 'unknown'
    | 'disabled'
    | 'attention';
};
export type DeviceSortKey = 'name' | 'signal' | 'battery' | 'lastSeen';
export const DEFAULT_FILTERS: DeviceFilters = { query: '', protocol: 'all', power: 'all', group: 'all', status: 'all' };

/**
 * Filter devices by search, protocol, power, canonical group and presentation status.
 * `groupOf` returns the accepted group ID for one device, or `''` when ungrouped.
 */
export function filterDevices(
  devices: Device[],
  f: DeviceFilters,
  isDisabled: (d: Device) => boolean,
  now: number = Date.now(),
  groupOf: (deviceId: string) => string = () => ''
): Device[] {
  const q = f.query.trim().toLowerCase();
  return devices.filter((d) => {
    if (q && !`${d.friendly_name} ${d.id} ${d.description ?? ''}`.toLowerCase().includes(q)) return false;
    if (f.protocol !== 'all' && d.connection_type !== f.protocol) return false;
    if (f.power !== 'all' && (f.power === 'battery') !== isBatteryPowered(d)) return false;
    if (f.group !== 'all') {
      const assigned = groupOf(d.id);
      if (f.group === 'ungrouped' ? assigned !== '' : assigned !== f.group) return false;
    }
    if (f.status !== 'all') {
      const presentation = presentationStatus(d, isDisabled(d), now);
      if (f.status === 'attention') {
        if (presentation === 'offline' || presentation === 'not-reporting' || presentation === 'disabled') return true;
        if (hasLowBattery(d) || hasWeakLink(d)) return true;
        if (presentation !== 'online') return false;
        const freshness = reportFreshness(d.last_seen, now, freshnessPolicy(d));
        if (freshness === 'quiet' || freshness === 'stale') return true;
        return false;
      }
      if (f.status === 'quiet' || f.status === 'stale') {
        // Freshness is orthogonal to availability; a quiet online device still counts.
        if (presentation !== 'online') return false;
        if (reportFreshness(d.last_seen, now, freshnessPolicy(d)) !== f.status) return false;
      } else if (f.status === 'online' ? presentation !== 'online' : presentation !== f.status) {
        return false;
      }
    }
    return true;
  });
}

/** Ascending = A–Z / weakest signal / lowest battery / most recent first. Missing values always sort last. */
export function sortDevices(devices: Device[], key: DeviceSortKey, ascending = true): Device[] {
  const value: Record<Exclude<DeviceSortKey, 'name'>, (d: Device) => number | null> = {
    signal: linkQuality,
    battery: batteryLevel,
    lastSeen: (d) => {
      const t = Date.parse(d.last_seen);
      return Number.isNaN(t) ? null : -t;
    },
  };
  const dir = ascending ? 1 : -1;
  return [...devices].sort((a, b) => {
    if (key === 'name') return dir * compareByName(a, b);
    const va = value[key](a), vb = value[key](b);
    if (va === null || vb === null) return va === vb ? compareByName(a, b) : va === null ? 1 : -1;
    return dir * (va - vb) || compareByName(a, b);
  });
}
