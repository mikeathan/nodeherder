# Tasks: Backup UI, scheduling and staged restore

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Resolve restore mechanism (staged-on-boot, maintainer-chosen),
  daily semantics, download transport, upload format/cap, gating, dir in
  `spec.md` Q1–Q6; IDs: AC-01…13; done: recorded above + ADR-001.
- [x] T002 — Check NH/BE/FE rules in `plan.md`; done: table complete, no exceptions.

## Coverage and implementation

- [x] T003 — Extract `ValidateArchive` from `restore.go`; extend
  `backup_test.go` table (keys manifest validates at core level); IDs: FR-05,
  AC-08; done: existing restore tests still green via shared core.
- [x] T004 — Upload→stage boot path: shared roots helper in `maintenance.go`,
  apply staged before `store.Create` in `main.go` (CLI precedence, failure
  quarantine per AC-11/13); IDs: FR-04, AC-10/11/13, SC-01; done: boot tests green.
- [x] T005 — `BackupConfig` in settings (defaults/backfill/clone/validate) +
  cache tests; IDs: FR-06, AC-07; done: `cache_test.go` green.
- [x] T006 — Backup scheduler in `internal/backup/scheduler.go` (mock-clock
  tests: publish 0600 atomic, retention pattern-only prune, busy/error state,
  stop); IDs: FR-07, AC-04/05/06, NFR-02; done: tests green.
- [x] T007 — HTTP routes in `system_backup.go` + wiring in `hub.go`: status,
  config save, validate/stage/discard outside the 1 MiB wrapper with 2 GiB cap;
  handler tests (413/400/409-keys/200 manifest); IDs: FR-02/03/08, AC-08/09/12,
  NFR-01/03; done: `system_backup_test.go` green, race run.
- [x] T008 — Frontend service `services/backup.service.ts` + Jest companion
  (`backup.service.test.ts`); IDs: FR-01, AC-01…03; done: Jest green.
- [x] T009 — Backup card in `StorageSettings.vue` (download, schedule save,
  status, validate→confirm→stage, staged banner/discard) + e2e cases in
  `frontend/e2e/StorageSettings.spec.ts`; IDs: FR-09, AC-01…03/09/12; done:
  desktop + mobile specs green.

## Handoff

- [x] T010 — Backend checks: `go test ./...`, `go build ./...`, `go vet ./...`,
  race on backup/settings/api; gate: NH-05; done: recorded in plan.
- [x] T011 — Frontend checks: `npm test -- --runInBand`, lint, build,
  type-check:e2e, StorageSettings e2e (desktop+mobile); IDs: FR-09; done: recorded.
- [x] T012 — Docs: OpenAPI backup routes, operations staged-restore section,
  spec 089 pointer note, plan 09 FEAT-05 status, `specs/README.md` 103 row,
  `TODO.md` line; gates: NH-01/04, BE-05; done: links verified.
