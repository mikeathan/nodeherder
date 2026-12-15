# Tasks: Automation list compact card grid

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Record affected paths, design decision (card grid D, left-aligned
  72rem, no split view) and rules in `spec.md`/`plan.md`; IDs: NH-01, Q-01..03;
  done: spec/plan/tasks created before production edits.
- [x] T002 — Add/extend unit tests for compact trigger parts in
  `frontend/src/__tests__/domain/automation.test.ts`; IDs: FR-03, AC-02/03;
  depends: T001; done: five tests cover device/sun/conditions/notify/step/preset/empty;
  pre-implementation run failed on missing export.

## Coverage and implementation

- [x] T003 — Add synthetic many-automation seed/cleanup support to the Node mock
  fixture (`frontend/tools/server/routes.mjs`, `routes.test.mjs`,
  `e2e/support/fixtures.ts`); update Playwright `frontend/e2e/automations.spec.ts`
  layout coverage for grid alignment, card parts, 320/390/768/1280 widths,
  many-card search/filter/empty state and touch targets; IDs: FR-01..05,
  AC-01..08, NFR-01; depends: T001/T002; done: 6 Node mock tests pass; e2e assertions
  target the new card layout.
- [x] T004 — Add `describeTriggerParts` in `frontend/src/domain/automation.ts`
  and keep `describeTrigger` unchanged; IDs: FR-03; depends: T002; done: Jest
  domain automation 30 tests pass.
- [x] T005 — Restructure `frontend/src/components/automations/AutomationList.vue`
  into the left-aligned 72rem compact card grid with WHEN/THEN rows, full-width
  header, toolbar/search count above four, inline controls and responsive/coarse
  styles; IDs: FR-01, FR-02, FR-04, FR-05, AC-01..08, NFR-01/02; depends:
  T003/T004; done: browser layout and existing automation flows pass.
- [x] T006 — Update `specs/README.md` and mark spec/plan/tasks evidence; IDs:
  NH-01/NH-05; depends: T005; done: artifacts updated truthfully.

## Handoff

- [x] T007 — Run frontend checks (`npm test -- --runInBand`, `npm run lint`,
  `npm run build`, `npm run type-check:e2e`) and targeted Playwright automations +
  layout/axe checks; gate: NH-05; depends: T005; done:
  - Node 24 (`npx -y node@24`) required for `.nvmrc` toolchain; system Node 18
    produced unrelated locale/File Jest failures.
  - `npm test -- --runInBand`: 187 suites, 1306 tests PASS.
  - `node --test tools/server/routes.test.mjs`: 6 tests PASS.
  - `npm run lint`: 0 errors, 116 pre-existing warnings (no new warnings in changed files).
  - `npm run type-check:e2e`: PASS.
  - `npm run build`: PASS.
  - `npm run build:e2e` + `npm run test:e2e:built -- e2e/automations.spec.ts e2e/layout.spec.ts`:
    layout/no-overflow/hamburger/theme checks passed (desktop + mobile, including
    the axe route scan); after adding 768px to the card loop,
    `npm run test:e2e:built -- e2e/automations.spec.ts` passed 18 tests on desktop
    + mobile (including many-card search/grid and 320/390/768/1280 geometry).
- [x] T008 — Review final diff for FE-04 accessibility, responsive overflow,
  stale CSS/comments, public JSDoc and rule compliance; IDs: NFR-01/02; depends:
  T007; done: review fixes applied — same-device target omission now compares
  action/source ids (not friendly names), stale search clears if the list drops
  to four or fewer, and danger run-history hover retains danger colour; visible
  On/Off label and aria names preserved; 44px coarse targets pass; no horizontal
  overflow; `describeTriggerParts` has JSDoc; checks rerun after fixes (Jest 1306
  passed, lint 0 errors, build/type-check:e2e passed, Playwright 24 passed); no
  unresolved code findings.
