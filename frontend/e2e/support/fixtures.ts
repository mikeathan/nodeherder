import { test as base, expect, Page } from '@playwright/test';

export const HUB_API = process.env.E2E_HUB_API ?? 'http://localhost:4110/api';

/**
 * Clear state the mock accumulated in earlier specs.
 *
 * The mock server is shared by every browser test in a run, so a triage decision made by one spec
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
 * The mock keeps an accepted layout in memory for the whole run, so any test that saves one changes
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
 * Publish the current wireless observation fixture on demand.
 *
 * @throws when the fixture rejects the publish.
 */
export async function pushObservations(page: Page): Promise<void> {
  const response = await page.request.post(`${HUB_API}/__test/observations/publish`);
  if (!response.ok()) throw new Error(`observation push failed: ${response.status()} ${await response.text()}`);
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

export const AUTOMATION_HUB_API = 'http://localhost:4120/api';

/** Select the isolated Go hub for this page only; the other suites keep the Node mock. */
export async function signInAutomationHub(page: Page, path: string): Promise<void> {
  await page.route(`${HUB_API}/**`, async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    await route.fulfill({ response });
  });
  await page.addInitScript(() => {
    const NativeWebSocket = window.WebSocket;
    window.WebSocket = class extends NativeWebSocket {
      constructor(url: string | URL, protocols?: string | string[]) {
        const target = new URL(url);
        if (target.hostname === 'localhost' && target.port === '4110' && target.pathname === '/ws') target.port = '4120';
        super(target, protocols);
      }
    };
  });
  const login = await page.request.post(`${AUTOMATION_HUB_API}/auth/login`);
  expect(login.ok()).toBeTruthy();
  const { url } = await login.json();
  await page.goto(url);
  await expect(page).not.toHaveURL(/auth=success/);
  const reset = await page.request.post(`${AUTOMATION_HUB_API}/__test/reset`);
  expect(reset.status()).toBe(204);
  await page.goto(path);
}

type Fixtures = { ws: WsRecorder; routeTeardown: void; homeReset: void };

export const test = base.extend<Fixtures>({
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
   * an accepted layout for the entire run, so a test that saved one used to decide what the next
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
