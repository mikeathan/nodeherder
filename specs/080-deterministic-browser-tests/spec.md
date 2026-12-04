# Spec: Deterministic browser tests

ID: 080 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: frontend browser-test tooling

## Problem, scope, exclusions

Browser tests still race the mock hub's background timers and use real-time waits. Every connected
page receives a `deviceUpdated` per fixture device on `settings[].delayInMs` and an `observations`
snapshot every two seconds; one test waited up to 20 s for the next periodic report
([plan 10, E2E-03…E2E-05](../../docs/improvement-plans/10-e2e-speed-and-reliability.md#workstreams)).
A handful of specs used fixed sleeps or `networkidle`, and the confirmation timeout, permit
countdown and ESPHome poll were measured in wall-clock time. The mock is shared by every spec in a
run, so a silent reset failure surfaced later as an unrelated failure.

This spec implements E2E-03, E2E-04 and E2E-05. It changes only the Node mock and Playwright specs;
the Go fixture and production routes are unchanged.

Exclusions: per-worker hub isolation (E2E-09), mobile project filtering (E2E-06), the slow lane
(E2E-07), duration-balanced shards (E2E-08 remainder) and the flake policy (E2E-10). The 50-cycle
leak case keeps its deliberate long budget until E2E-07.

## Scenarios and acceptance

### US-01 — A push arrives when the test sends it (P1)

Independent verification: affected Playwright specs on the built bundle, desktop project.

- AC-01: Given `NODEHERDER_E2E_RUN_ID` is set, when a page connects, then the mock sends one
  observation snapshot and no periodic device/observation/logger frames.
- AC-02: Given a connected page, when a test posts to `/api/__test/device/:id/update`, then every
  page receives that `deviceUpdated` payload and nothing else changes.
- AC-03: Given a connected page, when a test posts to `/api/__test/observations/publish` or changes
  `/api/__test/observation`, then every page receives the current observation snapshot.
- AC-04: Given a connected page, when a test posts to `/api/__test/console/log`, then every page
  receives one logger frame with the requested level and message.
- AC-05: Given `npm run test-server` without `NODEHERDER_E2E_RUN_ID`, when a page connects, then the
  live simulation keeps its background timers for manual exploration.

### US-02 — Resets fail loudly and report a version (P1)

- AC-06: Given the mock is reachable, when a test resets it, then the response is checked and carries
  an increasing version; a failed reset fails that test instead of leaking into the next.
- AC-07: Given the mock is unreachable during teardown, then the home-layout reset fails the current
  test rather than silently preserving state.

### US-03 — Timers are exercised without waiting (P2)

- AC-08: Given a pending command whose confirmation is suppressed, when virtual time advances past
  the 5 s window, then the timeout message appears without a real-time wait.
- AC-09: Given an open permit-join session, when virtual time advances five seconds, then the banner
  counts down from 2:00 to 1:55.
- AC-10: Given the ESPHome management dialog, when virtual time advances one poll interval, then the
  refresh runs without waiting five seconds.
- AC-11: Given a spatial slot capture, when the fixture ages, then the test waits for the visible
  "Captured" state instead of sleeping.

### US-04 — No unconditional wall-clock waits remain (P2)

- AC-12: Given the browser suite, when searched for `waitForTimeout` or `networkidle`, then none
  remain.
- AC-13: Given settings and route-layout checks, when the page changes, then readiness is asserted
  through route content and the absence of `aria-busy="true"` skeletons.
- AC-14: Given the slow-instance editor case, then a released route gate replaces the 200 ms sleep.

## Requirements and success

- FR-01: The mock MUST expose deterministic `__test` push routes and MUST NOT run background timers
  when `NODEHERDER_E2E_RUN_ID` is set.
- FR-02: Reset helpers MUST assert success and return the mock version/etag.
- FR-03: Timer specs MUST use `page.clock` for browser-owned timers; fixtures MUST expose explicit
  pushes for server-owned state.
- FR-04: Specs MUST replace sleeps with a visible readiness condition or an explicit push.
- NFR-01: No new production route, persistence or device-command behaviour; `__test` routes exist
  only in the Node mock.
- NFR-02: The suite keeps the same assertions and project coverage; only timing mechanics change.
- SC-01: The desktop suite passes on the built bundle, and `npm run type-check:e2e` and lint pass.

## Entities and external interfaces

`frontend/tools/server/ws.mjs` owns connected clients and broadcasts. `routes.mjs` owns the
`/api/__test/*` fixture surface. `frontend/e2e/support/fixtures.ts` exposes
`pushDeviceUpdate`, `resetMockState`, `resetHomeLayout` and `waitForContentReady`; the
observation publisher is exercised directly through its fixture route. These are test-only interfaces; production consumers don't see them.

## Questions and assumptions

- Assumption: Playwright's routed WebSocket frames are not visible to `WsRecorder`, so a spec that
  owns the socket continues to use its local `socket.send` and a paint wait rather than the mock
  endpoint.
- Assumption: `page.clock` is safe once a navigation has completed; specs that drag install it just
  before release so animation frames still run.
