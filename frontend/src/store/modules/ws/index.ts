import { DEVICE_CONFIG_SAVE_RESULT, parseDeviceConfigSaveResult } from '@/contracts/device-settings';
import { parseCorrelationId } from '@/contracts/ws';
import type { HubReplyEnvelope, HubRequestEnvelope } from '@/contracts/ws';
import { markRaw } from 'vue';
import type { ActionContext, Module } from 'vuex';
import type { RootState } from '../../state';
import type { WSClientState } from './state';
import type { ConnectionStatusType } from '@/types/connection.type';
import { getEnv } from '@/config/env';
import { resolveWebSocketUrl } from '@/utils/env.utils';
import { restoreSession } from '@/services/auth.service';
import { createUUID } from '@/utils/unique';
import { isAutomationRun } from '@/domain/automation-history';
import { RouteName } from '@/types/router';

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

/**
 * Requests whose answer the UI waits for. Events without an acknowledgement on the hub
 * (`deviceSetValue`, `deviceRename`, `deviceRemove`, `deviceInterview`, `bridgePermitJoin`,
 * `enableRemoteLogger`) stay untracked: their success arrives as a state broadcast.
 * `loadMCPStatus` and `loadSystemHealth` are emitted automatically on every connect, so
 * tracking them would only duplicate the reconnect banner.
 */
const operationAck = ['operationSuccess', 'operationFailed'] as const;
const replyTypes: Readonly<Record<string, readonly string[]>> = {
  loadAutomations: ['automations', 'operationFailed'],
  loadMetrics: ['metrics', 'operationFailed'],
  loadAppConfig: ['appConfig', 'operationFailed'],
  loadDashboardGroups: ['dashboardGroups', 'operationFailed'],
  saveAutomation: ['automations', 'operationFailed'],
  deleteAutomation: ['automations', 'operationFailed'],
  deleteAutomationTrigger: ['automationUpdated', 'operationFailed'],
  retargetAutomation: ['automations', 'operationFailed'],
  loadAutomationHistory: ['automationHistory', 'operationFailed'],
  clearAutomationHistory: ['automationHistory', 'operationFailed'],
  deleteDeviceConfigOverride: operationAck,
  saveObservationIdentity: operationAck,
  deleteObservationIdentity: operationAck,
  saveObservationCalibration: operationAck,
  resetObservationCalibration: operationAck,
  saveDeviceConfigDefaults: operationAck,
  saveHistoryConfig: operationAck,
  saveHubSettings: ['appConfig', 'operationFailed'],
  saveLoggerConfig: operationAck,
  saveAssistantConfig: operationAck,
  saveDashboardGroup: operationAck,
  renameDashboardGroup: operationAck,
  deleteDashboardGroup: operationAck,
  importDashboardGroups: ['dashboardGroups', 'operationFailed'],
};
const trackedRequests = new Set(Object.keys(replyTypes));
/** Long enough for a Raspberry-Pi metrics range; short enough to surface a lost reply. */
const requestTimeoutMs = 30_000;
/** Bounds untrusted-reply memory; the oldest pending request is evicted first. */
const maxPendingRequests = 128;

type PendingRequest = {
  expected: readonly string[];
  timer: Timer;
  event: string;
  automationId?: string;
  resolve?: (success: boolean) => void;
};
// Pending replies are transport bookkeeping, so they follow the module instance like the
// reconnect resources and never enter Vuex state.
const pendingByState = new WeakMap<WSClientState, Map<string, PendingRequest>>();

function pendingRequests(state: WSClientState): Map<string, PendingRequest> {
  let current = pendingByState.get(state);
  if (!current) {
    current = new Map();
    pendingByState.set(state, current);
  }
  return current;
}

function resolveRequest(entry: PendingRequest, success: boolean) {
  const resolve = entry.resolve;
  if (!resolve) return;
  entry.resolve = undefined;
  resolve(success);
}

function releaseRequest(pending: Map<string, PendingRequest>, id: string, success = false) {
  const entry = pending.get(id);
  if (!entry) return;
  clearTimeout(entry.timer);
  pending.delete(id);
  resolveRequest(entry, success);
}

/**
 * Registers the correlation id of a sent request. An unanswered request while the socket
 * still reports connected raises one error after 30 s (spec 076 AC-09); a request lost to a
 * disconnect is released silently because the reconnect snapshot reloads the state.
 */
function trackRequest(
  context: Context,
  id: string,
  event: string,
  message: unknown,
  resolve?: (success: boolean) => void,
) {
  if (!trackedRequests.has(event)) return;
  const pending = pendingRequests(context.state);
  if (pending.size >= maxPendingRequests) {
    const oldest = pending.keys().next().value;
    if (oldest !== undefined) releaseRequest(pending, oldest, false);
  }
  const automationId =
    message && typeof message === 'object' && 'automationId' in message && typeof (message as { automationId?: unknown }).automationId === 'string'
      ? (message as { automationId: string }).automationId
      : undefined;
  const timer = setTimeout(() => {
    const entry = pending.get(id);
    if (!entry || !pending.delete(id)) return;
    resolveRequest(entry, false);
    if (entry.event === 'loadAutomationHistory' && entry.automationId) {
      const text = context.state.connectionStatus === 'connected'
        ? 'The hub did not answer the history request in time. Try again.'
        : 'Not connected to the hub. Reconnect and retry.';
      context.dispatch('automations/setHistoryError', { id: entry.automationId, error: text }, { root: true });
    }
    if (context.state.connectionStatus === 'connected') {
      context.dispatch('alerts/showError', `The hub did not answer the ${event} request in time. Try again.`, { root: true });
    }
  }, requestTimeoutMs);
  pending.set(id, { expected: replyTypes[event] ?? [], timer, event, automationId, resolve });
}

/** Releases the matching pending request; an older hub that omits `replyTo` releases the
 * oldest entry expecting this response type, preferring the request kind that produced the
 * frame (a clear snapshot must not cancel an in-flight load timeout). */
function settleRequest(context: Context, message: HubMessage) {
  const pending = pendingRequests(context.state);
  const success = message.type !== 'operationFailed';
  if (message.replyTo) {
    releaseRequest(pending, message.replyTo, success);
    return;
  }
  const candidates = [...pending.entries()].filter(([, entry]) => entry.expected.includes(message.type));
  const preferred = message.type === 'automationHistory'
    ? (message.payload && typeof message.payload === 'object' && (message.payload as { cleared?: unknown }).cleared
      ? 'clearAutomationHistory'
      : 'loadAutomationHistory')
    : undefined;
  const match = candidates.find(([, entry]) => entry.event === preferred) ?? candidates[0];
  if (match) releaseRequest(pending, match[0], success);
}

/** Drop cached history and show the offline state for open dialogs on a lost hub. */
function resetHistoryOnDisconnect(context: Context) {
  context.commit('automations/resetHistory', null, { root: true });
  context.commit('automations/markHistoryOffline', null, { root: true });
}

/** Releases every pending request and its timer without user-visible noise. */
function clearPendingRequests(context: Context) {
  const pending = pendingRequests(context.state);
  for (const entry of pending.values()) {
    if (entry.event === 'loadAutomationHistory' && entry.automationId) {
      context.dispatch(
        'automations/setHistoryError',
        { id: entry.automationId, error: 'Not connected to the hub. Reconnect and retry.' },
        { root: true }
      );
    }
  }
  for (const id of [...pending.keys()]) releaseRequest(pending, id, false);
}

/** Maps a correlated failed history request to its bounded per-automation error state.
 * Returns true when the frame was handled so the generic error toast is not duplicated. */
function failPendingHistory(context: Context, message: HubMessage): boolean {
  if (message.type !== 'operationFailed' || !message.replyTo) return false;
  const entry = pendingRequests(context.state).get(message.replyTo);
  if (!entry || (entry.event !== 'loadAutomationHistory' && entry.event !== 'clearAutomationHistory') || !entry.automationId) return false;
  const text = typeof message.payload === 'string' && message.payload ? message.payload : 'History request failed.';
  context.dispatch('automations/setHistoryError', { id: entry.automationId, error: text }, { root: true });
  return true;
}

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
  ['logger', 'console/addMessage'], ['automationHistory', 'automations/setHistory'],
]);
const mutationEvents = new Map([
  [DEVICE_CONFIG_SAVE_RESULT, 'ws/setDeviceConfigSaveResult'],
  ['automationHistoryCleared', 'automations/clearAllHistory'],
  ['automationUpdated', 'automations/update'], ['automationRun', 'automations/appendRun'],
  ['deviceUpdated', 'hub/updateDevice'],
  // Complete, synchronized spatial snapshots; additive to deviceUpdated (spec 040).
  ['spatialTargets', 'hub/updateSpatialTargets'],
  // Validated wireless observation snapshot; unknown facets are ignored, not rejected (spec 064).
  ['observations', 'observations/setSnapshot'],
  ['zigbeeNetworkMap', 'zigbee-map/acceptedState'],
  ['bridgeConfig', 'hub/setBridgeSettings'], ['deviceAdded', 'hub/addDevice'],
  ['dashboardGroups', 'hub/setDashboardGroups'], ['mcpStatus', 'hub/setMCPStatus'],
  ['systemHealth', 'hub/setSystemHealth'],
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

type HubMessage = HubReplyEnvelope;
function decodeMessage(raw: string): HubMessage | null {
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value === 'object' && value !== null && 'type' in value && typeof value.type === 'string') {
      const replyTo = parseCorrelationId(Reflect.get(value, 'replyTo'));
      return { type: value.type, payload: Reflect.get(value, 'payload'), ...(replyTo ? { replyTo } : {}) };
    }
  } catch {
    console.error('Invalid hub message');
  }
  return null;
}

/**
 * Creates one durable inbox row for a failed automation run, regardless of whether the
 * history dialog is open. Unread repeats for the same automation/trigger update the same
 * row through the inbox dedupe key; successful or malformed frames are ignored.
 */
function notifyAutomationFailure(context: Context, payload: unknown) {
  if (!isAutomationRun(payload) || payload.outcome !== 'failure') return;
  const automations = (context.rootState as {
    automations?: { automationsMap?: Record<string, { friendlyname?: string }> };
  }).automations?.automationsMap;
  const name = automations?.[payload.automationId]?.friendlyname?.trim() || payload.automationId;
  const trigger = payload.triggerName.trim();
  const error = (payload.error?.trim() || 'The trigger could not complete.').slice(0, 500);
  context.dispatch(
    'notifications/notify',
    {
      severity: 'error',
      category: 'automation',
      title: `Automation failed: ${name}`,
      body: `${trigger ? `Trigger “${trigger}” failed: ` : ''}${error}`,
      dedupeKey: `automation-failure:${payload.automationId}:${payload.triggerName}`,
      action: { label: 'View automations', to: { name: RouteName.Viewer } },
    },
    { root: true }
  );
}

function routeMessage(context: Context, message: HubMessage) {
  touchLastSynced(context);
  const historyFailure = failPendingHistory(context, message);
  settleRequest(context, message);
  const action = actionEvents.get(message.type);
  if (action) {
    context.dispatch(action, message.payload, { root: true });
    return;
  }
  const mutation = mutationEvents.get(message.type);
  if (mutation) {
    context.commit(mutation, message.payload, { root: true });
    if (message.type === 'automationRun') notifyAutomationFailure(context, message.payload);
    return;
  }
  if (message.type === 'operationFailed') {
    if (historyFailure) return;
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
    context.dispatch('emit', { event: 'loadSystemHealth', message: {} });
  };
  socket.onmessage = (event) => {
    if (!isCurrent()) return;
    const message = decodeMessage(event.data);
    if (message) routeMessage(context, message);
  };
  socket.onclose = () => {
    if (!isCurrent()) return;
    clearPendingRequests(context);
    resetHistoryOnDisconnect(context);
    scheduleReconnect(context);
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
  clearPendingRequests(context);
  if (!automatic) current.attempts = 0;
  const previous = context.state.connectionStatus;
  // Slow automatic attempts keep "disconnected" so the banner does not flicker every minute.
  const status = previous === 'idle' ? 'connecting' : automatic && previous === 'disconnected' ? 'disconnected' : 'reconnecting';
  context.commit('setConnectionStatus', status);
  try {
    const next = markRaw(new WebSocket(resolveWebSocketUrl(
      getEnv('VITE_WS_BASE_URL'),
      typeof window === 'undefined' ? undefined : window.location,
    )));
    context.commit('setSocket', next);
    bindSocket(context, next);
  } catch {
    scheduleReconnect(context);
  }
}

function disconnect(context: Context) {
  const current = resources(context.state);
  clearTimers(current);
  clearPendingRequests(context);
  resetHistoryOnDisconnect(context);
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
    sendMessage(state, { event, message, id }: { event: string; message: unknown; id?: string }) {
      if (state.socket?.readyState === WebSocket.OPEN) {
        const frame: HubRequestEnvelope = { type: event, payload: message, ...(id ? { id } : {}) };
        state.socket.send(JSON.stringify(frame));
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
     *
     * Every frame carries a correlation id (spec 076). Requests the UI waits for are tracked so a
     * dropped reply becomes visible once; the hub answers only this socket.
     */
    emit(context, { event, message }): boolean {
      const { commit, dispatch, state } = context;
      const open = state.socket?.readyState === WebSocket.OPEN;
      const id = createUUID();
      commit('sendMessage', { event, message, id });
      if (open) trackRequest(context, id, event, message);
      if (!open && !isSilentWhenOffline(event)) {
        dispatch('alerts/showError', 'Not connected to the hub — the change was not sent. Try again once it reconnects.', { root: true });
      }
      return open;
    },
    /**
     * Sends one tracked request and resolves when the hub answers its correlated envelope.
     * Resolves false when the socket is closed, the hub reports `operationFailed`, the request
     * times out, or the connection drops before an answer arrives. Callers use this when controls
     * must stay pending until persistence is acknowledged rather than merely sent.
     */
    request(context, { event, message }): Promise<boolean> {
      const { commit, dispatch, state } = context;
      const open = state.socket?.readyState === WebSocket.OPEN;
      const id = createUUID();
      commit('sendMessage', { event, message, id });
      if (!open) {
        if (!isSilentWhenOffline(event)) {
          dispatch('alerts/showError', 'Not connected to the hub — the change was not sent. Try again once it reconnects.', { root: true });
        }
        return Promise.resolve(false);
      }
      if (!trackedRequests.has(event)) {
        trackRequest(context, id, event, message);
        return Promise.resolve(true);
      }
      return new Promise<boolean>((resolve) => {
        trackRequest(context, id, event, message, resolve);
      });
    },
  },
};
