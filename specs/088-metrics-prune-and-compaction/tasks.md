# Tasks: Bounded metrics prune and offline compaction

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

- [x] T001 — Add `DeleteBefore(cutoff, chunkSize)` to `KeyValueDatabase` with early exit,
  chunked commits and rollback tests; IDs AC-01…AC-06.
- [x] T002 — Switch metrics retention and purge to the prefix method; add boundary and
  batch-size tests; IDs AC-01, AC-02, AC-05, AC-06.
- [x] T003 — Add a prune benchmark with 20k keys (10k expired) and record the baseline in the plan;
  IDs NFR-01.
- [x] T004 — Implement the `-compact` one-shot; walk `DATA_DIR/*.db`, compact, sync,
  preserve mode, atomic rename, directory sync; IDs AC-07…AC-09, NFR-02.
- [x] T005 — Add compaction tests for size drop, locked database, copy failure and
  leftover temp cleanup; IDs AC-07…AC-09.
- [x] T006 — Add `manage-stack.sh compact` with stop/run/start ordering, scope rejection,
  failure message and dry-run; extend manager tests; IDs AC-10, AC-11.
- [x] T007 — Document retention/compaction commands and downtime in `docs/history.md` and
  `docs/setup.md`.
- [x] T008 — Run backend tests/build/race, manager tests and the benchmark; record results.
