# Tasks: Long-range history rollups

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | ADR: [adr-001](adr-001-history-rollups.md) | Status: In progress (maintainer review outstanding)

Each task maps to requirement/acceptance IDs. Mark done only with evidence.

## Preparation

- [x] T001 — Record the raw 30-day query baseline with `BenchmarkQueryRange` and confirm spec-094 fixtures are still green; IDs: NFR-01, SC-01. Evidence: `BenchmarkQueryRawHistory30Days` 6.26 ms/op and 44 640 raw rows vs `BenchmarkQueryRollups` 0.222 ms/op and 744 hour rows (31-day fixture, i5-6500T).
- [ ] T002 — Review ADR-001, Q1–Q5 and the reserved bucket-name convention with the maintainer; IDs: NH-01, NH-04.
- [ ] T003 — Confirm rollup retention parity, numeric-only scope and fallback behaviour in the spec; IDs: FR-01, FR-09, Q2, Q4.

## Storage and codec

- [x] T004 — Add rollup value codec with version/resolution tags, count/sum/min/max/last and strict decode errors; IDs: FR-01, AC-06. Evidence: `domain/rollup.go`, `TestRollupValueCodec*`.
- [x] T005 — Add reserved bucket-name helpers and an expose-name validation guard shared by write, query, migration and prune; IDs: FR-01, FR-09. Evidence: `storage/rollups.go`, `Store` guard, `rawExposeNames`.
- [x] T006 — Add `ViewNestedBucketNames` (or equivalent) and a prune count that excludes reserved rollup rows; IDs: FR-06, AC-11, NFR-03. Evidence: `utils/storage/key-value.go`, filtered prune tests, `TestPruneRetainsRollupBucketOverlappingCutoff`, `TestExplicitPurgeRemovesBoundaryAggregates`.
- [x] T007 — Add unit tests for codec round-trip, truncation, NaN handling, naming helpers and prune counting; IDs: AC-06, AC-11. Evidence: `rollup_test.go`, `key-value_test.go`, `rollups_test.go`.

## Generation and backfill

- [x] T008 — Add the repository-owned rollup worker with clock/ticker/context/join and shutdown budget; IDs: FR-01, AC-15, BE-03. Evidence: `rollupLoop`, `WithRollupInterval`, `TestRollupWorkerStartsAndStopsWithRepository`.
- [x] T009 — Generate 1-minute rollups from completed raw windows after flushing pending samples; IDs: FR-01, AC-06, AC-09, NFR-02. Evidence: `GenerateRollups`, `rollupMinuteWindow`, `TestRollupsGenerateMinuteBucketsAndGaps`.
- [x] T010 — Fold completed hours from minute rollups idempotently; IDs: FR-01, AC-09, NFR-03. Evidence: `foldHour`, `TestRollupsFoldHoursAndRemainIdempotent`.
- [x] T011 — Add the rollup format marker, persisted watermark and bounded hourly catch-up/backfill from the retention start; IDs: FR-02, AC-10, SC-03, NFR-04. Evidence: `initialiseRollups`, `storeRollupWatermark`, `catchUpRollups`, `TestRollupWatermarkSurvivesRestart`, `TestRollupSnapshotRestoresRollups`.
- [x] T012 — Expose rollup state/through/failures in `MaintenanceStatus`, system health and the hub controller; IDs: FR-07, AC-13, AC-14. Evidence: `domain/maintenance.go`, `systemhealth/*`, `hub.go`, collector tests including rollup progress signature.
- [x] T013 — Add worker tests for forward generation, interrupt/resume, crash idempotence, write failure fallback and race; IDs: AC-09, AC-10, AC-14, AC-15. Evidence: storage rollup tests (non-finite samples, prune boundary, restart, snapshot, write failure), service read/empty fallback tests, plus `go test -race ./internal/metrics/...`.

## Query and API

- [x] T014 — Add resolution selection and validation (`auto|raw|1m|1h`, thresholds) to the history service; IDs: FR-03, AC-02…AC-04. Evidence: `historyResolution`, `validateHistoryResolution`, `TestQueryHistorySelectsResolutionAndUsesRollups`, `TestQueryHistoryToleratesTickerPhase`.
- [x] T015 — Implement the rollup collector, bucket-overlap boundaries, gap omission and limit/partial handling; IDs: FR-04, FR-05, AC-06…AC-08. Evidence: `RollupResult`, `QueryRollups`, early-limit/budget tests, domain/storage tests.
- [x] T016 — Add raw fallback when rollups are unavailable and report the actual resolution; IDs: FR-05, FR-09, AC-05. Evidence: `rollupThrough` availability check, unavailable case test.
- [x] T017 — Add `resolution`/`min`/`max`/`last`/`count` to the history response without changing raw points; IDs: FR-04, AC-08, AC-20. Evidence: `HistoryPoint`, `HistoryResult.Resolution`, contract tests.
- [x] T018 — Add service/API tests for resolution table, overrides, invalid values, boundary buckets, empty buckets and fallback; IDs: AC-01…AC-08, AC-20. Evidence: `history_test.go` including coverage partial and ticker-phase cases.

## Frontend

- [x] T019 — Extend history types and runtime contracts for `resolution`, `min`, `max`, `last`, `count`; include resolution in the request key and body; IDs: FR-08, FR-09, FE-02. Evidence: `domain/history/types.ts`, `contracts/history.ts`, contract tests.
- [x] T020 — Render the min/max band with the mean line for aggregated numeric series; IDs: FR-08, AC-16, AC-17. Evidence: `NumericHistory.vue`, `HistoryCanvas.vue`, `options.ts`; aggregate Playwright case renders the band.
- [x] T021 — Label aggregated vs raw and fallback/partial states in `HistoryView` with accessible status text; IDs: AC-16, AC-17, AC-19, FE-03, FE-04. Evidence: `HistoryView.vue`, `NumericHistory.vue` aria label; aggregate Playwright case asserts the label.
- [x] T022 — Make statistics/daily buckets and CSV count-weighted with true extrema; update the sample table for aggregated points; IDs: FR-08, AC-18. Evidence: `numeric.ts`, `stats.ts`, `export.ts`, `HistoryStats.vue`, `HistorySamples.vue`.
- [x] T023 — Add Jest tests for decode, stats, export and chart data; add/adjust desktop and mobile Playwright coverage for `DeviceMetrics` and `EntityViewDialog`; IDs: AC-16…AC-19, SC-04. Evidence: Jest additions; new aggregated-history Playwright case; full desktop and mobile suites pass.

## Documentation and handoff

- [x] T024 — Update `docs/history.md`, `docs/setup.md`, health copy and FEAT-08 status/README notes; IDs: FR-07, SC-04. Evidence: history/improvement-plan updates (`docs/setup.md` needed no change).
- [x] T025 — Run backend `go test ./...`, `go vet ./...`, `go build ./...`, affected `-race` and benchmarks; IDs: NH-05, NFR-01…05. Evidence: all pass; benchmark numbers above.
- [x] T026 — Run frontend Jest, lint, build and desktop+mobile history Playwright specs; IDs: NH-05, FE-04. Evidence: `npm run build` under Node 24; full desktop (231 passed) and mobile (240 passed) Playwright suites; Jest/lint/`vue-tsc` pass (six unrelated environment failures remain in the full Jest run).
- [x] T027 — Review the final diff against NH/BE/FE rules, record passed/failed/unrun checks and the MINOR version bump; IDs: all. Evidence: version 3.1.0; review notes in the PR/spec.
