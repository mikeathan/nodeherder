# ADR-001: Persisted history rollups and automatic resolution

Status: Proposed | Date: 2026-12-07
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering (review pending) | Rules: NH-01, NH-04, NH-06, BE-03, BE-04, FE-02, FE-03

## Context and options

A 31-day history query currently scans every raw sample for the selected exposes
(`backend/internal/metrics/storage/metrics.go:829-861`) and stops at 10 001 points
(`backend/internal/metrics/domain/history.go:52-63`). Raw retention is finite and the browser
already marks truncated series as partial. Two aggregate layers are requested by FEAT-08:
1-minute and 1-hour numeric buckets with min/max/mean.

Options considered:

1. **Aggregate at read time.** Reuse the raw scan and fold samples into time buckets. No storage
   or migration, but it keeps the scan cost and cannot make a 30-day query cheap. Rejected.
2. **Write-time merge on every flush.** Maintain the open minute/hour bucket in the existing
   buffered flush. It needs read-modify-write support in `WriteBatch`, duplicates work on crash
   recovery, and adds per-flush writes. Rejected for cost and recovery complexity.
3. **Background resampler over completed raw windows (chosen).** A repository-owned worker reads
   each completed window once, writes idempotent rollups, and persists a backfill cursor. Forward
   generation and historical backfill share one code path; a crash simply recomputes the window.
4. **New root bucket / third bucket level for rollups.** Cleanest logically, but the
   `KeyValueDatabase` abstraction and `WriteBatch` expose exactly two levels, and prune/migration
   iterate nested buckets. Changing all of that widens the blast radius.
5. **On-the-fly downsampling with no persistence.** Keeps partial semantics and does not reduce
   DB scan cost. Rejected.

## Decision and consequences

- Rollups live in reserved nested buckets under the existing device bucket, named with a control
  prefix and resolution, e.g. `\x00r1m\x00<expose>` and `\x00r1h\x00<expose>`. Raw expose buckets
  are untouched, so v2 raw queries, migration and old readers keep working. Query and prune code
  must skip reserved names when enumerating or counting raw exposes; a shared
  `IsRollupBucket`/`RollupBucketName` helper owns that rule.
- Rollup values use a versioned compact binary codec (magic/version, count, sum, min, max, last).
  Mean is derived, never stored as a sample. Bucket keys are 8-byte epoch-aligned starts using the
  existing `encodeTimestamp` ordering.
- Bucket boundaries are UTC epoch multiples of 60 s/3 600 s. Hub-zone calendar bucketing remains a
  display concern in `frontend/src/domain/history/*`.
- A background worker owned by `MetricsRepo` generates completed windows with a one-window lag,
  uses the repository clock, is context-bound and joins on close. Hourly rollups fold minute
  rollups. Catch-up/backfill runs in bounded hourly windows from the raw retention start,
  persists a root watermark (`metrics_rollups_through`) after each window and resumes from it
  after restart; a crash between the window write and the watermark write repeats the window,
  which is idempotent.
- `QueryHistory` selects resolution from the range (raw ≤ 6 h, 1 m ≤ 48 h, 1 h otherwise) unless
  the request overrides it. Missing/disabled rollups fall back to raw and report the actual
  resolution; an absent bucket is a gap, never zero.
- Rollups expire with raw retention via bounded nested deletes; each resolution uses a
  bucket-aligned cutoff so the bucket containing the cutoff is retained if it still overlaps
  raw samples. Prune counts exclude reserved buckets so `PrunedReadings` still means logical raw
  readings.
- API changes are additive (optional request `resolution`; response `resolution`, `min`, `max`,
  `last`, `count`), so the release is MINOR. Old clients omit `resolution` and keep today's raw
  behaviour.
- Rollback: run the previous binary. It reads raw v2 normally and ignores reserved buckets for
  reads; its prune may count or delete reserved rows as nested data (cosmetic counter drift, no raw
  loss). A restored archive from a newer version keeps the reserved buckets unread, not corrupt.

Costs: extra nested buckets and roughly one write per device-expose per minute plus one per hour;
backfill reads retained raw once; query code gains a resolution branch. Verification: oracle
parity tests, boundary/gap fixtures, crash-resume tests, prune/backup tests, benchmarks against the
spec-094 baseline, and frontend history suites.

Reconsideration: add binary/enum state rollups, a UI resolution picker, persisted per-device
backfill cursors, or a third bucket level if the reserved-prefix convention becomes error-prone.

## Supersession

None. Supersedes no earlier decision; it extends the storage v2 ADR
([spec 094 ADR-001](../094-performance-foundation/adr-001-metrics-storage-v2.md)), which explicitly
left rollups to FEAT-08.
