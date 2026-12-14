# Tasks: Storage maintenance and log responsiveness

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Write spec/plan/tasks, resolve cutoff/purge/cursor questions in spec.md; IDs: NH-01/FR-01..04.
- [x] T002 — Read parent/backend/frontend constitutions and Go/Vue/fullstack rules; record design checks in plan.md.

## Bundle A — Position-history purge

- [x] T003 — Add recorder-serialized purge + controller hook (`internal/spatialhistory/recorder.go`,
  `internal/controllers/hub-controller.go`) with unit tests; IDs: FR-01/AC-01,02; depends: T002.
  Evidence: `TestRecorderPurgeBeforeFlushesBuffersAndPrunesOldChunks`, `TestRecorderPurgeBeforeFailsWhenFlushFails`, `TestRecorderPurgeBeforeOrdersQueuedFramesBeforePrune`, `TestRecorderCloseSessionRetainsBufferUntilFlushSucceeds`, `TestRecorderFailedNormalCloseStartsFreshSession`; `go test ./internal/spatialhistory/...` PASS.
- [x] T004 — Add `POST /api/spatial/history/purge` handler, route, usage invalidation and audit log;
  handler validation/error tests; IDs: AC-01,03,04; depends: T003.
  Evidence: `internal/api/maintenance.go`, `hub.go`; handler tests (cutoff/JSON/rate/503/500/usage invalidation) PASS.
- [x] T005 — Add Storage & retention position-history controls and browser coverage; document route
  in OpenAPI/README; IDs: FR-02/AC-05,06; depends: T004.
  Evidence: `StorageSettings.vue`, `StorageSettings.spec.ts` success/failure/mobile PASS; docs updated.

## Bundle B — Metrics migration cursor

- [x] T006 — Persist/resume/clear `metrics_migration_cursor` in metrics migration with injected
  failure/reopen and idempotency tests; IDs: FR-03/AC-07..11; depends: T002.
  Evidence: `TestMetricsMigrationResumesFromPersistedCursor` (including a new bucket sorting before the cursor), `TestMetricsMigrationRevisitDoesNotClobberCursor` (revisit then failure preserves durable cursor), `TestMetricsMigrationResumesPartialRevisitWithoutLoss` (multi-batch revisit resumes from tracked progress), `TestMetricsMigrationRevisitMarkerSurvivesCrashAndNewEarlierBucket` (marker saved before batch; earlier new bucket cannot overwrite), `TestMetricsMigrationIgnoresMalformedCursor`; storage suite PASS.

## Bundle C — Bounded log viewer

- [x] T007 — Add `domain/logs.ts` helpers + `domain/logs.test.ts`; IDs: FR-04/AC-12..15.
  Evidence: `src/__tests__/domain/logs.test.ts` 4 tests PASS.
- [x] T008 — Update `ConsoleViewer.vue` windowing/counts/new-message behavior; add
  `e2e/ConsoleViewer.spec.ts`; IDs: AC-12..16; depends: T007.
  Evidence: `ConsoleViewer.vue` uses `UiSelect` and row-identity diff for unseen counts; Playwright desktop 5 (including 1,000-message cap and clear-reset while paused) + mobile 1 `@responsive` PASS.

## Handoff

- [x] T009 — Version MINOR bump (`frontend/package.json` and lock), spec index update; IDs: NH-04.
  Evidence: `frontend/package.json` 3.8.0; `package-lock.json` 3.8.0; `specs/README.md` row 114.
- [x] T010 — Run Go tests/race/vet/build, Jest, lint, type-check/build, targeted Playwright;
  record actual results and update plan traceability/tasks; gates: NH-05.
  Evidence: see plan.md traceability for exact commands/results and the unrun `./...`/OpenAPI-lint notes.

## Results

- Go explicit package tests, `-race` affected packages, `go vet`, and targeted `go build`: PASS.
- `go test ./...` / `go build ./...`: blocked by pre-existing `backend/data/device-providers` permissions;
  equivalent explicit package sets run green.
- Frontend Node 24: Jest 187/1300 PASS, build PASS, lint 0 errors, e2e type-check PASS,
  Playwright updated affected desktop/mobile suite PASS.
- Full desktop/mobile Playwright matrix and OpenAPI lint are recorded in spec 120 plan/tasks.
