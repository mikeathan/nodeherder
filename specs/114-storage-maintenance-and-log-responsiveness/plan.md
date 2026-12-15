# Plan: Storage maintenance and log responsiveness

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- Spatial: `backend/internal/spatialhistory/{store,recorder,service,model}.go`; routes in
  `backend/internal/hub.go`; handler pattern in `backend/internal/api/maintenance.go`; usage cache
  in `backend/internal/systemhealth/storage.go`; UI in
  `frontend/src/components/hub/settings/StorageSettings.vue`.
- Metrics migration: `backend/internal/metrics/storage/metrics.go` (`migrateLegacy`,
  `migrateDevice`, `loadLayout`, `flushPending`); existing tests in
  `backend/internal/metrics/storage/metrics_test.go`.
- Logs: `frontend/src/store/modules/console/index.ts`,
  `frontend/src/components/hub/console/ConsoleViewer.vue`, fixture push route
  `frontend/tools/server/routes.mjs` (`/api/__test/console/log`), and `e2e/ConsoleViewer.spec.ts`
  (new page-owned spec).

Design:

### Bundle A — Explicit position-history purge

1. Add `Recorder.PurgeBefore(before time.Time) error` with a control request enqueued in the
   same FIFO as observed frames, so earlier accepted frames are handled before the purge. The
   worker flushes all in-memory buffers (a failed save fails the purge without pruning) before
   calling `repo.Prune(before)` (which deletes chunk keys whose start timestamp is before the
   cutoff) and replies on a result channel. Failed session-close flushes retain the buffer (and
   keep disabled devices from accepting new points) for a later retry; frames arriving while that
   retry still fails are dropped as history is best-effort. Closing the recorder unblocks callers
   through the recorder context; repeated calls are safe.
2. Add `HubController.PurgeSpatialHistory(before time.Time) error` that returns
   `spatialhistory.ErrUnavailable` when no recorder is configured (tests) and otherwise delegates to
   the recorder. Register `POST /api/spatial/history/purge` in `newRouter` with a dedicated
   1/10 s limiter and the shared storage usage provider.
3. Add `PurgeSpatialHistoryHandler` in `api/spatial_history.go` (or a small shared helper in
   `maintenance.go`) reusing the cutoff validation rules: JSON content type, RFC3339, non-zero and
   not future; nil/unavailable purger → 503; failure → 500 bounded plain text; success invalidates
   usage, logs a warning with the cutoff, and returns `{purgedBefore, purgedAt}`. Existing
   `NewPurgeMetricsHandler` stays unchanged for compatibility.
4. UI: add a `Position history` card in `StorageSettings.vue` with a date input (max today), a
   danger button `Delete position history`, confirmation naming the date and chunk-boundary scope,
   busy/offline states, inline error/success and `loadUsage()` after success. Keep the existing
   readings purge card untouched.
5. Document the route in `docs/api/openapi.yaml` and add the limit row in `docs/api/README.md`.

### Bundle B — Metrics migration cursor

1. Define root value `metrics_migration_cursor` as JSON
   `{device: string, afterKey?: base64, deviceDone?: bool}`. Root values are ignored by
   `DeleteBefore`/`DeleteNestedBeforeFiltered` and existing queries.
2. `migrateLegacy` loads the cursor (malformed → log warning and ignore) and starts at the sorted
   device position: skip devices before it, resume within the same device from `afterKey + 0x00`
   when not done, or the next device when done; a missing device resumes at the next sorted name.
   If no cursor exists, start from the beginning.
3. In `migrateDevice`, after each successful batch persist `{device, afterKey:lastKey}` while still
   under `writeMu`; after a device completes persist `{device, deviceDone:true}`. Batch failure or
   cancellation leaves the last saved cursor. On resume, revisit buckets sorting before the cursor
   that have no nested expose buckets so a newly-created legacy device bucket is not skipped; a
   completed non-empty device already has nested buckets and stays skipped. On full completion,
   write the v2 layout marker, set `v2Active`, and delete the cursor (best effort, warning if
   delete fails). `loadLayout` also removes a stale cursor when the layout marker already says v2.
4. Add tests with a failing/counting KV wrapper and a reopened probe wrapper to prove resumed runs
   skip earlier devices and key prefixes, complete idempotently, and clear the cursor.

### Bundle C — Bounded log viewer

1. Add `frontend/src/domain/logs.ts` with pure helpers (documented with JSDoc):
   - canonical log levels (`trace/debug/info/warn/error/fatal`; `warning→warn`,
     `critical→fatal`);
   - `countLogLevels(messages)` returning total + per-canonical-level counts;
   - `filterLogMessages(messages, { level, problemsOnly, query })` using canonical matching;
   - `logWindow(items, limit)` returning the newest `limit` items and hidden count.
2. Update `ConsoleViewer.vue`:
   - render `window.visible` (page size 300) instead of all filtered rows; footer shows
     `Showing latest X of Y matching · Z messages` and a `Show older` button that increases the
     limit and preserves scroll offset after prepending;
   - level options are computed from canonical levels with counts in labels; filtering uses
     `filterLogMessages`;
   - track `following` from scroll position/pause button; when new matching messages arrive while
     not following, accumulate `unseen` by comparing row identity so it works after the store's
     1,000-message cap evicts old rows and show `N new message(s)` + `Jump to latest`; following,
     reaching bottom, or changing filters resets unseen and jumps to latest; clearing the buffer
     resets unseen/follow/page state and shrinkage to an empty filtered list resets unseen;
   - keep stable row keys and safe cleanup (no new timers; existing shared stores only).
3. Add `src/__tests__/domain/logs.test.ts` (pure helpers) and `e2e/ConsoleViewer.spec.ts` using the
   fixture `/api/__test/console/log` push route to prove the 300-row cap, Show older, warning
   level filtering/counts, new-message indicator while paused, and mobile no-horizontal-scroll.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 114 with prioritized scenarios and resolved Q-01..03 | PASS | PASS (spec/plan/tasks updated) |
| NH-02 | No device state/command changes; spatial purge is history storage only; logs are display-only | PASS | PASS (diff review; automation tests unchanged) |
| NH-03 | New route stays protected; audit line contains only cutoff (no identifiers); position purge removes sensitive history; no secrets/data persistence added | PASS | PASS (router check + handler tests) |
| NH-04 | Existing store/controller/service/handler/component boundaries; one additive route and internal root key documented; no new dependency | PASS | PASS (docs/API + repository plan) |
| NH-05 | Go unit tests (handler/store/recorder/migration), Jest domain tests, Playwright desktop+mobile; commands recorded | PASS | PASS (commands below; `./...` blocked by pre-existing data-dir permissions) |
| NH-06 | Destructive position purge names cutoff/scope, requires confirmation, validates input, rate-limited, serialized with recorder; migration keeps v1 authoritative and resumes safely; log DOM bounded | PASS | PASS (handler/recorder/migration/browser tests) |
| BE-01 | Handler validates JSON/cutoff and delegates to controller/service; recorder serializes purge; metrics cursor stays in repository | PASS | PASS (`go test ./internal/...`) |
| BE-03 | Recorder purge uses worker-owned channel with ctx cancellation; no new goroutines; race run on affected packages | PASS | PASS (`go test -race` affected packages) |
| BE-04 | Migration key layout compatibility, cursor recovery fixtures, existing-data idempotency tests; prune ignores root values | PASS | PASS (resume + malformed cursor tests; full storage suite) |
| BE-05 | Route auth/errors/success documented in OpenAPI/README | PASS | PASS (`docs/api/openapi.yaml`, `docs/api/README.md`) |
| FE-01 | Helper logic in `domain/logs.ts`; component stays presentation; no new store truth | PASS | PASS (unit + browser tests) |
| FE-02 | No wire contract changes except documented additive HTTP route; frontend stays on existing console message type | PASS | PASS (build/type-check + service contract untouched) |
| FE-03 | Offline/error/busy states for purge; log empty/no-match/follow/unseen states defined; no optimistic device state | PASS | PASS (StorageSettings/ConsoleViewer Playwright) |
| FE-04 | Accessible labels, keyboard buttons, confirmation dialog, mobile 390px spec; no horizontal scroll | PASS | PASS (mobile project + `@responsive` specs) |
| FE-05 | No new browser persistence; localization remains existing; no raw HTML | PASS | PASS (diff review; no storage additions) |

## Contracts, data, rollout

- Additive HTTP route: `POST /api/spatial/history/purge` (protected), JSON request
  `{"before": "<RFC3339>"}`, success `{"purgedBefore":"...","purgedAt":"..."}`, errors 400/415/429/
  500/503. Existing metrics purge route unchanged. Document in `docs/api/openapi.yaml` and
  `docs/api/README.md`.
- Metrics storage internal root value `metrics_migration_cursor` only; no backup, query, MQTT or WS
  contract change. Rollback: older binaries ignore the extra root value and the existing v1/v2
  marker remains authoritative. Cursor is deleted after complete migration.
- Frontend version: MINOR bump in `frontend/package.json` (and lockfile top-level version) because
  the change adds a user-visible maintenance capability and endpoint.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01..04 | `backend/internal/spatialhistory/{recorder,store}.go`, `backend/internal/controllers/hub-controller.go`, `backend/internal/api/maintenance.go`, `backend/internal/hub.go` | `go test ./internal/api/... ./internal/spatialhistory/... ./internal/controllers/...`; handler validation/rate/503/500 tests + `TestRecorderPurgeBeforeFlushesBuffersAndPrunesOldChunks`, `TestRecorderPurgeBeforeFailsWhenFlushFails`, `TestRecorderPurgeBeforeOrdersQueuedFramesBeforePrune`, `TestRecorderCloseSessionRetainsBufferUntilFlushSucceeds`, `TestRecorderFailedNormalCloseStartsFreshSession` | PASS |
| FR-02/AC-05,06 | `frontend/src/components/hub/settings/StorageSettings.vue`, `frontend/e2e/StorageSettings.spec.ts` | desktop+mobile Playwright purge success/failure and responsive/no-scroll assertions; local-calendar max date shared by both date inputs | PASS (17 desktop / 5 mobile `@responsive`) |
| FR-03/AC-07..11 | `backend/internal/metrics/storage/metrics.go`, `metrics_test.go` | injected batch failure, cursor inspection, probe resume (skip completed bucket/prefix), new legacy bucket sorting before cursor, post-revisit failure preserving the durable forward cursor (`TestMetricsMigrationRevisitDoesNotClobberCursor`), partial multi-batch revisit resume without loss (`TestMetricsMigrationResumesPartialRevisitWithoutLoss`), explicit revisit marker surviving a post-batch crash and an earlier new bucket (`TestMetricsMigrationRevisitMarkerSurvivesCrashAndNewEarlierBucket`), malformed cursor, existing migration tests | PASS |
| FR-04/AC-12..16 | `frontend/src/domain/logs.ts`, `frontend/src/components/hub/console/ConsoleViewer.vue`, `frontend/src/__tests__/domain/logs.test.ts`, `frontend/e2e/ConsoleViewer.spec.ts` | Jest helpers (4) + Playwright desktop/mobile 300-row cap, Show older, grouping/counts, paused new-message indicator, 1,000-message-cap paused indicator, clear-resets-unseen, scroll offset | PASS (5 desktop + 1 mobile `@responsive`) |
| NFR-01/02/03, SC-01 | docs + above paths | lint/build/type-check + targeted race + changed-file lint | PASS |

Commands actually run (working directory noted):

- Backend (`backend/`):
  - `go test ./internal/... ./store/... ./models/... ./repository/... ./utils/... ./testing/... ./mocks/... -count=1` — PASS.
  - `go test . -count=1` — PASS.
  - `go test -race ./internal/spatialhistory/... ./internal/api/... ./internal/metrics/storage/... -count=1` — PASS.
  - `go vet ./internal/... ./store/... ./models/... ./repository/... ./utils/... ./testing/... ./mocks/... .` — PASS.
  - `go build . ./internal/... ./store/... ./models/... ./repository/... ./utils/...` — PASS.
  - UNRUN/BLOCKED: `go test ./...` and `go build ./...` fail during pattern expansion on the pre-existing `backend/data/device-providers` directory (mode 700 owned by uid 65532, not touched by this change); all Go packages were run explicitly above.
- Frontend (`frontend/`, Node 24 via Docker because the host default is Node 18 and `.nvmrc` requires 24; `vite` fails on host Node 18 loading `import.meta.dirname` in an existing plugin):
  - `npm test -- --runInBand` — 187 suites / 1300 tests PASS.
  - `npm run build` — PASS (vue-tsc + vite production build).
  - `npm run lint` — 0 errors, 116 pre-existing warnings; changed frontend files pass `npx eslint` with no output.
  - `npm run type-check:e2e` — PASS.
  - Playwright desktop `e2e/ConsoleViewer.spec.ts e2e/StorageSettings.spec.ts` — 22 passed after review (ConsoleViewer 5 including 1,000-message cap and clear-reset cases; StorageSettings 17).
  - Playwright mobile `--project=mobile e2e/ConsoleViewer.spec.ts e2e/StorageSettings.spec.ts` — 6 passed (ConsoleViewer 1 + StorageSettings 5 `@responsive`).
- OpenAPI Redocly lint is wired into CI by spec 120 and recorded there; live deployment gates remain UNRUN.

## Debt, risks, exceptions

- Spatial purge deletes an entire chunk whose start precedes the cutoff, including any points
  after the cutoff inside that chunk; the UI and spec state this explicitly. Splitting chunks is
  out of scope.
- All-owner online compaction for `spatial.db` and the other databases remains debt from spec 101;
  this change only adds explicit deletion and does not change compaction.
- Migration cursor stores a single JSON root value; a malformed value restarts migration safely
  rather than failing startup. No exception requested.

## Completion

Acceptance evidence, docs, version bump, exact Go/Jest/Playwright commands and any unrun checks
will be recorded here and in `tasks.md`.
