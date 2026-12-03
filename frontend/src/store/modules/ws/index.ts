import { DEVICE_CONFIG_SAVE_RESULT, parseDeviceConfigSaveResult } from '@/contracts/device-settings';
import { markRaw } from 'vue';
import type { ActionContext, Module } from 'vuex';
import type { RootState } from '../../state';
import type { WSClientState } from './state';
import type { ConnectionStatusType } from '@/types/connection.type';
import { getEnv } from '@/config/env';
import { restoreSession } from '@/services/auth.service';

type Context = ActionContext<WSClientState, RootState>;
type Timer = ReturnType<typeof setTimeout>;
type Resources = { retry: Timer | null; handshake: Timer | null; attempts: number };
// Transport handles are not reactive application data. Each module instance owns
// its resources, and disconnect disposes them before invalidating the socket.
const owned = new WeakMap<WSClientState, Resources>();
/** Fast attempts back off exponentially; later attempts wait slowRetryMs, indefinitely (spec 075 AC-34). */
const fastRetries = 10;
const maxFastDelayMs = 30_000;
const slowRetryMs = 60_000;
const handshakeTimeout = 10_000;

/** Spreads reconnects by ±20 % so several open tabs do not hit a restarting hub together. */
function withJitter(ms: number): number {
  return Math.round(ms * (0.8 + Math.random() * 0.4));
}

function resources(state: WSClientState): Resources {
  let current = owned.get(state);
  if (!current) {
    current = { retry: null, handshake: null, attempts: 0 };
    owned.set(state, current);
  }
  return current;
}

function clearTimers(current: Resources) {
  if (current.retry !== null) clearTimeout(current.retry);
  if (current.handshake !== null) clearTimeout(current.handshake);
  current.retry = null;
  current.handshake = null;
}

/**
 * Retries never stop while the shell owns the connection. After fastRetries failures the status
 * stays "disconnected" and each slow attempt first checks the session, so an expired sign-in goes to
 * the login page instead of retrying forever (spec 075 AC-34..36).
 */
function scheduleReconnect(context: Context) {
  const current = resources(context.state);
  clearTimers(current);
  const slow = current.attempts >= fastRetries;
  context.commit('setConnectionStatus', slow ? 'disconnected' : 'reconnecting');
  const delay = slow ? slowRetryMs : Math.min(1000 * 2 ** current.attempts, maxFastDelayMs);
  current.retry = setTimeout(() => {
    current.retry = null;
    current.attempts += 1;
    if (slow) void checkSessionThenConnect(context);
    else context.dispatch('connect', { automatic: true });
  }, withJitter(delay));
}

/**
 * Probes GET auth/me before a slow attempt. A definite "no session" signs the browser out (the shell
 * then stops the connection); a failed probe is ignored because the hub is simply unreachable.
 */
async function checkSessionThenConnect(context: Context) {
  let session: Awaited<ReturnType<typeof restoreSession>> | undefined;
  try {
    session = await restoreSession();
  } catch {
    session = undefined;
  }
  // ws/disconnect (sign-out, leaving the shell) ran while the probe was in flight.
  if (context.state.connectionStatus === 'idle') return;
  if (session === null) {
    context.commit('auth/logout', undefined, { root: true });
    return;
  }
  context.dispatch('connect', { automatic: true });
}

/** Read requests and the console's stream toggle are re-sent after reconnect, so failing them silently is safe. */
function isSilentWhenOffline(event: string): boolean {
  return event.startsWith('load') || event === 'enableRemoteLogger';
}

const actionEvents = new Map([
  ['automations', 'automations/init'], ['deviceList', 'hub/setDevices'],
  ['appConfig', 'hub/setAppConfig'], ['metrics', 'metrics/store'],
  ['logger', 'console/addMessage'],
]);
const mutationEvents = new Map([
  [DEVICE_CONFIG_SAVE_RESULT, 'ws/setDeviceConfigSaveResult'],
  ['automationUpdated', 'automations/update'], ['deviceUpdated', 'hub/updateDevice'],
  // Complete, synchronized spatial snapshots; additive to deviceUpdated (spec 040).
  ['spatialTargets', 'hub/updateSpatialTargets'],
  // Validated wireless observation snapshot; unknown facets are ignored, not rejected (spec 064).
  ['observations', 'observations/setSnapshot'],
  ['bridgeConfig', 'hub/setBridgeSettings'], ['deviceAdded', 'hub/addDevice'],
  ['dashboardGroups', 'hub/setDashboardGroups'], ['mcpStatus', 'hub/setMCPStatus'],
]);

/**
 * Data-sync timestamps churn on every message. Commit at most once per second; the age
 * banner only needs second-level accuracy and per-message commits would re-render the shell.
 */
const syncTouchIntervalMs = 1000;
let lastSyncTouch = 0;

function touchLastSynced(context: Context) {
  const now = Date.now();
  if (now - lastSyncTouch < syncTouchIntervalMs) return;
  lastSyncTouch = now;
  context.commit('hub/setLastSyncedAt', now, { root: true });
}

type HubMessage = { type: string; payload?: unknown };
function decodeMessage(raw: string): HubMessage | null {
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value === 'object' && value !== null && 'type' in value && typeof value.type === 'string') return { type: value.type, payload: Reflect.get(value, 'payload') };
  } catch {
    console.error('Invalid hub message');
  }
  return null;
}

function routeMessage(context: Context, message: HubMessage) {
  touchLastSynced(context);
  const action = actionEvents.get(message.type);
  if (action) {
    context.dispatch(action, message.payload, { root: true });
    return;
  }
  const mutation = mutationEvents.get(message.type);
  if (mutation) {
    context.commit(mutation, message.payload, { root: true });
    return;
  }
  if (message.type === 'operationFailed') {
    const text = typeof message.payload === 'string' && message.payload ? message.payload : 'Operation failed';
    context.dispatch('alerts/showError', text, { root: true });
    context.dispatch(
      'notifications/notify',
      {
        severity: 'error',
        category: 'system',
        title: 'Operation failed',
        body: text,
        dedupeKey: `operation:${text}`,
        action: { label: 'Open logs', to: '/consoleviewer' },
      },
      { root: true }
    );
    return;
  }
  if (message.type === 'operationSuccess') {
    context.dispatch('alerts/showSuccess', message.payload || 'Operation was successful.', { root: true });
    return;
  }
  console.error('Unhandled hub message type:', message.type);
}

function bindSocket(context: Context, socket: WebSocket) {
  const isCurrent = () => context.state.socket === socket;
  socket.onopen = () => {
    if (!isCurrent()) return;
    const current = resources(context.state);
    clearTimers(current);
    current.attempts = 0;
    context.commit('setConnectionStatus', 'connected');
    context.dispatch('emit', { event: 'loadMCPStatus', message: {} });
  };
  socket.onmessage = (event) => {
    if (!isCurrent()) return;
    const message = decodeMessage(event.data);
    if (message) routeMessage(context, message);
  };
  socket.onclose = () => {
    if (isCurrent()) scheduleReconnect(context);
  };
  // Browsers follow a failed handshake with close; close owns retry scheduling.
  socket.onerror = () => {};
  resources(context.state).handshake = setTimeout(() => {
    if (isCurrent()) socket.close();
  }, handshakeTimeout);
}

function connect(context: Context, { automatic = false } = {}) {
  const socket = context.state.socket;
  if (socket && socket.readyState <= WebSocket.OPEN) return;
  const current = resources(context.state);
  clearTimers(current);
  if (!automatic) current.attempts = 0;
  const previous = context.state.connectionStatus;
  // Slow automatic attempts keep "disconnected" so the banner does not flicker every minute.
  const status = previous === 'idle' ? 'connecting' : automatic && previous === 'disconnected' ? 'disconnected' : 'reconnecting';
  context.commit('setConnectionStatus', status);
  try {
    const next = markRaw(new WebSocket(getEnv('VITE_WS_BASE_URL')));
    context.commit('setSocket', next);
    bindSocket(context, next);
  } catch {
    scheduleReconnect(context);
  }
}

function disconnect(context: Context) {
  const current = resources(context.state);
  clearTimers(current);
  current.attempts = 0;
  const socket = context.state.socket;
  context.commit('setSocket', null);
  context.commit('setConnectionStatus', 'idle');
  if (socket && socket.readyState < WebSocket.CLOSING) socket.close();
}

export const WSClientModule: Module<WSClientState, RootState> = {
  namespaced: true,
  state: () => ({ deviceConfigSaveResult: null, socket: null, connectionStatus: 'idle' }),
  getters: {
    /** Last validated reply metadata; no configuration is retained on the socket module. */
    getDeviceConfigSaveResult: (state) => state.deviceConfigSaveResult,
    getConnectionStatus: (state) => state.connectionStatus,
    getSocket: (state) => state.socket,
  },
  mutations: {
    /** Decodes untrusted metadata before pending-save subscribers can observe it. */
    setDeviceConfigSaveResult(state, payload: unknown) {
      state.deviceConfigSaveResult = parseDeviceConfigSaveResult(payload);
    },
    setSocket(state, socket: WebSocket | null) { state.socket = socket; },
    setConnectionStatus(state, status: ConnectionStatusType) { state.connectionStatus = status; },
    sendMessage(state, { event, message }) {
      if (state.socket?.readyState === WebSocket.OPEN) {
        state.socket.send(JSON.stringify({ type: event, payload: message }));
      } else {
        console.error('Cannot send message: WebSocket is not open.');
      }
    },
  },
  actions: {
    connect,
    disconnect,
    /**
     * Sends one event; resolves false when the socket is not open. Changes that could not be sent
     * are reported to the user and never queued or replayed (NH-02, spec 075 AC-42); reads stay
     * silent because the reconnect snapshot reloads them.
     */
    emit({ commit, dispatch, state }, { event, message }): boolean {
      const open = state.socket?.readyState === WebSocket.OPEN;
      commit('sendMessage', { event, message });
      if (!open && !isSilentWhenOffline(event)) {
        dispatch('alerts/showError', 'Not connected to the hub — the change was not sent. Try again once it reconnects.', { root: true });
      }
      return open;
    },
  },
};
