import type { ActionContext, Module } from 'vuex';
import type { RootState } from '@/store/state';
import { parseZigbeeNetworkMapState } from '@/contracts/zigbee-network-map';
import { zigbeeNetworkMapApi } from '@/services/zigbee-network-map.service';
import type { ZigbeeNetworkMapState } from '@/types/zigbee-network-map';
import type { ZigbeeMapModuleState } from './state';

type Context = ActionContext<ZigbeeMapModuleState, RootState>;

function errorMessage(error: unknown, fallback: string): string {
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

/** Mesh-map state module; all HTTP/WS payloads validate before replacing state. */
export const ZigbeeMapModule: Module<ZigbeeMapModuleState, RootState> = {
  namespaced: true,

  state: (): ZigbeeMapModuleState => ({
    data: null,
    loaded: false,
    loading: false,
    loadError: null,
    refreshPending: false,
    refreshError: null,
    generation: 0,
    loadToken: 0,
    refreshToken: 0,
  }),

  getters: {
    /** Current validated map state, or null before any read. */
    state: (state: ZigbeeMapModuleState): ZigbeeNetworkMapState | null => state.data,
    /** True once a state payload has been accepted in this session. */
    loaded: (state: ZigbeeMapModuleState): boolean => state.loaded,
    /** Initial GET read in flight. */
    loading: (state: ZigbeeMapModuleState): boolean => state.loading,
    /** Failure message from the initial GET read. */
    loadError: (state: ZigbeeMapModuleState): string | null => state.loadError,
    /** Refresh HTTP request in flight. */
    refreshPending: (state: ZigbeeMapModuleState): boolean => state.refreshPending,
    /** Failure message from requesting a map. */
    refreshError: (state: ZigbeeMapModuleState): string | null => state.refreshError,
  },

  mutations: {
    /** Validate and accept a pushed or fetched state payload; malformed payloads keep prior state. */
    acceptedState(state: ZigbeeMapModuleState, payload: unknown) {
      const parsed = parseZigbeeNetworkMapState(payload);
      if (!parsed) {
        console.error('Rejected malformed zigbee network map state');
        return;
      }
      state.data = parsed;
      state.loaded = true;
      // A pushed hub state is newer than any in-flight HTTP read/refresh response
      // (they travel on separate connections); invalidate those stale replies.
      state.generation += 1;
      state.loadToken += 1;
      state.refreshToken += 1;
      state.loading = false;
      state.loadError = null;
      state.refreshPending = false;
      state.refreshError = null;
    },
    loadStarted(state: ZigbeeMapModuleState) {
      state.generation += 1;
      state.loadToken += 1;
      state.refreshToken += 1;
      state.loading = true;
      state.loadError = null;
      state.refreshPending = false;
      state.refreshError = null;
    },
    loadAccepted(
      state: ZigbeeMapModuleState,
      { generation, token, data }: { generation: number; token: number; data: ZigbeeNetworkMapState }
    ) {
      if (generation !== state.generation || token !== state.loadToken) return;
      state.data = data;
      state.loaded = true;
      state.loading = false;
      state.loadError = null;
      state.refreshPending = false;
      state.refreshError = null;
    },
    loadFailed(
      state: ZigbeeMapModuleState,
      { generation, token, error }: { generation: number; token: number; error: string }
    ) {
      if (generation !== state.generation || token !== state.loadToken) return;
      state.loading = false;
      state.loadError = error;
    },
    refreshStarted(state: ZigbeeMapModuleState) {
      state.generation += 1;
      state.loadToken += 1;
      state.refreshToken += 1;
      state.loading = false;
      state.loadError = null;
      state.refreshPending = true;
      state.refreshError = null;
    },
    refreshAccepted(
      state: ZigbeeMapModuleState,
      { generation, token, data }: { generation: number; token: number; data: ZigbeeNetworkMapState }
    ) {
      if (generation !== state.generation || token !== state.refreshToken) return;
      state.data = data;
      state.loaded = true;
      state.loading = false;
      state.loadError = null;
      state.refreshPending = false;
      state.refreshError = null;
    },
    refreshFailed(
      state: ZigbeeMapModuleState,
      { generation, token, error }: { generation: number; token: number; error: string }
    ) {
      if (generation !== state.generation || token !== state.refreshToken) return;
      state.refreshPending = false;
      state.refreshError = error;
    },
    /** Clear household topology state on logout/session end and invalidate pending replies. */
    clear(state: ZigbeeMapModuleState) {
      state.data = null;
      state.loaded = false;
      state.loading = false;
      state.loadError = null;
      state.refreshPending = false;
      state.refreshError = null;
      state.generation += 1;
      state.loadToken += 1;
      state.refreshToken += 1;
    },
  },

  actions: {
    /** Read the current in-memory map state; does not request a new map. */
    async load(context: Context): Promise<boolean> {
      const { commit, state } = context;
      if (state.loading) return false;
      commit('loadStarted');
      const generation = state.generation;
      const token = state.loadToken;
      try {
        const data = await zigbeeNetworkMapApi.read();
        commit('loadAccepted', { generation, token, data });
        return true;
      } catch (error) {
        commit('loadFailed', {
          generation,
          token,
          error: errorMessage(error, 'Could not load the Zigbee network map state. Try again.'),
        });
        return false;
      }
    },

    /** Request one fresh map from Zigbee2MQTT; refuses only a duplicate local POST. */
    async refresh(context: Context): Promise<boolean> {
      const { commit, state } = context;
      if (state.refreshPending) return false;
      commit('refreshStarted');
      const generation = state.generation;
      const token = state.refreshToken;
      try {
        const data = await zigbeeNetworkMapApi.refresh();
        commit('refreshAccepted', { generation, token, data });
        return true;
      } catch (error) {
        commit('refreshFailed', {
          generation,
          token,
          error: errorMessage(error, 'Could not request a network map. Try again.'),
        });
        return false;
      }
    },
  },
};
