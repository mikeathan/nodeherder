# Spec: Faster E2E CI (built bundle and cached dependencies)

ID: 077 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: CI, frontend build/test tooling

## Problem, scope, exclusions

The browser-test job is the CI critical path. Plan 10 measured 2m41s–4m57s per job against
≤2m26s for every other job ([plan 10](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)).
Each of the eight shard jobs repeats work: installs all npm dependencies, installs Go, compiles
the Go browser fixture, and starts a cold Vite dev server whose dependency optimizer can reload
pages mid-test (worked around by an eleven-route warm-up fixture in every shard).

This spec implements:

- **E2E-02** — run tests against a production-mode bundle served by `vite preview`, and remove the
  route warm-up.
- **E2E-08 (partial)** — shard jobs restore `node_modules` from cache instead of installing on
  every run, then build their own bundle and Go fixture. A shared prepare job was evaluated and
  rejected: it serialized every shard behind one job and could cost more wall clock than the
  repeated few-second builds.

Exclusions (kept for later work): E2E-03 deterministic mock, E2E-04 virtual time, E2E-05 sleep
replacement, E2E-06 mobile project filtering, E2E-07 slow lane, E2E-09 per-worker isolation,
E2E-10 flake policy, E2E-11 local scripts beyond the built-bundle toggle. Shard count stays at
four per project until the E2E-01 timing summary provides post-change data.

## Scenarios and acceptance

### US-01 — One browser build, served the way production serves it (P1)

- AC-01: Given `npm run test:e2e`, when Playwright starts, then it runs `vite build --mode e2e`
  once and serves `dist` with `vite preview` on port 4100; a browser test can navigate to any
  route, including deep links, without a dev-server dependency optimizer.
- AC-02: Given `E2E_DEV_SERVER=1`, when Playwright starts, then it uses the Vite dev server as
  before (debug escape hatch only).
- AC-03: Given the built bundle, then the route warm-up fixture and the e2e-mode `server.warmup`
  are gone, and no test relies on a mid-run reload.
- AC-04: Given a failing asset path or a missing `dist`, when the suite starts, then Playwright
  reports the web server as failed rather than running against a stale bundle.

### US-02 — Shard jobs stop repeating the dependency install (P1)

- AC-05: Given a CI run with a warm cache, when a shard job starts, then it restores
  `frontend/node_modules` and skips `npm ci`.
- AC-06: Given a shard job, when it starts, then it builds its own e2e bundle and Go fixture; it
  does not wait for a shared prepare job.
- AC-07: Given a cold cache, when a shard job starts, then it installs dependencies itself and
  still passes (cache is an optimisation, never a correctness dependency).
- AC-08: Given all shards, then the same desktop/mobile matrix, shard count, assertions, retries
  and timeouts run, and `Run Tests` still requires every shard.

### US-03 — The change is verifiable locally and in the workflow

- AC-09: Given the repository, when `npm run type-check:e2e` runs, then the Playwright config
  and fixtures type-check.
- AC-10: Given the new workflow, when `actionlint` runs, then it reports no error.
- AC-11: Given a local full desktop run on the built bundle, then all cases that pass today still
  pass (same 9 desktop skips).
- AC-12: Given the built-bundle run, when a spec starts a browser, then the Go fixture started
  from the precompiled binary works with the same ports and auth behaviour.

## Requirements and success

- FR-01: The default browser-test web server MUST be `vite preview` over a `--mode e2e` build.
- FR-02: The dev server MUST remain available only through `E2E_DEV_SERVER=1`.
- FR-03: Shard jobs MUST NOT run `npm ci` on a warm cache and MUST NOT depend on another job for the bundle or fixture.
- FR-04: A failed shard build MUST fail that shard; it must not fall back to a dev server.
- FR-05: No test assertion, skip, retry or timeout may be removed to gain speed.
- NFR-01: A warm shard SHOULD skip the measured 39–62 s `npm ci` step; wall clock must not gain
  a serialized prepare job.
- NFR-02: The built bundle MUST serve the same SPA fallback as nginx (`try_files … /index.html`).
- SC-01: E2E-01's run summary after a PR shows the new per-job timings; the suite stays green.

## Entities and external interfaces

- New scripts: `build:e2e`, `preview:e2e`, `test:e2e:built`.
- Playwright `webServer` entries: preview server by default, dev server opt-in; fixture command
  can be a precompiled binary through `E2E_HUB_BINARY`.
- Workflow: `frontend-e2e` gains a cached `node_modules` restore, a per-shard e2e build and a
  per-shard Go fixture compile. No new job.
- No product HTTP/WS/MQTT contract change.

## Questions and assumptions

- Q-01 Shard count: unchanged at 4×2 until timing data exists; E2E-08's duration balancing needs
  the E2E-01 history this branch does not have.
- Q-02 Cache portability: shards run in the Playwright noble container (Ubuntu 24.04/glibc), so
  `node_modules` cached from an earlier shard of the same run is compatible. A cache miss falls
  back to `npm ci` (AC-07).
- Q-03 Why not one shared build? A `needs:` prepare job adds its duration to every shard's start
  on the critical path; two per-shard builds take seconds and stay parallel.
