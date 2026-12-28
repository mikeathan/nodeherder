import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import http from 'node:http';

// The fixture mode is read when the mock modules load, so set it before importing them.
process.env.NODEHERDER_E2E_RUN_ID = 'fixture-test';
const express = (await import('express')).default;
const { initState, appendAutomationRun, getAutomations } = await import('./state.mjs');
const { registerRoutes } = await import('./routes.mjs');
const { registerWebsocket } = await import('./ws.mjs');

let server;
let base;
let socket;
let frames = [];
let nextId = 0;
const waiters = new Map();

function waitFor(type, match = () => true, timeoutMs = 2_000) {
  const existing = frames.find((frame) => frame.type === type && match(frame.payload));
  if (existing) return Promise.resolve(existing);
  const id = ++nextId;
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      waiters.delete(id);
      reject(new Error(`timed out waiting for ${type}`));
    }, timeoutMs);
    waiters.set(id, (frame) => {
      if (frame.type !== type || !match(frame.payload)) return false;
      clearTimeout(timer);
      waiters.delete(id);
      resolve(frame);
      return true;
    });
  });
}

async function post(path, body) {
  const response = await fetch(`${base}${path}`, {
    method: 'POST',
    headers: body === undefined ? undefined : { 'content-type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  assert.equal(response.ok, true, `${path} returned ${response.status}`);
  return response.status === 204 ? null : response.json();
}

before(async () => {
  initState();
  const app = express();
  app.use(express.json());
  server = http.createServer(app);
  registerWebsocket(app, server);
  registerRoutes(app);
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  base = `http://127.0.0.1:${server.address().port}`;
  socket = new WebSocket(`${base.replace('http', 'ws')}/ws`);
  socket.addEventListener('message', (event) => {
    const frame = JSON.parse(String(event.data));
    frames.push(frame);
    for (const waiter of [...waiters.values()]) waiter(frame);
  });
  await new Promise((resolve, reject) => {
    socket.addEventListener('open', resolve, { once: true });
    socket.addEventListener('error', reject, { once: true });
  });
});

after(async () => {
  socket?.close();
  if (server) await new Promise((resolve) => server.close(resolve));
});

test('e2e mode sends the connect snapshot and stops periodic observations', async () => {
  await waitFor('observations');
  frames = frames.filter((frame) => frame.type !== 'observations');
  await new Promise((resolve) => setTimeout(resolve, 2_100));
  assert.equal(frames.filter((frame) => frame.type === 'observations').length, 0);
});

test('fixture push routes deliver device, observation and logger frames', async () => {
  frames = [];
  assert.equal(await post('/api/__test/device/light-1/update', { data: { state: 'ON' }, availability: 'online' }), null);
  const device = await waitFor('deviceUpdated', (payload) => payload.id === 'light-1');
  assert.equal(device.payload.availability, 'online');
  assert.deepEqual(device.payload.data, { state: 'ON' });

  frames = [];
  assert.equal(await post('/api/__test/observations/publish'), null);
  const observation = await waitFor('observations');
  assert.equal(observation.payload.observing, true);

  frames = [];
  assert.equal(await post('/api/__test/console/log', { level: 'warning', message: 'fixture log' }), null);
  const log = await waitFor('logger');
  assert.equal(log.payload.level, 'warning');
  assert.equal(log.payload.message, 'fixture log');
});

test('integration signal catalog route serves synthetic sanitized descriptors', async () => {
  const response = await fetch(`${base}/api/automations/integration-signals`);
  assert.equal(response.status, 200);
  assert.equal(response.headers.get('cache-control'), 'private, no-store');
  const catalog = await response.json();
  const air = catalog.instances.find((instance) => instance.id === 'mock-air-quality');
  assert.ok(air);
  assert.equal(air.name, 'Home air quality');
  assert.equal(air.signals.find((signal) => signal.id === 'category').value.text, 'poor');
  const stale = catalog.instances.find((instance) => instance.id === 'mock-stale-fuel');
  assert.equal(stale.enabled, false);
  assert.equal(stale.signals[0].available, false);
  assert.equal(JSON.stringify(catalog).includes('credential'), false);
});

test('automation history clear returns counts and broadcasts convergence', async () => {
  const automationId = '0x0000000000000013';
  appendAutomationRun({ automationId, triggerName: 'presence', origin: 'device', outcome: 'success' });
  appendAutomationRun({ automationId, triggerName: 'presence', origin: 'manual', outcome: 'failure', error: 'fixture failure' });
  appendAutomationRun({ automationId: 'hidden-recipe', triggerName: 'sunset', origin: 'sun', outcome: 'success' });
  const summary = await (await fetch(`${base}/api/automations/history/summary`)).json();
  assert.deepEqual(summary, { runs: 3, automations: 2 });
  frames = frames.filter((frame) => frame.type !== 'automationHistoryCleared');
  await post('/api/automations/history/clear');
  const cleared = await waitFor('automationHistoryCleared', (payload) => payload.runs === 3);
  assert.equal(cleared.payload.automations, 2);
  assert.ok(cleared.payload.clearedThrough >= 3);
  assert.equal(getAutomations().find((item) => item.id === automationId).run, undefined);
  assert.deepEqual(await post('/api/automations/history/clear'), { runs: 0, automations: 0 });
  const empty = await (await fetch(`${base}/api/automations/history/summary`)).json();
  assert.deepEqual(empty, { runs: 0, automations: 0 });
});

test('zigbee mesh map fixture reads state and broadcasts refresh progress', async () => {
  const read = await fetch(`${base}/api/zigbee/network-map`);
  assert.equal(read.status, 200);
  assert.equal(read.headers.get('cache-control'), 'private, no-store');
  const initial = await read.json();
  assert.equal(initial.status, 'ready');
  assert.equal(initial.map.nodes.length, 4);
  assert.equal(initial.map.links.length, 3);

  frames = frames.filter((frame) => frame.type !== 'zigbeeNetworkMap');
  const started = await post('/api/zigbee/network-map/refresh');
  assert.equal(started.status, 'requesting');
  const requested = await waitFor('zigbeeNetworkMap', (payload) => payload.status === 'requesting');
  assert.ok(requested.payload.requestedAt);
  const conflict = await fetch(`${base}/api/zigbee/network-map/refresh`, { method: 'POST' });
  assert.equal(conflict.status, 409);
  assert.deepEqual(await conflict.json(), { error: 'request_in_progress' });
  const ready = await waitFor('zigbeeNetworkMap', (payload) => payload.status === 'ready' && payload.updatedAt !== initial.updatedAt);
  assert.equal(ready.payload.map.nodes.length, 4);
  await post('/api/__test/reset');
});

test('fixture reset restores notification config, counters and broadcasts the change', async () => {
  await post('/api/system/notify/config', {
    enabled: true,
    serverUrl: 'https://ntfy.sh',
    topic: 'home-reset-test',
    healthAlerts: false,
    deviceOfflineAlerts: true,
    deviceBatteryAlerts: true,
  });
  await post('/api/system/notify/test', {});
  const saved = await (await fetch(`${base}/api/system/notify/status`)).json();
  assert.equal(saved.configured, true);
  assert.equal(saved.sentCount, 1);

  frames = [];
  await post('/api/__test/reset');
  const notified = await waitFor('appConfig', (payload) => payload.hub?.notify?.enabled === false);
  assert.equal(notified.payload.hub.notify.topic, '');
  const status = await (await fetch(`${base}/api/system/notify/status`)).json();
  assert.deepEqual(status, {
    configured: false,
    lastSentAt: null,
    lastError: '',
    sentCount: 0,
    suppressedCount: 0,
  });
});

test('observation control publishes the new state and versions increase', async () => {
  const first = await post('/api/__test/reset');
  frames = [];
  const off = await post('/api/__test/observation', { enabled: false });
  assert.equal(off.observing, false);
  assert.ok(off.version > first.version);
  const observation = await waitFor('observations');
  assert.equal(observation.payload.observing, false);

  const second = await post('/api/__test/reset');
  assert.ok(second.version > off.version);
  await post('/api/__test/observation', { enabled: true });
});

test('many-automation layout fixture seeds and clears synthetic automations', async () => {
  const before = getAutomations().length;
  frames = [];
  await post('/api/__test/automations-many', { count: 12 });
  assert.equal(getAutomations().length, before + 12);
  const seeded = await waitFor('automations', (payload) => payload.length === before + 12);
  assert.ok(seeded.payload.some((automation) => automation.friendlyname === 'Test automation 12'));
  await post('/api/__test/automations-many/clear');
  assert.equal(getAutomations().length, before);
  const cleared = await waitFor('automations', (payload) => payload.length === before);
  assert.ok(cleared.payload.every((automation) => !automation.id.startsWith('0x000000000000e2')));
});

test('mock history load and clear replies satisfy the numeric snapshot contract', async () => {
  const automationId = '0x0000000000000013';
  appendAutomationRun({ automationId, triggerName: 'presence', origin: 'device', outcome: 'success' });
  frames = [];
  socket.send(JSON.stringify({ type: 'loadAutomationHistory', payload: { automationId }, id: 'load-history-contract' }));
  const loaded = await waitFor('automationHistory', (payload) =>
    payload.automationId === automationId && Array.isArray(payload.records) && payload.records.length === 1
  );
  assert.equal(typeof loaded.payload.generation, 'number');
  assert.equal(loaded.payload.records[0].generation, loaded.payload.generation);
  assert.equal(loaded.payload.clearedThrough, 0);

  frames = [];
  socket.send(JSON.stringify({ type: 'clearAutomationHistory', payload: { automationId }, id: 'clear-history-contract' }));
  const cleared = await waitFor('automationHistory', (payload) =>
    payload.automationId === automationId && payload.cleared === true
  );
  assert.equal(cleared.payload.generation, loaded.payload.generation + 1);
  assert.equal(typeof cleared.payload.clearedThrough, 'number');
  assert.ok(cleared.payload.clearedThrough >= 0);

  const afterClear = appendAutomationRun({ automationId, triggerName: 'presence', origin: 'manual', outcome: 'success' });
  assert.equal(afterClear.generation, cleared.payload.generation);
  const row = getAutomations().find((item) => item.id === automationId);
  assert.equal(row.run.generation, cleared.payload.generation);
});

test('energy tariff save/clear persists, broadcasts appConfig and survives reset', async () => {
  await post('/api/__test/reset');
  frames = [];
  const candidate = {
    currency: 'gbp',
    unitRate: 0.3269,
    standingChargePerDay: 0.5477,
    source: { kind: 'manual', label: 'Manual' },
  };
  const saved = await post('/api/system/energy-tariff', candidate);
  assert.equal(saved.currency, 'GBP');
  assert.equal(saved.unitRate, 0.3269);
  const broadcast = await waitFor('appConfig', (payload) => payload.hub?.energyTariff?.unitRate === 0.3269);
  assert.equal(broadcast.payload.hub.energyTariff.currency, 'GBP');
  assert.equal((await post('/api/__test/reset')).reset, true);
  frames = [];
  await post('/api/system/energy-tariff', candidate);
  const cleared = await fetch(`${base}/api/system/energy-tariff`, { method: 'DELETE' });
  assert.equal(cleared.status, 204);
  const afterClear = await waitFor('appConfig', (payload) => payload.hub?.energyTariff === null);
  assert.equal(afterClear.payload.hub.energyTariff, null);
  await post('/api/__test/reset');
});
