import { createStore } from 'vuex';
import { ZigbeeMapModule } from '@/store/modules/zigbee-map';
import type { ZigbeeMapModuleState } from '@/store/modules/zigbee-map/state';
import { zigbeeNetworkMapApi } from '@/services/zigbee-network-map.service';
import type { ZigbeeNetworkMapState } from '@/types/zigbee-network-map';

const stateFixture = (
  status: ZigbeeNetworkMapState['status'] = 'ready',
  friendlyName = 'Coordinator'
): ZigbeeNetworkMapState => ({
  status,
  ...(status === 'ready'
    ? {
        map: {
          nodes: [
            { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName, model: '', manufacturer: '' },
          ],
          links: [],
        },
        updatedAt: '2026-12-20T12:00:00Z',
      }
    : {}),
});

function fixture() {
  return createStore({ modules: { 'zigbee-map': ZigbeeMapModule } });
}
const state = (store: ReturnType<typeof fixture>) => (store.state as { 'zigbee-map': ZigbeeMapModuleState })['zigbee-map'];

afterEach(() => jest.restoreAllMocks());

test('load accepts a validated snapshot and clears loading', async () => {
  const store = fixture();
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockResolvedValue(stateFixture());
  await expect(store.dispatch('zigbee-map/load')).resolves.toBe(true);
  expect(state(store).data).toEqual(stateFixture());
  expect(state(store).loaded).toBe(true);
  expect(state(store).loading).toBe(false);
});

test('clear invalidates a late read so logout never publishes topology', async () => {
  const store = fixture();
  let finish!: (value: ZigbeeNetworkMapState) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      })
  );
  const pending = store.dispatch('zigbee-map/load');
  store.commit('zigbee-map/clear');
  finish(stateFixture());
  await pending;
  expect(state(store).data).toBeNull();
  expect(state(store).loaded).toBe(false);
  expect(state(store).loading).toBe(false);
});

test('malformed pushed state is rejected while prior state remains', () => {
  const store = fixture();
  store.commit('zigbee-map/acceptedState', stateFixture());
  store.commit('zigbee-map/acceptedState', { status: 'ready', map: [] });
  expect(state(store).data).toEqual(stateFixture());
});

test('refresh refuses duplicate pending but allows retrying a stale requesting state', async () => {
  const store = fixture();
  let reject!: (error: Error) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockImplementation(
    () =>
      new Promise((_resolve, fail) => {
        reject = fail;
      })
  );
  const pending = store.dispatch('zigbee-map/refresh');
  await expect(store.dispatch('zigbee-map/refresh')).resolves.toBe(false);
  reject(new Error('The MQTT broker is not connected.'));
  await expect(pending).resolves.toBe(false);
  expect(state(store).refreshPending).toBe(false);
  expect(state(store).refreshError).toBe('The MQTT broker is not connected.');

  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockResolvedValue(stateFixture('ready'));
  store.commit('zigbee-map/acceptedState', stateFixture('requesting'));
  await expect(store.dispatch('zigbee-map/refresh')).resolves.toBe(true);
  expect(state(store).data?.status).toBe('ready');
});

test('load and refresh supersede each other without leaving pending flags or errors stuck', async () => {
  const store = fixture();
  let resolveRefresh!: (value: ZigbeeNetworkMapState) => void;
  let rejectRefresh!: (error: Error) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockImplementation(
    () =>
      new Promise((resolve, reject) => {
        resolveRefresh = resolve;
        rejectRefresh = reject;
      })
  );
  const pendingRefresh = store.dispatch('zigbee-map/refresh');
  const refreshedError = new Error('stale refresh failed');
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockResolvedValue(stateFixture('ready', 'Loaded Coordinator'));
  await store.dispatch('zigbee-map/load');
  rejectRefresh(refreshedError);
  await pendingRefresh;
  expect(state(store).data?.map?.nodes[0].friendlyName).toBe('Loaded Coordinator');
  expect(state(store).refreshPending).toBe(false);
  expect(state(store).refreshError).toBeNull();
  expect(state(store).loading).toBe(false);
  void resolveRefresh;

  let resolveLoad!: (value: ZigbeeNetworkMapState) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveLoad = resolve;
      })
  );
  const pendingLoad = store.dispatch('zigbee-map/load');
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockResolvedValue(stateFixture('ready', 'Refreshed Coordinator'));
  await store.dispatch('zigbee-map/refresh');
  resolveLoad(stateFixture('ready', 'Stale load Coordinator'));
  await pendingLoad;
  expect(state(store).data?.map?.nodes[0].friendlyName).toBe('Refreshed Coordinator');
  expect(state(store).loading).toBe(false);
  expect(state(store).loadError).toBeNull();
});

test('a successful state operation clears the opposite local error banner', async () => {
  const store = fixture();
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockRejectedValueOnce(new Error('refresh failed'));
  await store.dispatch('zigbee-map/refresh');
  expect(state(store).refreshError).toBe('refresh failed');
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockResolvedValue(stateFixture('ready'));
  await store.dispatch('zigbee-map/load');
  expect(state(store).refreshError).toBeNull();
  expect(state(store).loadError).toBeNull();

  jest.spyOn(zigbeeNetworkMapApi, 'read').mockRejectedValueOnce(new Error('load failed'));
  await store.dispatch('zigbee-map/load');
  expect(state(store).loadError).toBe('load failed');
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockResolvedValue(stateFixture('ready'));
  await store.dispatch('zigbee-map/refresh');
  expect(state(store).loadError).toBeNull();
  expect(state(store).refreshError).toBeNull();
});

test('refresh accepted state converges and clears the local error', async () => {
  const store = fixture();
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockResolvedValue(stateFixture('requesting'));
  await expect(store.dispatch('zigbee-map/refresh')).resolves.toBe(true);
  expect(state(store).data?.status).toBe('requesting');
  expect(state(store).refreshError).toBeNull();
});

test('a newer WS push fences an older in-flight refresh response', async () => {
  const store = fixture();
  let resolveRefresh!: (value: ZigbeeNetworkMapState) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'refresh').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveRefresh = resolve;
      })
  );
  const pending = store.dispatch('zigbee-map/refresh');
  const pushed = stateFixture('ready', 'New Coordinator');
  store.commit('zigbee-map/acceptedState', pushed);
  resolveRefresh(stateFixture('requesting'));
  await pending;
  expect(state(store).data).toEqual(pushed);
  expect(state(store).refreshPending).toBe(false);
});

test('a newer WS push fences an older in-flight initial load response', async () => {
  const store = fixture();
  let resolveLoad!: (value: ZigbeeNetworkMapState) => void;
  jest.spyOn(zigbeeNetworkMapApi, 'read').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveLoad = resolve;
      })
  );
  const pending = store.dispatch('zigbee-map/load');
  const pushed = stateFixture('ready', 'New Coordinator');
  store.commit('zigbee-map/acceptedState', pushed);
  resolveLoad(stateFixture('ready', 'Old Coordinator'));
  await pending;
  expect(state(store).data).toEqual(pushed);
  expect(state(store).loading).toBe(false);
});
