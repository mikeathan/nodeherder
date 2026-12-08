# Plan: Long-range history rollups

Spec: [spec.md](spec.md) | Status: Draft | Author: engineering | Updated: 2026-12-07
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)
Decision: [ADR-001](adr-001-history-rollups.md) (storage layout, worker/backfill, resolution policy)

## Context and design

Observed facts (verified 2026-12-07):

- `QueryHistory` validates one device, 1–32 exposes, explicit dates, ≤ 31 days and ascending raw
  samples (`backend/internal/metrics/services/history.go:14-43`). It scans one device once through
  `QueryDevice` and shares a `HistoryBudget` (`history.go:45-95`).
- Storage v2 writes `<device>/<expose>/<8-byte timestamp>` in buffered batches
  (`backend/internal/metrics/storage/metrics.go:389-465`) and reads all requested exposes in one
  snapshot (`metrics.go:829-861`). Values use the compact codec in
  `backend/internal/metrics/domain/codec.go`.
- `HistoryResult.Collect` appends points until `Limit` and sets `Partial`
  (`backend/internal/metrics/domain/history.go:52-63`). Empty data currently yields `data: []`.
- Prune/purge delete nested v2 keys below the cutoff and count one layout
  (`metrics.go:505-595`); migration treats every nested bucket as an expose
  (`metrics.go:974-1028`).
- The frontend sends history through one queued service, decodes it in
  `frontend/src/contracts/history.ts`, and renders numeric series in
  `frontend/src/components/chart/history/HistoryView.vue` + `HistoryChart.vue`. Daily statistics
  and CSV already aggregate over points (`frontend/src/domain/history/stats.ts`,
  `export.ts`, `numeric.ts`).

Proposed design (details and rejected alternatives in ADR-001):

1. **Storage layout.** Add reserved two-level nested buckets under each device:
   `RollupBucketName(expose, "1m")` = `\x00r1m\x00<expose>` and the `1h` equivalent. The naming
   helpers live beside the existing key encoding in
   `backend/internal/metrics/storage/metrics.go` (or a new `rollups.go` in that package) and are
   the single owner of the prefix rule. Raw queries keep using the exact expose name, so they never
   see rollups. Migration and prune enumeration skip reserved names via the helper.
2. **Value codec.** New `backend/internal/metrics/domain/rollup.go`: versioned magic, resolution
   tag, `count uint64`, `sum/min/max/last float64`; encode/decode with truncation and NaN handling
   that returns an error rather than a zero. Mean is derived. Keys are minute/hour-aligned UTC
   epoch starts encoded with the existing `encodeTimestamp`.
3. **Generation.** A `rollupWorker` owned by `MetricsRepo`, created in
   `NewMetricsRepoFromDatabase`, with the repo clock, a ticker (one minute), a context and a join
   channel like `flushLoop`. It processes only completed windows (`now` truncated to the
   resolution minus one bucket), flushes pending samples first through the existing write lock,
   enumerates device buckets (`ViewBucketNames`) and expose sub-buckets (new
   `ViewNestedBucketNames` primitive on `KeyValueDatabase`), skips reserved names, reads the raw
   window, and writes 1 m rollups in one `WriteBatch`; a closed hour folds its minute rollups into
   one 1 h row. All writes go through `writeMu`, so migration/prune cannot interleave midway.
4. **Backfill/catch-up.** A root marker `metrics_rollups_format` and watermark
   `metrics_rollups_through` (Unix nanos) record how far completed windows are persisted. On first
   start the worker begins at the oldest retained raw key (or the configured retention cutoff) and
   advances one hour at a time, writing minute and hour rows for every device/expose and committing
   the new watermark after the window write. The same loop is the restart catch-up path, so a
   process that was down resumes at the watermark; it is idempotent. State is `backfilling` until
   the watermark is within one window of now, then `ready`. The worker reports
   `MaintenanceStatus` fields (`RollupState`, `RollupThrough`, `RollupFailures`, `RollupError`).
5. **Query resolution.** `QueryHistory` computes an effective resolution:
   - explicit request `resolution` (`auto`, `raw`, `1m`, `1h`) validated in
     `ValidateHistory`;
   - `auto`: raw for ≤ 6 h, `1m` for > 6 h and ≤ 48 h, `1h` for > 48 h;
   - if the chosen rollup layer is unavailable (worker disabled, marker missing, requested range
     extends newer than the watermark), use raw and report `raw`.
   A new `RollupResult` collector implements `domain.ExposeResult` (type numeric) and merges
   bucket rows into points with `{timestamp, value: mean, min, max, last, count}`. Only numeric
   exposes use it; binary/enum keep `NewExposeResult(..., raw)`. `HistoryResult` gains `Resolution`
   (JSON `resolution`) and point fields; the collector rejects corrupt rows while keeping readable
   ones.
6. **Boundaries and gaps.** A query includes every completed bucket overlapping `[from,to]`; the
   point timestamp is the bucket start and can precede `from` by less than one bucket. Empty
   buckets are never emitted, and the newest incomplete bucket is omitted until it closes. The
   collector sorts by bucket start and enforces the existing point limit.
7. **Prune/purge.** `DeleteNestedBefore` already deletes reserved buckets below the cutoff. Its
   count must exclude reserved rows; either add a predicate-aware variant or count through the
   existing raw bucket names only. `MetricsRepo.Prune`/`DeleteBefore` keep counting logical raw
   readings once and keep `clearTailCache`.
8. **Frontend.** Extend `HistorySeries` with `resolution` and `HistoryPoint` with optional
   `min/max/count`; decode and validate them in `contracts/history.ts` (runtime checks, no silent
   coercion). `historyBody` sends `resolution: 'auto'` and includes the field in the request key so
   a policy change invalidates cache entries. `NumericHistory` draws the band + mean when fields
   exist. `HistoryView` labels aggregated series and keeps the partial notice for raw fallback.
   `numericStats`/`dailyHistoryStats` merge buckets weighted by `count` and use true extrema;
   `HistorySamples` and `historyCSV` show/export min/max/count for aggregated series without
   breaking the raw column set.
9. **Health/UI.** Additive `MaintenanceStatus` fields flow into the existing system-health
   mapping (`backend/internal/systemhealth/*`, `backend/internal/controllers/hub-controller.go`)
   and the settings/system health view. Backfill progress is a timestamp/state string, never
   household values.

Implementation order: storage primitives + codec → worker/backfill → query resolution/collector →
API validation/response → frontend types/chart/stats → docs and verification. Each stage keeps
existing behaviour when rollups are absent.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec (this set) resolves outcomes, thresholds and exclusions before code; Q1–Q5 recorded | PASS (spec) | pending |
| NH-02 | Rollups derive from accepted samples only; no device state, debounce, automation or command path changes; raw reports still reach consumers first | PASS (design) | pending |
| NH-03 | `/api/metrics/query` keeps its existing authentication/rate limits; health carries no device names, values or paths; no new network surface | PASS (design) | pending |
| NH-04 | ADR-001 covers layout, codec, resolution and backfill; producers/consumers listed; additive HTTP/health, reserved storage buckets, dual-read raw fallback | PASS (design) | pending |
| NH-05 | Oracle parity, boundary/gap, crash-resume, prune/backup tests; benchmarks; frontend unit + desktop/mobile e2e selected below | PASS (design) | pending |
| NH-06 | Units (UTC bucket starts), retention parity, missing-data gaps, idempotent backfill with cursor, fallback on failure, bounded shutdown; measurable NFR-01/02/03 | PASS (design) | pending |
| BE-01 | Domain codec/collector in `internal/metrics/domain`, storage worker in `internal/metrics/storage`, service selection in `internal/metrics/services`, handler adaptation in `internal/api`; tests use temp bbolt/fakes | PASS (design) | pending |
| BE-02 | No `DeviceLifetimeService` change; rollup input is post-acceptance storage | N/A (reason: no device-update path) | pending |
| BE-03 | Worker ownership, ticker/context/join, write-lock ordering, shutdown budget and race tests specified | PASS (design) | pending |
| BE-04 | Aggregation, bucket inclusivity, ordering, limit/partial, empty/gap, retention, fixtures and recovery defined | PASS (design) | pending |
| BE-05 | No route/auth change; `resolution` validation returns 400; invalid or corrupt rows fail closed without leaking paths | PASS (design) | pending |
| FE-01 | State stays in the metrics Vuex module; chart components only present; no competing device truth | PASS (design) | pending |
| FE-02 | `src/contracts/history.ts` validates additive fields at ingress; mocks/dev server updated if they emit history | PASS (design) | pending |
| FE-03 | Aggregated vs raw, gap vs zero and partial/fallback states are explicit in the chart and status text; no silent retries | PASS (design) | pending |
| FE-04 | Aggregated label in accessible name/status, keyboard controls retained, mobile/desktop widths to be verified | PASS (design) | pending |
| FE-05 | No secrets or new browser persistence; history stays authenticated household data with no new exposure | PASS (design) | pending |

Planned checks are design evidence, not passed checks. Execution results belong in the
traceability table during implementation.

## Contracts, data, rollout

**HTTP `/api/metrics/query` (history mode).** Request gains optional
`"resolution": "auto"|"raw"|"1m"|"1h"` (omitted keeps raw for old clients; the new frontend
sends `auto`); unknown values are 400. Response groups
keep their shape; each `value` gains `"resolution"` and numeric points gain optional
`"min"`, `"max"`, `"last"`, `"count"`. `value` remains the mean for aggregated numeric points. Raw
points are unchanged. This is additive → **MINOR** (`X.Y.0` in `frontend/package.json`). Old clients
omit `resolution` and continue to receive raw data.

**Storage.** New reserved nested buckets and root markers only; raw v2 keys and
`metrics_layout` are unchanged. The previous binary reads raw v2 normally and ignores reserved
buckets, though its prune may count or delete them as nested data. Rollups are derived data:
deleting them causes a fallback to raw and a rebuild, not data loss. A backup archive includes them
automatically because it snapshots the whole bbolt file.

**Retention and recovery.** Prune/purge delete rollups at the same cutoff. Interrupted backfill
resumes from `metrics_rollups_through`; an interrupted window is recomputed. If the cursor is
missing or ahead of the data, the worker resets to the oldest readable raw window. Rollup failures
set `failed`, count, and force raw fallback; they never surface as measured zero.

**Rollout order.** Backend build → worker starts and backfills in the background → frontend serves
`auto` once deployed. No coordinated flag day; old tabs keep raw behaviour. Rollback: the previous
binary ignores reserved buckets for reads and continues to read raw v2; its prune may count or
delete reserved rows as nested data (counter drift only). Restore from a pre-upgrade backup if the
operator wants them removed sooner.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-06, AC-09 | `backend/internal/metrics/domain/rollup.go`, `storage/rollups.go` | Table tests: codec round-trip, truncation, NaN; minute/hour aggregation against raw oracle; recompute equality | PASS: codec/bucket tests; hour fold idempotence test |
| FR-02, AC-05, AC-10, AC-13 | `backend/internal/metrics/storage/rollups.go`, `metrics.go`, `utils/storage/key-value.go` | Backfill fixture with cursor restart, interrupt/resume, missing rollups fallback, failure injection; health assertions | PASS: watermark restart/snapshot tests, health projection tests, non-finite sample test, service read/empty fallback tests |
| FR-03, FR-04, AC-01…AC-05, AC-08 | `backend/internal/metrics/services/history.go`, `domain/history.go`, `api/history.go` | Resolution table (4h/24h/30d/override/invalid), boundary bucket fixture, response field assertions | PASS: service resolution table and contract tests |
| FR-05, AC-07, AC-14, AC-21 | `domain/history.go`, frontend contracts/chart | Gap fixture (no samples ⇒ no point, never zero), fallback `partial`/resolution assertions | PASS: gap/fallback tests; empty buckets omitted |
| FR-06, AC-11, AC-22 | `storage/metrics.go`, `utils/storage/key-value.go` | Prune/purge test with raw+rollups: same cutoff, raw logical count, no resurrected rows | PASS: prune count test and boundary-bucket retention test |
| FR-07, AC-12, AC-13, AC-15 | `domain/maintenance.go`, `systemhealth/*`, `storage/metrics.go` | Snapshot/restore includes rollups; maintenance/health additive fields; shutdown join deadline | PASS: health fields, backfill/ready state, snapshot restore and worker shutdown tests |
| FR-08, AC-16…AC-19 | `frontend/src/domain/history/*`, `components/chart/history/*`, `contracts/history.ts` | Jest stats/export/decode/band tests; Playwright `DeviceMetrics.spec.ts`, `EntityViewDialog.spec.ts` desktop + mobile | PARTIAL: Jest/contract/type-check pass; Playwright not run (Node 18 cannot build) |
| FR-09, AC-20 | `backend/internal/metrics/**`, `frontend/src/contracts/history.ts` | Existing raw history, migration and v2 parity suites unchanged; old-response decode test | PASS: full backend suite and legacy raw contract tests |
| NFR-01…05 | `storage/metrics_test.go` benchmarks, worker tests | `BenchmarkQueryRange` 30-day fixture vs spec-094 baseline; write-transaction and row-count assertions; deterministic recompute | PARTIAL: rollups 0.222 ms/op and 744 rows vs raw 6.26 ms/op and 44 640 rows; write-transaction accounting asserted by design, not instrumented |

Commands (from repository root):

- Backend: `cd backend && go test ./... && go vet ./... && go build ./...`
- Affected race: `go test -race ./internal/metrics/... ./utils/storage/...`
- Benchmarks: `go test -run '^$' -bench 'QueryRange|Rollup' ./internal/metrics/storage`
- Frontend: `cd frontend && npm test -- --runInBand && npm run lint && npm run build`
- Browser: `npm run test:e2e -- --project=desktop` plus `--project=mobile` for the history charts
  (`e2e/DeviceMetrics.spec.ts`, `e2e/EntityViewDialog.spec.ts`), because the shared
  `domain/history` and chart modules are covered from both pages.

## Debt, risks, exceptions

- **Backfill cost.** First deploy reads retained raw history once. Mitigation: bounded hourly
  chunks, cursor, shutdown join, health progress. If a real database makes this unacceptable,
  fall back to forward-only generation with raw fallback for older ranges (spec Q3).
- **Numeric-only.** Binary/enum long ranges remain raw and may stay partial; record as follow-up
  debt rather than silently bucketing state.
- **Global rollup coverage.** Availability is a single watermark. A series with some completed
  buckets but a missing per-device/expose window is indistinguishable from a genuine gap; only a
  wholly empty numeric series triggers the raw fallback. Per-device coverage markers are a
  follow-up if such gaps become observable.
- **Reserved-prefix convention.** Control-prefixed bucket names are a naming contract; a shared
  helper must own it. If an expose name could contain the prefix, writes/reads of that expose are
  rejected rather than corrupted; add a validation note.
- **Prune counting.** `DeleteNestedBefore` currently counts all nested keys; the implementation
  must not inflate `PrunedReadings`, which is an operator-visible health metric.
- **Clock changes.** Bucket alignment is UTC epoch-based, so DST and wall-clock changes do not
  move boundaries; display bucketing remains hub-zone in the frontend.
- **Partial first/last buckets.** Range edges include overlapping buckets; the frontend must accept
  a one-bucket overshoot consistently in charts, stats and CSV.
- **No exception requested.** No constitutional exception is proposed; all rules are met or N/A
  with reason above.

## Completion

Implemented locally on `feat/095-long-range-history-rollups`. Backend: `go test ./...`,
`go vet ./...`, `go build ./...` and `go test -race ./internal/metrics/... ./utils/storage/...
./internal/systemhealth/...` pass. Frontend: `npm run build`, `vue-tsc`, `type-check:e2e`, lint
(0 errors), targeted Jest suites, the full desktop browser suite (231 passed) and the full mobile
suite (240 passed) pass under Node 24 (`npx node@24`). Six unrelated Jest suites still fail under
the installed Node 18 (`File`/`crypto`/locale environment).

Review follow-up added: boundary-safe retention pruning and strict explicit purge, non-finite
sample filtering, `backfilling`/watermark health, retention-coverage partials, raw fallback on
empty/read failures, chunked backfill with yielding, floating range-band rendering, weighted
extrema/last statistics, system-health rollup fields, aggregate-aware chart decimation and
restart/snapshot/prune/fallback/limit tests. Maintainer review of ADR-001/Q1–Q5 remains. The PR
records the MINOR bump (3.1.0) and these results.
