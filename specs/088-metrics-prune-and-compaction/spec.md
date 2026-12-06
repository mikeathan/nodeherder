# Spec: Bounded metrics prune and offline compaction

ID: 088 | Status: Implemented | Owner: engineering | Updated: 2026-12-06
Constitution: 1.0.0 (proposed) | Components: backend, deployment tooling

## Problem, scope, exclusions

Metrics retention deletes old readings in one bbolt write transaction that visits every
key of every device bucket, even though keys are timestamp-prefixed and therefore ordered.
A large first prune on a Raspberry Pi holds the writer lock for the whole pass, and a
failure rolls back every deletion. bbolt files also never shrink: deleting readings frees
pages inside the file but leaves its size unchanged, so a hub that once stored a long
retention window keeps that disk footprint after lowering it.

Current evidence (read 2026-12-06):

- `BoltKeyValueDatabase.Prune` opens one `db.Update`, iterates every key in every bucket
  and calls the predicate for each (`utils/storage/key-value.go:232-261`). Metrics keys
  are `<RFC3339Nano>_<expose>` (`internal/metrics/domain/key_generator.go:30-36`), so the
  bucket cursor is already time-ordered.
- `MetricsRepo.Prune` and `DeleteBefore` both call that single-pass method
  (`internal/metrics/storage/metrics.go:96-152`).
- There is no compaction command, route or manager action anywhere in `backend/` or
  `scripts/manage-stack.sh`.

In scope: early-exit chunked deletion for metrics, an offline compaction command, the
manager action, tests and docs. Out of scope: metrics storage v2 (PERF-06), online
compaction or a Storage-settings button, migrating `spatialhistory` or observation
summaries onto the new storage method, and changing retention defaults.

## Scenarios and acceptance

### US-01 — Prune finishes in bounded write transactions (P1)

Independent verification: `key-value_test.go` and `metrics_test.go` with a tiny chunk size.

- AC-01: Given many readings older than the cutoff and some newer, `DeleteBefore` removes
  exactly the older keys and keeps the cutoff key and newer keys.
- AC-02: Given a chunk size of N, a prune deletes at most N keys per write transaction and
  resumes from the first remaining key; the total deleted count is returned.
- AC-03: Given a bucket whose first remaining key is newer than the cutoff, the prune stops
  immediately instead of scanning that bucket to the end.
- AC-04: Given a delete failure inside a chunk, that chunk rolls back, no partial batch is
  reported as success, and earlier committed chunks stay deleted.
- AC-05: Metrics retention and the explicit purge keep their current time boundary:
  readings strictly older than the cutoff are deleted, readings at the cutoff are kept.
- AC-06: A metrics key shorter than its timestamp prefix or otherwise unqueryable is not
  preserved by the new prune; it is removed when it sorts before the cutoff. The spec
  records this as corruption cleanup rather than measured data loss.

### US-02 — Operators can reclaim file size safely (P1)

Independent verification: Go test on a temp database plus manager tests and dry-run.

- AC-07: Given `nodeherder -compact`, each bbolt database under `DATA_DIR` is compacted
  into a temporary file in the same directory, synced, and atomically renamed over the
  original; the reported after-size is smaller when free pages exist.
- AC-08: Given a database locked by a running server, `-compact` fails with an actionable
  message and leaves every original file unchanged.
- AC-09: Given a failure while copying or syncing, the original database remains readable
  and no partially written temporary file replaces it.
- AC-10: `scripts/manage-stack.sh compact` (backend or all) stops the backend, runs the
  one-shot command, restarts it, and reports the freed bytes; `--dry-run` prints the
  commands without Docker.
- AC-11: `compact` rejects the frontend-only stack before Docker mutation.

## Requirements and success

- FR-01: Storage exposes a cutoff-prefix deletion that stops at the first retained key and
  commits at most a fixed number of deletions per transaction.
- FR-02: Metrics uses it for retention and explicit purge without changing query meaning.
- FR-03: `-compact` compacts every `*.db` below `DATA_DIR` (including nested provider DBs).
- FR-04: `manage-stack.sh compact` orchestrates stop, compact and restart.
- NFR-01: One prune transaction deletes at most 10,000 keys; a prune of 100,000 expired
  keys therefore uses at least 10 commits. No single transaction scans retained history.
- NFR-02: Compaction writes a temporary file of at most the original size and requires
  free space equal to that size before starting.
- SC-01: A test database with 10,000 expired keys and 10 retained keys prunes correctly
  with chunk size 1,000, and its file size drops after compaction.

## Entities and external interfaces

- `KeyValueDatabase` gains `DeleteBefore(cutoff []byte, chunkSize int) (int, error)`.
  `cutoff` is a lexicographic key prefix, so keys with the cutoff timestamp remain.
- `nodeherder -compact` is an offline one-shot mode. It mutates files below `DATA_DIR`
  only; it does not start HTTP, MQTT or background workers.
- `manage-stack.sh compact` is additive; existing actions and flags are unchanged.

Compatibility: no storage format change. Rollback is the previous binary; compacted files
are ordinary bbolt databases readable by older releases.

## Questions and assumptions

- Q1 — Chunk size. Resolution: 10,000 deletions per transaction. It bounds lock time while
  keeping transaction overhead low on SD cards; tests use a smaller size directly.
- Q2 — Corrupt keys. Resolution: treat keys that sort before the cutoff as expired and
  delete them. They cannot be queried by timestamp anyway; retaining them leaks space.
- Q3 — Why offline compaction. Resolution: swapping a database file under live readers
  requires every repository to share a lifecycle lock; stopping the backend is simpler,
  auditable and consistent for all seven databases. Online compaction is deferred.
