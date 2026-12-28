# Tasks: Positions history clarity, mobile layout and heatmap truth

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks)

## Preparation

- [x] T001 — Write spec/plan for the Positions clarity scope; IDs: NH-01; done: `spec.md`, `plan.md`.
- [x] T002 — Check applicable rules in `plan.md`; depends: T001; done: constitution table filled.

## Coverage and implementation

- [x] T003 — Update and add domain tests in `frontend/src/__tests__/domain/spatial/playback.test.ts`
  (duplicates preserved, marks unique) and `positions-strip.test.ts` (recorded positions total);
  IDs: AC-15; done: targeted Jest 59/59 pass.
- [x] T004 — Update `domain/spatial/playback.ts`, `positions-strip.ts`, `positions-labels.ts`,
  `positions-playback.ts`, `analytics.ts`; IDs: AC-05/07/08/09/15; done: unit tests pass.
- [x] T005 — Update `usePositionsHistory.ts` lazy heatmap/freshness/refresh and its unit tests;
  IDs: AC-10/11/12; done: `usePositionsHistory.test.ts` 8 tests pass.
- [x] T006 — Restyle/restructure `SpatialPositions.vue`, `SpatialViewer.vue`,
  `PositionsTransport.vue`, `PositionsCoverageBar.vue`, `PositionsSessionRail.vue`,
  `SpatialCanvas.vue`; IDs: AC-01..AC-13; done: build/lint pass, browser walk passes, screenshots
  reviewed at 1440 and 390.
- [x] T007 — Backend newest-session truncation + test in `internal/api/spatial_history_test.go`;
  IDs: AC-14; done: `go test ./internal/api` pass.
- [x] T008 — Update browser walk in `frontend/e2e/devices.spec.ts` for collapsed View controls
  and add assertions for readout, preview, legend, mobile order, touch-action; IDs:
  AC-01..AC-13; done: desktop + mobile projects pass.

## Handoff

- [x] T009 — Run frontend Jest, lint, build, type-check:e2e; backend build/test; affected browser
  spec; record actual results in `plan.md`; gates: NH-05; done: results recorded with environment
  limits (unrelated Jest suites, root-owned `backend/data`).
- [x] T010 — Audit diff, public JSDoc/comments, spec index entry; gates: NH-01/04/05; done:
  index row added; exported helpers and new props documented.
