import { beforeEach, describe, expect, test } from '@jest/globals';
import { store } from '@/store/index';
import { default as hubState } from '../../../../../../docs/hub_state.json';

const snapshot = JSON.parse(JSON.stringify((hubState as { payload: { devices: unknown[]; config: unknown } }).payload));

describe('hub data-sync timestamp', () => {
  beforeEach(() => {
    store.commit('hub/clear');
  });

  test('is recorded by init and visible through the getter', () => {
    expect(store.getters['hub/lastSyncedAt']()).toBeNull();
    store.dispatch('hub/init', snapshot);
    expect(store.getters['hub/lastSyncedAt']()).toEqual(expect.any(Number));
  });

  test('is cleared with the snapshot so a logged-out shell cannot claim fresh data', () => {
    store.dispatch('hub/init', snapshot);
    store.commit('hub/resetSnapshot');
    expect(store.getters['hub/lastSyncedAt']()).toBeNull();
  });
});

function health() {
  return {
    status: 'ok',
    generatedAt: '2026-12-05T12:00:00Z',
    uptimeSeconds: 60,
    version: '1.2.3',
    mqtt: { status: 'connected', connected: true, reconnects: 0, lastConnectedAt: null, lastErrorAt: null, lastError: null, lastMessageAt: null },
    zigbee2mqtt: { status: 'ok', state: 'online', stateAt: null, lastDevicesAt: null },
    storage: {
      status: 'ok', entries: [], dataDirBytes: 0, diskFreeBytes: 0, diskTotalBytes: 0,
      metricsRetentionDays: 0, positionsRetentionDays: 0, lowDisk: false,
      lastMetricsPruneAt: null, lastMetricsPruneError: null,
    },
    lanes: { busy: 0, queued: 0, capacity: 0, rejected: 0 },
    websocket: { sessionErrors: 0, clientDrops: 0, droppedFrames: 0, oversizedFrames: 0 },
    integrations: { status: 'ok', available: true, queueDepth: 0, running: 0, capacity: 0, error: null },
  };
}

describe('hub system health', () => {
  beforeEach(() => {
    store.commit('hub/clear');
  });

  test('accepts a validated snapshot and ignores malformed payloads', () => {
    store.commit('hub/setSystemHealth', health());
    expect(store.getters['hub/systemHealth']().status).toBe('ok');
    store.commit('hub/setSystemHealth', { status: 'degraded' });
    expect(store.getters['hub/systemHealth']().status).toBe('ok');
  });

  test('is cleared on logout but survives a snapshot reset', () => {
    store.commit('hub/setSystemHealth', health());
    store.commit('hub/resetSnapshot');
    expect(store.getters['hub/systemHealth']()).not.toBeNull();
    store.commit('hub/clear');
    expect(store.getters['hub/systemHealth']()).toBeNull();
  });
});
