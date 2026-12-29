import type { Module, MutationTree } from 'vuex';
import type { RootState } from '../../state';
import type { HubStateModuleState } from './state';
import type { HubLoadStatus, HubStateSnapshot } from '@/types/hub.type';
import type { Device, Devices, DeviceMap, DeviceUpdate } from '../../../types/device';
import type {
  AppConfig,
  BridgeSettingsType,
  DashboardGroup,
  DashboardGroups,
  DeviceConfig,
  EnergyTariffType,
  HistorySettingsType,
  HubLocationType,
  HubSettingsType,
  NotifyConfigType,
  AssistantSettingsType,
  LoggerSettingsType,
  MCPStatusType,
} from '../../../types/settings.type';
import type { KeyValuePair } from '@/types/types.type';
import type { SpatialFrame } from '@/types/spatial';
import { createAppconfig, DEFAULT_MQTT_BASE_TOPIC } from '@/contracts/settings';
import { DEFAULT_NOTIFY_CONFIG, parseNotifyConfig } from '@/contracts/notify';
import { parseEnergyTariff } from '@/domain/power/tariff';
import { parseFirmwareSummary } from '@/contracts/firmware';
import { parseSystemHealth } from '@/contracts/system-health';
import { parseSpatialFrame } from '@/domain/spatial/frames';
import type { SystemHealth } from '@/types/system-health';

/** Parses external firmware data at ingress; invalid summaries are dropped, never trusted. */
function withValidatedFirmware(device: Device): Device {
  const raw = (device as Device & { firmware?: unknown }).firmware;
  if (raw === undefined) return device;
  const firmware = parseFirmwareSummary(raw);
  if (firmware) return { ...device, firmware };
  const cleaned = { ...device } as Device & { firmware?: unknown };
  delete cleaned.firmware;
  return cleaned;
}

// Shared by live Vuex commits and recovery replay; config changes have one implementation.
export const appConfigMutations: MutationTree<Pick<HubStateModuleState, 'appConfig'>> = {
  setMCPSettings(state, enabled: boolean) {
    if (state.appConfig.hub.mcp) {
      state.appConfig.hub.mcp.enabled = enabled;
    }
  },
  setAppConfig(state, config: AppConfig) {
    state.appConfig = config;
  },
  /** Applies one saved notification projection without waiting for a broadcast. */
  setNotifyConfig(state, config: NotifyConfigType) {
    state.appConfig.hub.notify = config;
  },
  /** Applies one saved tariff projection without waiting for the appConfig broadcast. */
  setEnergyTariff(state, tariff: EnergyTariffType | null) {
    state.appConfig.hub.energyTariff = tariff;
  },
  setDeviceDefaults(state, defaults: DeviceConfig) {
    state.appConfig.hub.devices.defaults = defaults;
  },
  removeDeviceConfigOverride(state, id: string) {
    delete state.appConfig.hub.devices.overrides[id];
  },
  setDeviceConfigOverride(state, setting: DeviceConfig) {
    state.appConfig.hub.devices.overrides[setting.id] = setting;
  },
  setDashboardGroups(state, dashboardGroups: DashboardGroups) {
    state.appConfig.hub.dashboardGroups = dashboardGroups;
  },
  setDashboardGroup(state, dashboardGroup: DashboardGroup) {
    state.appConfig.hub.dashboardGroups[dashboardGroup.name] = dashboardGroup;
  },
  renameDashboardGroup(state, { oldName, newName }: { oldName: string; newName: string }) {
    const groups = state.appConfig.hub.dashboardGroups;
    const group = groups[oldName];
    if (!group || oldName === newName) return;
    delete groups[oldName];
    groups[newName] = { ...group, name: newName };
  },
  removeDashboardGroup(state, name: string) {
    delete state.appConfig.hub.dashboardGroups[name];
  },
  setHistorySettings(state, historySetting: HistorySettingsType) {
    state.appConfig.hub.history = historySetting;
  },
  setAssistantSettings(state, assistantSettings: AssistantSettingsType) {
    state.appConfig.hub.assistant.url = assistantSettings.url;
  },
  setLoggerSettings(state, loggerSettings: LoggerSettingsType) {
    state.appConfig.hub.logger = loggerSettings;
  },
  setBridgeSettings(state, bridgeSettings: BridgeSettingsType) {
    state.appConfig.bridge = bridgeSettings;
  },
};

export const HubStateModule: Module<HubStateModuleState, RootState> = {
  namespaced: true,

  state: () => ({
    deviceMap: {} as DeviceMap,
    spatialFrames: {},
    appConfig: createAppconfig(),
    initialized: false,
    loadStatus: 'idle',
    lastSyncedAt: null,
    mcpStatus: null as MCPStatusType | null,
    systemHealth: null as SystemHealth | null,
  }),

  getters: {
    loadStatus: (state) => state.loadStatus,
    isInitialized: (state) => (): boolean => state.initialized,
    /** Epoch ms of the last accepted data sync; null before init. Display-only. */
    lastSyncedAt: (state) => (): number | null => state.lastSyncedAt,

    // Device getters
    /**
     * All devices as a Vuex-cached array. State mutations replace `deviceMap` entries
     * or the map itself, so Vuex re-evaluates this only when the inventory changes.
     */
    devices: (state): Devices => {
      return Object.values(state.deviceMap) as Devices;
    },
    /** The device index by friendly name; read directly instead of a lookup closure. */
    deviceMap: (state): DeviceMap => state.deviceMap,
    /** Latest validated spatial frame for one device, or undefined before the first frame. */
    spatialFrame:
      (state) =>
      (id: string): SpatialFrame | undefined => {
        return state.spatialFrames[id];
      },
    deviceExists:
      (state) =>
      (id: string): boolean => {
        return state.deviceMap[id] != null;
      },

    deviceDefaults: (state) => (): DeviceConfig => {
      return state.appConfig?.hub.devices?.defaults;
    },

    mcpConfig: (state) => (): boolean => {
      return state.appConfig?.hub.mcp?.enabled;
    },

    // AppConfig getters
    history: (state) => (): HistorySettingsType => {
      return state.appConfig.hub.history;
    },
    assistant: (state) => (): AssistantSettingsType => state.appConfig.hub.assistant,
    logger: (state) => (): LoggerSettingsType => state.appConfig.hub.logger,
    /** IANA display zone; empty means the view falls back to the browser zone. */
    timezone: (state): string => state.appConfig.hub?.timezone ?? '',
    /** Picked hub place for sun triggers (spec 104); null when unset. */
    hubLocation: (state): HubLocationType | null => state.appConfig.hub?.location ?? null,
    /** Outbound notification settings (spec 105/134); normalized or disabled defaults when absent. */
    notifyConfig: (state): NotifyConfigType =>
      parseNotifyConfig(state.appConfig.hub?.notify) ?? { ...DEFAULT_NOTIFY_CONFIG },
    /** Saved hub electricity tariff, or null when none is configured or stored value is invalid. */
    energyTariff: (state): EnergyTariffType | null => parseEnergyTariff(state.appConfig.hub?.energyTariff) ?? null,
    /** Zigbee2MQTT topic prefix shown in settings. */
    mqttBaseTopic: (state): string => state.appConfig.mqtt?.baseTopic ?? DEFAULT_MQTT_BASE_TOPIC,
    bridge: (state) => (): BridgeSettingsType => state.appConfig.bridge,
    dashboardGroups: (state) => (): DashboardGroups => state.appConfig.hub.dashboardGroups,
    mcpStatus: (state) => (): MCPStatusType | null => state.mcpStatus,
    /** Latest aggregate health snapshot, or null before the hub answers. */
    systemHealth: (state) => (): SystemHealth | null => state.systemHealth,
    findDeviceSetting:
      (state) =>
      (id: string): DeviceConfig | undefined => {
        var override = state.appConfig?.hub.devices?.overrides?.[id];
        var defaults = state.appConfig?.hub.devices?.defaults;
        return override ?? defaults;
      },
    hasDeviceConfigOverride:
      (state) =>
      (id: string): boolean => {
        return state.appConfig?.hub.devices?.overrides?.[id] != null;
      },
  },

  mutations: {
    // Device mutations
    addDevice(state, device: Device) {
      state.deviceMap[device.id] = withValidatedFirmware(device);
    },
    setDevices(state, devices: Devices) {
      // clear the device map
      Object.entries(state.deviceMap).forEach(([key, value]) => {
        delete state.deviceMap[key];
      });

      devices.forEach((device: Device) => {
        state.deviceMap[device.id] = withValidatedFirmware(device);
      });

      // A frame describes a device that must still exist; keep the map bounded to the list.
      const known = new Set(devices.map((device) => device.id));
      Object.keys(state.spatialFrames).forEach((id) => {
        if (!known.has(id)) delete state.spatialFrames[id];
      });
    },
    /**
     * Stores one validated spatial frame. The payload is external data, so it is parsed
     * here before it can reach view state; frames for unknown devices are ignored rather
     * than inventing a device entry.
     */
    updateSpatialTargets(state, payload: unknown) {
      const frame = parseSpatialFrame(payload);
      if (!frame || !state.deviceMap[frame.id]) return;
      state.spatialFrames[frame.id] = frame;
    },

    updateDevice(state, deviceUpdate: DeviceUpdate) {
      const current = state.deviceMap[deviceUpdate.id];
      if (!current) {
        console.error('device ', deviceUpdate.id, ' not found');
        return;
      }
      // Create a shallow cloned device object to ensure Vue reactivity triggers
      let changed = false;
      const updated = { ...current };

      // Clone exposes map only if needed
      const newExposes = { ...current.exposes };

      for (const key in deviceUpdate.data) {
        const incoming = deviceUpdate.data[key];
        const expose = newExposes[key];
        if (!expose) continue;

        if (expose.data !== incoming) {
          newExposes[key] = { ...expose, data: incoming };
          changed = true;
        }
      }

      if (changed) {
        updated.exposes = newExposes;
      }

      if (deviceUpdate.last_seen && deviceUpdate.last_seen !== current.last_seen) {
        updated.last_seen = deviceUpdate.last_seen;
        changed = true;
      }

      if (deviceUpdate.availability && deviceUpdate.availability !== current.availability) {
        updated.availability = deviceUpdate.availability;
        changed = true;
      }

      // Firmware is optional and untrusted: a malformed value is ignored while
      // the rest of the device update still applies (spec 156).
      if ('firmware' in deviceUpdate && deviceUpdate.firmware !== undefined) {
        const firmware = parseFirmwareSummary(deviceUpdate.firmware);
        if (firmware && JSON.stringify(firmware) !== JSON.stringify(current.firmware)) {
          updated.firmware = firmware;
          changed = true;
        }
      }

      if (changed) {
        state.deviceMap[deviceUpdate.id] = updated;
      }
    },
    ...appConfigMutations,
    setMCPStatus(state, mcpStatus: MCPStatusType) {
      state.mcpStatus = mcpStatus;
    },
    /** Parses the untrusted health payload before it can reach view state. */
    setSystemHealth(state, payload: unknown) {
      const health = parseSystemHealth(payload);
      if (health) state.systemHealth = health;
    },
    /** Reset the snapshot-owned state, leaving live transport state (MCP status) intact. */
    resetSnapshot(state) {
      state.deviceMap = {};
      state.spatialFrames = {};
      state.appConfig = createAppconfig();
      state.initialized = false;
      state.loadStatus = 'idle';
      state.lastSyncedAt = null;
    },
    clear(state) {
      state.deviceMap = {};
      state.spatialFrames = {};
      state.appConfig = createAppconfig();
      state.initialized = false;
      state.loadStatus = 'idle';
      state.lastSyncedAt = null;
      state.mcpStatus = null;
      state.systemHealth = null;
    },

    setLoadStatus(state, status: HubLoadStatus) { state.loadStatus = status; },

    /**
     * Records a data sync for freshness display. Callers own throttling; this mutation is
     * intentionally side-effect free so it can also be used by the snapshot path.
     */
    setLastSyncedAt(state, at: number) { state.lastSyncedAt = at; },

    setInitialized(state, initialized: boolean) {
      state.initialized = initialized;
    },
  },

  actions: {
    refresh({ commit }, payload: HubStateSnapshot) {
      commit('setAppConfig', payload.config);
      commit('setDevices', payload.devices);
      commit('setInitialized', true);
      commit('setLastSyncedAt', Date.now());
    },
    init({ commit }, payload: HubStateSnapshot) {
      // The socket may report MCP status before this HTTP snapshot lands, so init resets
      // only snapshot-owned state; logout still clears everything via `hub/clear`.
      commit('resetSnapshot');
      commit('setAppConfig', payload.config);
      commit('setDevices', payload.devices);
      commit('setInitialized', true);
      commit('setLastSyncedAt', Date.now());
    },

    // AppConfig actions
    setAppConfig({ state, commit }, appConfig: AppConfig) {
      commit('setAppConfig', appConfig);
    },

    saveDeviceConfigOverride({ commit, dispatch }, deviceSetting: DeviceConfig) {
      commit('setDeviceConfigOverride', deviceSetting);
      dispatch(
        'ws/emit',
        {
          event: 'saveDeviceConfigOverride',
          message: deviceSetting,
        },
        { root: true }
      );
    },
    deleteDeviceConfigOverride({ commit, dispatch }, id: string) {
      commit('removeDeviceConfigOverride', id);

      var payload = {
        id: id,
      };
      dispatch(
        'ws/emit',
        {
          event: 'deleteDeviceConfigOverride',
          message: payload,
        },
        { root: true }
      );
    },

    saveDeviceConfigDefaults({ commit, dispatch }, config: DeviceConfig) {
      commit('setDeviceDefaults', config);
      dispatch(
        'ws/emit',
        {
          event: 'saveDeviceConfigDefaults',
          message: config,
        },
        { root: true }
      );
    },

    renameDashboardGroup({ commit, dispatch }, { oldName, newName }: { oldName: string; newName: string }) {
      commit('renameDashboardGroup', { oldName, newName });
      dispatch(
        'ws/emit',
        {
          event: 'renameDashboardGroup',
          message: { oldName, newName },
        },
        { root: true }
      );
    },

    saveDashboardGroup({ commit, dispatch }, dashboardGroup: DashboardGroup) {
      commit('setDashboardGroup', dashboardGroup);
      dispatch(
        'ws/emit',
        {
          event: 'saveDashboardGroup',
          message: dashboardGroup,
        },
        { root: true }
      );
    },

    importDashboardGroups({ commit, dispatch }, dashboardGroups: DashboardGroups) {
      dispatch(
        'ws/emit',
        {
          event: 'importDashboardGroups',
          message: dashboardGroups,
        },
        { root: true }
      );
    },

    deleteDashboardGroup({ commit, dispatch }, name: string) {
      commit('removeDashboardGroup', name);

      var payload = {
        groupName: name,
      };
      dispatch(
        'ws/emit',
        {
          event: 'deleteDashboardGroup',
          message: payload,
        },
        { root: true }
      );
    },

    saveHubSettings({ dispatch }, settings: HubSettingsType) {
      // The backend broadcasts the authoritative appConfig on success; committing
      // here would leave a rejected value visible and re-format history early.
      dispatch(
        'ws/emit',
        {
          event: 'saveHubSettings',
          message: settings,
        },
        { root: true }
      );
    },
    saveHistorySettings({ commit, dispatch }, historySettings: HistorySettingsType) {
      commit('setHistorySettings', historySettings);
      dispatch(
        'ws/emit',
        {
          event: 'saveHistoryConfig',
          message: historySettings,
        },
        { root: true }
      );
    },
    saveAssistantSettings({ commit, dispatch }, assistantSettings: AssistantSettingsType) {
      commit('setAssistantSettings', assistantSettings);
      dispatch(
        'ws/emit',
        {
          event: 'saveAssistantConfig',
          message: assistantSettings,
        },
        { root: true }
      );
    },
    saveLoggerSettings({ commit, dispatch }, loggerSetings: LoggerSettingsType) {
      commit('setLoggerSettings', loggerSetings);
      dispatch(
        'ws/emit',
        {
          event: 'saveLoggerConfig',
          message: loggerSetings,
        },
        { root: true }
      );
    },
    loadMCPStatus({ dispatch }) {
      dispatch('ws/emit', { event: 'loadMCPStatus', message: {} }, { root: true });
    },
    restartMCP({ dispatch }) {
      dispatch('ws/emit', { event: 'restartMCP', message: {} }, { root: true });
    },
    stopMCP({ commit, dispatch }) {
      commit('setMCPSettings', false);
      dispatch('ws/emit', { event: 'stopMCP', message: {} }, { root: true });
    },
    startMCP({ commit, dispatch }) {
      commit('setMCPSettings', true);
      dispatch('ws/emit', { event: 'startMCP', message: {} }, { root: true });
    },
    enablePermitJoin({ dispatch }, timeout: number) {
      const cfg: BridgeSettingsType = {
        permitJoin: true,
        maxTimeAllowed: { value: timeout, unit: 'seconds' },
      };
      dispatch(
        'ws/emit',
        {
          event: 'bridgePermitJoin',
          message: cfg,
        },
        { root: true }
      );
    },

    disablePermitJoin({ dispatch }) {
      const cfg: BridgeSettingsType = {
        permitJoin: false,
        maxTimeAllowed: { value: 0, unit: 'seconds' },
      };

      dispatch(
        'ws/emit',
        {
          event: 'bridgePermitJoin',
          message: cfg,
        },
        { root: true }
      );
    },

    // Device actions
    setDevices({ commit, dispatch }, devices: Devices) {
      commit('setDevices', devices);
    },

    setDeviceValue({ dispatch }, payload: KeyValuePair<any>) {
      dispatch('ws/emit', { event: 'deviceSetValue', message: payload }, { root: true });
    },

    renameDevice({ dispatch }, { name, newName }) {
      var payload = {
        from: name,
        to: newName,
      };

      dispatch('ws/emit', { event: 'deviceRename', message: payload }, { root: true });
    },

    interviewDevice({ dispatch }, { id }) {
      dispatch('ws/emit', { event: 'deviceInterview', message: { id } }, { root: true });
    },

    removeDevice({ dispatch }, { id, force, block }) {
      var payload = {
        id: id,
        force: force,
        block: block,
      };
      dispatch('ws/emit', { event: 'deviceRemove', message: payload }, { root: true });
    },
  },
};
