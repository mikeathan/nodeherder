# Tasks: Declutter the All devices toolbar and place configuration controls

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate.

## Preparation

- [x] T001 — Author spec/plan for the approved toolbar placement direction; IDs: all; done: `spec.md` and `plan.md` drafted, questions resolved, `specs/README.md` indexed.
- [x] T002 — Recheck applicable NH/FE rules in `plan.md`; IDs: NH-01…NH-06, FE-01…FE-05; done: design evidence recorded; implementation follows the plan.

## Coverage and implementation

- [x] T003 — Update unit/browser expectations for the new toolbar, section registry and moved entries; IDs: AC-01…AC-13, FR-01…FR-08; depends: T002; done: `sections.test.ts`, `DevicesLens.spec.ts`, `DeviceGroupsDialog.spec.ts`, `Settings.spec.ts`, `ZigbeeMeshMap.spec.ts`, `devices.spec.ts` updated; `home.spec.ts`/`overview.spec.ts` verified unaffected.
- [x] T004 — Replace the duplicated All devices toolbar with search, one Filters disclosure, result count and a single Cards | Table `UiSegmented` control; move Manage groups into the filter panel; remove map layout from the lens; IDs: FR-01…FR-03, AC-01…AC-04; depends: T003; done: `DevicesLens.vue`/`DeviceFilterBar.vue` implemented; affected browser specs pass.
- [x] T005 — Add Settings Hub sections `groups`, `esphome`, `zigbee-network` with distinct icons, lazy components and wide layout for the map; move ESPHome actions and mesh map into Settings; IDs: FR-04, FR-06, FR-07, AC-05, AC-08, AC-11; depends: T004; done: `sections.ts`, `Settings.vue`, `icons.ts`, new section components and `ZigbeeMeshMap.vue` heading ownership updated.
- [x] T006 — Add `layout=map` → `/settings?section=zigbee-network` redirect and preserve existing Cards/Table URL behavior; IDs: FR-03, AC-03, AC-09; depends: T005; done: `router/index.ts` redirect and `DevicesLens.spec.ts` old-URL coverage pass.
- [x] T007 — Keep Home Rooms card-creation flows untouched and verify no card-creation control appears in All devices; IDs: FR-08, AC-13; depends: T004; done: `GroupDashboard.vue` unchanged; Home and Device lens browser specs pass.
- [x] T008 — Fix dialog stacking so confirm dialogs over Settings-hosted managers remain interactive; IDs: NFR-01, AC-06, AC-12; depends: T005; done: `UiDialog.vue` assigns later-opened dialogs a higher layer; ESPHome enrollment smoke test passes desktop+mobile.
- [x] T009 — Reset notification fixture state in mock `__test/reset` and reset mock state per Settings browser test to remove cross-test coupling exposed by the new section order; IDs: SC-01; depends: T003; done: `tools/server/routes.mjs`/`Settings.spec.ts`; Settings suite passes desktop+mobile.

## Handoff

- [x] T010 — Run focused frontend checks: section unit test, lint, build, type-check:e2e; gate: NH-05; done: recorded in `plan.md` (unit 6/6 pass, lint 0 errors, build pass, type-check:e2e pass; full Jest has the 6 pre-existing environment/locale failures recorded in spec 141).
- [x] T011 — Run affected Playwright suites desktop+mobile: `DevicesLens`, `DeviceGroupsDialog`, `ZigbeeMeshMap`, `Settings`, `devices`, `home`, `overview`; gate: NH-05; done: recorded in `plan.md` (81/81 and 26/26 pass after fixes).
- [x] T012 — Independent reviewer review, fix findings, run final desktop/mobile PR verification and record actual results; gates: NH-01/NH-05/FE-04; depends: T010, T011; done: reviewer blocker/major findings resolved; full desktop 313 passed/10 skipped, mobile 126 passed/1 skipped/1 unrelated timeout that passes alone; results recorded in `plan.md`.
- [x] T013 — Commit, push branch and open PR with version-bump decision and verification summary; gates: NH-01/NH-05; depends: T012; done: PR #183 opened (https://github.com/mikeathan/nodeherder/pull/183).
