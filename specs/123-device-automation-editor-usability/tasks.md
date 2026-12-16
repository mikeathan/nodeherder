# Tasks: Device automation editor usability (sentence builder)

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Record concept-A decision, scope/exclusions and rules in `spec.md`/`plan.md`;
  IDs: NH-01, Q-01..03; done: artifacts created before production edits.
- [x] T002 — Add/extend companion Jest tests in
  `frontend/src/__tests__/domain/automation.test.ts` for event-condition lookup/alignment
  and wording-sensitive validation summaries; IDs: FR-02, AC-01..04; depends: T001;
  done: added `matchingEventCondition`/`setDeviceTriggerProperty` and folded-event
  `describeTrigger` coverage; initial helper tests failed before the exports existed.

## Coverage and implementation

- [x] T003 — Add pure event-condition helpers and friendlier condition comparison labels
  in `frontend/src/domain/automation.ts` and `frontend/src/components/automations/editor/options.ts`;
  IDs: FR-02, FR-03; depends: T002; done: 35 domain tests pass; non-matching/empty legacy
  cases preserve prior conditions and `changes` behavior.
- [x] T004 — Restructure `frontend/src/components/automations/editor/AutomationEditor.vue`
  with full-width header, Rule summary, main/rail grid, Health/History card, Advanced &
  payload with confirmed Delete, save-bar state, and concept-A shared CSS; add
  `RuleSettingsCard.vue` replacing `ScheduleCard.vue`; IDs: FR-01, FR-04, FR-05, FR-06,
  AC-05..07, AC-09, AC-10; depends: T003; done: settings/health/history/delete flows and
  responsive styling implemented; `useAutomations.runSummary` exposes existing getter.
- [x] T005 — Rework `TriggerCard.vue` for kind segmented choice, event-first device WHEN
  controls, inline event errors, Only-if entries with mapped move/remove and explanatory
  empty states; restyle `ConditionRow.vue` while preserving labels/roles; IDs: FR-02,
  AC-01..04, AC-10; depends: T003; done: event-first/sun/legacy flows work without
  changing payload on open/unchanged save.
- [x] T006 — Update `ActionCard.vue`, `actions/SetValuesAction.vue`,
  `actions/StepAction.vue`, `actions/PresetAction.vue`, `actions/NotifyAction.vue` for
  plain-language labels/helpers and collapsed wait/send options with descriptive summary;
  IDs: FR-03, AC-03, AC-08; depends: T003; done: all action fields remain editable and
  payload-equivalent.
- [x] T007 — Update `frontend/e2e/support/ui.ts` and `frontend/e2e/automations.spec.ts`
  for the new labels/roles; cover event-first trigger, round-trip/sun/notify/orphan,
  settings/health/history/delete and editor responsive geometry; IDs: all ACs, NFR-01/02;
  depends: T004–T006; done: desktop + mobile targeted specs pass; editor width loop
  (320/390/768/1280) no overflow.
- [x] T008 — Update `specs/README.md` entry and record implementation/verification
  evidence in this task list; IDs: NH-01/NH-05; depends: T007; done: docs/evidence updated.

## Handoff

- [x] T009 — Run frontend checks (`npm test -- --runInBand`, `npm run lint`,
  `npm run build`, `npm run type-check:e2e`) and targeted Playwright automation specs on
  desktop + mobile; gate: NH-05; depends: T007; done:
  - Toolchain: `.nvmrc` Node 24 via `npx -y node@24`; system Node 18 not used for final checks.
  - `npm test -- --runInBand --silent`: 187 suites, 1314 tests PASS.
  - `npm run lint`: 0 errors, 116 pre-existing warnings; no warnings in changed files.
  - `npm run build`: PASS.
  - `npm run type-check:e2e`: PASS.
  - `npm run build:e2e` + `npx playwright test e2e/automations.spec.ts e2e/layout.spec.ts --project=desktop`:
    16 tests PASS (automations 12 incl. new editor settings/health/layout test; layout 4
    incl. no-overflow sweep and axe route scan).
  - `npx playwright test e2e/automations.spec.ts --project=mobile`: 8 tests PASS.
  - Visual check: captured desktop 1440px and fresh mobile 390px screenshots of seeded
    editor; layout/labels/helper text reviewed; sticky save bar and mobile stacking no overflow.
  - Backend tests/checks: UNRUN — no backend files changed; no device commands used outside
    the existing isolated browser fixture.
- [x] T010 — Review final diff for FE-04/FE-01/02/03/05, payload round-trip, responsive
  overflow, stale CSS/comments, JSDoc on changed public functions and rule compliance;
  gate: NH-01/02/04/05/06; depends: T009; done: independent review findings resolved —
  duplicate-property rename now reuses the existing condition/no empty rename, global
  `.nh-help` and `.nh-block-head` CSS leaks removed, Run now eligibility/History copy and
  spec aligned with existing manual-run rules, false wording corrected, `describeTriggerParts`
  folds matching conditions consistently, and `useAutomations` public methods have JSDoc.
  Version bumped to MINOR `3.9.0` in `frontend/package.json` and lockfile root for the
  user-visible editor capability; checks rerun after fixes (Jest 1314, lint/build/type-check,
  Playwright desktop 16 + mobile 8 pass); no unresolved findings.
