# Spec: Long-range history rollups

ID: 095 | Status: Implemented (local checks pass; maintainer review pending) | Owner: engineering | Updated: 2026-12-07
Constitution: 1.0.0 (proposed) | Components: backend, frontend

Implements improvement-plan feature **FEAT-08** (`docs/improvement-plans/09-features.md:26,71-72`),
the rollup work deferred by PERF-06 in [spec 094](../094-performance-foundation/spec.md).

## Problem, scope, exclusions

Long history is capped and becomes incomplete. `QueryHistory` requires an explicit range of at
most 31 days and scans every raw sample per expose
(`backend/internal/metrics/services/history.go:14-43`). Per-expose storage v2 scans raw keys in
one snapshot (`backend/internal/metrics/storage/metrics.go:829-861`), and the result stops at
`HistoryResult.Limit` (10 001 points) with `partial: true`
(`backend/internal/metrics/domain/history.go:52-63`; UI notice in
`frontend/src/components/chart/history/HistoryView.vue:37-42`). A 30-day chart therefore either
returns a partial series or forces the user to narrow the period.

The storage now has compact per-expose raw buckets ([spec 094](../094-performance-foundation/spec.md)),
so a persisted aggregate layer can answer long ranges with a bounded number of points without
changing device state or raw retention.

Scope:

- Persist **1-minute and 1-hour numeric rollups** (count, sum, min, max, last) per device/expose,
  generated in the background from accepted raw samples, with a resumable backfill for data that
  already exists.
- Choose the finest resolution that bounds the response for the requested range, and let the
  request override it explicitly.
- Add resolution and aggregate fields additively to the existing history response
  (`/api/metrics/query` with `history: true`).
- Render numeric history from rollups with a min/max band and mean line, label aggregated data
  clearly, and keep missing buckets as gaps (NH-06).
- Update statistics/CSV aggregation so count-weighted means and true min/max survive rollup
  points.
- Expose rollup state (disabled/backfilling/ready/failed, backfilled-through time, failures) in
  the existing additive maintenance/health payload.

Exclusions:

- Binary and enum rollups. Their history stays raw (`resolution: "raw"`); state charts are not
  silently converted to numeric buckets. A follow-up may add state-duration rollups.
- Extending retention beyond the raw metrics retention cutoff. Rollups expire at the same cutoff,
  so no history is kept longer than raw readings.
- Changing raw storage v2, the v2 migration, prune chunking, or the history maximum range.
- Changing device update/debounce/automation semantics (NH-02, BE-02, spec 068).
- MCP intent aggregation. MCP device metrics use the aggregate query path, not `QueryHistory`,
  and are unchanged.
- A UI resolution picker. The UI uses `auto`; an explicit request field exists for
  API/MCP/browser follow-ups and tests.

Assumptions to validate during review:

- A 6-hour raw window is an acceptable detail floor before switching to 1-minute buckets; the
  thresholds are policy, not a safety boundary (Q1).
- Numeric-only rollups deliver the FEAT-08 value; binary/enum long-range charts may remain
  partial until a later change (Q2).
- Backfilling the retained raw window on first deploy is affordable in bounded hourly chunks
  (Q3). If it is not, forward-only generation with raw fallback is a smaller fallback scope.

## Scenarios and acceptance

### US-01 — Read a long numeric range completely (priority P1)

Independent verification: metrics storage/query-service tests with a raw oracle; history API
tests; device history e2e.

- AC-01: Given a numeric expose with rollups ready, when a 30-day history query runs, then the
  series uses 1-hour resolution, contains at most 1 000 points, and `partial` is false when the
  covered window is complete.
- AC-02: Given a 24-hour query, when rollups are ready, then the series uses 1-minute resolution;
  given a 4-hour query, it uses raw samples.
- AC-03: Given any range, when `resolution` is `auto`, then the backend selects raw for ≤ 6 h,
  1-minute for > 6 h and ≤ 48 h, and 1-hour for > 48 h; an omitted field keeps raw for older
  clients.
- AC-04: Given an explicit `resolution` of `raw`, `1m` or `1h`, when the request is valid, then the
  response reports exactly that resolution; an unknown value is rejected with 400.
- AC-05: Given a requested resolution whose rollup buckets are not available (backfill incomplete
  or rollup disabled), when the query runs, then the backend falls back to raw for that series,
  reports `resolution: "raw"`, and never returns fabricated points or silent zeros.

### US-02 — Preserve meaning at aggregate boundaries (priority P1)

Independent verification: codec/aggregator unit tests, boundary fixtures, migrated fixture tests.

- AC-06: Given raw samples in a minute, when its rollup is generated, then count, min, max, last
  and sum match the raw oracle exactly; mean is `sum/count` and is not stored as a fabricated
  sample.
- AC-07: Given no samples in a bucket, when history is read, then the bucket is omitted (a gap),
  not emitted as zero; sparse ranges stay sparse.
- AC-08: Given a query edge inside a bucket, when the bucket overlaps the range, then the bucket is
  included and its reported timestamp is the bucket start; clients accept one bucket-width
  overshoot at each edge instead of clipping aggregated data, and the newest incomplete bucket is
  omitted rather than fabricated.
- AC-09: Given 1-hour rollups, when they are generated, then they aggregate the complete set of
  matching 1-minute rollups (or raw only during backfill) and are idempotent; recomputing a
  window produces the same value.
- AC-10: Given a process crash or restart during rollup generation, when it resumes, then already
  committed buckets are not double-counted and missing buckets are recomputed from raw.
- AC-11: Given retention prune or explicit purge, when it removes raw readings before the
  cutoff, then rollups before the cutoff are removed too (the bucket overlapping the cutoff is
  retained because it can still contain retained samples), the `PrunedReadings` count still
  counts logical raw readings once, and no rollup references a pruned-only window.
- AC-21: Given retention removed rollups before the requested `from`, when a long query runs, then the series is marked partial so the UI can show the covered window.
- AC-22: Given an explicit purge cutoff inside a bucket, when it completes, then that rollup bucket and all older buckets are removed, even though retention pruning would retain the boundary bucket.
- AC-12: Given a backup/restore, when the archive is restored, then rollups and the backfill
  marker are included and long-range history is immediately available.

### US-03 — Keep the rollup layer observable (priority P2)

Independent verification: maintenance/health tests; failure injection.

- AC-13: Given the feature is active, when system health is read, then rollup state is one of
  `backfilling`, `ready` or `failed`, with the backfilled-through timestamp, and failures are a
  bounded counter/category without device names or values.
- AC-14: Given a rollup write fails, when history is queried, then the failure is counted and
  logged, and the query falls back to raw rather than claiming completeness.
- AC-15: Given shutdown, when the repository closes, then the rollup worker stops within the
  repository shutdown budget and does not block the database close indefinitely.

### US-04 — Show aggregated history honestly (priority P2)

Independent verification: frontend unit tests; desktop and mobile Playwright history/entity specs.

- AC-16: Given an aggregated numeric series, when the chart renders, then it shows a mean line
  with a min/max band and a visible label such as "1-hour buckets", not raw-sample wording.
- AC-17: Given an aggregated series, when a bucket has no reported samples, then the chart and
  sample table show a gap, not zero; a single-bucket series is still labelled as aggregated.
- AC-18: Given statistics or CSV export over aggregated points, when the mean/min/max/count is
  computed, then it uses count-weighted means and true extrema, not the mean of bucket means.
- AC-19: Given the history view on desktop and mobile, when the chart is focused, then the
  aggregated label and band are exposed in the accessible name/status text, keyboard controls
  still work, and colour is not the only indicator (FE-04).
- AC-20: Given a client that omits `resolution` or a stored raw-only response, when it decodes
  history, then raw point shape and values are unchanged and unknown additive fields are ignored.

## Requirements and success

- FR-01: MUST persist per-device, per-expose 1-minute and 1-hour numeric rollups derived only from
  accepted raw samples; acceptance: AC-01, AC-06, AC-09.
- FR-02: MUST backfill retained raw history idempotently with persisted progress and bounded
  batches; acceptance: AC-05, AC-10, AC-13.
- FR-03: MUST select resolution automatically and support an explicit validated override;
  acceptance: AC-02…AC-05.
- FR-04: MUST return bucket start, mean as `value`, and additive `min`, `max`, `last`, `count`;
  raw points keep their current shape; acceptance: AC-06, AC-08.
- FR-05: MUST omit empty buckets and preserve partial/fallback signalling; acceptance: AC-05,
  AC-07, AC-14.
- FR-06: MUST prune rollups with raw retention and keep prune counters meaningful; acceptance:
  AC-11.
- FR-07: MUST expose rollup state and failures through the existing additive health payload;
  acceptance: AC-13…AC-15.
- FR-08: MUST render and label aggregated numeric history and aggregate statistics/export
  correctly; acceptance: AC-16…AC-19.
- FR-09: MUST keep old readers working: raw v2 keys and the history response stay readable, and
  clients that omit `resolution` see today's behaviour; acceptance: AC-05, AC-08, AC-20.

- NFR-01: A 30-day numeric history query over a synthetic fixture MUST scan at most 1/10 of the
  raw keys and return ≤ 1 000 points (measured against the spec-094 `BenchmarkQueryRange`
  baseline), with `resolution: "1h"`.
- NFR-02: Rollup generation MUST add at most two write transactions per device-expose per minute
  (1-minute plus the hourly merge) and MUST NOT run per raw sample.
- NFR-03: Rollup storage overhead for 31 days MUST be bounded by the bucket count: ≤ 44 640
  minute rows and ≤ 744 hour rows per expose.
- NFR-04: Backfill MUST process bounded work per tick (at most one hour of raw range per
  device-expose per iteration) and expose progress; it must be interruptible within the
  repository shutdown budget.
- NFR-05: All rollup arithmetic MUST be deterministic for the same raw input and flags; no
  floating-point drift across recomputation beyond normal float64 equality in tests.

- SC-01: A 30-day chart no longer shows "Partial history" for a continuously reporting device, and
  the response point count is under 1 000 (AC-01).
- SC-02: Aggregate values for every bucket match a raw-oracle computation in tests (AC-06, AC-09).
- SC-03: Backfill resumes from its persisted watermark after restart and reaches `ready` with the
  health timestamps advancing (AC-10, AC-13).
- SC-04: Existing raw history tests, v2 migration tests and the frontend history suites pass
  unchanged except for additive assertions (AC-20).

## Entities and external interfaces

- **History series**: existing `{name,type,from,to,data,partial}` gains `resolution:
  "raw"|"1m"|"1h"`. Each numeric point keeps `{timestamp, value}` and MAY add
  `{min,max,last,count}` when aggregated. `value` is the bucket mean; `min`/`max` are the true
  extrema; `last` is the newest sample (used by cumulative counters); `count` is the number of
  contributing samples. Absent fields mean raw.
- **History request**: existing body gains optional `resolution: "auto"|"raw"|"1m"|"1h"`
  (omitted keeps raw for older clients; `auto` opts into range selection). `aggregation` stays
  `""`, filters and descending sort stay unsupported for
  history.
- **Storage**: device bucket gains reserved nested buckets prefixed with a control character
  (for example `\x00r1m\x00<expose>` and `\x00r1h\x00<expose>`), plus root markers for rollup
  format and backfill progress. Raw expose buckets and the `metrics_layout` marker are unchanged.
- **Health**: `MaintenanceStatus` gains additive rollup state/timestamp/failure fields. Existing
  JSON consumers ignore them.
- **Consumers**: `frontend/src/services/history.service.ts`,
  `frontend/src/contracts/history.ts`, `frontend/src/domain/history/*`,
  `frontend/src/components/chart/history/*`, `frontend/src/components/device/DeviceMetrics.vue`,
  `frontend/src/components/dialogs/EntityViewDialog.vue`, system-health UI, CSV export.
- **Compatibility**: additive MINOR release. Old browsers ignore the new fields and keep raw
  behaviour because they omit `resolution`. Rollback runs the previous binary, which ignores
  reserved buckets for reads and keeps raw history readable; its prune may count or delete those
  rows as nested data (counter drift only).

## Questions and assumptions

- Q1 — Resolution thresholds (6 h raw, 48 h 1-minute). Consequence: chart detail changes at the
  boundary; owner: maintainer; default assumption above; does not block implementation.
- Q2 — Numeric-only scope. Consequence: binary/enum long ranges stay raw and may remain partial;
  owner: maintainer; assume acceptable for FEAT-08.
- Q3 — Backfill affordability on large databases. Consequence: first query after upgrade may fall
  back to raw until backfill reaches the range; owner: maintainer; assume bounded hourly chunks
  are acceptable, otherwise ship forward-only generation.
- Q4 — Retention parity. Consequence: rollups cannot extend history beyond raw retention;
  owner: maintainer; assume same cutoff.
- Q5 — Should the UI expose a manual resolution picker? Consequence: none for API; owner:
  maintainer; assume no for this spec.
