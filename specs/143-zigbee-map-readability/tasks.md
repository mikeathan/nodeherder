# Tasks: Zigbee mesh map readability and focus

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Resolve spec scope, assumptions and questions in `specs/143-zigbee-map-readability/spec.md`; IDs: FR-01–06, AC-01–08; done: Q1–Q4 resolved, frontend-only scope recorded.
- [x] T002 — Record constitutional/component rule design checks in `plan.md`; IDs: NH-01–06, FE-01–05; depends: T001; done: Constitution Check table populated (execution checks pending).

## Coverage and implementation

- [x] T003 — Add companion domain regressions in `frontend/src/__tests__/domain/zigbee/mesh-map.test.ts` for grouped connections, parent-aware layout/labels and deterministic ordering; IDs: FR-01–03, NFR-01, AC-01–03; done: failing tests confirmed before implementation where feasible.
- [x] T004 — Implement grouped connection model, summary/weak-link grouping and deterministic parent-aware layout in `frontend/src/domain/zigbee/mesh-map.ts`; IDs: FR-01, FR-02, AC-01, AC-02; depends: T003; done: domain tests pass.
- [x] T005 — Implement collision-aware label placement and focus helper support in `frontend/src/domain/zigbee/mesh-map.ts`; IDs: FR-03, AC-03, AC-04; depends: T003/T004; done: domain tests pass.
- [x] T006 — Implement focus/trace state, layered SVG rendering, clear interactions, grouped diagnostics/details and visual hierarchy in `frontend/src/components/zigbee/ZigbeeMeshMap.vue`; IDs: FR-04–06, NFR-02, AC-03–08; depends: T004, T005; done: component builds and targeted browser tests pass.
- [x] T007 — Add dense reciprocal/weak fixture browser regressions in `frontend/e2e/ZigbeeMeshMap.spec.ts`; IDs: AC-01–08, SC-01; depends: T006; done: desktop/mobile Playwright assertions pass and existing map regressions remain green.
- [x] T008 — Update spec/plan/tasks evidence, `specs/README.md` status and frontend MINOR version metadata if required; IDs: NH-01, NH-04, NH-05; depends: T007; done: artifacts trace actual results and docs/lockfile are consistent.

## Verification and handoff

- [x] T009 — Run targeted Jest companion suite, existing affected map/DevicesLens browser suites (desktop + mobile), lint, build and e2e type-check; IDs: NH-05, SC-01; depends: T006–T008; done: exact commands/results recorded in `plan.md`.
- [x] T010 — Review final diff against applicable FE/NH rules and report unresolved findings; IDs: NH-01–06, FE-01–05; depends: T009; done: independent reviewer completed; findings below addressed.
- [x] T011 — Fix independent review findings: section-wide Escape clear, focus-visible dim override, isolated-router grouping, collision-safe fallback placement, full focused names, traced/non-colour legend, duplicate weakest-LQI presentation and stale comments/index count; IDs: FR-02, FR-03, FR-05, AC-02, AC-05, AC-07; depends: T010; done: domain + browser regressions added and passing.
- [x] T012 — Re-run targeted/full Jest, lint, build, type-check:e2e and affected Playwright suites after review fixes; IDs: NH-05, SC-01; depends: T011; done: results recorded in `plan.md`.
