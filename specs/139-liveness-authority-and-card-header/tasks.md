# Tasks: Restored device liveness authority and card header layout

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm root cause and scope in `spec.md`; IDs: NH-01, Q1-Q3;
  done: code inspection and spec decisions in spec 139.
- [x] T002 — Map applicable rules and checks in `plan.md`; depends: T001;
  done: constitution checks and traceability table recorded.

## Coverage and implementation

- [x] T003 — Add failing regression test for restored MQTT authority before
  bridge refresh in `backend/store/store_test.go`; IDs: FR-02, AC-04, AC-07;
  depends: T002; done: test failed on current code and passes after fix.
- [x] T004 — Seed mapper authority on store construction in
  `backend/repository/mapper.go` / `backend/store/store.go`; IDs: FR-02,
  AC-04, AC-07, BE-03; depends: T003; done: store/repository tests and race
  checks pass; bridge rename/removal and provider/non-MQTT rejection preserved.
- [x] T005 — Add failing regression test for unknown->online report promotion
  and missing `last_seen` in
  `backend/internal/services/device_lifetime_test.go`; IDs: FR-03, AC-05,
  AC-06, AC-08; depends: T002; done: test failed on current code.
- [x] T006 — Extend liveness restore in
  `backend/internal/services/device_lifetime.go`; IDs: FR-03, AC-05, AC-08,
  BE-02; depends: T005; done: lifetime and affected backend suites pass.
- [x] T007 — Update DeviceCard header layout in
  `frontend/src/components/entity/DeviceCard.vue`; IDs: FR-01, AC-01..03,
  FE-04; depends: T002; done: chip no longer crowds title, accessible name and
  tones preserved.
- [x] T008 — Extend Devices lens browser coverage for header geometry in
  `frontend/e2e/DevicesLens.spec.ts`; IDs: FR-01, AC-01..03, NFR-02;
  depends: T007; done: desktop 13/13 and mobile 8/8 browser checks pass.

## Handoff

- [x] T009 — Run planned backend and frontend checks; gate: NH-05; done:
  exact commands/results recorded in `plan.md`.
- [x] T010 — Review diff, docs, acceptance and rule checks; gates:
  NH-01/04/05; done: completion evidence recorded; groups deferred to draft
  spec 140 with open design questions.
