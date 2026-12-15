# Plan: Persistent automation run history and failure inbox

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- Recorder/domain: `backend/internal/automations/run_history.go`, `run_history_test.go`;
  recording points in `device.go`; engine lifecycle in `engine.go`; controller wiring in
  `internal/controllers/hub-controller.go`; production composition in `internal/hub.go`.
- Storage/backup: `utils/storage` bbolt wrapper; root sources in `internal/hub.go` and
  `store/store.go`; backup `Snapshotter` contract in `internal/backup/archive.go`.
- Frontend: `store/modules/ws/index.ts` routeMessage mutation/action maps;
  `store/modules/automation/index.ts` history state and `isAutomationRun` guard;
  `domain/automation-history.ts`; `components/automations/AutomationHistoryDialog.vue`;
  `store/modules/notifications/index.ts`; tests in `src/__tests__/store/modules/{ws,automation}/`,
  `e2e/NotificationBell.spec.ts`, `e2e/automations.spec.ts`.

Design:

### Bundle A — Persistent run-history store and recorder

1. Add `internal/automations/run_history_store.go`:
   - `RunHistoryStore` over `storage.NewBoltKeyValueDatabase(path, "automation_history")`;
     `OpenRunHistoryStore()` uses `data/automation-history.db`; `OpenRunHistoryStoreAt(path)`
     for tests.
   - Root value per automation id: JSON `storedAutomationHistory{records, generation}`;
     internal meta root key `\x00meta` holds `{nextId}`. `Load` returns entries + nextId,
     skips corrupt entries (log warning), reads owned byte copies. `Write(updates, deletes,
     nextID)` and `Reset()` apply all deletes/writes/meta atomically through
     `Storage.KeyValueDatabase.ApplyBatch`; `Snapshot()` calls an attached flush hook then
     `kv.Snapshot()`; `Close()` closes the DB. Expose `RunHistoryStore` as a
     `storage.Snapshotter` so backups use one source (`automation-history.db`).
2. Extend `RunHistory` (`internal/automations/run_history.go`) with optional persistence:
   - `NewPersistentRunHistory(store, opts...) (*RunHistory, error)` loads state into memory
     (applying caps, preserving generations/IDs, sanitising loaded errors), attaches
     `store.SetBeforeSnapshot(h.Flush)`, and starts one flush goroutine with a configurable
     flush interval (default 1s; test option `WithRunHistoryFlushInterval`).
   - `Record` remains under the existing mutex and calls no disk I/O: it marks the changed
     automation(s) dirty (including global eviction) and sets `nextIdDirty`; observer still runs
     after unlock. `Clear`/`ClearSnapshot` return an error when synchronous persistence fails,
     restoring prior records/generation/summary memory so the server and clients do not claim a
     false clear; WS clear errors propagate as `operationFailed`. `Remove` deletes state and
     persists deletion; `ClearAllSnapshot` uses the same worker reset path and restores memory on
     failure. `Flush()` requests a worker flush and waits; `Close()` stops after flushing pending
     dirty entries and closes the store (idempotent; in-memory no-op).
   - Writer serialises writes through the worker, copies bounded dirty snapshots under `mu`,
     ignores/retries failed writes without altering memory/execution, and logs bounded errors.
   - Engine `Delete`/`Retarget` call `Remove` for the affected ids; existing caps/observer/
     lookup APIs stay compatible. `Engine` interface unchanged except no signature changes to
     callers (if needed add `Close` only on `AutomationEngine` not interface? controller holds
     concrete `*RunHistory`).
3. Controller/hub wiring:
   - Add `WithAutomationHistoryStore(*automations.RunHistoryStore)` option to
     `RegisterHubController`; create persistent recorder when supplied, otherwise default
     in-memory. Expose `AutomationHistory() *automations.RunHistory` and
     `AutomationHistoryStore() *automations.RunHistoryStore`.
   - `shutdownLanes` closes the recorder after device lanes drain; flush/close errors logged.
   - `hub.Register` opens the store under `DATA_DIR`, passes it to the controller, adds
     `automation-history.db` as a backup source when active, and falls back to in-memory
     recording with a log line if open/load fails. On MQTT connect failure the controller joins
     and closes the history worker/store via `shutdownLanes`; the composition root does not
     double-close it.
4. Tests:
   - Store round-trip/meta/corrupt entry/snapshot/close tests;
   - Persistent recorder restart (records, order, generations, next id, clear/remove, caps
     enforced on load, malformed/oversized entries), failed write retry/log/no impact,
     flush-on-snapshot/close, race;
   - Controller integration with temp store + second controller restart reading via
     `loadAutomationHistory`, and `hub.Register`/backup source where feasible without
     touching household data.

### Bundle B — Failure notification producer and copy

1. Move/export runtime guard `isAutomationRun` from the automation store to
   `domain/automation-history.ts` (JSDoc) and reuse it in both stores. It validates the existing
   record shape (`id`, `automationId`, `triggerName`, `at`, known origin/outcome, optional
   error) at the WS ingress.
2. In `store/modules/ws/index.ts` after committing `automations/appendRun`, call a focused
   private helper for `automationRun` failures: look up inventory friendly name through the
   automations store getter when available, dispatch `notifications/notify` with error severity,
   category `automation`, title/body using bounded trigger/error text, dedupe key
   `automation-failure:<automationId>:<triggerName>`, and action
   `{label:'View automations', to:{name: RouteName.Viewer}}`. Success/malformed payloads do
   nothing. No toast added (inbox is the durable surface).
3. Update `AutomationHistoryDialog.vue` copy: empty state says history is saved on the hub and
   kept across restarts; while records exist show a small note that history is saved on the hub
   with the 100-per-automation cap. Keep clear confirmation/focus behavior.
4. Tests:
   - Domain validator tests; ws store tests for failure notification, dedupe, success/malformed
     ignored, friendly-name fallback; existing automation history tests updated for moved guard.
   - Update `e2e/automations.spec.ts` empty-state copy assertion; add `NotificationBell.spec.ts`
     test injecting a failure `automationRun` frame via routeWebSocket to assert inbox row,
     action link, dedupe, and desktop/mobile visibility (`@responsive`).
5. Docs/version: update `docs/api/websocket-events.md` if it describes in-memory-only history
   (check and update wording only; no contract change), `docs/operations.md` data files list if
   present, spec index. Version bump: MINOR (user-visible durable capability) in
   `frontend/package.json` + lockfile.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 115 with prioritized scenarios and resolved Q-01..03 | PASS | PASS (spec/plan/tasks updated) |
| NH-02 | Recording stays observational after execution; device lane does no disk I/O; no automation selection/ordering/action changes | PASS | PASS (unchanged tests + persistence tests; flush worker only) |
| NH-03 | Existing authenticated WS only; file stays under DATA_DIR with existing bounded/sanitized text; no payloads/secrets; inbox browser-local | PASS | PASS (diff review; bounded error/sanitize tests) |
| NH-04 | New internal store behind existing recorder/controller boundaries; existing WS contract unchanged; backup source explicit; no new dependency | PASS | PASS (docs + architecture updated) |
| NH-05 | Go persistence/engine/ws tests, Jest store/domain tests, Playwright desktop/mobile; commands recorded | PASS | PASS (commands below; `./...` blocked by known data-dir permissions) |
| NH-06 | Bounded memory/disk caps; clean close flush; corrupt/missing DB degrades safely; destructive clear/delete durable; backup/restore includes data; failure write logged/retried | PASS | PASS (restart/clear/remove/corrupt/retry/snapshot/caps tests) |
| BE-01 | Store/recorder in automations domain; controller/hub composition; handler/Ws unchanged | PASS | PASS (`go test ./internal/...`) |
| BE-03 | One owned flush goroutine per persistent recorder; mutex + dirty snapshot; ctx/close joins; no extra device-lane goroutines; race tests | PASS | PASS (`-race` affected packages; shutdown hook joins) |
| BE-04 | New storage file format documented; no migration from memory; caps enforced on load; corrupt entries skipped; snapshot consistent after flush | PASS | PASS (store persistence tests + architecture/operations docs) |
| BE-05 | No new route/event schema; existing WS event docs updated only if stale; errors bounded | PASS | PASS (`docs/api/websocket-events.md` history rows) |
| FE-01 | Guard in domain helper; state continues in Vuex modules; ws transport dispatch owns producer | PASS | PASS (domain/store tests) |
| FE-02 | Runtime guard at WS ingress; existing types/contracts; mock unchanged; browser tests update copy | PASS | PASS (validator + ws store tests) |
| FE-03 | Failure notification uses existing inbox/read/dedupe/action; no toast; offline reconnect behavior unchanged | PASS | PASS (ws store + Bell Playwright) |
| FE-04 | Existing accessible dialog/button; new notification row uses existing bell/dialog with action link; mobile spec | PASS | PASS (desktop + mobile `@responsive`) |
| FE-05 | Bounded error text displayed as text; inbox localStorage already existing; no new household persistence in browser | PASS | PASS (diff review) |

## Contracts, data, rollout

- No HTTP/WS/MQTT/MCP contract changes. `automationHistory` and `automationRun` payloads
  unchanged; clients continue to ignore unknown history fields.
- New persisted file `DATA_DIR/automation-history.db`:
  - root key `<automationId>` → JSON `{records, generation}` (bounded newest 100 checked on
    load; global 1000 enforced);
  - root key `\x00meta` → JSON `{nextId}`;
  - missing file → empty history; corrupt entries skipped/logged; unreadable DB → hub logs and
    continues in memory.
- Backup/restore includes `automation-history.db` through the live backup source list; legacy
  archives without it restore empty history (no failure). Rollback to an older binary ignores
  the extra file.
- Version: this branch/PR already carries the MINOR bump to `3.8.0` from spec 114; per
  AGENTS.md the bump is made once per PR at the highest precedence (MINOR), so no second
  bump is added for this bundle.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01..03 | `internal/automations/run_history.go`, `run_history_store.go`, `engine.go`, `utils/storage/key-value.go` | `TestPersistentRunHistorySurvivesRestartWithGenerationsAndIds`, `TestPersistentRunHistoryClearAndRemoveAreDurableWithoutClose`, `TestPersistentRunHistoryClearFailureRestoresStateAndRetries`, `TestPersistentRunHistoryClearAllFailurePreservesGenerationsAcrossReopen`, `TestPersistentRunHistoryClearAllUsesSingleResetTransaction`, `TestRunHistoryObserverRunsOutsideOperationLock`, `TestRunHistoryObserverCallbacksStayInRunIDOrder`, `TestRunHistoryClearWatermarkSerializesZero`, `TestPersistentRunHistoryClearAllRollbackKeepsPendingDeletions`, `TestRunHistoryStoreAtomicResetRejectsFailureWithoutPartialDelete`, `TestBoltKeyValueDatabaseApplyBatchIsAtomic`, `TestEngineReloadRemovesHistoryForMissingReadyRecipe`, existing generation/caps tests | PASS |
| FR-02/AC-04..06 | store + controller + `internal/hub.go` | `TestRunHistoryStoreLoadSkipsCorruptEntriesAndRoundTrips`, `TestPersistentRunHistoryRetriesFailedWriteAndSnapshotFlushes`, `TestPersistentRunHistoryApplyLoadedEnforcesCapsAndValidity`, `TestPersistentRunHistoryRejectsClosedFlush`, `TestHubControllerRestoresPersistedAutomationHistory`, `TestHubControllerConnectFailureClosesHistoryWorker`; backup source wiring in `hub.go` reviewed against existing generic `backup.Source` snapshot tests | PASS (backup source wiring code-reviewed; store snapshot flush tested) |
| FR-03/AC-07,08 | `frontend/src/domain/automation-history.ts`, `store/modules/ws/index.ts`, `store/modules/automation/index.ts` | `automation-history.test.ts` validator cases; ws store `automationRun failures create one deduplicated inbox item...`; `NotificationBell.spec.ts` failure inbox desktop + mobile | PASS |
| FR-04/AC-09 | `AutomationHistoryDialog.vue`, `e2e/automations.spec.ts` | existing history live/clear browser spec updated to persisted copy; Jest automation history/store suites | PASS |
| NFR-01..03, SC-01 | all above | race + Jest + lint/build/type-check + targeted Playwright + injection tests | PASS |

Commands actually run:

- Backend (`backend/`):
  - `go test ./internal/... ./store/... ./repository/... ./models/... ./utils/... ./testing/... ./mocks/... -count=1` and `go test . -count=1` — PASS (rerun after review fixes).
  - `go test -race ./internal/automations/... ./internal/controllers/... ./internal/ws/... -count=1` — PASS.
  - `go vet ./internal/automations/... ./internal/controllers/... ./internal/ws/... ./internal/... ./store/... ./models/... ./repository/... ./utils/... ./testing/... ./mocks/... .` — PASS.
  - `go build . ./internal/... ./store/... ./models/... ./repository/... ./utils/...` — PASS.
  - UNRUN/BLOCKED: `go test ./...` / `go build ./...` remain blocked by pre-existing unreadable `backend/data/device-providers` (mode 700, uid 65532); explicit package set above covers all packages.
- Frontend (`frontend/`, Node 24 via Docker because host Node is 18 and `.nvmrc` requires 24):
  - `npm test -- --runInBand` — 187 suites / 1301 tests PASS.
  - `npm run build` — PASS; `npm run build:e2e` — PASS.
  - `npm run lint` — 0 errors, 116 pre-existing warnings; changed source/test files clean.
  - `npm run type-check:e2e` — PASS.
  - Playwright desktop `automations.spec.ts NotificationBell.spec.ts` — 12 passed.
  - Playwright mobile `--project=mobile automations.spec.ts NotificationBell.spec.ts` — 7 passed; post-review affected mobile `automations.spec.ts` — 5 passed.
- Full desktop/mobile Playwright matrix and OpenAPI lint are recorded in spec 120 plan/tasks; live rollout gates UNRUN.

## Debt, risks, exceptions

- Write-behind means an unclean crash can lose up to the 1 s flush window; clean shutdown,
  clear/delete and backup snapshot are synchronous/durable. Recorded in plan/spec; no exception.
- The persisted history contains automation ids, trigger names, timestamps and sanitized error
  text; it stays inside the existing backup boundary (which already contains household data)
  and is bounded by the existing caps.
- Automation duplicate/import remains a separate identity-model decision (spec 071 Q-03).
- No exceptions requested; maintainer approval is not claimed.

## Completion

Acceptance evidence, docs/copy updates, version bump, exact Go/Jest/Playwright commands and any
unrun checks will be recorded here and in `tasks.md`.
