import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import http from 'node:http';
import { fileURLToPath } from 'node:url';
import { after, before, test } from 'node:test';

const PROXY_SCRIPT = fileURLToPath(new URL('./proxy.mjs', import.meta.url));

const PROXY_PORT = 5510;
const MOCK_BASE = 5511;
const STRIDE = 1;
const PROXY = `http://127.0.0.1:${PROXY_PORT}`;

let proxy;
const mocks = [];

function startMock(port, label) {
  return new Promise((resolve) => {
    const server = http.createServer((_req, res) => res.end(label));
    server.listen(port, '127.0.0.1', () => resolve(server));
  });
}

async function waitForProxy() {
  const deadline = Date.now() + 5_000;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(`${PROXY}/__proxy/health`);
      if (response.ok) return;
    } catch {
      // Still starting.
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error('proxy did not become ready');
}

before(async () => {
  mocks.push(await startMock(MOCK_BASE, 'worker-0'));
  mocks.push(await startMock(MOCK_BASE + STRIDE, 'worker-1'));
  proxy = spawn(process.execPath, [PROXY_SCRIPT], {
    env: {
      ...process.env,
      NODEHERDER_PROXY_PORT: String(PROXY_PORT),
      NODEHERDER_MOCK_BASE_PORT: String(MOCK_BASE),
      NODEHERDER_WORKER_STRIDE: String(STRIDE),
      NODEHERDER_MOCK_CORS_ORIGIN: 'http://localhost:4100',
      NODEHERDER_E2E_RUN_ID: 'proxy-test',
    },
    stdio: 'ignore',
  });
  await waitForProxy();
});

after(async () => {
  proxy?.kill('SIGKILL');
  await Promise.all(mocks.map((server) => new Promise((resolve) => server.close(resolve))));
});

test('routes HTTP by worker cookie', async () => {
  const zero = await fetch(`${PROXY}/api/who`, { headers: { cookie: 'nh-e2e-worker=0' } });
  assert.equal(await zero.text(), 'worker-0');
  const one = await fetch(`${PROXY}/api/who`, { headers: { cookie: 'nh-e2e-worker=1' } });
  assert.equal(await one.text(), 'worker-1');
});

test('answers CORS preflight without a worker cookie', async () => {
  const response = await fetch(`${PROXY}/api/who`, {
    method: 'OPTIONS',
    headers: {
      Origin: 'http://localhost:4100',
      'Access-Control-Request-Method': 'POST',
      'Access-Control-Request-Headers': 'content-type',
    },
  });
  assert.equal(response.status, 204);
  assert.equal(response.headers.get('access-control-allow-origin'), 'http://localhost:4100');
  assert.equal(response.headers.get('access-control-allow-credentials'), 'true');
});

test('rejects a non-preflight request without a worker cookie', async () => {
  const response = await fetch(`${PROXY}/api/who`);
  assert.equal(response.status, 400);
  assert.deepEqual(await response.json(), { error: 'missing_worker_cookie' });
});

test('reports a worker-unavailable error for an unstarted worker port', async () => {
  const response = await fetch(`${PROXY}/api/who`, { headers: { cookie: 'nh-e2e-worker=2' } });
  assert.equal(response.status, 502);
  assert.deepEqual(await response.json(), { error: 'worker_unavailable' });
});
