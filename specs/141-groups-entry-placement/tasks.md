# Tasks: Single contextual entry point for device group management

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

Each task maps to requirement/acceptance IDs or a constitutional gate.

## Preparation

- [x] T001 — Record duplicate/Home placement problem and expected behavior in `spec.md`; IDs: AC-01…AC-04; done: spec drafted from observed `GroupDashboard.vue`/`DevicesLens.vue` entry points.
- [x] T002 — Check applicable NH/FE rules in `plan.md`; IDs: NH-01…NH-06, FE-01…FE-05; done: constitution check recorded.

## Coverage and implementation

- [x] T003 — Update browser regression in `frontend/e2e/DeviceGroupsDialog.spec.ts` for one Groups entry in All devices, none on Home views, and adjusted Home binding workflow; IDs: AC-01…AC-04; depends: T002; done: reproduced failure before fix (Rooms had 1 Groups button) and placement/unified tests pass after.
- [x] T004 — Remove Home header Groups button in `frontend/src/components/home/GroupDashboard.vue`; IDs: FR-01, AC-01, AC-02; depends: T003; done: placement regression passes.

## Handoff

- [x] T005 — Run frontend lint/build/type-check and affected Playwright specs desktop/mobile; gate: NH-05; done: results recorded in `plan.md`.
- [x] T006 — Review final diff against FE/NH rules and report checks/findings; IDs: all; done: completion recorded; only DeviceGroupsDialog/DevicesLens/Home/overview browser suites affected and passing.
