# Plan: Faster E2E CI (built bundle and cached dependencies)

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)
Programme source: [plan 10, E2E-02 and E2E-08](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)

## Context and design

Observed: `playwright.config.ts` starts `npx vite --mode e2e`; `vite.config.js` warms the whole
component graph in e2e mode; `fixtures.ts` visits eleven routes once per worker. Each of the
eight CI shards installs Node + Go, runs `go test -run '^$' ./internal`, runs `npm ci`, then
starts the dev server. The E2E job is the critical path.

### Browser bundle (E2E-02)

- `frontend/package.json`: add `build:e2e` (`vite build --mode e2e`), `preview:e2e`
  (`vite preview --port 4100 --strictPort`), `test:e2e:built` (`playwright test`). Prefix
  `test:e2e` with `npm run build:e2e` so the documented local command stays one step.
- `frontend/playwright.config.ts`: default frontend `webServer` entry is `npm run preview:e2e`;
  `E2E_DEV_SERVER=1` selects the old `npx vite --mode e2e` command. The Go entry uses
  `E2E_HUB_BINARY` when set, otherwise today's `go test` command. `vite preview` uses Vite's SPA
  fallback, matching nginx's `try_files` (NFR-02).
- Remove the `warmRoutes` worker fixture from `frontend/e2e/support/fixtures.ts` and the
  e2e-only `server.warmup` from `frontend/vite.config.js`; a built bundle has no optimizer.

### CI shard preparation (E2E-08)

Each `frontend-e2e` shard:
1. sets up Go + Node and restores `frontend/node_modules` from `actions/cache/restore` keyed on
   `.nvmrc` and the lockfile; `npm ci` runs only on a miss;
2. builds its own bundle with `npm run build:e2e`;
3. compiles its own fixture with `go test -c -o ./e2e-hub.test ./internal` from `backend/`;
4. runs `npx playwright test` with `E2E_HUB_BINARY=./e2e-hub.test`.

The matrix, container image, guard, reporters, artifacts, shard count and timeouts are unchanged.
A cache miss installs dependencies in the shard, so correctness never depends on the cache
(AC-07). A shared `e2e-prepare` job was prototyped and removed: `needs:` put its install/build/
upload time in front of every shard, which can outweigh the repeated few-second builds.

### Alternatives considered

1. Upload `node_modules` as an artifact — large download, slower than a cache restore. Rejected.
2. One `e2e-prepare` job with shared bundle/fixture artifacts — serializes all shards behind it;
   the saved few-second builds do not repay the added critical-path time. Rejected after review.
3. Keep `npm run test:e2e` in CI shards — it rebuilds the bundle but does not compile the Go
   fixture or set `E2E_HUB_BINARY`; shards call the steps directly. Rejected.
4. Reduce shard count now — no post-change timings, and coverage matrix changes are E2E-06/E2E-08
   follow-ups. Deferred.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 077 with acceptance; this plan; tasks | PASS | pending |
| NH-02 | No test changes device semantics; fixtures unchanged | PASS | pending |
| NH-03 | Same isolated mock/Go fixtures, no household data, no new exposure | PASS | pending |
| NH-04 | CI/tooling change documented in `docs/ci.md`; no product contract change | PASS | pending |
| NH-05 | Same assertions/matrix; local full desktop run; actionlint | PASS | pending |
| NH-06 | Cache miss falls back to install; prepare failure blocks gate | PASS | pending |
| FE-01..05 | No product UI/state change | N/A | N/A |

## Contracts, data, rollout

- CI-only and tooling: no HTTP/WS/MQTT/MCP persistence change. `E2E_HUB_BINARY` and
  `E2E_DEV_SERVER` are test-only environment switches.
- Rollback: revert the workflow/scripts; the dev-server mode remains in the config.
- Local impact: `npm run test:e2e` now builds first (single pass); `test:e2e:built` skips it for
  repeated runs.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-04, NFR-02 | playwright.config.ts, package.json | `npm run test:e2e -- --project=desktop`; deep-link specs (`layout`, `devices`) | PASS: desktop 226 passed + 9 skipped; mobile 235 passed; preview SPA fallback served deep links |
| AC-02 | playwright.config.ts | one spec with `E2E_DEV_SERVER=1` | PASS: `auth.spec.ts` 12/12 on the dev server |
| AC-03 | fixtures.ts, vite.config.js | grep shows no `warmRoutes`/`server.warmup`; full suite | PASS |
| AC-05..AC-08 | .github/workflows/ci.yml | `actionlint`; review cache-hit and build/fixture paths; cold/warm logic | PASS (actionlint clean; miss path still runs `npm ci`; CI timings pending) |
| AC-09 | tsconfig.e2e.json | `npm run type-check:e2e` | PASS |
| AC-10 | ci.yml | `actionlint` | PASS (v1.7.12) |
| AC-11, AC-12 | e2e/ | full desktop run; `E2E_HUB_BINARY` smoke on the automation specs | PASS: desktop 226 passed; automations 4/4 from the binary |

Selected checks: `npm run type-check:e2e`, `npm run build:e2e`,
`npm run test:e2e -- --project=desktop` (full), Node `--check` for touched scripts, `actionlint`.
Backend code is unchanged.

## Debt, risks, exceptions

- A stale `dist` would be served if someone runs `test:e2e:built` without building; the
  documented command builds, and each CI shard builds its own bundle.
- Cached `node_modules` is Ubuntu/Node-version dependent; the key includes `.nvmrc` and the
  lockfile. A base-image change may still need a manual cache bust; fallback is install.
- Shard durations may still be uneven until E2E-08's balancing follow-up.
- No exceptions requested.

## Completion

Acceptance evidence in the table; `docs/ci.md`, plan 10 status and plan index updated; PR reports
timings and any unrun checks.
