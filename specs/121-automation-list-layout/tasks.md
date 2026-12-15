# Tasks: Automation list responsive card layout

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm affected UI/test paths and rules; IDs: NH-01/FE-04; done: spec/plan recorded.

## Coverage and implementation

- [x] T002 — Add responsive layout regression in `frontend/e2e/automations.spec.ts`;
  IDs: AC-01..03/NFR-01; depends: T001; done: test covers mobile/desktop geometry and coarse targets.
- [x] T003 — Restructure rows in `frontend/src/components/automations/AutomationList.vue`;
  IDs: FR-01; depends: T002; done: mobile/desktop card layout test passes.
- [x] T004 — Fix switch centering and coarse hit area in `frontend/src/components/ui/UiToggle.vue`;
  IDs: FR-02/AC-02; depends: T002; done: toggle geometry and touch assertions pass.
- [x] T005 — Update docs/spec index; IDs: NH-01; depends: T003/T004; done: `specs/README.md` lists 121.

## Handoff

- [x] T006 — Run Jest, lint, build, type-check:e2e and automations/layout Playwright checks;
  gate: NH-05; done: Node 24 Jest 187 suites/1301 tests PASS, lint 0 errors, type-check:e2e PASS,
  `vite build` PASS, automations 16 passed, ActivityFeed/overview/layout 14 passed,
  DeviceDashboard 7 passed.
- [x] T007 — Review diff for FE-04 accessibility, responsive overflow and stale CSS;
  IDs: NFR-01/02; done: automated geometry/axe checks pass; mobile/desktop screenshots reviewed.
