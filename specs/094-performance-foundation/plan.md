# Plan: Performance foundation — baselines, batched metrics, hub-state snapshots and storage v2

Spec: [spec.md](spec.md) | Status: Implemented (local checks) | Author: engineering | Updated: 2026-12-07
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Affected paths: `backend/utils/storage`, `backend/internal/metrics/**`, `backend/store`,
`backend/internal/api`, `backend/internal/ws`, `backend/internal/services`, `backend/models/devices`,
`backend/internal/systemhealth`, `backend/utils/logger.go`, `frontend/vite.config.js` and
`frontend/package.json`.

The changes are staged in dependency order:

1. **PERF-00 baselines and counters.** Add benchmarks next to their source owners; extend
   `domain.MaintenanceStatus` with write/flush/query/prune counters and project them through
   `systemhealth.StorageStatus` (additive JSON). Add `rollup-plugin-visualizer` as a dev dependency
   and a `build:analyze` script. Normal builds are unchanged.
2. **PERF-08 log policy.** Default the remote hook to warning and above; keep
   `LOG_STREAM_LEVEL` as the environment override; keep `Logger.Level` as the local level. The
   hook filters in `Fire` against an atomic threshold so a future runtime update cannot rely on
   logrus's registration-time `Levels()` snapshot. Update tests and setup docs.
3. **PERF-04 hub-state fragments.** Add optional store revision capabilities:
   `DeviceRevision(id)`, `ConfigRevision()`, `NotifyDeviceStateChanged(id)`. `appStore` keeps
   monotonic revisions; config saves bump the config revision; `StoreDevice`/`RemoveDeviceById`
   bump device revisions (tombstones are retained so re-add cannot reuse bytes). The handler caches
   config bytes and per-device bytes, assembles
   `{"config":...,"devices":[...]}`, and keeps the existing generation fence and TTL. The config
   revision is captured before `LoadHubState` so a save landing between the config snapshot and
   the revision read cannot cache older bytes under the new revision. A locked
   `Device.MarshalJSON` and locked metadata getters make marshalling race-free. The MCP prompt
   cache becomes lazy so a settings-save callback cannot re-enter the config cache lock; a
   generation fence keeps invalidations that arrive during a rebuild pending for the next read.
4. **PERF-02 buffered writes.** `MetricsRepo` owns a bounded pending queue and one flush goroutine.
   `Store` captures one timestamp per report, encodes v1/v2 values, updates the tail cache and
   enqueues. A flush writes all pending entries in one bbolt transaction through a new
   `WriteBatch`. `flushInterval=0` keeps a synchronous mode for tests. `CloseContext` stops the
   flusher, joins the migration under the shutdown context and bounds the final flush wait;
   write-lock acquisition and worker joins honour the deadline. If the deadline expires, an
   in-flight flush or bbolt close continues in the background because a transaction already in
   progress cannot be cancelled. `appStore.CloseContext` forwards the HTTP shutdown hook's
   context, and `Snapshot`/`SnapshotContext` bound the flush wait before opening the back-up view.
   The hub registers a shutdown hook for the metrics owner. The tail cache provides
   read-your-writes; prune and purge clear it and drop pending samples so removed data cannot be
   served or resurrected. Buffer overflow after a failed flush logs the dropped count.
5. **PERF-06 storage v2.** Metrics keys become
   `metrics/<device>/<expose>/<8-byte big-endian signed-nanos>`; values use a tagged compact codec
   with a gob fallback for v1. A `metrics_layout=2` root value marks completion. Until then writes
   are dual-written (v1 gob + v2 compact) and queries read v1. A background migrator enumerates
   device buckets, copies direct v1 keys into per-expose v2 buckets in chunks, and sets the marker.
   Migration is idempotent and restartable from the beginning; it is synchronous in tests and
   asynchronous in production, and its state (`pending`/`complete`/`failed`/`canceled`) is exposed
   through health. Queries after completion read per-expose buckets through one read transaction
   per device (`ViewNestedRanges`), so multi-expose responses are a single snapshot. Prune/purge run
   both the one-level v1 delete and the nested v2 delete and count one logical reading from the
   authoritative layout. Backup/restore already snapshot the whole database, so the marker and
   both layouts travel together. Rollups are deferred to FEAT-08.

## Key interfaces and algorithms

- `storage.BatchEntry{Bucket, SubBucket string; Key, Value []byte}` and
  `WriteBatch([]BatchEntry) error` commit all entries in one `db.Update`.
- `ViewNestedRanges(bucket, subBuckets, from, to, callback)`, `DeleteNestedBefore(cutoff, chunkSize)`
  and `ViewBucketNames(...)` support v2 data and migration; the multi-bucket read opens one
  transaction for a whole multi-expose query.
- `EncodeMetricValue(any)` writes `NH2` + tag + payload (`numeric float64`, `binary bool`,
  `enum string`, `gob fallback`). `DecodeMetricValue(exposeType, raw)` accepts tagged v2, gob v1
  and the expose type for conversion.
- `MetricsRepo` options: `WithFlushInterval`, `WithAsyncMigration`. Defaults are synchronous for
  existing constructors; `NewMetricsRepo` opts into 1 second and asynchronous migration.
  `CloseContext` forwards the shutdown deadline; `Maintenance` reports migration state.
- Time keys use `uint64(ts.UnixNano()) ^ (1<<63)` in big-endian order so negative and positive
  timestamps sort correctly. The cutoff is the same transform.
- Migration cursor is intentionally not persisted: a second pass is idempotent. This trades restart
  work for correctness and avoids a partially migrated marker.
- Hub-state revisions are optional interfaces. Test doubles that do not implement them keep the
  current full-snapshot path; production uses fragments. The config revision is read before the
  state load; device revisions are read immediately before each device marshals.
- `appStore.CloseContext()` closes the metrics, settings and assistant owners within the hook
  deadline; `hub.Register` adds it as a shutdown hook after the HTTP server drains. Registration
  failure closes the store on the startup error path.

## Alternatives considered

- **bbolt `db.Batch` only for PERF-02:** rejected as the primary mechanism because it only coalesces
  concurrent callers and adds a per-call batch delay; a bounded writer meets the 10× target for
  infrequent sensors. `WriteBatch` still uses one transaction, so the durability change is explicit.
- **Nested buckets via repeated `SetBatch`:** rejected; v2 needs one transaction for a flush and
  per-expose reads.
- **Migrate by rewriting values compactly:** rejected for this PR; copying gob bytes is safer and
  the decoder already supports both. New writes use compact values.
- **Delete v1 automatically after migration:** rejected; retaining it keeps rollback and old-data
  reads possible. Pruning still bounds it.
- **Rollups in this PR:** deferred; aggregation semantics need their own feature acceptance and
  change query meaning. Storing them without a tested query policy would add write amplification
  without a safe user-visible benefit.
- **Global dirty callback for hub-state fragments:** rejected; it cannot tell which device changed.
  Optional revisions isolate production from mocks.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks and ADR 001; behavior changes specified before code | PASS (artifacts) | PASS (local) |
| NH-02 | No change to device dedup, debounce, observation filtering, automation inputs or command confirmation; hub changes are presentation-only | PASS (design) | PASS (local) |
| NH-03 | Health counters exclude household values/names/paths; no new entry point; bundle analyzer is dev-only | PASS (design) | PASS (local) |
| NH-04 | Storage v2, layout marker, migration/rollback and WS/HTTP compatibility documented; ADR 001 | PASS (design) | PASS (local) |
| NH-05 | Benchmarks, migration fixture, query parity, prune/backup and race tests; actual commands recorded | PASS (plan) | PASS (local) |
| NH-06 | Durability window, migration recovery, pruning, missing/bad records, bounded goroutines and shutdown defined | PASS (design) | PASS (local) |
| BE-01 | Storage primitives stay in `utils/storage`; metrics semantics stay in `metrics`; handlers adapt | PASS (design) | PASS (local) |
| BE-02 | No `DeviceLifetimeService` selection/timing change; hub cache only | PASS (design) | PASS (local) |
| BE-03 | Flusher/migrator ownership, cancellation, join and race tests specified | PASS (design) | PASS (local) |
| BE-04 | Query aggregation/limit/boundary/empty results unchanged; schema fixtures and recovery evidence | PASS (design) | PASS (local) |
| BE-05 | No route/error/payload change except additive health counters | PASS (design) | PASS (local) |
| FE-01/02 | No frontend state/contract change; analyzer script only | PASS (design) | PASS (local) |
| FE-03 | No offline/error UI change | N/A | N/A |
| FE-04 | No layout/accessibility change | N/A | N/A |
| FE-05 | Analyzer report is local and dev-only; no household data | PASS (design) | PASS (local) |

## Contracts, data, rollout

- `/api/hubstate` JSON is byte-compatible. `/api/system/health` gains additive counters.
- `metrics.db` gains a root `metrics_layout` value and per-expose child buckets. v1 keys remain.
- v1 and v2 are dual-written until migration completes; after completion new writes are v2-only.
- A v1 archive restores into this build and starts migration. A v2 archive requires this build or a
  later one; an older binary reads v1 only.
- Version bump: **MAJOR** for the persistence format change, even with dual-read and retained v1,
  because post-completion data is not readable by an older binary.
- Rollout: start once; migration runs in the background. Operators see v1 queries until it finishes.
  No manual action is required. Compaction remains offline and layout-agnostic.
- Rollback: previous binary reads v1; post-migration writes are absent. Documented in
  `docs/history.md` and the PR.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, SC-02 | `internal/metrics/storage/metrics_test.go`, `internal/api/routes_test.go`, `internal/ws/websocket_test.go` | `go test -run '^$' -bench . ./internal/metrics/storage ./internal/api ./internal/ws` | PASS (local, 2026-12-07): `BenchmarkStore` 5.96 ms/op, `BenchmarkBufferedStore` 5.1 µs/op, `BenchmarkQueryRange` 1.61 ms/op (98 KB/op, 4 077 allocs), `BenchmarkPrune` 6.78 ms/op, `BenchmarkHubStateHandler` 2.51 ms/op, `BenchmarkBroadcast` 0.61 ms/op (16 sessions). Pre-change v1 comparison in a clean worktree: Store 3.52 ms/op, QueryRange 15.93 ms/op (2.27 MB/op, 54 878 allocs), Prune 5.24 ms/op. Query range is ~9.9× faster with ~23× fewer bytes; buffered enqueue is ~690× faster than the v1 per-report commit. |
| AC-02 | `internal/metrics/domain/maintenance.go`, `internal/systemhealth`, `internal/hub.go` | health collector/storage tests; route test | PASS (local): counters wired through `MaintenanceStatus` -> `StorageStatus`; `TestMaintenanceRecordsPruneOutcome` asserts writes, flushes and pruned readings. |
| AC-03 | `frontend/package.json`, `frontend/vite.config.js` | `npm run build:analyze` | PASS (local, Node 24): `bundle-report.html` generated; largest chunks `index` 458.55 kB (152.80 kB gzip), `GroupDashboard` 250.81 kB, `chart` 208.27 kB. Normal build unchanged. |
| AC-04…AC-09 | `internal/metrics/storage/metrics.go`, `utils/storage`, `store`, `internal/hub.go` | storage buffer tests, shutdown test, purge-with-pending, `-race` | PASS (local): read-your-writes, flush-on-close, purge-drops-pending, async failure counters and `-race` metrics/storage pass. Follow-up: `CloseContext` uses the hook deadline, snapshot flushes pending, overflow is logged and prune clears the tail cache. |
| AC-10…AC-15 | `internal/api/routes.go`, `store/store.go`, `models/devices/device.go`, `internal/mcp/resources` | hub-state fragment/byte-equality tests, store revision tests, config-save deadlock regression, `-race` | PASS (local): fragment bytes equal full marshal; device/config revisions and tombstone invalidation tested; settings-save and TTL/rename/remove/re-add tests pass; prompt settings-save no longer deadlocks; `-race` API/store/MCP pass. The config revision is read before the state load so an in-flight save cannot poison the cache. |
| AC-16…AC-18 | `internal/metrics/storage`, `internal/metrics/domain`, `internal/metrics/query`, `internal/metrics/services` | v2 store/query parity tests, filters/history/empty cases | PASS (local): existing numeric/binary/enum/filter/history/tail-cache/scan-budget suites run on v2; codec round-trip and legacy gob tests pass. Multi-expose queries now scan one transaction and missing requested exposes return an empty result. |
| AC-19…AC-23 | `internal/metrics/storage`, `utils/storage`, `internal/backup` | v1 fixture migration, interrupted/restart, backup/restore, old-layout read | PASS (local): v1 fixture migrates, v1 keys remain, partial-v2 restart is idempotent, backup suite unchanged. Follow-up: migration failure is exposed in health and `Snapshot` flushes pending samples. Unrun: a restore drill on a real archive. |
| AC-22, AC-24 | `metrics` prune, `utils/storage` nested delete | cutoff/chunk/corrupt-key tests | PASS (local): nested delete keeps cutoff and direct v1 keys; corrupt keys are skipped by v2 queries; prune/purge tests pass. Follow-up: both layouts are pruned and `PrunedReadings` counts the authoritative layout once. |
| AC-25 | metrics storage | same-timestamp overwrite test | PASS (by existing behavior): v2 keys are exactly 8 bytes, so a later report at the same nanosecond overwrites the earlier one; no sequence suffix is added. |
| AC-26 | `metrics` benchmarks | v1/v2 benchmark comparison recorded | PASS (local): query range ~9.9× faster and ~23× fewer bytes; prune is ~1.3× slower from visiting per-expose buckets; buffered enqueue is ~690× faster. |
| AC-27…AC-31 | `utils/logger.go`, `utils/logger_test.go`, `docs/setup.md`, `LoggerSettings.vue` | default/env/invalid/local-intersection tests; copy review | PASS (local): default warning, env widening, invalid fallback, local-level intersection and existing logger tests pass; setup/UI copy updated. |
| AC-32…AC-44, SC-05 | `internal/api/routes.go`, `internal/metrics/storage`, `internal/mcp/resources`, `internal/systemhealth`, `utils/storage`, `store`, `main.go` | follow-up regression tests; `go test`, `go vet`, `go build`, affected `-race` | PASS (local, 2026-12-07): config-save/TTL/rename-remove tests, dual-layout prune and logical counter tests, migration-failure health test, snapshot-flush test, multi-expose single-snapshot test, empty-collector error test, prompt invalidation-during-rebuild test, blocked-flusher/write-lock `CloseContext` tests, blocked-write `SnapshotContext` test and concurrent device marshal/rename race test pass. |

Commands: backend `go test ./...`, `go vet ./...`, `go build ./...`,
`go test -race ./internal/metrics/... ./utils/storage/... ./internal/api/... ./store/... ./models/devices/...`;
frontend `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`,
`npm run build:analyze`; browser specs for Settings/Storage/DeviceMetrics/EntityViewDialog.

## Debt, risks, exceptions

- **Rollups deferred** to FEAT-08. Consequence: long-range aggregate queries remain raw-scanned;
  the v2 layout is the prerequisite. Recorded in the spec and improvement plan.
- **v1 rollback is data-lossy after completion**: old binaries do not see post-migration writes.
  Mitigated by retaining v1 and documenting the MAJOR upgrade.
- **Migration restarts from the beginning** after interruption; it is idempotent but can redo work.
  Mitigated by batching and background execution.
- **Async write failures** cannot be returned to the original `Store` caller after acknowledgment;
  they are logged, counted and retried, and overflow drops are logged. The durability window makes
  this unavoidable; clean shutdown flushes.
- **Shutdown commits cannot be cancelled**: `CloseContext` uses a context-aware write lock and
  bounded worker/final-flush waits, and stops starting new flushes after the deadline. A bbolt
  transaction already in flight (or a repository close waiting for one) may finish after the
  deadline; the caller returns the context error and the flush/close continues in the background.
  Batch size and the 5–10 s hook budget keep this practical.
- **Hub-state TTL** remains the backstop for live state changes that do not bump a revision
  (filtered `LastSeen`); the availability broadcast notifies explicitly. Spec 006's non-atomic
  snapshot limitation remains. Reading the config revision before the state load prevents the
  narrower cache-poisoning race.
- **Migration failure** is now visible as health `failed`/`migration_failed`; retry still requires a
  restart. A persisted cursor remains future work.
- **Prune holds `writeMu` across the v1 and v2 passes** so the cutoff cannot race a flush or the
  migrator. A very large first prune can delay writes; batches bound each transaction and the
  cleanup task runs on the configured cadence. Revisit with a per-pass lock only if real data
  shows stalls.
- Unrun: GitHub Actions matrix and a Pi-class benchmark; the full desktop browser suite was run
  locally. CI will be the first matrix run for this branch.
- No exceptions requested; constitutions are proposals and maintainer approval is not claimed.

## Completion

Local checks on 2026-12-07 (Node 24 for frontend):

- `go build ./...`, `go vet ./...`, `go test ./...` pass.
- `go test -race ./internal/metrics/... ./utils/storage/... ./internal/api/... ./store/... ./models/devices/... ./internal/mcp/resources/...` passes.
- Benchmarks recorded above; v1 baseline from a clean `main` worktree.
- Frontend `npm test -- --runInBand` (1 197 tests), `npm run lint` (0 errors), `npm run build`,
  `npm run type-check:e2e`, `npm run build:analyze` pass on Node 24.
- Playwright desktop suite: 231 passed, 9 skipped.
- Unrun: mobile Playwright project, GitHub Actions, Pi-class benchmark, restore drill on a real archive.
- Release bump: 3.0.0 (MAJOR, metrics persistence format).
- Follow-up hardening (AC-32…AC-44) verified with `go test ./...`, `go vet ./...`, `go build ./...`
  and `-race` on the affected packages; frontend assets were unchanged.
