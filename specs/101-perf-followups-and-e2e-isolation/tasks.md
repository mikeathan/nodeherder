# Tasks: Per-worker browser isolation and performance follow-ups

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks; first two-worker CI run pending)

Each task maps to requirement/acceptance IDs. Mark done only with evidence.

## Preparation

- [x] T001 — Confirm the worker port/cookie contract and external-mode behaviour in `spec.md`; IDs: FR-01…FR-04, AC-01…AC-06; done: proxy on 4110, mock base 4210, Go base 4220, stride 20; external mode one worker.
- [x] T002 — Confirm the online compaction lifecycle and metrics-only scope; IDs: FR-05…FR-07, AC-07…AC-13; done: per-database lifecycle lock, metrics only; other DBs stay offline.
- [x] T003 — Confirm the registry authority and bridge allow-list; IDs: FR-08/FR-09, AC-14…AC-19; done: fixed bridge set + `AppStore.HasDeviceFriendlyName`.

## Bundle A — E2E per-worker isolation

- [x] T004 — Add `frontend/e2e/support/ports.ts` and `frontend/tools/server/proxy.mjs`; IDs: FR-01/FR-02; done: `node --test tools/server/proxy.test.mjs` covers cookie routing, CORS preflight and missing-cookie rejection; manual WS check passed.
- [x] T005 — Add the worker-scoped mock/Go fixture and page cookie in `frontend/e2e/support/fixtures.ts`; IDs: FR-01/FR-02/FR-04, AC-01…AC-03; done: two workers started disjoint servers; StorageSettings/SystemHealth/automations/home/ExposeControl/NotificationBell passed.
- [x] T006 — Prebuild the Go fixture in `frontend/e2e/support/global-setup.ts` and remove the single-server checks; IDs: FR-01, AC-05; done: worker health verifies fixture and run id; no cold compile in the test.
- [x] T007 — Parameterise `backend/internal/hub_test.go` port/callback/origin from env; IDs: FR-03, AC-01; done: fixture served `/api/__test/health` on 4220 with run id.
- [x] T008 — Update `frontend/playwright.config.ts` webServer/workers; IDs: FR-04, AC-06; done: `E2E_WORKERS=2` ran two workers; the config caps the count at 32.
- [x] T009 — Update `docs/ci.md`, `frontend/README.md` and the CI workflows for the proxy/ports/worker model; IDs: FR-04; done: six shard jobs use two workers, nightly uses one, and external-server commands include the run id and temp data/log dirs.
- [x] T010 — Run two-worker desktop and mobile suites for changed pages; IDs: NFR-01, SC-01, AC-02/AC-03; done: full desktop 234 passed/9 skipped and full mobile 89 passed with two workers; focused home/ExposeControl/NotificationBell/Connections/auth runs also passed; no cross-worker leakage observed.

## Bundle B — Online metrics compaction

- [x] T011 — Move the file rewrite to `utils/storage.CompactFile` and keep the offline facade; IDs: FR-05, AC-13; done: existing compaction tests pass.
- [x] T012 — Add the `BoltKeyValueDatabase` snapshot-drain gate, `Compact` and reopen path; IDs: FR-05, AC-07/AC-09/AC-10/AC-11; done: size/data, snapshot read/write progress, busy timeout and closed-operation tests pass; concurrent prune/rollup during the swap is not separately exercised.
- [x] T013 — Add `domain.Repository.Compact`, `MetricsRepo.Compact`, `AppStore.CompactMetrics` and the mock; IDs: FR-05; done: metrics compaction test reclaims pages and retains all expected readings.
- [x] T014 — Add the protected rate-limited compaction route, 409 busy mapping and usage-cache invalidation; IDs: FR-06, AC-07/AC-10; done: handler success/failure/rate-limit/busy tests pass.
- [x] T015 — Add the Storage-settings action, confirmation, busy/success/error state and usage refresh; IDs: FR-07, AC-12; done: success, failure and usage-refresh browser flows pass on desktop/mobile; the loading/busy phase is not asserted.
- [x] T016 — Record the MINOR version bump and docs; IDs: NH-01/NH-04; done: `frontend/package.json` is `3.2.0`.

## Bundle C — Registry-backed MQTT topics

- [x] T017 — Add `mqtt.TopicAuthority`/`WithTopicAuthority` and bridge allow-list; IDs: FR-08, AC-16; done: authority and bridge tests pass.
- [x] T018 — Add `AppStore.HasDeviceFriendlyName` and inject the authority in `internal/hub.go` and `testing/hubharness`; IDs: FR-08, AC-14/AC-15/AC-17; done: stale, removed, disabled and provider names rejected; active zero-expose bridge names accepted.
- [x] T019 — Remove `AddTopic`/`RemoveTopic` from the MQTT contract and controller call sites; IDs: FR-09, AC-14/AC-15; done: build and controller tests pass.
- [x] T020 — Update mocks and MQTT tests to a fake authority, including concurrent updates; IDs: AC-18/AC-19; done: nil-authority, fake-authority, store-backed bridge refresh and `-race` tests pass.

## Handoff

- [x] T021 — Run backend build/tests and affected race packages; IDs: NH-05, SC-03; done: `go build` and `go vet` pass; broad `go test ./internal/... ./utils/... ./store/... ./repository/... ./mocks/...` passes (an earlier run hit one unrelated `internal/ws` timeout that passed on rerun); affected `-race` packages pass, including storage snapshot progress, store bridge-refresh race, MQTT authority and compaction API paths.
- [x] T022 — Run frontend Jest/lint/build/type-check and the changed browser specs; IDs: NH-05, SC-01; done: Jest 175 suites/1209 tests, lint 0 errors, build and `type-check:e2e` pass under Node 24; full desktop 234 passed/9 skipped and full mobile 89 passed with two workers; one earlier desktop run had a LoggerSettings disconnect flake that passed in isolation and on rerun. The first two-worker CI run remains UNRUN.
- [x] T023 — Review the final diff against the constitutions and record passed/failed/unrun checks and debt; IDs: NH-01…NH-06; done: plan completion and ADR-001 updated; no exceptions requested.
