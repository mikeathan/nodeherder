# Tasks: Consistent backup and restore

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | ADR: [adr-001](adr-001-archive-and-restore.md) | Status: Implemented

- [x] T001 — Add `Snapshot`/`Snapshotter` to storage with size, stream, idempotent close
  and tests; IDs AC-02, NFR-01.
- [x] T002 — Expose snapshots from metrics, settings, assistant, spatial, summaries,
  integrations and enrollment repositories; extend mocks; IDs FR-01.
- [x] T003 — Build `internal/backup` archive writer (manifest, sources, configs,
  revoked sessions, busy guard) with unit tests; IDs AC-02…AC-06.
- [x] T004 — Wire backup sources through `AppStore`, `hub.Register` and router options;
  add `GET /api/system/backup` with auth/409/503 and handler tests; IDs AC-01…AC-06.
- [x] T005 — Add `-backup` and `-restore` one-shots with validation, staging, swap,
  rollback directory, ownership and key opt-in; IDs AC-09, AC-10, NFR-03.
- [x] T006 — Add manager `backup`/`restore` with stop/start ordering, archive chown,
  `--from`/`--to`, `--include-keys`, dry-run and tests; IDs AC-07, AC-08, AC-10, AC-11.
- [x] T007 — Add the CI smoke restore drill; IDs AC-12, SC-01.
- [x] T008 — Document archive scope, keys, rollback, restore drill and permissions;
  IDs AC-13, AC-14.
- [x] T009 — Run backend tests/build/race, manager tests, frontend checks if touched and
  record unrun CI checks.
