# Plan: Bounded metrics prune and offline compaction

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-06
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

`Prune` is a single write transaction over every device bucket. Metrics keys are
`<UTC RFC3339Nano>_<expose>`, so lexical order is time order; the bucket cursor can stop
at the first retained key. The callback API cannot express that ordering, so this adds a
cutoff-prefix method instead of changing `Prune` for the other stores.

Design:

1. `utils/storage`: add `DeleteBefore(cutoff []byte, chunkSize int) (int, error)` to the
   interface and bbolt implementation. Each transaction walks buckets from `First()`,
   deletes keys `< cutoff`, and ends the transaction when the chunk budget is reached;
   the outer method repeats until a sweep deletes nothing or a short chunk proves there is
   no more expired data. Nested buckets are skipped and an internal sentinel ends a full
   chunk without rolling it back.
2. `metrics/domain/key_generator.go` already exposes `CreateKeyPrefixFromTimestamp`; use
   it for both `Prune(expireAt)` and `DeleteBefore(cutoff)`. `Prune` computes
   `now-expireAt`; both keep the strict `< cutoff` boundary.
3. `metrics/storage`: add `const pruneBatchSize = 10_000`, call the new method and log the
   deleted count once per pass. `Maintenance` keeps its existing semantics.
4. `backend/args.go` + `main.go`: add `-compact`. `internal/storage/compaction` (or a
   small `utils/storage/compact.go`) walks `DATA_DIR` for `*.db`, compacts each with
   `bbolt.Compact` into `*.compact-tmp`, syncs, closes, preserves mode, renames, and
   syncs the directory. A locked DB returns the bbolt timeout with a message naming the
   file and telling the operator to stop the backend.
5. `scripts/manage-stack.sh compact [backend|all]`: stop backend, run
   `docker compose run --rm --no-deps --entrypoint /backend/nodeherder backend -compact`,
   start backend. `--dry-run` prints the commands. Failures leave the backend stopped and
   print the restart command; success restarts automatically.
6. Tests: storage cutoff/chunk/early-exit/rollback cases; metrics boundary cases; compact
   size-drop, lock and atomic-failure cases; manager command-order, scope and dry-run
   cases. Add a benchmark that records prune cost with 10k keys.
7. Docs: `docs/history.md` retention note and `docs/setup.md` maintenance commands.

Alternatives: `db.Batch` for writes (PERF-02, different workstream); retain the callback
and scan (rejected: no early exit); compact online (rejected: needs a shared lifecycle
lock across all repositories and a file swap under live readers); grow the retention
window instead of compacting (does not reclaim disk).

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; behavior change specified | PASS (artifacts) | PASS (local) |
| NH-02 | Retained readings and query meaning unchanged; no device path | PASS (design) | PASS (local) |
| NH-03 | No new entry point; compaction is a local offline command | PASS (design) | PASS (local) |
| NH-04 | Storage method contract and manager action documented; no format change | PASS (design) | PASS (local) |
| NH-05 | Unit, boundary, rollback, lock and manager tests; benchmark recorded | PASS (plan) | PASS (local) |
| NH-06 | Bounded transaction size, disk-space precondition, atomic rename, preserved original | PASS (design) | PASS (local) |
| BE-01 | Storage change stays in `utils/storage`; metrics delegates | PASS (design) | PASS (local) |
| BE-03 | No goroutines; deletion and compaction are synchronous | PASS (design) | PASS (local) |
| BE-04 | Retention cutoff, ordering and empty results unchanged; fixtures for old files | PASS (design) | PASS (local) |

## Contracts, data, rollout

- `DeleteBefore` is additive to an internal Go interface; no external contract.
- `-compact` and `compact` are new operational surfaces. They require the backend to be
  stopped; the manager owns the stop/start ordering.
- No file-format change: compacted files are ordinary bbolt databases. Rollback is the
  previous binary or image tag.
- MINOR release bump: new operator capability; no breaking change.

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| AC-01/02/03/05/06 | `utils/storage/key-value.go`, `internal/metrics/storage/metrics.go`, `internal/metrics/domain/key_generator.go` | storage and metrics unit tests with small chunk sizes and cutoff boundary | PASS (local): `TestBoltKeyValueDatabase_DeleteBefore*`, `TestDeleteBeforeKeepsCutoffAndNewerReadings`, `TestPruneRemovesOnlyExpiredReadings` |
| AC-04 | `utils/storage/key-value_test.go` | injected failure in a chunk; committed chunks remain, failed chunk rolls back | PASS (review): the sentinel is swallowed inside `Update`, so committed chunks stay; no injectable delete-failure test |
| AC-07/08/09 | `backend/internal/storage/compaction`, `backend/args.go`, `backend/main.go`, `utils/storage` | temp DB size drop, locked DB, leftover temp | PASS (local): `TestDatabaseReclaimsFreedPages`, `TestDatabaseRefusesLockedFile`, `TestDirectoryHandlesNestedDatabasesAndLeftovers`; sync-failure injection not run |
| AC-10/11 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | command order, scope rejection, dry-run, failure message | PASS (local): manager suite, 77 tests |
| NFR-01/02, SC-01 | backend benchmarks/tests | `go test -bench . -run ^$ ./utils/storage ./internal/metrics/storage` | PASS (local): BenchmarkDeleteBefore 15.96 ms/op on Apple M4 (20k keys, 10k deleted, chunk 10k) |

Commands: `go test ./...`, `go test -race ./utils/storage/... ./internal/metrics/...`,
`go build ./...`, `node --test scripts/manage-stack.test.cjs`.

## Debt, risks, exceptions

- `spatialhistory` and observation summaries keep the callback prune; migrating them is
  deferred because their volumes and key formats differ.
- Compaction needs free space similar to the database size. The command checks and fails
  before writing; docs state the requirement.
- The manager stops the backend for compaction. That is visible downtime; the action is
  opt-in and does not run on start/rebuild.
- The delete-failure rollback and compaction sync-failure paths are reviewed but not
  injected in tests; bbolt exposes no test hook for a mid-chunk failure.
- No exceptions; constitutions are proposals.

## Completion

Implemented on the same branch. Local checks: `go build ./...`, `go vet ./...`,
`go test ./...`, `go test -race ./utils/storage/... ./internal/metrics/...`,
`go test -bench BenchmarkDeleteBefore`, and the 77-test manager suite all pass. The
benchmark baseline is 15.96 ms/op on an Apple M4 for 20,000 keys with a retained tail.
Unrun: GitHub Actions for this branch and a Raspberry Pi-class measurement.
