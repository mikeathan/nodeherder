# Plan: Deterministic browser tests

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)
Programme source: [plan 10, E2E-03…E2E-05](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)

## Context and design

Observed: `frontend/tools/server/ws.mjs` starts one interval per fixture device and a two-second
observation interval per connection; `frontend/e2e/home.spec.ts` waited up to 20 s for a periodic
report. Five specs used `waitForTimeout`/`networkidle` or a 200 ms route delay. The mock's reset
helpers swallowed every error.

### Deterministic mock (E2E-03)

- `config.mjs` exports `E2E`, true when `NODEHERDER_E2E_RUN_ID` is set by Playwright.
- `ws.mjs` keeps a `clients` set, exports `broadcastMessage`/`broadcastObservationSnapshot`, and
  skips device, observation and remote-logger intervals in e2e mode. The connect snapshot and
  explicit pushes remain.
- `routes.mjs` adds `POST /api/__test/device/:id/update`, `/observations/publish`,
  `/console/log`; `/api/__test/observation` publishes immediately; `/__test/reset` returns an
  increasing version.
- `fixtures.ts` checks every reset response and exposes push helpers. `home.spec.ts` pushes the
  living-room report it needs instead of waiting for one.

### Virtual time (E2E-04)

- Confirmation timeout: install `page.clock` just before the drag release (or before the keyboard
  change), advance 6 s, then resume. Animations and drag frames stay real.
- Permit countdown: install after sign-in, advance five seconds, assert `1:55`.
- ESPHome poll: install after sign-in, advance one 5 s interval.
- Spatial ageing: wait for the visible "Captured" state rather than sleeping 3.5 s.

### Readiness (E2E-05)

- Replace `networkidle` with `waitForContentReady`: `#nh-content` visible and no
  `[aria-busy="true"]` skeleton.
- Replace the touch-drag 16 ms sleep with a paint frame.
- Replace the 200 ms editor delay with a released route gate.

### Alternatives considered

1. Keep periodic timers but slow them down — still nondeterministic; a slow machine can cross the
   interval during an assertion. Rejected.
2. Set fixed times with `page.clock.setFixedTime` — breaks timeout and countdown arithmetic.
   Rejected.
3. Move the spatial tick to a test-configurable constant — production code change for a single
   assertion; waiting on the real visible state keeps the invariant and avoids the sleep. Rejected.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 080, this plan and tasks | PASS | PASS |
| NH-02 | No device command semantics change; tests push synthetic state only | PASS | PASS |
| NH-03 | `__test` routes exist only in the Node mock; no household data | PASS | PASS |
| NH-04 | Test-only interfaces documented here; no product contract change | PASS | PASS |
| NH-05 | Same assertions; affected specs and full desktop suite run | PASS | PASS |
| NH-06 | N/A — no persistence or recovery change | N/A | N/A |
| FE-02 | Pushed payload shapes match the browser's `DeviceUpdate` contract | PASS | PASS |
| FE-04 | Desktop suite unchanged; no viewport-specific assertion removed | PASS | PASS |
| BE-03 | N/A — no Go fixture process change | N/A | N/A |

## Contracts, data, rollout

- Test-only HTTP routes in the Node mock under `/api/__test/*`; no production route, MQTT topic or
  storage format changes.
- Rollback: revert the mock and spec changes; the live dev-server mode is unchanged.
- Local impact: `npm run test-server` still simulates updates; Playwright runs are push-driven.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-05 | tools/server/{config,ws,routes}.mjs, tools/server/routes.test.mjs | `node --test tools/server/routes.test.mjs`; `node --check`; full desktop suite | PASS: route test covers connect snapshot, no periodic observations, device/observation/logger pushes, versioned reset; dev mode keeps timers |
| AC-06, AC-07 | e2e/support/fixtures.ts, routes.mjs | reset helpers throw on non-2xx; wireless/home suite | PASS |
| AC-08…AC-11 | ExposeControl, StatusBanners, devices specs | targeted Playwright runs with `page.clock` | PASS: 11 devices tests, ExposeControl and StatusBanners green |
| AC-12…AC-14 | e2e/**, fixtures | `grep waitForTimeout|networkidle` returns nothing | PASS |
| NFR-02, SC-01 | frontend | `npm run type-check:e2e`, `npm run lint`, full desktop suite | PASS: type-check and lint clean; suite green after fixes |

Selected commands: `npm run build:e2e`, `npm run type-check:e2e`, `npm run lint`,
`npx playwright test --project=desktop`.

## Debt, risks, exceptions

- `WsRecorder` cannot see frames injected through `page.routeWebSocket`; specs that own the socket
  keep a local send and a two-frame paint wait.
- The 50-cycle leak case is marked `test.slow()` until E2E-07 moves it to the slow lane. The long
  spatial walk now runs on the default budget; the home cases no longer need 60 s overrides.
- The calibration "Captured" assertion still waits for real ageing (~3 s) because the spatial
  freshness window has no fixture control; it waits on the visible state, not a fixed sleep.
- The pending-selection case uses two paints after a routed WebSocket frame because Playwright does
  not expose those frames to the recorder and the mapping pane shows no live value to poll.
- No exceptions requested.
