# ADR-001: Metrics storage v2 with dual-read migration

Status: Proposed | Date: 2026-12-07
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: engineering (review pending)
Rules: NH-04, NH-06, BE-04

## Context and options

Metrics storage is keyed per device with a 30-byte RFC3339 timestamp prefix and the expose
name as a suffix; values are gob-encoded. A single-expose query must scan every expose for the
device, payloads carry avoidable key bytes, and values carry gob type overhead.

Options:

1. **Keep v1 and add indexes.** Lower migration risk, but the per-device scan and key/value
   overhead remain; two structures need consistency.
2. **Replace v1 in place.** Simplest read path, but old binaries cannot read the file and an
   interrupted rewrite can lose history. Violates rollback/recovery expectations.
3. **Add per-expose v2 alongside v1, dual-write, migrate, then read v2.** Higher implementation
   cost, but preserves v1 during migration and rollback, allows idempotent recovery, and delivers
   the query/key/value wins after completion.
4. **Store v2 only and convert at startup.** Startup is blocked by the migration and a crash can
   leave a partial rewrite.

## Decision and consequences

Choose **option 3**.

- v2 samples live at `metrics/<device>/<expose>/<8-byte big-endian signed nanos>`.
- Values use an `NH2` magic plus a type tag and compact payload; v1 gob bytes remain valid input
  through a fallback decoder.
- A root `metrics_layout=2` marker means v2 is authoritative. Before the marker, writes are
  dual-written to v1 (gob) and v2 (compact), and queries read v1.
- A background migrator copies direct v1 keys into per-expose v2 buckets in bounded transactions,
  then writes the marker. It is idempotent and restarts from the beginning after interruption. Its
  state is exposed through health; a failure keeps v1 authoritative and is retried on restart.
- Multi-expose queries scan every requested expose sub-bucket in one read transaction, preserving
  v1's single-snapshot view; a missing requested expose is an empty result, a missing device bucket
  remains `ErrBucketNotFound`.
- v1 buckets are retained and pruned alongside v2. An older binary can read pre-migration data but
  not writes made after completion; this is a documented MAJOR-format rollback limitation.
- Backups flush buffered samples before taking the snapshot, so the archive matches accepted
  readings rather than the buffered durability window. The flush honours `SnapshotContext`; the
  default snapshot uses a bounded timeout.
- Shutdown uses a context-aware write lock and bounded worker/final-flush waits. If the deadline
  expires, the caller returns and an in-flight flush or bbolt close continues in the background
  because a transaction already in progress cannot be cancelled.
- Rollups are not part of v2 here. FEAT-08 owns rollup persistence and resolution semantics.
- Verification: v1 fixture migration, query parity across numeric/binary/enum/filters/history,
  prune/purge boundaries, backup/restore and interrupted-restart tests.

Costs: temporary dual-write amplification until migration completes; extra disk while v1 remains;
background work on first start after upgrade; older binaries cannot see post-completion writes.
Reconsideration: add rollups in FEAT-08; add a persisted migration cursor if real databases show
restart cost is material.
