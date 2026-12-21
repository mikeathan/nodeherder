# Tasks: Grouped settings navigation with section tabs

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete

## Preparation

- [x] T001 — Resolve category map and Groups placement (Q1/Q2) in `spec.md`; IDs: FR-01, FR-04; done: maintainer selected four categories and Devices → Groups tab.
- [x] T002 — Check NH/FE rules and owner guidance in `plan.md`; IDs: NH-01…06, FE-01…05; done: constitution check records design evidence and pending checks.

## Coverage and implementation

- [x] T003 — Update registry unit coverage in `frontend/src/__tests__/components/hub/settings/sections.test.ts` for four categories, exact mapping/order, all-sections-once, stable ids/aliases; IDs: FR-01, FR-03, AC-01, AC-02, AC-05; depends: T002; done: targeted Jest 18/18 passed.
- [x] T004 — Update `frontend/src/components/hub/settings/sections.ts` with the four category groups and reordered sections while keeping ids/titles/icons/lazy components and aliases; IDs: FR-01, FR-03, FR-04; depends: T003; done: registry tests and settings browser checks pass.
- [x] T005 — Rework `frontend/src/components/hub/settings/Settings.vue` into category navigation + section tab strip (desktop rail/mobile scrollers, URL-derived active state, accessible links/focus, remove old summary rail) and add matching responsive styles; IDs: FR-02, FR-03, FR-06, FR-07, FR-08, AC-03…AC-10; depends: T004; done: desktop/mobile Settings + layout suites pass; active links revealed at 360/390 px.
- [x] T006 — Update browser regression coverage in `frontend/e2e/Settings.spec.ts` (categories, mapping, tabs, deep links, keyboard, mobile layout) and adjust `DeviceGroupsDialog.spec.ts` / search specs only for changed navigation/labels; IDs: FR-02…FR-07, AC-01…AC-10; depends: T005; done: Settings 10 desktop + 6 mobile, DeviceGroupsDialog 9 desktop + 1 mobile, GlobalSearchDialog pass.
- [x] T007 — Update global search setting description/keyword expectations in `frontend/src/__tests__/composables/useGlobalSearch.test.ts` and `frontend/e2e/GlobalSearchDialog.spec.ts` if needed; IDs: FR-05, AC-06; depends: T004; done: registry labels are derived from `SETTINGS_GROUP_LABELS`; global search unit and browser suites pass unchanged.

## Handoff

- [x] T008 — Run planned frontend checks: `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, affected browser suites, desktop/mobile PR suites; IDs: SC-01, NH-05, FE-04; depends: T003…T007; done: targeted Jest 18/18, lint 0 errors (113 pre-existing warnings), build/type-check/build:e2e pass; full desktop 313 passed/10 skipped, full mobile 127 passed/1 skipped; full Jest 198 passed/6 unrelated pre-existing environment failures recorded in `plan.md`; Settings/layout/DeviceGroups specs rerun after final scroll helper and pass.
- [x] T009 — Review final diff against NH/FE rules, update spec/plan status and traceability, confirm docs/spec index; IDs: NH-01…06, FE-01…05; depends: T008; done: plan constitution check marked, traceability filled, spec/status and `specs/README.md` updated.
- [x] T010 — Address independent review findings: bump MINOR version to `3.25.0`; add direct search category assertions, keyboard/focus/mobile scroller checks, Cleanup and TriggerCard link click-throughs; IDs: FR-05…FR-08, AC-03, AC-06…AC-09, SC-01; depends: T009; done: reviewer re-check found no blockers; targeted Jest 18/18, lint 0 errors, build/type-check/build:e2e pass, Settings 16/16 desktop+mobile, full desktop 314 passed/10 skipped, full mobile 126 passed/1 skipped with one unrelated timing flake passing isolated (11.6s).
