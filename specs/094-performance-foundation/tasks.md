# Tasks: Performance foundation

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

Each task maps to requirement/acceptance IDs. Mark done only with evidence.

## Preparation

- [x] T001 — Record the existing v1 baselines and confirm the dirty worktree is clean; IDs: AC-01, SC-02; done: benchmark output in plan.
- [x] T002 — Confirm the target fixtures and parity tests for v1/v2; IDs: AC-16…AC-26; done: test list and fixture plan.

## Baselines and log policy

- [x] T003 — Add `BenchmarkStore`, `BenchmarkQueryRange`, `BenchmarkPrune` beside `metrics_test.go`; IDs: AC-01.
- [x] T004 — Add `BenchmarkHubStateHandler` and `BenchmarkBroadcast`; IDs: AC-01.
- [x] T005 — Add metrics write/flush/query/prune counters to `MaintenanceStatus` and system health; IDs: AC-02.
- [x] T006 — Add `rollup-plugin-visualizer`, `build:analyze` and verify normal build; IDs: AC-03.
- [x] T007 — Default the remote stream to warning, keep `LOG_STREAM_LEVEL`, filter in `Fire`; IDs: AC-27…AC-30.
- [x] T008 — Update logger docs/UI copy and tests; IDs: AC-31.

## Hub-state fragments

- [x] T009 — Add store device/config revisions and tombstone invalidation; IDs: AC-10…AC-15.
- [x] T010 — Add locked device marshalling/name reads and availability notification; IDs: AC-13, AC-15.
- [x] T011 — Implement handler fragment cache with generation fence and TTL fallback; IDs: AC-10…AC-15.
- [x] T012 — Make the MCP prompt cache lazy and add the config-save deadlock regression; IDs: AC-12, AC-15.
- [x] T013 — Add byte-equality, rename/remove/re-add, TTL and race tests; IDs: AC-10…AC-15.

## Batched metrics writes

- [x] T014 — Add `WriteBatch` and nested storage primitives with tests; IDs: AC-04, AC-16…AC-18, AC-22.
- [x] T015 — Add the bounded metrics buffer, synchronous test mode and read-your-writes; IDs: AC-04, AC-05.
- [x] T016 — Add clean-shutdown flush, metrics `Close` and the hub shutdown hook; IDs: AC-06.
- [x] T017 — Surface flush failures and prevent purge resurrection; IDs: AC-07, AC-08.
- [x] T018 — Add durability, shutdown, purge and race tests; IDs: AC-04…AC-09.

## Metrics storage v2

- [x] T019 — Add compact value codec and dual decoders; IDs: AC-16, AC-24, AC-25.
- [x] T020 — Add binary time keys, layout marker and v2 read/write paths; IDs: AC-16…AC-18.
- [x] T021 — Add background idempotent v1 migration and synchronous test mode; IDs: AC-19…AC-21.
- [x] T022 — Add nested v2 prune/purge and retain v1 cutoff behavior; IDs: AC-22, AC-24.
- [x] T023 — Add v1 fixture migration, parity, restart, backup/restore and old-layout tests; IDs: AC-19…AC-26.
- [x] T024 — Record v1/v2 benchmarks and prune/query measurements; IDs: AC-26, SC-02.

## Handoff

- [x] T025 — Run backend `go test ./...`, `go vet ./...`, `go build ./...`, affected `-race`; IDs: NH-05.
- [x] T026 — Run frontend Jest/lint/build/type-check and affected Playwright specs; IDs: NH-05.
- [x] T027 — Update `docs/history.md`, `docs/setup.md`, improvement-plan status and PR notes; IDs: AC-21, AC-31, SC-04.
- [x] T028 — Final diff review against NH/BE/FE rules and report passed/failed/unrun checks; IDs: all.

## Follow-up hardening

- [x] T029 — Fence the config fragment by reading `ConfigRevision` before `LoadHubState`; add a settings-save regression; IDs: AC-32.
- [x] T030 — Add `CloseContext`/`ContextCloser`, forward the shutdown hook context and bound the migration join; IDs: AC-33.
- [x] T031 — Flush pending samples before a backup snapshot; IDs: AC-34.
- [x] T032 — Expose migration state/error through `MaintenanceStatus` and system health; degrade on failure; IDs: AC-35.
- [x] T033 — Count one logical pruned reading from the authoritative layout and clear the tail cache on prune/purge; IDs: AC-36, AC-38.
- [x] T034 — Replace per-expose nested reads with `ViewNestedRanges` so a multi-expose query is one snapshot; return empty for missing exposes; IDs: AC-37.
- [x] T035 — Log buffer-overflow drops and correct `WriteCount`/`PrunedReadings` documentation; IDs: AC-39.
- [x] T036 — Add hub-state TTL/rename/remove/re-add, dual-layout prune, migration-failure health, snapshot-flush and device-marshal race tests; IDs: SC-05.
- [x] T037 — Update the stale log-level/CI claims and ADR/plan/history drift; IDs: SC-04, SC-05.

## Review follow-up

- [x] T038 — Make `writeMu` context-aware, bound flusher/migration joins and run bbolt close with a deadline; add blocked-flusher/write-lock tests; IDs: AC-40.
- [x] T039 — Add `SnapshotContext` and a default snapshot flush timeout; add a blocked-write regression; IDs: AC-41.
- [x] T040 — Fence prompt invalidations with a generation counter and test a dirty notification during rebuild; IDs: AC-42.
- [x] T041 — Close the store when `hub.Register` fails after creation; IDs: AC-43.
- [x] T042 — Preserve missing-device errors for empty collector sets, snapshot spatial metadata once, use the named `ContextCloser`, and correct the remaining contract docs; IDs: AC-44, SC-05.
