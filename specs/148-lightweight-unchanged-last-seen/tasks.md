# Tasks: Lightweight unchanged-report last-seen refresh

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and includes
completion evidence.

## Preparation

- [x] T001 — Record the narrow scope and resolved maintainer choice in `spec.md`;
  IDs: FR-01..02, NFR-01; done: spec 148 states no broadcast/persistence/cadence work.
- [x] T002 — Check applicable rules in `plan.md`; depends: T001; done: NH-01..06 and
  BE-01..05 reviewed; execution evidence remains pending.

## Coverage and implementation

- [x] T003 — Add unchanged-online and unchanged-restoration regressions in
  `backend/internal/services/device_lifetime_test.go`; IDs: AC-01..03; depends: T002;
  done: the unchanged-online test failed before the production change because spatial
  targets were published; the restoration boundary passed.
- [x] T004 — Add the guarded early return and GoDoc in
  `backend/internal/services/device_lifetime.go`; IDs: FR-01..02, NFR-01; depends: T003;
  done: focused regressions and `go test -count=1 ./internal/services ./models/devices`
  pass, including existing event/echo/availability coverage.
- [x] T005 — Re-check contracts and scope in `spec.md`/`plan.md`; IDs: AC-01..04;
  depends: T004; done: diff confirms no broadcast, persistence, timer or schema changes.

## Handoff

- [x] T006 — Run focused/full backend tests, build, vet and affected-package race checks;
  gate: NH-05; done: focused packages, 20× regression repeat, explicit full backend suite,
  build, vet and services race pass; `./...` permission limitation recorded in `plan.md`.
- [x] T007 — Review final diff for BE-02/BE-03 and unchanged-report boundaries;
  IDs: AC-01..04; done: early return is guarded by online + empty delta + empty live data;
  existing event/echo/restoration/disabled/cancelled suites pass; no new lifecycle work.
- [x] T008 — Update completion evidence and status; gates: NH-01/04/05; done: acceptance
  evidence and actual check results recorded without claiming maintainer approval.
