# Plan: Verification, CI contract gate and rollout readiness

Spec: [spec.md](spec.md) | Status: Implemented (local checks; external rollout/review gates pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- CI: `.github/workflows/ci.yml` (`stack-tools` job on Ubuntu with `.nvmrc` Node).
- API docs: `docs/api/README.md` (currently says OpenAPI lint is not in CI),
  `docs/ci.md`, `docs/improvement-plans/08-documentation.md`.
- Router/auth tests: `backend/internal/hub_test.go`; service credentials in
  `backend/utils/enviroment.go` (`SERVICE_CLIENTS`/`SERVICE_SECRET_<id>`);
  `POST /api/auth/token` in `backend/internal/auth/auth.go`; metrics handler in
  `backend/internal/api/system_metrics.go`.
- Frontend mock tests: `frontend/tools/server/routes.test.mjs`.

Design:

1. Add a "Lint OpenAPI reference" step to `stack-tools` running
   `npx --yes @redocly/cli@2.92.0 lint docs/api/openapi.yaml` (with telemetry disabled);
   update `docs/api/README.md`, `docs/ci.md` and Documentation plan DOC-06 to record CI
   enforcement. Validate locally with Docker Node 24.
2. Extend `internal/hub_test.go` with a service-token scrape test: set isolated
   `JWT_SECRET_KEY`, `SERVICE_CLIENTS`/`SERVICE_SECRET_<id>`, construct the real router,
   POST credentials to `/api/auth/token`, then GET `/metrics` with the bearer token and
   assert 200, Prometheus content type, no-store, `nodeherder_info`, no fixture device
   names/private values, plus 401 without credentials.
3. Add a route test in `frontend/tools/server/routes.test.mjs` for
   `POST /api/automations/history/clear` verifying response counts, `automationHistoryCleared`
   broadcast and repeated-clear zero counts; reuse existing mock WebSocket harness.
4. Run full local verification: frontend production/e2e build, full Jest, lint,
   `type-check:e2e`, nginx and mock route/history/proxy tests, full Playwright desktop and
   mobile projects (sequential containers to avoid port conflicts), deployment tooling
   tests, backend explicit package tests, affected `-race`, nested ESPHome module race,
   `go vet`/targeted build. Fix discovered failures in the owning bundle and update its
   evidence if behavior changed.
5. Update `specs/README.md`, improvement-plan index/status notes and this spec's
   traceability with actual results and explicitly UNRUN external/reviewer gates.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 120 defines verification/rollout scope before edits | PASS | PASS |
| NH-02 | No device-control/automation behavior change; verification only | PASS | PASS (no such production change) |
| NH-03 | Scrape test uses existing protected auth; no household data in metrics; no secrets committed | PASS | PASS (auth/scrape test with synthetic service creds) |
| NH-04 | CI/docs/test-only additions; no new runtime dependency or contract change | PASS | PASS |
| NH-05 | OpenAPI lint, router scrape, mock routes, full browser, backend race/vet/build recorded | PASS | PASS (commands below) |
| NH-06 | No persistence/retention change; external rollout gaps explicit rather than hidden | PASS | PASS (UNRUN gates listed) |
| BE-01 | Auth/token test uses real handler/router; no fake domain bypass | PASS | PASS |
| BE-03 | Final `-race` across affected packages and nested module | PASS | PASS (`-race` suite + nested module race/fuzz) |
| BE-04 | No schema/query change | PASS | PASS |
| BE-05 | OpenAPI lint enforced; docs updated accurately | PASS | PASS (Redocly valid, exit 0) |
| FE-01/02 | Mock route test uses existing state/ws modules; no UI production change unless a discovered fix is needed | PASS | PASS (routes test) |
| FE-03/04 | Full desktop/mobile browser run covers all existing interactions | PASS | PASS (desktop 279 passed/9 skipped; mobile 109 passed) |
| FE-05 | No secrets/household data in CI fixtures or docs | PASS | PASS |

## Contracts, data, rollout

- No runtime contract change; CI adds OpenAPI validation and tests cover existing routes.
- Version: PR already carries its single MINOR bump (`3.8.0`, spec 114).
- Rollout gates left to maintainers/CI: remote GitHub Actions run, live Compose Prometheus
  scrape, restore drill, arm64 runtime smoke, full review/approval. Recorded as UNRUN.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01 | `.github/workflows/ci.yml`, docs/api/README.md, docs/ci.md, plan 08 | pinned Redocly lint local + workflow review | PASS: `@redocly/cli@2.92.0 lint docs/api/openapi.yaml` valid with 124 non-blocking warnings, exit 0; YAML parsed; workflow step added |
| FR-02/AC-02,03 | `internal/hub_test.go`, `frontend/tools/server/routes.test.mjs` | Go router scrape test; node mock route test | PASS: `TestPrometheusMetricsScrapeUsesProtectedServiceToken`, `TestSystemHealthRouteRequiresAuthentication`, mock routes (10 tests) |
| FR-03/AC-04,05 | full frontend/backend check matrix | commands recorded below | PASS |
| NFR-01, SC-01 | all above | diff/check + unrun list | PASS (local); external gates UNRUN |

Commands/results actually run:

- OpenAPI: Docker Node 24 `npx --yes @redocly/cli@2.92.0 lint docs/api/openapi.yaml` — valid (124 warnings, exit 0); fixed 3 OpenAPI 3.1 `nullable` schema errors; YAML parse `.github/workflows/ci.yml`/OpenAPI OK.
- Mock/deployment tests (Node 24 Docker): `node --test scripts/manage-stack.compose.test.cjs scripts/manage-stack.test.cjs frontend/config/nginx.test.cjs frontend/tools/server/history.test.mjs frontend/tools/server/routes.test.mjs frontend/tools/server/proxy.test.mjs` — 107 passed, 1 skipped (`real Compose configuration` requires `NODEHERDER_COMPOSE_TESTS=1`); includes compose nginx/Caddy `/metrics` routing assertions, mock summary/clear-all/history-snapshot contract tests and nginx `/metrics` proxy test.
- Frontend (`frontend/`, Node 24 Docker): Jest 187 suites / 1301 tests PASS (final run); `npm run lint` 0 errors / 116 pre-existing warnings; `npm run type-check:e2e`, `npm run build`, `npm run build:e2e` PASS.
- Full Playwright local matrix (pre-remediation baseline): desktop — 279 passed, 9 skipped (5.5 m); mobile — 109 passed (2.5 m); sequential containers, no failures.
- Post-review affected Playwright rerun (`e2e/layout.spec.ts e2e/ConsoleViewer.spec.ts e2e/automations.spec.ts e2e/Settings.spec.ts`): desktop — 25 passed (axe scan now covers all 10 settings sections; overflow sweep covers all 10); mobile — 12 passed; `e2e/StorageSettings.spec.ts` desktop 17 / mobile 5 passed. The full desktop/mobile matrix was not rerun after remediation; its pre-remediation baseline remains recorded above.
- Backend (`backend/`): explicit package tests `go test ./internal/... ./store/... ./repository/... ./models/... ./utils/... ./testing/... ./mocks/... -count=1` and `go test . -count=1` PASS; `-race` on automations/controllers/ws/api/deviceproviders/integrations-runtime/systemhealth/compaction/store/repository PASS; `go vet` and targeted `go build` PASS.
- Nested ESPHome module: `go test -race -count=1 ./...`, `go vet ./...` PASS (rerun after review fixes); both 3 s fuzz runs PASS (spec 119 run).
- `git diff --check` clean.

Independent review remediation (commit after `554366b4`):

- Fixed all 13 review findings: compose nginx/Caddy `/metrics` routing assertions; atomic
  `KeyValueDatabase.ApplyBatch` for history write/reset; clear/clear-all persistence failures
  restore memory and return errors to WS/HTTP callers; connect-failure joins the history worker
  and avoids double store close; bounded/fenced automation summaries and retained clear-all
  generations; cap-safe console unseen indicator with a 1,000-message E2E; authoritative
  `GET /api/automations/history/summary` for cleanup counts; spatial flush errors fail purges;
  locked integration readiness/compaction race test; lazy encrypted-repository reopen recovery;
  retryable enrollment/manager close after busy; Prometheus omits absent integration sources;
  GoDoc/docs/OpenAPI/Caddy wording cleanup.
- Added companion tests across automations, controllers, spatial history, integrations runtime,
  device providers, repository, system health, API, frontend store/mock routes and Playwright.
- Second independent review remediation: cloned generation maps on clear-all rollback
  (verified across reopen); FIFO spatial work queue plus buffered/disabled session retention
  on failed flush; migration cursor revisit of newly-created legacy buckets sorting before the
  cursor; closed-view clear handling and retained generation fencing; `clearedThrough` run-id
  watermark on clear responses/events preserving raced-ahead runs; bounded outcome ring for
  exact closed summaries at cap; history observer invoked outside locks; single-transaction
  reset flush; context-bounded controller `Shutdown`; cleanup summary refresh on live runs and
  before confirmation plus unmount invalidation. Companion tests added in all affected domains.
- Third independent review remediation: revisit migration buckets no longer overwrite the
  durable forward cursor; observer callbacks are serialized in run-ID order via a dedicated
  mutex while state/clear locks are released; any failed session close marks pending-close so
  new points wait/flush then start a fresh session; `clearedThrough` is always serialized
  (including zero); inventory summaries carry bounded real recent IDs/outcomes plus generation
  so closed summaries stay exact across cap eviction; inventory reconciliation preserves newer
  live summaries and clear-generation fencing; stale performance-plan/API/WS/spec wording fixed.
  Added regression tests for each and reran the full affected check matrix.
- Fourth independent review remediation: revisit progress is tracked inside the durable cursor
  without overwriting forward progress so a partial multi-batch revisit resumes without loss;
  live runs advance generation fencing and clear stale inventory/history cache; open clear
  reconciliation preserves closed-ring entries and never lowers the last-id watermark;
  clear-all rollback keeps pending dirty deletion intent; runtime reload removes persisted
  history for missing ready recipes; observer contract documents serialization/non-reentrancy;
  cleanup totals refresh on clear/init/delete mutations; API/WS/spec wording aligned with the
  always-numeric watermark and bounded summary fields. Added regression tests and reran checks.
- Fifth independent review remediation: revisit in-progress marker is persisted before the first
  revisited batch and an interrupted revisit is completed before any newly appearing earlier
  bucket; reconnect `resetHistory` clears summaries/rings/last-id fences; malformed clear-all
  frames are ignored; cleanup totals also refresh on single-automation clear snapshots; Console
  clear/shrink resets unseen/follow state. Added backend/frontend/E2E regressions and reran
  affected checks; a transient local ws timeout was rerun clean in isolation and race.
- Sixth independent review remediation: reconnect now resets inventory initialization so
  automations/summaries reload; inventory init commits a real Vuex mutation so cleanup
  refresh works; clear-all guard requires numeric `clearedThrough` (omission ignored);
  evidence counts/wording narrowed to actual runs. Added reconnect/omission regressions and
  reran the affected check matrix.
- Seventh independent review remediation: cleared `automationHistory` snapshots also require
  a numeric watermark and malformed snapshots are ignored; mock WS load/clear replies include
  generation and clearedThrough with per-automation generations; axe/overflow sweeps cover all
  10 settings sections plus explicit cleanup no-overflow assertion; purge date max uses local
  calendar components. Added mock contract/omission regressions and reran affected checks.
- Eighth independent review remediation: Console rows now use stable per-message keys with
  pause-safe scroll/eviction handling (and guarded deferred scroll); mock run/summary records
  include per-automation generation and are asserted by route tests; snapshot generation is
  validated before fencing; StorageSettings purge tests compute local-calendar dates/expected
  local-midnight ISO. Reran full frontend/backend checks and affected Console/Storage/layout
  Playwright (final Console+Storage desktop 22 / mobile 6 passed).
- Ninth independent review remediation: `isAutomationRun` rejects non-positive/non-integer
  IDs and negative/non-integer generations (summary recent/generation tightened too);
  `useAutomationHistory` reloads an open dialog when a newer generation invalidates its loaded
  cache; `setHistory` rejects non-boolean `cleared`; spec index/mock-test evidence counts
  refreshed. Added regression coverage and reran affected checks.
- Tenth independent review remediation: history snapshot/clear-all/summary guards now require
  integer counts/generations/watermarks (rejecting fractional malformed frames), with
  regressions and a final affected/full frontend verification run.
- Eleventh independent review remediation: CleanupSection HTTP summary/clear parsing now
  requires non-null objects with non-negative integer counts and maps parse/shape errors to
  bounded messages; ESPHome optional counters require integer values; added malformed-response
  E2E/contract regressions and reran full frontend/affected Playwright checks.

UNRUN external gates (not claimed):

- Maintainer review/approval of specs/plans/constitutions/ADRs.
- Remote GitHub Actions execution of this branch/PR.
- Real Compose/Prometheus live scrape, restore drill on a deployed stack, arm64 runtime smoke and physical ESPHome firmware interoperability.
- Full `go test ./...` remains blocked locally by pre-existing unreadable `backend/data/device-providers`; explicit package set covers all packages.

## Debt, risks, exceptions

- External gates cannot be completed in this local environment: maintainer review,
  remote CI run, live Compose/Prometheus scrape, restore drill, arm64 smoke and physical
  ESPHome firmware evidence. They remain recorded as UNRUN.
