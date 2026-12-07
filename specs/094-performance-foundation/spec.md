# Spec: Performance foundation — baselines, batched metrics, hub-state snapshots and storage v2

ID: 094 | Status: Implemented (local checks; GitHub Actions and mobile browser project unrun) | Owner: engineering | Updated: 2026-12-07
Constitution: 1.0.0 (proposed) | Components: backend, frontend, deployment tooling

## Problem, scope, exclusions

The 2026-12 performance review records four structural costs and one logging policy gap:

- Metrics writes perform one bbolt write transaction (and fsync) per device report
  (`backend/internal/metrics/storage/metrics.go:64-83`, `backend/utils/storage/key-value.go:142-164`).
- `/api/hubstate` invalidates the whole snapshot on every device write and re-marshals every
  device (`backend/internal/api/routes.go:481-556`, `backend/store/store.go:104-114`).
- Metrics keys are `<device bucket>/<RFC3339Nano>_<expose>` with gob values, so a single-expose
  query scans every expose in the range and every key carries a 30-byte timestamp string
  (`backend/internal/metrics/domain/key_generator.go`, `backend/internal/metrics/storage/metrics.go`).
- The remote log stream defaults to every level (`backend/utils/logger.go:198-227`), while the
  improvement plan records a follow-up configurable policy (`docs/improvement-plans/03-performance.md:98-100`).

There are no baselines for the affected paths (`BenchmarkStore`, `BenchmarkQueryRange`,
`BenchmarkPrune`, `BenchmarkHubStateHandler`, `BenchmarkBroadcast`) and no bundle report script.

This spec implements improvement-plan workstreams **PERF-00, PERF-02, PERF-04, PERF-06** and the
remaining **PERF-08 level policy** in one branch, as requested. The work is staged internally so
each behavior can be verified before the next depends on it.

Out of scope:

- Rollup persistence and rollup-based query resolution. The performance plan's PERF-06 design lists
  rollups, but long-range rollup semantics are the FEAT-08 feature (`docs/improvement-plans/09-features.md:71-72`),
  which already depends on PERF-06. This spec delivers the per-expose storage prerequisite and
  leaves rollup aggregation to FEAT-08.
- Changing device update semantics, debounce, observation filtering, automation inputs or command
  confirmation (`NH-02`, `BE-02`, spec 068).
- New HTTP/WS/MQTT/MCP request or response shapes. `/api/hubstate`, metrics query/history, MCP and
  backup contracts stay byte-compatible except for additive health counters.
- Online compaction or concurrent file swaps.
- Rebuilding v1 data into compact values; migrated values remain readable gob until rewritten.

## Scenarios and acceptance

### US-01 — Measure the affected paths (priority P2)

Independent verification: `go test -bench` and the authenticated system-health route.

- AC-01: Given the backend test suite, when `go test -run '^$' -bench . ./internal/metrics/storage ./internal/api ./internal/ws`
  runs, then `BenchmarkStore`, `BenchmarkQueryRange`, `BenchmarkPrune`, `BenchmarkHubStateHandler`
  and `BenchmarkBroadcast` execute and report allocations and bytes/op.
- AC-02: Given the authenticated system-health snapshot, when metrics writes, flushes, queries or
  prunes occur, then the snapshot exposes process-lifetime counters without device names, values,
  paths or raw storage errors.
- AC-03: Given `frontend`, when `npm run build:analyze` runs, then it writes an opt-in bundle report
  and does not change the normal `npm run build` output.

### US-02 — Batched metric writes with a bounded durability window (priority P1)

Independent verification: metrics storage tests, shutdown test and `-race`.

- AC-04: Given concurrent metric reports for multiple devices, when they are stored, then they are
  committed in bounded coalesced transactions and the configured fsync reduction target is measured
  against the PERF-00 baseline.
- AC-05: Given a report is accepted, when a query runs before the next flush, then the report is
  visible immediately (read-your-writes) through the tail cache.
- AC-06: Given the process shuts down cleanly, when the store closes, then pending samples are
  flushed within a bounded timeout before the database closes.
- AC-07: Given an asynchronous flush fails, then the failure is logged and exposed as a bounded
  health counter; a queued sample is not silently reported as committed to the caller.
- AC-08: Given an explicit purge or retention prune runs while samples are pending, then the flush
  cannot resurrect readings older than the cutoff.
- AC-09: Given a crash or power loss, then at most the configured flush interval of accepted samples
  is lost; the database remains readable.

### US-03 — Per-device hub-state snapshots (priority P2)

Independent verification: `internal/api` and `store` tests, `-race`, and the PERF-00 benchmark.

- AC-10: Given two unchanged requests, when `/api/hubstate` is served, then the first builds the
  snapshot and the second serves cached bytes.
- AC-11: Given one device is written while the snapshot is cached, when the next request runs, then
  only that device is re-marshalled; the response is byte-identical to a full `json.Marshal` of the
  same state.
- AC-12: Given a settings save, when the next request runs, then only the config fragment is
  re-marshalled and the new value is visible.
- AC-13: Given a device rename, removal, re-add, availability change or TTL expiry, then the
  snapshot reflects the change and device order remains friendly-name order.
- AC-14: Given a write lands while a refresh is loading, then the next request reloads rather than
  serving stale bytes (preserves spec 075 AC-18).
- AC-15: Given concurrent requests and device writes, when the race detector runs, then no data
  race is reported on the device/config fragments.

### US-04 — Metrics storage v2 with migration and rollback (priority P1)

Independent verification: storage tests, migration fixture, backup/restore tests and `-race`.

- AC-16: Given a numeric, binary or enum reading, when it is stored in v2, then the value is
  encoded compactly and the key is an 8-byte big-endian timestamp under
  `metrics/<device>/<expose>/`.
- AC-17: Given a v2 reading range, when a single-expose query runs, then it scans only that expose's
  bucket and returns the same values, ordering and inclusive boundaries as v1.
- AC-18: Given filters, limits, `last_event`, history raw samples, empty results and missing
  buckets, then query meaning is unchanged from v1.
- AC-19: Given a v1 `metrics.db`, when the hub starts, then a background, idempotent migration copies
  readings to v2 while new writes are dual-written; queries serve v1 until migration completes and
  v2 afterwards.
- AC-20: Given migration is interrupted and restarted, then it completes without duplicating or
  losing readings and without blocking startup or queries indefinitely.
- AC-21: Given an old binary starts after v2 completed, then it can still read the retained v1
  readings; readings written after completion exist only in v2 and are documented as unreachable by
  the old binary.
- AC-22: Given retention or explicit purge runs, then readings strictly older than the cutoff are
  removed from both layouts and readings at the cutoff remain.
- AC-23: Given a backup or restore, then both layouts and the layout marker are preserved; restoring
  a v1-only archive into this build starts migration.
- AC-24: Given a short/corrupt key or an unknown value, then one bad entry does not abort a query or
  prune, and a corrupt key before the cutoff is removed.
- AC-25: Given same-timestamp reports for one expose, then the later report wins exactly as before.
- AC-26: Given the v2 benchmark, then single-expose query rows/bytes and prune time are recorded
  against the v1 baseline.

### US-05 — Log stream level policy (priority P2)

Independent verification: `utils` logger tests and docs.

- AC-27: Given no `LOG_STREAM_LEVEL`, when the remote logger is enabled, then warning and more
  severe entries stream by default; this supersedes spec 075 AC-31's all-level default.
- AC-28: Given `LOG_STREAM_LEVEL=debug`, then debug and more severe entries stream, subject to the
  local logger's own level.
- AC-29: Given an invalid `LOG_STREAM_LEVEL`, then the hub logs one bounded warning and falls back
  to warning.
- AC-30: Given the local hub level is `info`, then the remote stream still never includes debug,
  because the local level filters before hooks fire.
- AC-31: Given the settings UI, then the "minimum level" control remains the hub's local log level
  and the help text does not claim the browser stream ignores the warning floor.

### US-06 — Follow-up hardening (priority P1)

Independent verification: the affected backend suites plus `-race`; no breaking wire changes
(the health snapshot gains additive migration fields).

- AC-32: Given a settings save that completes between the hub-state state load and fragment assembly, when the next request runs, then the saved value is served; a stale config snapshot is never cached under the new revision.
- AC-33: Given a shutdown deadline, when the metrics migration or flusher is still working, then `CloseContext` uses the hook context, stops starting new flushes after the deadline and does not join the migration unbounded. A bbolt commit already in flight may finish.
- AC-34: Given buffered samples, when a backup snapshot is taken, then queued samples are flushed first and the archive includes them.
- AC-35: Given a background migration, when it fails or is cancelled, then the health snapshot reports `pending`/`complete`/`failed`/`canceled` with a bounded error category; `failed` degrades storage status and v1 remains authoritative.
- AC-36: Given both layouts contain a reading, when prune or purge removes it, then `PrunedReadings` counts one logical reading: v2 after migration, v1 while v1 is authoritative.
- AC-37: Given a multi-expose query, when it runs, then all expose buckets are scanned in one read transaction, a missing requested expose yields an empty result and a missing device bucket still returns `ErrBucketNotFound`.
- AC-38: Given a prune or purge, then the in-memory tail cache is cleared so removed readings cannot be served.
- AC-39: Given the pending buffer overflows after a failed flush, then the dropped oldest samples are reported in the log.
- AC-40: Given a blocked flusher, write lock or final flush, when `CloseContext` reaches its deadline, then it returns the context error without waiting; an in-flight flush or bbolt close continues in the background if necessary.
- AC-41: Given a blocked metrics writer, when `SnapshotContext` reaches its deadline, then it returns an error; an in-flight flush may finish in the background, and the default `Snapshot` uses the same bounded wait.
- AC-42: Given a dirty notification during a prompt rebuild, then the cache remains stale and the next read rebuilds from the newer state.
- AC-43: Given server registration fails after store creation, then store-owned resources are closed on the error path.
- AC-44: Given an empty collector set, then an existing device returns an empty result and an unknown device still returns `ErrBucketNotFound`.

## Requirements and success

- FR-01: Add benchmarks for metrics store/query/prune, hub-state rendering and broadcast fan-out;
  expose metrics write/flush/query/prune counters through the authenticated health snapshot.
  Acceptance: AC-01, AC-02.
- FR-02: Add an opt-in frontend bundle analyzer. Acceptance: AC-03.
- FR-03: Buffer accepted metrics writes and flush them in bounded coalesced transactions, with
  read-your-writes through the tail cache, clean-shutdown flush and observable failures.
  Acceptance: AC-04…AC-09.
- FR-04: Cache hub-state device fragments and config separately, invalidated by per-device and
  config revisions, preserving the existing generation fence and TTL. Acceptance: AC-10…AC-15.
- FR-05: Write metrics v2 to per-expose buckets with binary timestamp keys and compact tagged
  values; keep v1 readable during migration and rollback. Acceptance: AC-16…AC-26.
- FR-06: Migrate v1 data in the background, idempotently, with dual-writes until completion.
  Acceptance: AC-19…AC-23.
- FR-07: Prune and purge both layouts with the existing strict cutoff. Acceptance: AC-22, AC-24.
- FR-08: Apply the remote log stream policy with warning as the default, an environment override
  and the local-level intersection. Acceptance: AC-27…AC-31.
- FR-09: Harden the delivered foundation: fence the config fragment by reading its revision before
  the state load, bound shutdown with the hook context, flush before backup snapshots, expose the
  migration state, count logical pruned readings, scan multi-expose queries in one transaction,
  clear the tail cache after prune/purge and log buffer overflow. Follow-up review fixes bound
  worker joins/lock acquisition and snapshot flushes, fence prompt invalidations during rebuild,
  close the store on registration failure and preserve empty-collector error semantics.
  Acceptance: AC-32…AC-44.
- NFR-01: Buffered writes lose at most the configured flush interval (default 1 second) of accepted
  samples on an unclean shutdown; clean shutdown flushes.
- NFR-02: At 50 synthetic reporting devices, the measured fsync rate is at least 10× lower than the
  PERF-00 baseline under the same load.
- NFR-03: `/api/hubstate` p95 under synthetic load is at least 5× faster than the PERF-00 baseline.
- NFR-04: A single-expose v2 query scans no other expose bucket; the recorded bytes/rows are lower
  than the equivalent v1 query.
- NFR-05: Migration and flush goroutines are bounded, owned and cancellable. Normal shutdown
  joins them within the hook context; if the deadline expires, `CloseContext` returns and the
  bbolt close may finish in the background because an in-flight transaction cannot be cancelled.
  They never hold the config-cache lock or a device lock.
- NFR-06: No household values, device names, storage paths or secrets enter health counters, logs or
  the frontend bundle.
- SC-01: Existing backend suites, race checks on affected packages, frontend Jest/lint/build and the
  affected Playwright specs pass; benchmark and bundle results are recorded in the plan.

## Entities and external interfaces

- `KeyValueDatabase` gains batched entry writes, nested per-expose multi-bucket reads, nested
  delete and bucket enumeration for migration. Existing one-level methods remain for other
  repositories.
- `MetricsRepo` gains a layout marker (`metrics_layout=2`), a background migrator, a bounded write
  buffer, migration state/counters and a context-bounded close. `domain.Repository` keeps its
  existing method signatures; `Snapshot` uses a bounded flush and `SnapshotContext` accepts a
  caller deadline.
- `/api/system/health` gains additive metrics counters and migration state. No existing field changes.
- `/api/hubstate` JSON shape is unchanged; the handler uses optional store revision interfaces and
  falls back to the current full snapshot for test doubles. The config revision is captured before
  the state load so an in-flight save cannot poison the fragment cache.
- `LoggerConfig` is unchanged. `LOG_STREAM_LEVEL` remains the environment override.
- v1 layout remains readable and retained for rollback; new writes after completion are v2-only.
- Backup archives include the same `metrics.db`; the layout marker travels with it.

## Questions and assumptions

- Q1 — Rollups. Resolution: deferred to FEAT-08; PERF-06 here delivers per-expose storage, compact
  values, migration and dual-read. Consequence: long-range aggregate queries remain raw-scanned
  until FEAT-08; recorded as plan debt.
- Q2 — Flush durability. Resolution: default 1 second, bounded and documented; clean shutdown
  flushes. Consequence: a power cut can lose up to one flush interval.
- Q3 — v1 rollback. Resolution: keep v1 buckets and prune them alongside v2; the old binary reads
  pre-migration data but not post-completion writes. Documented as a MAJOR-format limitation.
- Q4 — Log default. Resolution: warning floor by default, environment override, local level always
  intersects. Supersedes spec 075 AC-31's default, not its env-filter behavior.
- Assumption: no real household devices are used for tests; all synthetic.

## Success criteria

- SC-02: Benchmark results are recorded for v1 and v2 on the same machine, with commands.
- SC-03: Migration fixture tests prove a v1 file opens, migrates, queries and prunes correctly.
- SC-04: The PR reports the chosen version bump (MAJOR for the persistence format) and all unrun
  checks.
- SC-05: Follow-up hardening (FR-09) is verified by the affected backend suites and `-race`; the
  hub-state config fence, bounded close/snapshot, prompt invalidation fence, migration health,
  logical prune count, single-snapshot multi-expose query and tail invalidation have regression
  tests.
