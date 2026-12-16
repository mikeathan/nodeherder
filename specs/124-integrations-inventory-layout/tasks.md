# Tasks: Integrations inventory layout and two-step setup

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks passed; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and includes
paths, dependencies and completion evidence.

## Coverage and implementation

- [x] T001 — Add display state/reason/search helpers and attention summary in
  `frontend/src/domain/integrations/connection-board.ts`; add/adjust unit coverage in
  `frontend/src/__tests__/domain/integrations/connection-board.test.ts`.
  IDs: AC-01, AC-02, AC-05, AC-11; depends: spec/plan; done: Jest `connection-board.test.ts` passed.
- [x] T002 — Add draft unhide support and tests in
  `frontend/src/composables/integrations/useConnectionBoardLayout.ts` and
  `frontend/src/__tests__/composables/integrations/useConnectionBoardLayout.test.ts`.
  IDs: AC-17; depends: T001; done: Jest `useConnectionBoardLayout.test.ts` passed.
- [x] T003 — Add optional dialog back affordance in `frontend/src/components/ui/UiDialog.vue`
  and wire step state/title/back in `ConnectionCatalogDialog.vue`.
  IDs: AC-19, AC-22; depends: T001; done: E2E dialog/back checks passed.
- [x] T004 — Convert `IntegrationCatalog.vue` and `IntegrationTypeCard.vue` to the two-step
  catalog flow and remove hidden integrations from the dialog.
  IDs: AC-19–22; depends: T003; done: E2E setup/back/hidden-absence checks passed.
- [x] T005 — Rework `ConnectionsPage.vue`: summary, attention section, responsive split
  layout, type rail, desktop/mobile toolbars, hidden panel and empty/error states.
  IDs: AC-01–04, AC-08, AC-12–15, AC-17; depends: T001, T002; done: Connections E2E passed.
- [x] T006 — Rework `ConnectionBoard.vue` and `IntegrationEntry.vue` into the desktop
  inventory table and narrow card layout with status/actions semantics.
  IDs: AC-04–10, AC-15; depends: T001, T005; done: Connections desktop/mobile E2E passed.
- [x] T007 — Update `frontend/e2e/support/ui.ts` helpers and `frontend/e2e/ConnectionsPage.spec.ts`
  selectors/flows; add coverage for mobile selects, attention filter, hidden panel and two-step
  dialog. IDs: AC-01–22; depends: T004–T006; done: full desktop and mobile E2E suites passed.
- [x] T008 — Run full required checks and record actual evidence in `plan.md`/`tasks.md`:
  `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, and
  affected browser specs (desktop + mobile). IDs: FR-07, NFR-01–02, SC-01; depends: T001–T007;
  done: Node v24.24.0 — Jest 187 suites/1317 tests passed; lint 0 errors (116 pre-existing warnings);
  build passed; E2E desktop 288 passed/9 skipped; mobile 113 passed.
- [x] T009 — Final diff/constitution review against spec/plan; record findings or confirm none
  before PR creation. IDs: all; depends: T008; done: self-review completed, no blocking findings;
  minor review fixes (provider separator, hidden-restore focus, accurate attention copy) applied
  and rechecked before PR.
