# Tasks: Automation view switcher (Cards, List, Compact)

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm affected paths, rules and existing spec 121/122 constraints;
  record spec/plan before production edits; IDs: NH-01, FR-01..06; done: spec 132
  and plan recorded before source edits.
- [x] T002 — Add domain view helper and Jest coverage; IDs: FR-01, AC-02/03/05;
  done: `automation-view.test.ts` 5 tests pass.
- [x] T003 — Add view-switch, shared row enable/actions/meta and Cards/List/Compact
  item components; IDs: FR-02..06, AC-01..16; done: focused components added,
  cards keep existing hooks and styles.
- [x] T004 — Wire `AutomationList.vue` to URL-backed reactive view, toolbar
  switcher, transition and responsive layout; IDs: FR-02, FR-05, AC-01..05/13/14;
  done: route-query view via `router.replace`, always-visible switcher, reduced-
  motion-aware swap transition and container-query rows.
- [x] T005 — Extend Playwright automation coverage for switching, reload and
  direct-URL state, filtering, action parity, unready rows, coarse targets,
  column alignment and responsive geometry; IDs: AC-01..16; done: 2 new view
  tests plus list/compact checks in orphan test; alignment uses fixed Run slot
  and column-edge spread assertions at 1280 px.
- [x] T006 — Update `specs/README.md` and record evidence; IDs: NH-01/NH-05; done.

## Handoff

- [x] T007 — Run checks with Node 24: `npm test -- --runInBand` (194 suites / 1379
  tests PASS), `npm run lint` (0 errors, 112 pre-existing warnings; no new changed-
  file warnings), `npm run type-check:e2e` PASS, `npm run build` PASS, and
  `vite build --mode e2e` + Playwright `e2e/automations.spec.ts e2e/layout.spec.ts`
  (32 passed, desktop + mobile, including axe route scan); gate: NH-05.
- [x] T008 — Review diff for FE-01..05, accessibility, alignment, overflow, stale
  CSS and JSDoc; done: desktop 1440 px and phone 360/390 px screenshots reviewed;
  compact WHEN/THEN groups keep labels with values, controls align in stable
  columns across rows (reserved Run slot when unavailable); no unresolved findings.
