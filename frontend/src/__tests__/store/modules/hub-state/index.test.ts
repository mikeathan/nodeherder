import { beforeEach, describe, expect, test } from '@jest/globals';
import { store } from '@/store/index';
import { appConfigMutations } from '@/store/modules/hub-state';
import { createAppconfig } from '@/contracts/settings';
import { getDisplayTimeZone, setDisplayTimeZone } from '@/utils/display-time';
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

describe('display timezone plugin', () => {
  beforeEach(() => {
    store.commit('hub/clear');
    setDisplayTimeZone(undefined);
  });

  test('a committed app config applies the hub zone', () => {
    const config = createAppconfig();
    config.hub.timezone = 'Europe/Berlin';
    store.commit('hub/setAppConfig', config);
    expect(getDisplayTimeZone()).toBe('Europe/Berlin');
  });

  test('reset and clear return formatting to the browser zone', () => {
    const config = createAppconfig();
    config.hub.timezone = 'Europe/Berlin';
    store.commit('hub/setAppConfig', config);
    store.commit('hub/resetSnapshot');
    expect(getDisplayTimeZone()).toBeUndefined();
  });

  test('replay mutation tables do not change live formatting', () => {
    setDisplayTimeZone('Europe/Berlin');
    const candidate = { appConfig: createAppconfig() };
    const config = createAppconfig();
    config.hub.timezone = 'America/New_York';
    appConfigMutations.setAppConfig(candidate, config);
    expect(getDisplayTimeZone()).toBe('Europe/Berlin');
  });
});

describe('notifyConfig defaults', () => {
  test('device alert opt-ins default off and saved projections round-trip', () => {
    store.commit('hub/clear');
    expect(store.getters['hub/notifyConfig']).toEqual({
      enabled: false,
      serverUrl: 'https://ntfy.sh',
      topic: '',
      healthAlerts: true,
      deviceOfflineAlerts: false,
      deviceBatteryAlerts: false,
    });
    store.commit('hub/setNotifyConfig', {
      enabled: true,
      serverUrl: 'https://ntfy.example.com',
      topic: 'home-alerts',
      healthAlerts: true,
      deviceOfflineAlerts: true,
      deviceBatteryAlerts: false,
    });
    expect(store.getters['hub/notifyConfig']).toMatchObject({ deviceOfflineAlerts: true, deviceBatteryAlerts: false });
  });

  test('normalizes legacy notify snapshots missing device alert opt-ins', () => {
    store.commit('hub/clear');
    const config = createAppconfig();
    (config.hub as unknown as { notify: unknown }).notify = {
      enabled: true,
      serverUrl: 'https://ntfy.example.com',
      topic: 'home-alerts',
      healthAlerts: false,
    };
    store.commit('hub/setAppConfig', config);
    expect(store.getters['hub/notifyConfig']).toEqual({
      enabled: true,
      serverUrl: 'https://ntfy.example.com',
      topic: 'home-alerts',
      healthAlerts: false,
      deviceOfflineAlerts: false,
      deviceBatteryAlerts: false,
    });
  });
});

describe('energyTariff getter', () => {
  test('returns null for absent or malformed saved tariffs and parses valid ones', () => {
    store.commit('hub/clear');
    expect(store.getters['hub/energyTariff']).toBeNull();
    const config = createAppconfig();
    (config.hub as unknown as { energyTariff: unknown }).energyTariff = { currency: 'GBP', unitRate: -1 };
    store.commit('hub/setAppConfig', config);
    expect(store.getters['hub/energyTariff']).toBeNull();

    store.commit('hub/setEnergyTariff', {
      currency: 'GBP',
      unitRate: 0.3269,
      standingChargePerDay: 0.5477,
      source: { kind: 'manual', label: 'Manual' },
    });
    expect(store.getters['hub/energyTariff']).toEqual({
      currency: 'GBP',
      unitRate: 0.3269,
      standingChargePerDay: 0.5477,
      source: { kind: 'manual', label: 'Manual' },
    });
    store.commit('hub/setEnergyTariff', null);
    expect(store.getters['hub/energyTariff']).toBeNull();
  });
});
