// Per-worker browser-test ports. The compiled app targets 4110; the proxy on that port
// reads the worker cookie and forwards to the worker's mock. Worker 0 starts above the
// documented 4100/4110/4120 pair so worker servers do not collide with the proxy or a
// manually started mock.
export const PROXY_PORT = 4110;
export const MOCK_BASE_PORT = 4210;
export const HUB_BASE_PORT = 4220;
export const WORKER_STRIDE = 20;
// Worker ports use Playwright's parallelIndex (0…workers-1), not the global worker
// index, so the proxy cap follows the per-project worker count.
export const MAX_WORKERS = 32;
export const MAX_WORKER_INDEX = MAX_WORKERS - 1;
// Browser origin served by the preview/dev server. The mock CORS policy and Go fixture
// origin checks use the same value.
export const APP_ORIGIN = process.env.E2E_APP_ORIGIN
  ?? (process.env.E2E_BASE_URL ? new URL(process.env.E2E_BASE_URL).origin : 'http://localhost:4100');

/** Mock port owned by one Playwright parallel slot. */
export function mockPortFor(slot: number): number {
  return MOCK_BASE_PORT + slot * WORKER_STRIDE;
}

/** Go fixture port owned by one Playwright parallel slot. */
export function hubPortFor(slot: number): number {
  return HUB_BASE_PORT + slot * WORKER_STRIDE;
}
