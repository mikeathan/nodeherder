import { defineConfig, devices } from '@playwright/test';
import { randomUUID } from 'node:crypto';
import { APP_ORIGIN, MAX_WORKERS, MAX_WORKER_INDEX, MOCK_BASE_PORT, PROXY_PORT, WORKER_STRIDE } from './e2e/support/ports';

// Browser tests use the Node mock hub plus an isolated Go hub with in-memory MQTT.
// Never point these tests at a real hub: they toggle devices and save automations.
const CI = !!process.env.CI;
// Set E2E_EXTERNAL_SERVERS=1 with E2E_BASE_URL/E2E_HUB_API to target a manually
// started isolated servers (including the Go fixture on 4120).
const baseURL = process.env.E2E_BASE_URL ?? 'http://localhost:4100';
const externalServers = process.env.E2E_EXTERNAL_SERVERS === '1';
if (externalServers && !process.env.NODEHERDER_E2E_RUN_ID) throw new Error('External servers require a matching NODEHERDER_E2E_RUN_ID fixture handshake.');
process.env.NODEHERDER_E2E_RUN_ID ??= randomUUID();

// Browser tests default to the production-mode bundle: no dependency optimizer can reload a
// page mid-navigation, and pages load the way users receive them. The dev server stays available
// for debugging with E2E_DEV_SERVER=1.
const devServer = process.env.E2E_DEV_SERVER === '1';
// The PR lane skips deliberate soak and quarantined cases. The nightly slow lane sets
// E2E_INCLUDE_SLOW=1 and selects them with --grep; ordinary local runs keep the short variants.
const includeSlow = process.env.E2E_INCLUDE_SLOW === '1';
const excludeSlow = includeSlow ? undefined : /@slow|@quarantine/;
// Mobile reruns only viewport-sensitive and core smoke flows; @slow cases join only when they are
// also @responsive, so a desktop-only quarantine cannot leak into the mobile lane.
const mobileTags = /@responsive|@smoke/;
// Each worker owns its Node mock and Go fixture; the proxy on 4110 routes the compiled
// app's traffic by worker cookie. External servers are single-instance, so they stay at
// one worker. CI defaults to two; E2E_WORKERS=4 is supported for measurement.
const workers = externalServers ? 1 : Number(process.env.E2E_WORKERS ?? 2);
if (!Number.isInteger(workers) || workers < 1 || workers > MAX_WORKERS) {
  throw new Error(`E2E_WORKERS must be an integer between 1 and ${MAX_WORKERS}, got ${process.env.E2E_WORKERS}`);
}

export default defineConfig({
  globalSetup: './e2e/support/global-setup.ts',
  testDir: './e2e',
  // Shard by individual test, not by file: file-level sharding left one job with most of
  // EntityViewDialog/DeviceMetrics while another finished in half the time. Each worker now
  // owns its own mock/Go fixture, so tests can run in parallel safely.
  fullyParallel: true,
  workers,
  forbidOnly: CI,
  // One retry on CI, none locally.
  //
  // These tests drive real servers, sockets and animations, so a small number of them can lose a
  // race that has nothing to do with the product: a frame that had not settled, a socket that
  // closed a millisecond early. With `retries: 0` any one of those fails the build, which trains
  // people to re-run rather than read the failure, and that is how a genuine regression gets waved
  // through. A retry keeps the signal honest: a real defect fails both attempts, and a flake is
  // reported as "flaky" rather than hiding. Reproduce locally by running the file directly.
  retries: CI ? 1 : 0,
  timeout: 15_000,
  expect: { timeout: 7_000 },
  reporter: CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'desktop',
      grepInvert: excludeSlow,
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } },
    },
    {
      name: 'mobile',
      grep: mobileTags,
      grepInvert: excludeSlow,
      use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 } },
    },
  ],
  webServer: externalServers
    ? undefined
    : [
        {
          command: 'node tools/server/proxy.mjs',
          env: {
            NODEHERDER_E2E_RUN_ID: process.env.NODEHERDER_E2E_RUN_ID,
            NODEHERDER_PROXY_PORT: String(PROXY_PORT),
            NODEHERDER_MOCK_BASE_PORT: String(MOCK_BASE_PORT),
            NODEHERDER_WORKER_STRIDE: String(WORKER_STRIDE),
            NODEHERDER_MAX_WORKER_INDEX: String(MAX_WORKER_INDEX),
            NODEHERDER_MOCK_CORS_ORIGIN: APP_ORIGIN,
          },
          url: `http://localhost:${PROXY_PORT}/__proxy/health`,
          reuseExistingServer: false,
          stdout: 'pipe',
        },
        {
          command: devServer ? 'npx vite --mode e2e --port 4100 --strictPort' : 'npm run preview:e2e',
          url: 'http://localhost:4100',
          reuseExistingServer: false,
          timeout: 120_000,
        },
      ],
});
