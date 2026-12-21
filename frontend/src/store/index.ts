import { InjectionKey } from 'vue';
import { createStore, useStore as baseUseStore, Store } from 'vuex';
import { RootState } from './state';
import { HubStateModule as hub } from './modules/hub-state/index';
import { AutomationModule as automations } from './modules/automation/index';
import { WSClientModule as ws } from './modules/ws/index';
import { MetricsModule as metrics } from './modules/metrics/index';
import { ConsoleModule as console } from './modules/console/index';
import { AlertsModule as alerts } from './modules/alerts/index';
import { AuthModule as auth } from './modules/auth';
import { AssistantModule as assistant } from './modules/assistant/index';
import { IntegrationsModule as integrations } from './modules/integrations';
import { HomeModule as home } from './modules/home';
import { GroupsModule as groups } from './modules/groups';
import { ObservationsModule as observations } from './modules/observations';
import { ZigbeeMapModule as zigbeeMap } from './modules/zigbee-map';
import { NotificationsModule as notifications } from './modules/notifications';
import createPersistedState from 'vuex-persistedstate';
import { setDisplayTimeZone } from '@/utils/display-time';

// https://blog.openreplay.com/integrate-vuex-and-typescript/

export const key: InjectionKey<Store<RootState>> = Symbol();

export type StoreType = Store<RootState>;

/**
 * Applies the committed hub display zone. Keeping this in a subscriber means the
 * mutation table stays pure, so snapshot replay can apply mutations to a candidate
 * without changing formatting for the live view.
 */
const displayTimeZonePlugin = (stateStore: Store<RootState>) => {
  stateStore.subscribe((mutation) => {
    if (
      mutation.type !== 'hub/setAppConfig' &&
      mutation.type !== 'hub/resetSnapshot' &&
      mutation.type !== 'hub/clear'
    ) {
      return;
    }
    setDisplayTimeZone(stateStore.getters['hub/timezone'] as string);
  });
};

export const store = createStore<RootState>({
  plugins: [
    (stateStore) =>
      stateStore.subscribe((mutation) => {
        if (mutation.type === 'auth/logout') void stateStore.dispatch('cleanup');
      }),
    displayTimeZonePlugin,
    createPersistedState({
      key: 'nodeherder_auth',
      paths: ['auth.authenticated', 'auth.user'],
    }),
    createPersistedState({
      key: 'nodeherder_assistant',
      paths: ['assistant.activeConversation.id'],
    }),
    createPersistedState({
      key: 'nodeherder_notifications',
      paths: ['notifications.items'],
    }),
  ],
  state: {},
  actions: {
    cleanup({ commit, dispatch }) {
      void dispatch('ws/disconnect');
      commit('hub/clear');
      commit('automations/clear');
      commit('metrics/clear');
      commit('alerts/clear');
      commit('assistant/clear');
      commit('console/clear');
      commit('integrations/clear');
      commit('home/clear');
      commit('groups/clear');
      commit('observations/clear');
      commit('zigbee-map/clear');
      commit('notifications/clear');
      commit('console/setEnabled', false);
    },
  },
  modules: {
    automations,
    metrics,
    console,
    alerts,
    hub,
    ws,
    auth,
    assistant,
    integrations,
    home,
    groups,
    observations,
    'zigbee-map': zigbeeMap,
    notifications,
  },
});

// Connection alerts are no longer produced (spec 074). Purge rows persisted by older builds so the
// inbox does not keep showing a historical “Hub connection lost”.
store.commit('notifications/removeCategory', 'connection');

export function useStore_temp() {
  return baseUseStore(key);
}
