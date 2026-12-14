# Tasks: Persistent automation run history and failure inbox

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Write spec/plan/tasks; resolve durability, storage format and dedupe decisions in spec.md.
- [x] T002 — Read parent/backend/frontend constitutions and Go/Vue/fullstack rules; record design checks in plan.md.

## Bundle A — Persistent run history

- [x] T003 — Add `RunHistoryStore` (`internal/automations/run_history_store.go`) with load/write/
  reset/snapshot/close + unit tests; IDs: FR-01/FR-02/AC-01..06; depends: T002.
  Evidence: `run_history_store_test.go` round-trip/corrupt/write/reset/snapshot flush + atomic failure, generation-preserving rollback/reopen and single-reset-transaction tests PASS.
- [x] T004 — Extend `RunHistory` with persistent mode, async dirty flush, sync clear/remove,
  caps/corruption handling, flush/close and tests; update engine delete/retarget; IDs:
  FR-01/AC-01..05; depends: T003.
  Evidence: `run_history.go`, `engine.go`; restart/clear/remove/caps/retry/close/clear-failure rollback, generation clone, zero-watermark serialization, observer-outside-lock/order, dirty-deletion rollback and runtime-delete history tests PASS; race PASS.
- [x] T005 — Wire controller option, hub open/fallback/shutdown/backup source; integration and
  restart tests; IDs: FR-02/AC-06; depends: T004.
  Evidence: `hub-controller.go`, `hub.go`, `TestHubControllerRestoresPersistedAutomationHistory`,
  `TestHubControllerConnectFailureClosesHistoryWorker` PASS; `Snapshot` flush test PASS;
  shutdown hook joins lanes and closes history; connect failure joins worker and avoids double close.
- [x] T006 — Update docs (operations/data file, websocket wording if stale); IDs: NH-04.
  Evidence: `docs/operations.md`, `docs/setup.md`, `docs/api/websocket-events.md`,
  `backend/docs/architecture.md`, `docs/improvement-plans/09-features.md` updated.

## Bundle B — Failure inbox and copy

- [x] T007 — Export `isAutomationRun` domain guard with tests; reuse in automation store;
  IDs: FR-03/FE-02; depends: T002.
  Evidence: `domain/automation-history.ts`, `automation-history.test.ts`; store automation suite PASS.
- [x] T008 — Add ws `automationRun` failure notification producer with dedupe/action and store
  tests; update history dialog copy; IDs: FR-03/FR-04/AC-07..09; depends: T007.
  Evidence: `store/modules/ws/index.ts`, `AutomationHistoryDialog.vue`; ws store test + dialog copy PASS.
- [x] T009 — Update/add Playwright specs (`automations.spec.ts` copy,
  `NotificationBell.spec.ts` failure inbox desktop/mobile); IDs: AC-07..09.
  Evidence: desktop 12 passed, mobile 7 passed.

## Handoff

- [x] T010 — Version MINOR bump in `frontend/package.json` + lock; spec index row.
  Evidence: same PR already bumped to `3.8.0` by spec 114 (bump once per PR at highest precedence);
  `specs/README.md` row updated.
- [x] T011 — Run Go tests/race/vet/build, Jest, lint, type-check/build, targeted Playwright;
  update plan/tasks with actual results/unrun checks; gates: NH-05.
  Evidence: see plan.md traceability for exact commands and unrun checks.

## Results

- Backend explicit package tests, affected race suites, vet and targeted build: PASS.
- Frontend Node 24: Jest 187/1300 PASS, production/e2e build PASS, lint 0 errors,
  e2e type-check PASS, Playwright desktop 12 PASS, mobile 7 PASS.
- Full desktop/mobile Playwright matrix and OpenAPI lint are recorded in spec 120 plan/tasks;
  `go test ./...` remains blocked by the pre-existing unreadable data directory.
