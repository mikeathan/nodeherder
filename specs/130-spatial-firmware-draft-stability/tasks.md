# Tasks: Spatial firmware drafts survive live device updates

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete locally (maintainer review pending)

## Preparation

- [x] T001 — Record problem, scope, and acceptance in `spec.md`/`plan.md`; IDs: NH-01; done: spec 130 written before production edits.
- [x] T002 — Audit array-returning watch getters and record design; IDs: NH-04, FE-01; done: constitution check table filled.

## Coverage and implementation

- [x] T003 — Extend the spatial Playwright scenario with a mapped firmware draft sent an unrelated `deviceUpdated`; IDs: FR-01, AC-01, SC-01; depends: T002; done: pre-fix run failed with input reset from "45" to "0".
- [x] T004 — Compare mapped firmware role/entity/reading signature in `SpatialFirmwarePanel.vue` and convert remaining audited array getters in `SpatialZoneDevice.vue`/`StateHistory.vue`; IDs: FR-01/02, AC-01..03; depends: T003; done: regression and affected checks pass.
- [x] T005 — Run frontend checks (Jest, lint, build, type-check:e2e, targeted Playwright) and record actual results; IDs: NH-05, FE-04; depends: T004; done: results recorded in plan.
- [x] T006 — Review final diff against constitutions/rules and update index; IDs: NH-01/03/05; depends: T005; done: no unresolved findings; `specs/README.md` updated.
