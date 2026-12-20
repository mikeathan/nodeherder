# Tasks: Global search and command palette

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and records paths,
dependencies and completion evidence.

## Preparation

- [x] T001 — Confirm no source-contract change and resolve assumptions in `spec.md`
  (panel exclusion, metadata fields, no persistence); IDs: FR-01/02/09, AC-01/11; done:
  spec/plan references `AppShell`, `UiDialog`, settings registry and existing reads.
- [x] T002 — Check applicable rules in `plan.md`; gates: NH-01…06, FE-01…05; depends:
  T001; done: Constitution Check populated with design and final evidence.

## Coverage and implementation

- [x] T003 — Add pure domain search tests in `frontend/src/__tests__/domain/global-search.test.ts`;
  IDs: FR-02…05, AC-02…04; depends: T002; done: matching/title-tier ranking/grouping/cap/
  absent-field tests pass.
- [x] T004 — Implement pure search domain in `frontend/src/domain/global-search.ts`;
  IDs: FR-02…05; depends: T003; done: domain tests pass (title-priority ranking and
  runtime-absent keyword tolerance included).
- [x] T005 — Add composable tests in `frontend/src/__tests__/composables/useGlobalSearch.test.ts`
  and integrations store readiness test in `frontend/src/__tests__/store/modules/integrations/index.test.ts`;
  IDs: FR-02/08, AC-08…10; depends: T002; done: candidate mapping, automation diagnostic
  and non-indexed trigger/type, catalog+instances readiness, catalog-only load,
  postcondition/no-instance guard, loaded-state-wins ownership, error-then-loaded recovery,
  dispatch/abort/late-reply/error retry, automation failure retry, offline and reconnect
  tests pass.
- [x] T006 — Implement shared panel state and source/search adapter in
  `frontend/src/composables/useGlobalSearchPanel.ts`, `useGlobalSearch.ts` and session-only
  `instancesLoaded` tracking in `store/modules/integrations`; IDs: FR-01/02/08; depends:
  T004/T005; done: composable/store tests pass.
- [x] T007 — Implement accessible responsive palette in
  `frontend/src/components/shell/GlobalSearchDialog.vue`; IDs: FR-05…07, FR-10, AC-04…07,
  AC-12; depends: T006; done: states, keyboard/pointer navigation, shortcut listener,
  unmount reset/cleanup, loading guidance, coarse-pointer targets and non-panel mounting
  implemented; desktop/mobile/tablet e2e and axe pass.
- [x] T008 — Wire triggers in `AppHeader.vue` (wide) and `NavSidebar.vue` (narrow), and
  mount non-panel dialog in `AppShell.vue`; IDs: FR-01, AC-01; done: e2e and panel exclusion
  tests pass, including shared shortcut ARIA constant and coarse touch size.
- [x] T009 — Add Playwright coverage in `frontend/e2e/GlobalSearchDialog.spec.ts`;
  IDs: AC-01…12; depends: T007/T008; done: desktop 12 passed/1 mobile-only skipped,
  mobile 3 passed/1 desktop-only skipped (device/settings/automation/integration navigation,
  keyboard wrap/reset/hover/active-Enter/focus, loading/failure/offline/no-match, mobile
  390+320 sheet/touch/font/focus-return, coarse tablet targets, unmount/panel reset,
  desktop+mobile axe); layout desktop 2 + mobile 2 passed.

## Handoff

- [x] T010 — Update user/programme docs and version metadata (`README.md`,
  `specs/README.md`, `docs/improvement-plans/README.md`, `docs/improvement-plans/04-frontend-ui.md`,
  `frontend/package.json` and lockfile `3.19.0`); gates: NH-01/04; done: docs updated and
  auto-updated `frontend/components.d.ts` retained.
- [x] T011 — Run verification (`npm test -- --runInBand`, `npm run lint`,
  `npm run build`, `npm run type-check:e2e`, targeted Playwright desktop/mobile, layout/axe);
  gates: NH-05/FE verification; done: 20 new tests + readiness test pass, e2e desktop
  12 passed/1 skipped + mobile 3 passed/1 skipped, layout desktop 2/2 + mobile 2/2, lint
  0 errors, build/type-check pass; full Jest 1402 passed with 6 unrelated Node-18
  environment failures documented in plan.
- [x] T012 — Review final diff against acceptance/rules (FE-01…05, NH-01…06), update
  status/evidence and report unresolved findings; gates: NH-05/NH-06; done: initial,
  follow-up and final independent review findings addressed with regression tests/docs;
  final reviewer confirmation: no findings — clear to create PR.
