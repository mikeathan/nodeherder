import { test as base, expect, Page } from '@playwright/test';
import { spawn, type ChildProcess } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { APP_ORIGIN, PROXY_PORT, hubPortFor, mockPortFor } from './ports';

export const HUB_API = process.env.E2E_HUB_API ?? `http://localhost:${PROXY_PORT}/api`;
// The WebSocket origin compiled into the app. It derives from PROXY_PORT; set
// E2E_APP_WS_URL only when running a custom-built bundle with a different origin.
export const APP_WS_URL = process.env.E2E_APP_WS_URL ?? `ws://localhost:${PROXY_PORT}/ws`;
// Worker-scoped: the Go fixture port differs per worker. ES module live bindings mean
// importers see the value assigned by the worker fixture before their tests run.
export let AUTOMATION_HUB_API = process.env.E2E_AUTOMATION_HUB_API ?? 'http://localhost:4120/api';

/**
 * Clear state the mock accumulated in earlier specs.
 *
 * The mock server is shared by every browser test in a worker, so a triage decision made by one spec
 * was still applied in the next — desktop marked a device known and mobile then started without it,
 * which surfaced as an intermittent failure that passed in isolation.
 *
 * @returns the mock's increasing reset version, for callers that assert isolation.
 * @throws when the fixture is unreachable or rejects the reset, so the failure stays local.
 */
export async function resetMockState(page: Page): Promise<number> {
  const response = await page.request.post(`${HUB_API}/__test/reset`);
  if (!response.ok()) throw new Error(`mock reset failed: ${response.status()} ${await response.text()}`);
  return (await response.json()).version as number;
}

/**
 * Put the Node mock's Home layout back to the fixture.
 *
 * The mock keeps an accepted layout in memory for the worker's lifetime, so any test that saves one changes
 * what every later test sees. Tests previously restored by hand in a `finally`; two did not, and one
 * of those shipped and failed on CI. Resetting here makes the suite order-independent instead of
 * relying on each test to remember.
 *
 * @returns the fixture layout's ETag, for callers that need the fresh precondition.
 * @throws when the fixture is unreachable or rejects the reset.
 */
export async function resetHomeLayout(page: Page): Promise<string> {
  const response = await page.request.post(`${HUB_API}/__test/home/reset`);
  if (!response.ok()) throw new Error(`home reset failed: ${response.status()} ${await response.text()}`);
  return (await response.json()).data.etag as string;
}

/**
 * Seed synthetic automations into the Node mock and broadcast the inventory.
 *
 * @param count requested synthetic automations (the mock clamps to 5..20).
 * @throws when the fixture rejects the seed request.
 */
export async function seedMockAutomations(page: Page, count = 12): Promise<void> {
  const response = await page.request.post(`${HUB_API}/__test/automations-many`, { data: { count } });
  if (!response.ok()) throw new Error(`automation seed failed: ${response.status()} ${await response.text()}`);
}

/** Remove synthetic spec 122 automations and broadcast the fixture inventory. */
async function resetMockAutomations(page: Page): Promise<void> {
  const response = await page.request.post(`${HUB_API}/__test/automations-many/clear`);
  if (!response.ok()) throw new Error(`automation reset failed: ${response.status()} ${await response.text()}`);
}

/**
 * Push one live device report through the mock, the way the hub broadcasts an MQTT update.
 *
 * Browser tests used to wait for the mock's background timer, which made the report arrive at a
 * random moment and sometimes during another assertion. They now push the exact report they need.
 *
 * @param options.availability optional availability to apply with the report.
 * @param options.last_seen optional RFC3339 timestamp to apply with the report.
 * @throws when the fixture rejects the push.
 */
export async function pushDeviceUpdate(
  page: Page,
  id: string,
  data: Record<string, unknown>,
  options: { availability?: string; last_seen?: string } = {}
): Promise<void> {
  const response = await page.request.post(`${HUB_API}/__test/device/${encodeURIComponent(id)}/update`, {
    data: { data, ...options },
  });
  if (!response.ok()) throw new Error(`device push failed: ${response.status()} ${await response.text()}`);
}

/**
 * Wait for a route's content to finish its initial load without relying on network idleness.
 *
 * Passes once `#nh-content` is visible and no descendant still reports `aria-busy="true"`, so a
 * loading skeleton cannot satisfy an assertion that was meant for loaded content.
 */
export async function waitForContentReady(page: Page): Promise<void> {
  await expect(page.locator('#nh-content')).toBeVisible();
  await expect(page.locator('#nh-content [aria-busy="true"]')).toHaveCount(0);
}

export type Frame = { type: string; payload: any };

/**
 * Matches one lazy route module in both server modes: the `.vue` source path on the Vite dev
 * server (`E2E_DEV_SERVER=1`) and the hashed route chunk in the built bundle. Tests that defer a
 * chunk to prove loading behaviour stay valid after the suite moved to `vite preview` (spec 077).
 */
export function lazyModuleMatcher(componentPath: string): (url: URL) => boolean {
  const chunk = componentPath.split('/').pop() ?? componentPath;
  const source = new RegExp(`/src/components/${componentPath}\\.vue$`);
  const built = new RegExp(`/assets/${chunk}-[^/]+\\.js$`);
  return (url) => source.test(url.pathname) || built.test(url.pathname);
}

/** Records every WebSocket frame the page sends and receives (wire-contract assertions). */
export class WsRecorder {
  readonly sent: Frame[] = [];
  readonly received: Frame[] = [];

  constructor(page: Page) {
    page.on('websocket', (ws) => {
      ws.on('framesent', (f) => this.push(this.sent, f.payload));
      ws.on('framereceived', (f) => this.push(this.received, f.payload));
    });
  }

  private push(list: Frame[], raw: string | Buffer) {
    try {
      const obj = JSON.parse(String(raw));
      if (obj && typeof obj.type === 'string') list.push({ type: obj.type, payload: obj.payload });
    } catch {
      /* non-JSON frame */
    }
  }

  sentOf(type: string): Frame[] {
    return this.sent.filter((f) => f.type === type);
  }

  async waitForSent(type: string, match: (payload: any) => boolean = () => true, timeout = 7_000): Promise<Frame> {
    let found: Frame | undefined;
    await expect.poll(() => (found = this.sent.find((f) => f.type === type && match(f.payload))), { message: `frame ${type} sent`, timeout }).toBeTruthy();
    return found!;
  }

  async waitForReceived(type: string, match: (payload: any) => boolean = () => true, timeout = 7_000): Promise<Frame> {
    let found: Frame | undefined;
    await expect.poll(() => (found = this.received.find((f) => f.type === type && match(f.payload))), { message: `frame ${type} received`, timeout }).toBeTruthy();
    return found!;
  }
}

/**
 * Signs in through the real mock OAuth round trip (POST /auth/login -> provider URL ->
 * /auth/callback sets the session cookie -> redirect to /?auth=success), without clicking.
 */
export async function signIn(page: Page, path = '/'): Promise<void> {
  const res = await page.request.post(`${HUB_API}/auth/login`);
  const { url } = await res.json();
  // Set the session cookie through the shared request context instead of mounting the
  // callback page, then navigate once to the destination. This removes one full app mount
  // from every test that only needs an authenticated page.
  await page.request.get(url);
  await page.goto(path);
}

/** Select the isolated Go hub for this page only; the other suites keep the Node mock. */
export async function signInAutomationHub(page: Page, path: string): Promise<void> {
  await page.route(`${HUB_API}/**`, async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    await route.fulfill({ response });
  });
  const appWs = new URL(APP_WS_URL);
  const automation = new URL(AUTOMATION_HUB_API);
  await page.addInitScript(({ appHost, appPort, appPath, automationHost, automationPort }) => {
    const NativeWebSocket = window.WebSocket;
    window.WebSocket = class extends NativeWebSocket {
      constructor(url: string | URL, protocols?: string | string[]) {
        const target = new URL(url, window.location.href);
        if (target.hostname === appHost && target.port === appPort && target.pathname === appPath) {
          target.hostname = automationHost;
          target.port = automationPort;
        }
        super(target, protocols);
      }
    };
  }, {
    appHost: appWs.hostname,
    appPort: appWs.port,
    appPath: appWs.pathname,
    automationHost: automation.hostname,
    automationPort: automation.port,
  });
  const login = await page.request.post(`${AUTOMATION_HUB_API}/auth/login`);
  expect(login.ok()).toBeTruthy();
  const { url } = await login.json();
  const callback = await page.request.get(url);
  expect(callback.ok()).toBeTruthy();
  const reset = await page.request.post(`${AUTOMATION_HUB_API}/__test/reset`);
  expect(reset.status()).toBe(204);
  await page.goto(path);
}

type ManagedProcess = { child: ChildProcess; output: () => string; error: () => Error | undefined };
type WorkerHub = { slot: number };
type WorkerFixtures = { workerHub: WorkerHub };

const moduleDir = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(moduleDir, '../..');
const backendDir = path.resolve(frontendDir, '../backend');

/** Start a child and keep its recent output for a startup failure message. */
function startProcess(command: string, args: string[], options: { cwd: string; env: NodeJS.ProcessEnv }): ManagedProcess {
  const child = spawn(command, args, {
    ...options,
    // A new process group lets teardown kill the Go test wrapper and its compiled test
    // binary together. Windows has no equivalent; child.kill remains the fallback there.
    detached: process.platform !== 'win32',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  let output = '';
  let spawnError: Error | undefined;
  const append = (chunk: Buffer) => {
    output = (output + chunk.toString()).slice(-8192);
  };
  child.stdout?.on('data', append);
  child.stderr?.on('data', append);
  child.on('error', (error) => {
    spawnError = error;
    output += `\n${error.message}`;
  });
  return { child, output: () => output, error: () => spawnError };
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Poll a fixture health route until its identity and run id match. */
async function waitForHealth(
  url: string,
  fixture: string,
  runId: string,
  timeoutMs: number,
  process?: ManagedProcess
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const spawnError = process?.error();
    if (spawnError) {
      throw new Error(`${fixture} failed to start: ${spawnError.message}\n${process?.output() ?? ''}`);
    }
    if (process && (process.child.exitCode !== null || process.child.signalCode)) {
      throw new Error(`${fixture} exited before becoming ready:\n${process.output()}`);
    }
    try {
      const response = await fetch(url, { signal: AbortSignal.timeout(1_000) });
      if (response.ok) {
        const body = (await response.json()) as { fixture?: string; run_id?: string };
        if (body.fixture === fixture && body.run_id === runId) return;
        throw new Error(
          `${fixture} identity mismatch at ${url}: got ${body.fixture ?? 'unknown'}/${body.run_id ?? 'unknown'}, want ${fixture}/${runId}` +
            (process ? `\n${process.output()}` : '')
        );
      }
    } catch (error) {
      if (error instanceof Error && error.message.includes('identity mismatch')) throw error;
      // Server is still starting.
    }
    await delay(100);
  }
  throw new Error(`timed out waiting for ${fixture} at ${url}${process ? `:\n${process.output()}` : ''}`);
}

/** Stop a child, escalating to SIGKILL if it ignores SIGTERM. */
async function stopProcess(process: ManagedProcess): Promise<void> {
  if (process.child.exitCode !== null || process.child.signalCode) return;
  await new Promise<void>((resolve) => {
    const timer = setTimeout(() => {
      signalProcess(process.child, 'SIGKILL');
      resolve();
    }, 5_000);
    process.child.once('exit', () => {
      clearTimeout(timer);
      resolve();
    });
    signalProcess(process.child, 'SIGTERM');
  });
}

/** Signal the child's process group on POSIX so a `go test` grandchild is included. */
function signalProcess(child: ChildProcess, signal: NodeJS.Signals): void {
  if (process.platform !== 'win32' && child.pid) {
    try {
      process.kill(-child.pid, signal);
      return;
    } catch {
      // Fall back to the direct child if the group is already gone.
    }
  }
  child.kill(signal);
}

function startMock(mockPort: number, runId: string): ManagedProcess {
  return startProcess(process.execPath, [path.join(frontendDir, 'tools/server/index.mjs')], {
    cwd: frontendDir,
    env: {
      ...process.env,
      NODEHERDER_MOCK_PORT: String(mockPort),
      NODEHERDER_MOCK_CORS_ORIGIN: APP_ORIGIN,
      NODEHERDER_E2E_RUN_ID: runId,
    },
  });
}

function startHub(hubPort: number, runId: string, dataDir: string, logsDir: string): ManagedProcess {
  const configured = process.env.E2E_HUB_BINARY;
  const configuredBinary = configured
    ? (path.isAbsolute(configured) ? configured : path.resolve(backendDir, configured))
    : undefined;
  if (configuredBinary && !existsSync(configuredBinary)) {
    throw new Error(`E2E_HUB_BINARY points to a missing file: ${configuredBinary}`);
  }
  const defaultBinary = path.join(backendDir, process.platform === 'win32' ? 'e2e-hub.test.exe' : 'e2e-hub.test');
  const binary = configuredBinary ?? defaultBinary;
  const useBinary = existsSync(binary);
  const command = useBinary ? binary : 'go';
  const args = useBinary
    ? ['-test.run', '^TestAutomationBrowserHub$', '-test.timeout=20m']
    : ['test', '-count=1', '-timeout=20m', '-run', '^TestAutomationBrowserHub$', './internal'];
  return startProcess(command, args, {
    cwd: backendDir,
    env: {
      ...process.env,
      NODEHERDER_BROWSER_HUB: '1',
      NODEHERDER_E2E_RUN_ID: runId,
      NODEHERDER_E2E_HUB_PORT: String(hubPort),
      NODEHERDER_E2E_FRONTEND_ORIGIN: APP_ORIGIN,
      DATA_DIR: dataDir,
      LOGS_DIR: logsDir,
    },
  });
}

type Fixtures = { ws: WsRecorder; routeTeardown: void; homeReset: void; automationsReset: void };

export const test = base.extend<Fixtures, WorkerFixtures>({
  /**
   * Own one Node mock and one Go fixture per worker.
   *
   * The built app still targets localhost:4110; the proxy on that port reads the
   * `nh-e2e-worker` cookie set by the page fixture and forwards to this worker's mock.
   * The Go fixture port is worker-specific because automation tests talk to it directly.
   */
  workerHub: [
    async ({}, use, workerInfo) => {
      const runId = process.env.NODEHERDER_E2E_RUN_ID;
      if (!runId) throw new Error('NODEHERDER_E2E_RUN_ID is required for browser fixtures');
      if (process.env.E2E_EXTERNAL_SERVERS === '1') {
        AUTOMATION_HUB_API = process.env.E2E_AUTOMATION_HUB_API ?? AUTOMATION_HUB_API;
        await waitForHealth(`${HUB_API}/__test/health`, 'nodeherder-node-browser', runId, 15_000);
        await waitForHealth(`${AUTOMATION_HUB_API}/__test/health`, 'nodeherder-go-browser', runId, 15_000);
        await use({ slot: 0 });
        return;
      }

      const workerIndex = workerInfo.parallelIndex;
      const mockPort = mockPortFor(workerIndex);
      const hubPort = hubPortFor(workerIndex);
      const workerData = path.join(tmpdir(), 'nodeherder-e2e', runId, String(hubPort));
      const logsDir = path.join(workerData, 'logs');
      await waitForHealth(`http://localhost:${PROXY_PORT}/__proxy/health`, 'nodeherder-e2e-proxy', runId, 5_000);
      mkdirSync(logsDir, { recursive: true });
      let mock: ManagedProcess | undefined;
      let hub: ManagedProcess | undefined;
      let killOnExit: (() => void) | undefined;
      let killOnSignal: (() => void) | undefined;
      try {
        mock = startMock(mockPort, runId);
        hub = startHub(hubPort, runId, workerData, logsDir);
        killOnExit = () => {
          if (mock) signalProcess(mock.child, 'SIGKILL');
          if (hub) signalProcess(hub.child, 'SIGKILL');
        };
        killOnSignal = () => {
          killOnExit?.();
          process.exit(1);
        };
        process.once('exit', killOnExit);
        process.once('SIGINT', killOnSignal);
        process.once('SIGTERM', killOnSignal);
        await waitForHealth(`http://localhost:${mockPort}/api/__test/health`, 'nodeherder-node-browser', runId, 30_000, mock);
        await waitForHealth(`http://localhost:${hubPort}/api/__test/health`, 'nodeherder-go-browser', runId, 90_000, hub);
        AUTOMATION_HUB_API = `http://localhost:${hubPort}/api`;
        await use({ slot: workerIndex });
      } finally {
        if (killOnExit) process.off('exit', killOnExit);
        if (killOnSignal) {
          process.off('SIGINT', killOnSignal);
          process.off('SIGTERM', killOnSignal);
        }
        await Promise.all([mock && stopProcess(mock), hub && stopProcess(hub)]);
        // Keep the fixture logs available to Playwright's failure artifacts before the
        // temporary data directory is removed.
        try {
          const artifacts = path.resolve(frontendDir, 'test-results', `worker-${workerIndex}`);
          mkdirSync(artifacts, { recursive: true });
          cpSync(logsDir, path.join(artifacts, 'logs'), { recursive: true });
        } catch {
          // Diagnostics are best effort; never mask the test result.
        }
        rmSync(workerData, { recursive: true, force: true });
      }
    },
    { scope: 'worker' },
  ],
  /**
   * Carry the worker identity to the proxy. `page.request` and `route.fetch()` include
   * context cookies, so one rule covers the browser and every test helper.
   */
  page: async ({ page, workerHub }, use) => {
    await page.context().addCookies([
      { name: 'nh-e2e-worker', value: String(workerHub.slot), url: `http://localhost:${PROXY_PORT}`, httpOnly: true, sameSite: 'Lax' },
    ]);
    await use(page);
  },
  ws: async ({ page }, use) => {
    await use(new WsRecorder(page));
  },
  /**
   * Abandon any route handler still in flight before the context closes.
   *
   * Automatic and unconditional. A handler that is mid-`route.fetch` when the page closes rejects
   * with "Target page, context or browser has been closed", and Playwright surfaces that as a test
   * failure. It is a race between the proxy and teardown, not a product defect: it depends on
   * whether anything happens to be loading at the end of the test, which is why the suite could
   * pass for months and then fail once on CI. Playwright's own message for it recommends exactly
   * this call. A no-op for tests that install no routes.
   */
  routeTeardown: [
    async ({ page }, use) => {
      await use();
      await page.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => undefined);
    },
    { auto: true },
  ],
  /**
   * Return the mock's Home layout to the fixture after every test.
   *
   * Cheap (one local request) and it removes a whole class of cross-test coupling: the mock keeps
   * an accepted layout for the worker's lifetime, so a test that saved one used to decide what the next
   * test saw. Hand-written `finally` restores could not cover that, because forgetting one is
   * invisible until it fails somewhere unrelated. Suites that use the Go hub are unaffected —
   * this route only exists on the mock.
   */
  homeReset: [
    async ({ page }, use) => {
      await use();
      await resetHomeLayout(page);
    },
    { auto: true },
  ],
  /** Remove spec 122 synthetic automation cards after every test. */
  automationsReset: [
    async ({ page }, use) => {
      await use();
      await resetMockAutomations(page);
    },
    { auto: true },
  ],
});

export { expect };

type Point = { x: number; y: number };

/**
 * Drags from one point to another the way the device would: touch events on touch devices
 * (phones), mouse events otherwise. Moves in small steps so drag libraries see a gesture.
 */
export async function dragBetween(
  page: Page, from: Point, to: Point, steps = 14, beforeRelease?: () => Promise<void>
): Promise<void> {
  const touch = await page.evaluate(() => navigator.maxTouchPoints > 0);
  const at = (i: number) => ({ x: from.x + ((to.x - from.x) * i) / steps, y: from.y + ((to.y - from.y) * i) / steps });
  if (!touch) {
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    for (let i = 1; i <= steps; i++) await page.mouse.move(at(i).x, at(i).y);
    await beforeRelease?.();
    await page.mouse.up();
    return;
  }
  const cdp = await page.context().newCDPSession(page);
  const send = (type: 'touchStart' | 'touchMove' | 'touchEnd', p?: Point) =>
    cdp.send('Input.dispatchTouchEvent', { type, touchPoints: p ? [{ x: p.x, y: p.y }] : [] });
  await send('touchStart', from);
  for (let i = 1; i <= steps; i++) {
    await send('touchMove', at(i));
    // Let the browser paint the move instead of guessing at a 16 ms delay.
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
  }
  await beforeRelease?.();
  await send('touchEnd');
  await cdp.detach();
}
