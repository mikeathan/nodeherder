# Plan: Storage compaction completion and operator metrics

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- Existing lifecycle gate: `backend/utils/storage/key-value.go` (`BoltKeyValueDatabase.Compact`,
  `ErrDatabaseBusy`), handler/UI in `internal/api/system_storage.go`,
  `frontend/src/components/hub/settings/StorageSettings.vue`.
- Database owners: `internal/metrics/storage` (already compacts), `repository/device_file.go`,
  `repository/settings.go`, `repository/assistant.go`, `internal/spatialhistory/store.go`,
  `internal/observations/summaries/store.go`, `internal/automations/run_history_store.go`.
- Health/snapshot: `internal/systemhealth/{collector,snapshot,storage}.go`;
  `internal/api/system_health.go`; `internal/hub.go` composition root; nginx
  `frontend/config/nginx.conf`; docs in `docs/api/` and `docs/operations.md`.

Design:

### Bundle A — All-database online compaction

1. Add `Compact() (storage.CompactionResult, error)` to each key-value database owner:
   - `FileSettingsRepo`, `AssistantRepo`, `spatialhistory.Store`, `summaries.Store`,
     `RunHistoryStore` delegate to their `storage.KeyValueDatabase.Compact()`.
   - `FileDeviceRepo.Compact()` calls `FlushPending()` then `db.Compact()`; the KV lifecycle
     gate serialises with concurrent writes/snapshots.
   - `RunHistory.Compact()` calls `Flush()` then `store.Compact()`.
   - `AppConfigCache.Compact()` forwards through its notifying wrapper to the underlying
     repository when it supports `Compact()`.
   - `store.appStore` implements `CompactDatabase(id)` (optional interface
     `store.DatabaseCompactor`, not widening `AppStore`) for `metrics`, `devices`, `settings`,
     `assistant`; unknown/unavailable databases return bounded errors.
2. Add `internal/storage/compaction/online.go` with a small `OnlineCoordinator`:
   `Database{ID, Label, Compact}` targets, mutex-serialised `CompactAll()` returning per-target
   `{ID, Label, Before, After, Freed}` and aggregate totals. Propagate `storage.ErrDatabaseBusy`
   unchanged so the handler maps 409 vs 500; stop on first failure (non-destructive/idempotent).
3. Add API `POST /api/system/storage/compact/all` in `system_storage.go` with 1/10 s limiter,
   JSON response/error categories matching the existing compact route, and usage-cache
   invalidation on success. Keep `NewSystemStorageCompactHandler` unchanged.
4. Wire in `hub.Register` a coordinator with targets:
   metrics, devices, settings, assistant (via store compactor registration), spatial,
   observation summaries and automation history (when present). Pass via
   `WithDatabaseCompactor` option into `newRouter`; route returns 503 if no coordinator (test
   routers).
5. Storage usage: add bounded entries for `automation-history`, `devices`, `settings`,
   `assistant`, `observation-summaries` (keeping existing metrics/spatial/logs order); update
   systemhealth tests. UI: add `Compact all databases` button/confirmation/result summary and
   per-database freed list to the existing Maintenance card; preserve existing metrics button.
6. Tests: repository compact delegation tests; coordinator success/busy/error tests; API
   compact-all success/validation/rate/error/usage tests; browser StorageSettings compact-all
   success/error/mobile.

### Bundle B — Prometheus `/metrics`

1. Add `internal/systemhealth/prometheus.go`:
   - `Prometheus(snapshot Snapshot) string` writes Prometheus text exposition (`# HELP`/`# TYPE`
     and series) for `nodeherder_info`, status/uptime, MQTT connected/reconnects, Zigbee
     bridge state, storage per-entry bytes + data dir/disk/low-disk, metrics maintenance
     counters/migration/rollup states, lanes, WebSocket diagnostics, integrations status/
     capacities and optional notifications counters.
   - Escape label values; omit/empty-state series deterministically; no device identifiers,
     values, topics or error text.
2. Add `internal/api/system_metrics.go` handler `NewPrometheusMetricsHandler(collector)` with
   `Content-Type: text/plain; version=0.0.4; charset=utf-8`, `Cache-Control: no-store`; register
   protected `GET /metrics` in `newRouter`.
3. Edge proxies: add `location = /metrics` in nginx and include `/metrics` in the Caddy TLS
   `@hub` matcher with Host/forwarded headers; update docs/api/openapi.yaml and
   docs/api/README.md (auth/exposition), docs/operations.md/setup for scrape/auth note; keep no
   public exposure. Prometheus omits integration series when no integrations source is present
   instead of reporting false unavailable/unknown values.
4. Tests: `prometheus_test.go` formatting/no-household/escaping; API handler test for content
   type/cache/body and protected route test; existing systemhealth tests updated for new
   storage entries.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 116 scenarios and resolved Q-01..03 | PASS | PASS (spec/plan/tasks updated) |
| NH-02 | Compaction can pause reads/writes briefly under existing gate; no device/automation semantics change; metrics endpoint read-only | PASS | PASS (existing execution/ordering tests unaffected) |
| NH-03 | `/metrics` protected by existing middleware; no public route/scope; no household names/values/topics/errors exposed; compaction never exposes paths | PASS | PASS (route auth test + formatter leakage test) |
| NH-04 | Existing KV lifecycle/store/API boundaries; additive routes/entries documented; no new dependency | PASS | PASS (docs/OpenAPI/nginx updated) |
| NH-05 | Go repository/coordinator/API/systemhealth tests, Jest, Playwright StorageSettings; commands recorded | PASS | PASS (commands below) |
| NH-06 | Compaction preserves data/recovery (existing CompactFile atomic rename), bounded busy/error behavior, usage cache invalidation; scope/debt for encrypted DBs explicit | PASS | PASS (round-trip tests + existing KV compaction tests + debt noted) |
| BE-01 | Domain/store compaction methods; API adapter validates/limits; hub composition wires targets | PASS | PASS (`go test ./internal/...`) |
| BE-03 | Coordinator mutex + per-DB KV lifecycle gate; flush-before-compact for write-behind owners; race tests | PASS | PASS (`-race` affected packages) |
| BE-04 | No storage format change; existing data preserved; maintenance state unchanged; health snapshot remains source | PASS | PASS (repository/spatial/summaries/history compact tests) |
| BE-05 | Routes document auth/content type/errors; Prometheus docs; no secret leakage | PASS | PASS (`api/system_metrics.go`, OpenAPI/README) |
| FE-01 | Existing Settings component/domain patterns; API service helpers | PASS | PASS (StorageSettings bounded local state) |
| FE-02 | Additive response shape in UI contract; existing metrics response unchanged; no mock contract break | PASS | PASS (build/type-check + existing StorageSettings specs) |
| FE-03 | Busy/offline/error/success states for compact-all; no optimistic state; safe confirm | PASS | PASS (desktop/mobile browser specs) |
| FE-04 | Accessible button/dialog/result list; mobile/no horizontal scroll spec | PASS | PASS (`@responsive` desktop/mobile) |
| FE-05 | No secrets/household data; outputs show bytes/counts only; labels bounded | PASS | PASS (diff/format tests) |

## Contracts, data, rollout

- Additive `POST /api/system/storage/compact/all` protected; response
  `{results, before, after, freed}`; errors JSON categories `compaction_busy` (409),
  `compaction_failed` (500), `too_many_requests` (429). Existing `/compact` unchanged.
- Additive `GET /metrics` protected; Prometheus text 0.0.4; 401 without session/bearer.
- Storage usage entries are additive fields in existing array; UI tolerates extra entries.
- No schema/file format change. Compaction is idempotent and data-preserving; partial success
  on failure is possible (each target atomic) and documented in error handling.
- Version: branch PR already bumped MINOR to `3.8.0` (spec 114); new additive routes are
  covered by that one PR-level MINOR bump.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01 | repository/store/spatial/summaries/automations compact methods + tests | `TestFileSettingsRepoCompactPreservesSettings`, `TestAssistantRepoCompactPreservesConversations`, `TestFileDeviceRepoCompactFlushesAndPreservesDevices`, `TestStoreCompactPreservesChunks`, `TestStoreCompactPreservesSummaries`, `TestPersistentRunHistoryCompactFlushesAndPreservesRecords`, `TestAppStoreCompactDatabaseRoutesOwnedTargets` | PASS |
| FR-02/AC-02,03,05 | `internal/storage/compaction/online.go`, `internal/api/system_storage.go`, `store/store.go`, `internal/hub.go` | `online_test.go` success/busy/partial/invalid; `system_storage_test.go` compact-all success/rate/busy/failure/nil; existing compact tests; storage usage test 10 entries | PASS |
| FR-03/AC-04 | `frontend/src/components/hub/settings/StorageSettings.vue`, `e2e/StorageSettings.spec.ts` | StorageSettings desktop 17 passed, mobile 5 passed including compact-all success/error/mobile layout | PASS |
| FR-04/AC-06..09 | `internal/systemhealth/prometheus.go`, `internal/api/system_metrics.go`, nginx/Caddy/docs | `prometheus_test.go` (incl. nil-source omission), `system_metrics_test.go`, `TestSystemHealthRouteRequiresAuthentication` (includes `/metrics`), nginx test 6 passed, Caddy/compose routing test, docs/OpenAPI updated | PASS |
| NFR-01..03, SC-01 | all above | race + Jest 187/1301 + lint/type-check/build + targeted Playwright | PASS |

Commands actually run:

- Backend (`backend/`):
  - `go test ./internal/... ./store/... ./repository/... ./models/... ./utils/... ./testing/... ./mocks/... -count=1` and `go test . -count=1` — PASS.
  - `go test -race ./internal/automations/... ./internal/controllers/... ./internal/ws/... ./internal/api/... ./internal/systemhealth/... ./internal/storage/compaction/... ./store/... ./repository/... -count=1` — PASS.
  - `go vet ./internal/... ./store/... ./repository/... ./models/... ./utils/... ./testing/... ./mocks/... .` — PASS.
  - `go build . ./internal/... ./store/... ./models/... ./repository/... ./utils/...` — PASS.
  - UNRUN/BLOCKED: `go test ./...` / `go build ./...` remain blocked by the pre-existing unreadable `backend/data/device-providers` directory; explicit package set above covers all packages.
- Frontend (`frontend/`, Node 24 via Docker because host Node is 18 and `.nvmrc` requires 24):
  - `npm test -- --runInBand` — 187 suites / 1301 tests PASS.
  - `npm run build` and `npm run build:e2e` — PASS.
  - `npm run lint` — 0 errors, 116 pre-existing warnings; changed code clean.
  - `npm run type-check:e2e` — PASS.
  - `node --test config/nginx.test.cjs` — 6 passed; `scripts/manage-stack.compose.test.cjs` covers nginx/Caddy `/metrics` routing.
  - Playwright desktop `e2e/StorageSettings.spec.ts` — 17 passed; mobile — 5 passed (post-review rerun, see spec 114 plan).
- Full desktop/mobile Playwright matrix and OpenAPI lint are recorded in spec 120; live Prometheus scrape against a running deployment and encrypted integration DB online compaction remain UNRUN/out of scope for spec 116 (encrypted stores completed by spec 118).

## Debt, risks, exceptions

- Encrypted integration/provider databases (`integrations.db`,
  `device-providers/integrations.db`) remained offline-only in spec 116 because their
  raw-bbolt keyed repositories did not use the shared lifecycle gate; spec 118 resolved
  this follow-up debt with a lifecycle-gated online compaction path.
- `/metrics` reuses existing protected auth (no `ops:read` scope) because roles/scopes were
  descoped in spec 075; documented for scrapers using bearer tokens.
- Existing KV `Compact` can pause the target database briefly during swap; coordinator runs
  targets sequentially and returns busy if snapshots do not drain.
- No exceptions requested; maintainer approval is not claimed.

## Completion

Acceptance evidence, docs/nginx updates, exact Go/Jest/Playwright commands and any unrun
checks will be recorded here and in `tasks.md`.
