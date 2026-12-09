# Tasks: Persisted last-known device state

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Resolve load-availability, ghost, bridge-inventory, funnel and
  freshness questions in `spec.md` Q1–Q5; IDs: AC-01…11; done: recorded above.
- [x] T002 — Check NH/BE/FE rules in `plan.md`; done: table complete, no exceptions.

## Coverage and implementation

- [x] T003 — Restart round-trip + tombstone + corrupt-record tests in
  `backend/repository/device_file_test.go` (owner: `device_file.go`); IDs:
  AC-01/02/07/11, SC-01; reproduce failure first (feature absent); done: failing
  compile/test observed, then green after T004.
- [x] T004 — Implement `FileDeviceRepo` (load unknown-forced, coalesced 1 s
  flush, tombstones, Close flush, Snapshot) in `backend/repository/device_file.go`;
  IDs: FR-01…04/06, AC-01/02/06/07/08/11; done: T003 green.
- [x] T005 — Wire store: `store/initialiser.go` uses file repo, `CloseContext`
  closes it, "memory-only" comments corrected; IDs: FR-01/07; done: store tests green.
- [x] T006 — Availability-change scheduling via the store path in
  `internal/controllers/hub-controller.go`; IDs: FR-03; done: controller/store test.
- [x] T007 — Bridge schema reconciliation in `device_registrar.go` + test in
  `device_registrar_test.go`; IDs: FR-05, AC-09; done: test green.
- [x] T008 — Backup source `devices.db` in `store.BackupSources()` + archive
  listing test in `internal/backup/backup_test.go`; IDs: FR-07, AC-10; done: green.
- [x] T009 — Frontend: `DeviceCard.vue` seen-mode for non-online; extend
  `frontend/e2e/devices.spec.ts`; IDs: FR-08, AC-03; done: desktop e2e green.

## Handoff

- [x] T010 — Backend checks: `go test ./...`, `go build ./...`, `go vet ./...`,
  race on repository/store/services; gate: NH-05; done: recorded in plan.
- [x] T011 — Frontend checks: `npm test -- --runInBand`, lint, build,
  type-check:e2e + desktop e2e for devices pages; IDs: AC-03; done: recorded.
- [x] T012 — Docs: superseded note in spec 089, plan 09 FEAT-04 status,
  `specs/README.md` 102 row, `TODO.md` line; gates: NH-01/04; done: links verified.
