import { describe, expect, test, beforeEach, afterEach, jest } from '@jest/globals';
import { store } from '@/store/index';
import { default as hubState } from '../../../../../../docs/hub_state.json';
import { restoreSession } from '@/services/auth.service';

jest.mock('@/services/auth.service', () => ({
  ...jest.requireActual<typeof import('@/services/auth.service')>('@/services/auth.service'),
  restoreSession: jest.fn(),
}));

// Characterization of inbound WebSocket routing (backend -> store). Spec 007 FR-03.
type Handler = ((ev: { data?: string }) => void) | null;
class FakeSocket {
  static OPEN = 1;
  static CONNECTING = 0;
  static CLOSED = 3;
  static CLOSING = 2;
  static instances: FakeSocket[] = [];
  static last: FakeSocket | null = null;
  readyState = 0;
  sent: string[] = [];
  onopen: Handler = null;
  onmessage: Handler = null;
  onclose: Handler = null;
  onerror: Handler = null;
  constructor(public url: string) {
    FakeSocket.last = this;
    FakeSocket.instances.push(this);
  }
  close() { this.readyState = 3; this.onclose?.({}); }
  open() { this.readyState = 1; this.onopen?.({}); }
  send(raw: string) {
    this.sent.push(raw);
  }
  receive(type: string, payload: unknown, replyTo?: string) {
    this.onmessage?.({ data: JSON.stringify({ type, payload, ...(replyTo ? { replyTo } : {}) }) });
  }
}

const payload = (hubState as { payload: { devices: unknown[]; config: unknown } }).payload;

function healthPayload() {
  return {
    status: 'ok',
    generatedAt: '2026-12-05T12:00:00Z',
    uptimeSeconds: 60,
    version: '1.2.3',
    mqtt: { status: 'connected', connected: true, reconnects: 0, lastConnectedAt: null, lastErrorAt: null, lastError: null, lastMessageAt: null },
    zigbee2mqtt: { status: 'ok', state: 'online', stateAt: null, lastDevicesAt: null },
    storage: {
      status: 'ok',
      entries: [{ id: 'metrics', label: 'Metrics database', bytes: 12, retentionDays: 10 }],
      dataDirBytes: 100,
      diskFreeBytes: 50,
      diskTotalBytes: 100,
      metricsRetentionDays: 10,
      positionsRetentionDays: 2,
      lowDisk: false,
      lastMetricsPruneAt: null,
      lastMetricsPruneError: null,
    },
    lanes: { busy: 1, queued: 0, capacity: 1000, rejected: 0 },
    websocket: { sessionErrors: 0, clientDrops: 0, droppedFrames: 0, oversizedFrames: 0 },
    integrations: { status: 'ok', available: true, queueDepth: 0, running: 0, capacity: 64, error: null },
  };
}

describe('ws inbound routing', () => {
  const g = globalThis as unknown as { WebSocket: unknown };
  let previous: unknown;

  beforeEach(() => {
    jest.useFakeTimers();
    store.dispatch('ws/disconnect');
    FakeSocket.instances = [];
    previous = g.WebSocket;
    g.WebSocket = FakeSocket;
    store.dispatch('hub/init', JSON.parse(JSON.stringify(payload)));
    store.commit('automations/clear');
    store.dispatch('ws/connect');
    jest.spyOn(console, 'log').mockImplementation(() => {});
    jest.spyOn(console, 'error').mockImplementation(() => {});
  });
  afterEach(() => {
    store.dispatch('ws/disconnect');
    jest.clearAllTimers();
    jest.useRealTimers();
    g.WebSocket = previous;
    jest.restoreAllMocks();
  });

  test('open marks connected and requests MCP status and system health', () => {
    FakeSocket.last!.open();
    expect(store.getters['ws/getConnectionStatus']).toBe('connected');
    const types = FakeSocket.last!.sent.map((s) => JSON.parse(s).type);
    expect(types).toContain('loadMCPStatus');
    expect(types).toContain('loadSystemHealth');
  });

  test('settings acknowledgements are validated before entering shared socket state', () => {
    const result={requestId:'00000000-0000-0000-0000-000000000001',deviceId:'radar',success:true};
    FakeSocket.last!.receive('deviceConfigSaveResult',result);
    expect(store.getters['ws/getDeviceConfigSaveResult']).toEqual(result);
    FakeSocket.last!.receive('deviceConfigSaveResult',{...result,success:'yes'});
    expect(store.getters['ws/getDeviceConfigSaveResult']).toBeNull();
  });

  test('deviceUpdated merges known exposes, last_seen and availability', () => {
    const id = '0x0000000000000011';
    FakeSocket.last!.receive('deviceUpdated', { id, last_seen: '2026-10-10T10:00:00Z', availability: 'offline', data: { power: 77, unknown_key: 1 } });
    const d = store.getters['hub/deviceMap'][id];
    expect(d.exposes.power.data).toBe(77);
    expect(d.exposes.unknown_key).toBeUndefined();
    expect(d.last_seen).toBe('2026-10-10T10:00:00Z');
    expect(d.availability).toBe('offline');
  });

  test('automations, automationUpdated, dashboardGroups, bridgeConfig and mcpStatus update state', () => {
    const s = FakeSocket.last!;
    s.receive('automations', [{ id: 'a1', triggers: [] }]);
    expect(store.getters['automations/initialized']()).toBe(true);
    s.receive('automationUpdated', { id: 'a1', triggers: [], description: 'changed' });
    expect(store.getters['automations/find']('a1').description).toBe('changed');
    s.receive('dashboardGroups', { X: { name: 'X', deviceGroup: {} } });
    expect(Object.keys(store.getters['hub/dashboardGroups']())).toEqual(['X']);
    s.receive('bridgeConfig', { permitJoin: true, maxTimeAllowed: { value: 120, unit: 'seconds' } });
    expect(store.getters['hub/bridge']().permitJoin).toBe(true);
    s.receive('mcpStatus', { running: true, enabled: true, name: 'm', version: '1', connectedClients: 2 });
    expect(store.getters['hub/mcpStatus']().connectedClients).toBe(2);
  });

  test('validated systemHealth updates state and malformed payloads are ignored', () => {
    const s = FakeSocket.last!;
    s.receive('systemHealth', healthPayload());
    expect(store.getters['hub/systemHealth']().status).toBe('ok');

    s.receive('systemHealth', { status: 'degraded' });
    expect(store.getters['hub/systemHealth']().status).toBe('ok');
  });

  test('validated zigbeeNetworkMap updates mesh state and malformed payloads are ignored', () => {
    const s = FakeSocket.last!;
    const map = {
      status: 'ready',
      map: {
        nodes: [{ id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' }],
        links: [],
      },
      updatedAt: '2026-12-20T12:00:00Z',
    };
    s.receive('zigbeeNetworkMap', map);
    expect(store.getters['zigbee-map/state']).toEqual(map);
    s.receive('zigbeeNetworkMap', { status: 'ready', map: [] });
    expect(store.getters['zigbee-map/state']).toEqual(map);
    store.commit('zigbee-map/clear');
  });

  test('operationSuccess and operationFailed raise alerts', () => {
    const before = store.getters['alerts/messages']().length;
    FakeSocket.last!.receive('operationFailed', 'boom');
    FakeSocket.last!.receive('operationSuccess', null);
    const msgs = store.getters['alerts/messages']();
    expect(msgs.length).toBe(before + 2);
  });

  test('automationRun failures create one deduplicated inbox item without an open history dialog', async () => {
    store.dispatch('notifications/clear');
    await store.dispatch('automations/init', [{
      id: 'a', friendlyname: 'Hall light', type: 'device', description: '', enabled: true, schedules: [], triggers: [],
    }]);
    const socket = FakeSocket.last!;
    const failure = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z',
      origin: 'device', outcome: 'failure', error: 'publish failed',
    };
    socket.receive('automationRun', failure);
    let items = store.getters['notifications/items']() as Array<Record<string, unknown>>;
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({
      severity: 'error',
      category: 'automation',
      title: 'Automation failed: Hall light',
      body: 'Trigger “action” failed: publish failed',
      action: { label: 'View automations', to: { name: 'viewer' } },
    });

    // Repeated failures for the same automation/trigger refresh one unread row.
    socket.receive('automationRun', { ...failure, id: 2, error: 'publish failed again' });
    items = store.getters['notifications/items']() as Array<Record<string, unknown>>;
    expect(items).toHaveLength(1);
    expect(items[0].body).toContain('publish failed again');

    // Success and malformed frames do not create notifications.
    socket.receive('automationRun', { ...failure, id: 3, outcome: 'success' });
    socket.receive('automationRun', { ...failure, id: 4, origin: 'future' });
    expect(store.getters['notifications/items']()).toHaveLength(1);

    // Without a loaded inventory the title falls back to the automation id.
    await store.dispatch('automations/init', []);
    socket.receive('automationRun', { ...failure, id: 5, automationId: 'unknown', triggerName: '', error: undefined });
    items = store.getters['notifications/items']() as Array<Record<string, unknown>>;
    expect(items).toHaveLength(2);
    expect(items[0].title).toBe('Automation failed: unknown');
    expect(items[0].body).toBe('The trigger could not complete.');
  });

  test('invalid JSON and envelopes cannot mutate hub state, unknown events are observable', () => {
    const socket = FakeSocket.last!;
    const before = store.getters['hub/devices'].length;
    for (const data of ['not-json', 'null', '42', '{"type":4}']) socket.onmessage?.({ data });
    socket.receive('unknown-type', {});
    expect(store.getters['hub/devices']).toHaveLength(before);
    expect(console.error).toHaveBeenCalledWith('Invalid hub message');
    expect(console.error).toHaveBeenCalledWith('Unhandled hub message type:', 'unknown-type');
  });
  test('sending while the socket is not open refuses the message', async () => {
    await store.dispatch('ws/emit', { event: 'setValue', message: {} });
    expect(FakeSocket.last!.sent).toEqual([]);
    expect(console.error).toHaveBeenCalledWith('Cannot send message: WebSocket is not open.');
  });

  // Spec 075 AC-42/43: unsent changes are reported, reads stay silent, nothing is queued.
  test('a change that cannot be sent is reported once and never replayed', async () => {
    const before = store.getters['alerts/messages']().length;
    await expect(store.dispatch('ws/emit', { event: 'saveAutomation', message: { id: 'a' } })).resolves.toBe(false);
    const messages = store.getters['alerts/messages']();
    expect(messages).toHaveLength(before + 1);
    expect(JSON.stringify(messages.at(-1))).toContain('Not connected to the hub');
    FakeSocket.last!.open();
    expect(FakeSocket.last!.sent.some((raw) => raw.includes('saveAutomation'))).toBe(false);
  });

  test('request resolves on correlated success, failure, timeout and disconnect', async () => {
    const socket = FakeSocket.last!;
    const offline = store.dispatch('ws/request', { event: 'saveObservationCalibration', message: {} });
    await expect(offline).resolves.toBe(false);

    socket.open();
    const pending = store.dispatch('ws/request', {
      event: 'saveObservationCalibration',
      message: { txPowerAt1m: -59, pathLossExponent: 2.5 },
    });
    const frame = JSON.parse(socket.sent.at(-1)!);
    expect(frame.type).toBe('saveObservationCalibration');
    expect(typeof frame.id).toBe('string');
    socket.receive('operationSuccess', null, frame.id);
    await expect(pending).resolves.toBe(true);

    const failed = store.dispatch('ws/request', { event: 'resetObservationCalibration', message: {} });
    const failedFrame = JSON.parse(socket.sent.at(-1)!);
    socket.receive('operationFailed', 'rejected', failedFrame.id);
    await expect(failed).resolves.toBe(false);

    const timedOut = store.dispatch('ws/request', {
      event: 'saveObservationCalibration',
      message: { txPowerAt1m: -59, pathLossExponent: 2.5 },
    });
    jest.advanceTimersByTime(30_000);
    await expect(timedOut).resolves.toBe(false);

    socket.open();
    const disconnected = store.dispatch('ws/request', {
      event: 'saveObservationCalibration',
      message: { txPowerAt1m: -59, pathLossExponent: 2.5 },
    });
    store.dispatch('ws/disconnect');
    await expect(disconnected).resolves.toBe(false);
  });

  test.each(['loadMetrics', 'loadAutomations', 'enableRemoteLogger'])('%s fails silently while offline', async (event) => {
    const before = store.getters['alerts/messages']().length;
    await expect(store.dispatch('ws/emit', { event, message: {} })).resolves.toBe(false);
    expect(store.getters['alerts/messages']()).toHaveLength(before);
  });

  test('an open socket sends and reports success to the caller', async () => {
    FakeSocket.last!.open();
    await expect(store.dispatch('ws/emit', { event: 'saveAutomation', message: { id: 'a' } })).resolves.toBe(true);
    expect(FakeSocket.last!.sent.at(-1)).toContain('saveAutomation');
  });

  test('close moves to connecting and schedules a reconnect', () => {
    jest.useFakeTimers();
    FakeSocket.last!.onclose?.({});
    expect(store.getters['ws/getConnectionStatus']).toBe('reconnecting');
  });

  // Spec 076: correlated request/reply. The hub answers only this socket.
  test('every request carries a top-level correlation id', async () => {
    const socket = FakeSocket.last!;
    socket.open();
    await store.dispatch('ws/emit', { event: 'saveAutomation', message: { id: 'a' } });
    const frame = JSON.parse(socket.sent.at(-1)!);
    expect(typeof frame.id).toBe('string');
    expect(frame.id.length).toBeGreaterThan(0);
    expect(frame.payload).toEqual({ id: 'a' });
  });

  test('a correlated reply releases the pending request without a timeout alert', async () => {
    const socket = FakeSocket.last!;
    socket.open();
    const before = store.getters['alerts/messages']().length;
    await store.dispatch('ws/emit', { event: 'loadMetrics', message: { id: 'lamp' } });
    const request = JSON.parse(socket.sent.at(-1)!);
    socket.receive('metrics', { deviceId: 'lamp' }, request.id);
    jest.advanceTimersByTime(30_000);
    expect(store.getters['alerts/messages']()).toHaveLength(before);
    expect(store.getters['metrics/view']('lamp')).toEqual({ deviceId: 'lamp' });
  });

  test('a legacy reply without replyTo releases the pending request', async () => {
    const socket = FakeSocket.last!;
    socket.open();
    const before = store.getters['alerts/messages']().length;
    await store.dispatch('ws/emit', { event: 'loadMetrics', message: { id: 'lamp' } });
    socket.receive('metrics', { deviceId: 'lamp' });
    jest.advanceTimersByTime(30_000);
    expect(store.getters['alerts/messages']()).toHaveLength(before);
  });

  test('an unanswered request raises an alert after 30 s while connected', async () => {
    const socket = FakeSocket.last!;
    socket.open();
    const before = store.getters['alerts/messages']().length;
    await store.dispatch('ws/emit', { event: 'loadMetrics', message: { id: 'lamp' } });
    jest.advanceTimersByTime(29_999);
    expect(store.getters['alerts/messages']()).toHaveLength(before);
    jest.advanceTimersByTime(1);
    const messages = store.getters['alerts/messages']();
    expect(messages).toHaveLength(before + 1);
    expect(JSON.stringify(messages.at(-1))).toContain('did not answer');
  });

  test('disconnect releases pending requests without an alert', async () => {
    const socket = FakeSocket.last!;
    socket.open();
    await store.dispatch('ws/emit', { event: 'loadMetrics', message: { id: 'lamp' } });
    expect(jest.getTimerCount()).toBe(1);
    const before = store.getters['alerts/messages']().length;
    await store.dispatch('ws/disconnect');
    expect(jest.getTimerCount()).toBe(0);
    jest.advanceTimersByTime(60_000);
    expect(store.getters['alerts/messages']()).toHaveLength(before);
  });

  test('a reply for an unknown or malformed correlation id is still routed', () => {
    const socket = FakeSocket.last!;
    socket.receive('metrics', { deviceId: 'lamp' }, 'not-pending');
    expect(store.getters['metrics/view']('lamp')).toEqual({ deviceId: 'lamp' });
    socket.onmessage?.({ data: JSON.stringify({ type: 'metrics', payload: { deviceId: 'lamp' }, replyTo: 42 }) });
    expect(store.getters['metrics/view']('lamp')).toEqual({ deviceId: 'lamp' });
  });
});

// Lifecycle assertions share the same production owner as inbound routing.
describe('connection lifecycle', () => {
 let previous: unknown;
 beforeEach(() => {
  jest.useFakeTimers();
  previous = globalThis.WebSocket;
  Object.assign(globalThis, { WebSocket: FakeSocket });
  store.dispatch('ws/disconnect');
  FakeSocket.instances = [];
  jest.spyOn(console, 'log').mockImplementation(() => {});
  jest.spyOn(console, 'error').mockImplementation(() => {});
  // Jitter factor 1.0 keeps delays exact; individual tests override it.
  jest.spyOn(Math, 'random').mockReturnValue(0.5);
  jest.mocked(restoreSession).mockReset().mockResolvedValue({ id: 'local', username: 'Offline User' } as never);
 });
 afterEach(() => {
  store.dispatch('ws/disconnect');
  jest.clearAllTimers(); jest.useRealTimers();
  Object.assign(globalThis, { WebSocket: previous });
  jest.restoreAllMocks();
 });
 test('startup is idle then connecting, with one socket for repeated clicks', async () => {
  expect(store.getters['ws/getConnectionStatus']).toBe('idle');
  await store.dispatch('ws/connect');
  expect(store.getters['ws/getConnectionStatus']).toBe('connecting');
  await store.dispatch('ws/connect');
  expect(FakeSocket.instances).toHaveLength(1);
  FakeSocket.last!.open();
  await store.dispatch('ws/connect');
  expect(FakeSocket.instances).toHaveLength(1);
 });
 test('production without an explicit URL derives wss from the page', async () => {
  const previousUrl = process.env.VITE_WS_BASE_URL;
  const previousWindow = (globalThis as any).window;
  process.env.VITE_WS_BASE_URL = '';
  (globalThis as any).window = { location: { protocol: 'https:', host: 'hub.example' } };
  try {
   await store.dispatch('ws/connect');
   expect(FakeSocket.last!.url).toBe('wss://hub.example/ws');
  } finally {
   if (previousUrl === undefined) delete process.env.VITE_WS_BASE_URL;
   else process.env.VITE_WS_BASE_URL = previousUrl;
   if (previousWindow === undefined) delete (globalThis as any).window;
   else (globalThis as any).window = previousWindow;
  }
 });
 test('hung first handshake times out at ten seconds and recovers', async () => {
  await store.dispatch('ws/connect');
  jest.advanceTimersByTime(9999);
  expect(store.getters['ws/getConnectionStatus']).toBe('connecting');
  jest.advanceTimersByTime(1);
  expect(store.getters['ws/getConnectionStatus']).toBe('reconnecting');
  jest.advanceTimersByTime(1000);
  expect(FakeSocket.instances).toHaveLength(2);
  FakeSocket.last!.open();
  expect(store.getters['ws/getConnectionStatus']).toBe('connected');
  expect(jest.getTimerCount()).toBe(0);
 });
 test('cleanup ignores late callbacks and cancels pending reconnect', async () => {
  await store.dispatch('ws/connect');
  const old = FakeSocket.last!;
  old.open(); old.close();
  await store.dispatch('ws/disconnect');
  old.onopen?.({}); old.onclose?.({});
  old.receive('deviceList', []);
  jest.advanceTimersByTime(120000);
  expect(store.getters['ws/getConnectionStatus']).toBe('idle');
  expect(store.getters['ws/getSocket']).toBeNull();
  expect(FakeSocket.instances).toHaveLength(1);
  expect(jest.getTimerCount()).toBe(0);
 });
 test('replaced sockets cannot change the current connection', async () => {
  await store.dispatch('ws/connect'); const old = FakeSocket.last!;
  old.close();
  await store.dispatch('ws/connect'); const current = FakeSocket.last!;
  current.open(); old.onopen?.({}); old.onclose?.({});
  expect(store.getters['ws/getSocket']).toBe(current);
  expect(store.getters['ws/getConnectionStatus']).toBe('connected');
  expect(jest.getTimerCount()).toBe(0);
 });
 test('constructor failures use bounded retry and disconnect cancels it', async () => {
  Object.assign(globalThis, { WebSocket: class { constructor() { throw new Error('invalid endpoint'); } } });
  await store.dispatch('ws/connect');
  expect(store.getters['ws/getConnectionStatus']).toBe('reconnecting');
  expect(jest.getTimerCount()).toBe(1);
  await store.dispatch('ws/disconnect');
  expect(jest.getTimerCount()).toBe(0);
 });
 const flush = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
 async function failFastRetries() {
  await store.dispatch('ws/connect');
  for (let i = 0; i < 10; i++) {
   FakeSocket.last!.close();
   const delay = Math.min(1000 * 2 ** i, 30000);
   jest.advanceTimersByTime(delay - 1);
   expect(FakeSocket.instances).toHaveLength(i + 1);
   jest.advanceTimersByTime(1);
   expect(FakeSocket.instances).toHaveLength(i + 2);
  }
  FakeSocket.last!.close();
 }
 // Spec 075 AC-34/35: no retry ceiling; after ten fast attempts it retries every minute as "disconnected".
 test('ten failed fast retries continue every minute without flickering the status', async () => {
  await failFastRetries();
  expect(store.getters['ws/getConnectionStatus']).toBe('disconnected');
  expect(jest.getTimerCount()).toBe(1);
  for (let slow = 1; slow <= 2; slow++) {
   jest.advanceTimersByTime(59_999);
   expect(FakeSocket.instances).toHaveLength(11 + slow - 1);
   jest.advanceTimersByTime(1);
   await flush();
   expect(restoreSession).toHaveBeenCalledTimes(slow);
   expect(FakeSocket.instances).toHaveLength(11 + slow);
   expect(store.getters['ws/getConnectionStatus']).toBe('disconnected');
   FakeSocket.last!.close();
  }
  FakeSocket.last!.open();
  expect(store.getters['ws/getConnectionStatus']).toBe('connected');
 });
 // Spec 075 AC-36: an expired session goes to sign-in instead of retrying forever.
 test('a slow attempt with no session signs out and stops retrying', async () => {
  store.commit('auth/login', { id: 'local', username: 'Offline User' });
  jest.mocked(restoreSession).mockResolvedValue(null);
  await failFastRetries();
  jest.advanceTimersByTime(60_000);
  await flush();
  expect(store.getters['auth/isAuthenticated']()).toBe(false);
  expect(FakeSocket.instances).toHaveLength(11);
 });
 test('an unreachable session check still retries and adds no session notice', async () => {
  store.commit('auth/login', { id: 'local', username: 'Offline User' });
  jest.mocked(restoreSession).mockRejectedValue(new Error('offline'));
  await failFastRetries();
  jest.advanceTimersByTime(60_000);
  await flush();
  expect(FakeSocket.instances).toHaveLength(12);
  expect(store.getters['auth/validation']).toBe('authenticated');
 });
 // Spec 075 AC-37: leaving the shell while the probe runs cancels the attempt.
 test('disconnect during the session check cancels the slow attempt', async () => {
  let release!: () => void;
  jest.mocked(restoreSession).mockReturnValue(new Promise((resolve) => { release = () => resolve({ id: 'local', username: 'Offline User' } as never); }));
  await failFastRetries();
  jest.advanceTimersByTime(60_000);
  await store.dispatch('ws/disconnect');
  release();
  await flush();
  expect(FakeSocket.instances).toHaveLength(11);
  expect(store.getters['ws/getConnectionStatus']).toBe('idle');
  expect(jest.getTimerCount()).toBe(0);
 });
 test('retry delays carry ±20 % jitter', async () => {
  jest.spyOn(Math, 'random').mockReturnValue(0);
  await store.dispatch('ws/connect');
  FakeSocket.last!.close();
  jest.advanceTimersByTime(799);
  expect(FakeSocket.instances).toHaveLength(1);
  jest.advanceTimersByTime(1);
  expect(FakeSocket.instances).toHaveLength(2);
 });
 test('manual reconnect from the slow phase resets to fast backoff', async () => {
  await failFastRetries();
  await store.dispatch('ws/connect');
  expect(store.getters['ws/getConnectionStatus']).toBe('reconnecting');
  FakeSocket.last!.close();
  jest.advanceTimersByTime(1000);
  expect(FakeSocket.instances).toHaveLength(13);
 });
});

describe('spatial target frames', () => {
  beforeEach(() => {
    store.commit('hub/clear');
  });

  test('a validated frame is stored for a known device', () => {
    const id = '0x0000000000000011';
    store.commit('hub/setDevices', (hubState.payload as any).devices);
    store.commit('hub/updateSpatialTargets', {
      id,
      at: '2026-11-03T10:00:00.000Z',
      targets: [
        { id: 1, active: true, x: { value: 1200, unit: 'mm' }, y: { value: 2000, unit: 'mm' } },
        { id: 2, active: false },
      ],
    });
    const frame = store.getters['hub/spatialFrame'](id);
    expect(frame.targets).toHaveLength(2);
    expect(frame.targets[0].x).toEqual({ value: 1200, unit: 'mm' });
    expect(frame.targets[1].x).toBeUndefined();
  });

  test('malformed payloads and unknown devices are ignored', () => {
    store.commit('hub/setDevices', (hubState.payload as any).devices);
    store.commit('hub/updateSpatialTargets', { id: 'missing', at: '2026-11-03T10:00:00.000Z', targets: [] });
    expect(store.getters['hub/spatialFrame']('missing')).toBeUndefined();

    store.commit('hub/updateSpatialTargets', { id: '0x0000000000000011', at: 'not-a-date', targets: [] });
    expect(store.getters['hub/spatialFrame']('0x0000000000000011')).toBeUndefined();
  });
});
