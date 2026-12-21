import { describe, expect, test } from '@jest/globals';
import { DEFAULT_FILTERS, filterDevices, needsAttention, sortDevices, summarizeNetwork } from '@/domain/network';
import { device, expose, hubDevices } from '../helpers/devices';
import { deviceStatus } from '@/domain/devices';

const NOW = Date.parse('2026-12-10T12:00:00Z');
const ago = (ms: number) => new Date(NOW - ms).toISOString();

const never = () => false;

describe('network summary', () => {
  test('counts the fixture network', () => {
    const s = summarizeNetwork(hubDevices());
    expect(s.total).toBe(13);
    expect(s.online + s.offline).toBe(13);
    expect(s.notReporting).toBe(0);
    expect(s.starting).toBe(0);
    expect(s.unknown).toBe(0);
    expect(s.disabled).toBe(0);
    expect(s.zigbeeRouters + s.zigbeeEndDevices).toBe(13);
    expect(s.otherProtocols).toBe(0);
  });
  test('weak link and low battery', () => {
    const s = summarizeNetwork([device('a', {}, [expose('linkquality', { data: 10 })]), device('b', { power_source: 'battery', connection_type: 'http' }, [expose('battery', { data: 5 })])]);
    expect(s).toMatchObject({ weakLink: 1, lowBattery: 1, zigbeeRouters: 1, otherProtocols: 1 });
  });
});

describe('needs attention', () => {
  test('orders offline, low battery, weak link, disabled, then by name', () => {
    const items = needsAttention(
      [device('weak', {}, [expose('linkquality', { data: 3 })]), device('dis'), device('off', { availability: 'offline' as never }), device('bat', {}, [expose('battery', { data: 2 })]), device('fine')],
      (d) => d.id === 'dis'
    );
    expect(items.map((i) => [i.device.id, i.reason])).toEqual([['off', 'offline'], ['bat', 'low-battery'], ['weak', 'weak-link'], ['dis', 'disabled']]);
  });
});

describe('filter and sort', () => {
  const list = [
    device('z1', { friendly_name: 'Garage weather', connection_type: 'http', last_seen: '2026-10-10T10:05:00Z' }, [expose('rssi', { data: -60 })]),
    device('z2', { friendly_name: 'attic light', power_source: 'battery', availability: 'offline' as never, last_seen: '2026-10-10T09:00:00Z' }, [expose('linkquality', { data: 80 }), expose('battery', { data: 50 })]),
    device('z3', { friendly_name: 'Bedroom valve', power_source: 'battery', last_seen: 'not a date' }, [expose('linkquality', { data: 20 }), expose('battery', { data: 10 })]),
  ];
  test('query matches name, id and description; protocol, power and status filters', () => {
    expect(filterDevices(list, { ...DEFAULT_FILTERS, query: 'ATTIC' }, never).map((d) => d.id)).toEqual(['z2']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, protocol: 'http' }, never).map((d) => d.id)).toEqual(['z1']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, power: 'mains' }, never).map((d) => d.id)).toEqual(['z1']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, status: 'offline' }, never).map((d) => d.id)).toEqual(['z2']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, status: 'disabled' }, (d) => d.id === 'z3').map((d) => d.id)).toEqual(['z3']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, status: 'online' }, (d) => d.id === 'z3').map((d) => d.id)).toEqual(['z1']);
  });
  test('group filter composes with other filters and distinguishes Ungrouped', () => {
    const groupOf = (id: string) => ({ z1: 'attic', z2: 'living' })[id] ?? '';
    expect(filterDevices(list, { ...DEFAULT_FILTERS, group: 'attic' }, never, NOW, groupOf).map((d) => d.id)).toEqual(['z1']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, group: 'living', status: 'offline' }, never, NOW, groupOf).map((d) => d.id)).toEqual(['z2']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, group: 'ungrouped' }, never, NOW, groupOf).map((d) => d.id)).toEqual(['z3']);
    expect(filterDevices(list, { ...DEFAULT_FILTERS, group: 'missing' }, never, NOW, groupOf)).toEqual([]);
  });
  test('not-reporting is separate from offline and included in attention', () => {
    const notReporting = device('nr', { availability: 'unknown' as never, last_seen: ago(22 * 60 * 1000) });
    const starting = device('st', { availability: 'unknown' as never, last_seen: ago(2 * 60 * 1000) });
    const unknown = device('u', { availability: 'unknown' as never, last_seen: '' });
    expect(summarizeNetwork([notReporting, starting, unknown], never, NOW)).toMatchObject({
      total: 3,
      notReporting: 1,
      starting: 1,
      unknown: 1,
      offline: 0,
    });
    expect(needsAttention([notReporting, starting, unknown], never, NOW)).toEqual([
      expect.objectContaining({ device: expect.objectContaining({ id: 'nr' }), reason: 'not-reporting' }),
    ]);
    expect(filterDevices([notReporting, starting, unknown], { ...DEFAULT_FILTERS, status: 'not-reporting' }, never, NOW).map((d) => d.id)).toEqual(['nr']);
    expect(filterDevices([notReporting, starting, unknown], { ...DEFAULT_FILTERS, status: 'attention' }, never, NOW).map((d) => d.id)).toEqual(['nr']);
  });

  test('freshness filters never reclassify availability', () => {
    const now = Date.parse('2026-10-10T12:00:00Z');
    const quiet = device('q', { last_seen: '2026-10-10T09:00:00Z' });
    const stale = device('s', { last_seen: '2026-10-10T05:00:00Z' });
    const fresh = device('f', { last_seen: '2026-10-10T11:59:00Z' });
    const offline = device('o', { availability: 'offline' as never, last_seen: '2026-10-10T09:00:00Z' });
    expect(filterDevices([quiet, stale, fresh, offline], { ...DEFAULT_FILTERS, status: 'quiet' }, never, now).map((d) => d.id)).toEqual(['q']);
    expect(filterDevices([quiet, stale, fresh, offline], { ...DEFAULT_FILTERS, status: 'stale' }, never, now).map((d) => d.id)).toEqual(['s']);
    expect(filterDevices([quiet, stale, fresh, offline], { ...DEFAULT_FILTERS, status: 'attention' }, never, now).map((d) => d.id)).toEqual(['q', 's', 'o']);
    expect(deviceStatus(quiet, false)).toBe('online');
  });

  test('sorts by name case-insensitively, signal/battery with missing last both directions, recent first', () => {
    expect(sortDevices(list, 'name').map((d) => d.id)).toEqual(['z2', 'z3', 'z1']);
    expect(sortDevices(list, 'name', false).map((d) => d.id)).toEqual(['z1', 'z3', 'z2']);
    expect(sortDevices(list, 'signal').map((d) => d.id)).toEqual(['z3', 'z2', 'z1']);
    expect(sortDevices(list, 'signal', false).map((d) => d.id)).toEqual(['z2', 'z3', 'z1']);
    expect(sortDevices(list, 'battery').map((d) => d.id)).toEqual(['z3', 'z2', 'z1']);
    expect(sortDevices(list, 'lastSeen').map((d) => d.id)).toEqual(['z1', 'z2', 'z3']);
  });
});
