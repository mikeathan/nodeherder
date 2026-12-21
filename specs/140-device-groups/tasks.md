# Tasks: Device groups for filtering and reusable room/group views

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Resolve direction, membership, management and Home relationship in
  `spec.md`; IDs: Q1-Q8; done: dedicated manual one-group-per-device unified
  model selected and recorded.
- [x] T002 — Map rules, contracts and checks in `plan.md`; depends: T001;
  done: design and constitution table recorded.

## Backend

- [x] T003 — Add `DeviceGroupsLayout` model/validation/ETag/migration and Home
  `group_id` field in `backend/models/settings`; IDs: FR-01, AC-04..06;
  depends: T002; done: `device_groups_test.go` and settings suite pass.
- [x] T004 — Add cache load/save with ETag conflict, Home sync and public
  snapshot stripping in `home_cache.go`/`config.go`; IDs: FR-01, AC-04..06,
  NH-06; depends: T003; done: cache sync/failure/delete/public tests pass.
- [x] T005 — Add authenticated revisioned `/api/groups` handler and router
  registration; IDs: FR-02, AC-01..03, AC-07, NH-03; depends: T004; done:
  API tests and CORS preflight checks pass.
- [x] T006 — Normalise/validate Home bound groups in Home handler/save; IDs:
  FR-04, AC-08..09; depends: T004; done: Home API bound-group tests pass.

## Frontend

- [x] T007 — Add groups types/contracts/service/store/composable/domain
  helpers; IDs: FR-01, FR-03, FR-04, FE-01/02; depends: T005; done:
  parser/proposal/store/filter unit tests and Home integration test pass.
- [x] T008 — Extend Devices filter/bar/lens with Group select, URL state,
  summary/clear and Manage groups entry; IDs: FR-03, AC-01..03, AC-07;
  depends: T007; done: network unit and browser filter/reload checks pass.
- [x] T009 — Build shared `DeviceGroupsDialog.vue` master-detail management
  UI with create/rename/delete/reorder/assign, validation, errors/reload and
  responsive layout; IDs: FR-04, AC-04..08, FE-04; depends: T007; done:
  desktop/mobile browser checks pass.
- [x] T010 — Integrate Home new area/rename/delete with canonical groups and
  Home binding display; IDs: FR-04, AC-08..09; depends: T007/T009; done:
  existing Home specs plus new unified group/Home checks pass.
- [x] T011 — Update frontend mock server with `/api/groups` fixture and reset;
  IDs: NFR-02; depends: T007; done: browser suites use parity fixture.

## Handoff

- [x] T012 — Run backend explicit package tests/vet/build/race and frontend
  unit/lint/build/type-check/browser specs; gate: NH-05; done: exact commands
  and results recorded in `plan.md`.
- [x] T013 — Review diff, contracts, OpenAPI docs, acceptance and rule checks;
  gates: NH-01/03/04/05; done: completion evidence and limitations recorded.
