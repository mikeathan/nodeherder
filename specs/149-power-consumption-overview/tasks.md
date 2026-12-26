# Tasks: Power consumption overview

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and records completion evidence. Synthetic fixtures only; no real household devices or broker were used.

## Preparation

- [x] T001 — Resolve placement question in `spec.md`/`plan.md`; IDs: FR-01; done: maintainer confirmed Home → `Power` lens (`/power` redirect/default view), generic sensor/gauges/charts scope recorded.
- [x] T002 — Check parent/frontend rules and existing history/energy contracts; IDs: NH-01…06, FE-01…05; done: design uses existing per-device history contract, read-only lens and bounded local preference; plan Constitution Check reviewed.

## Coverage and implementation

- [x] T003 — Add generic sensor classification, unit conversion, freshness/readings, live gauges, exclusion preference and domain tests in `frontend/src/domain/power/sensors.ts`, `frontend/src/__tests__/domain/power/sensors.test.ts`, `frontend/src/utils/units.ts`, `units.test.ts`; IDs: FR-02…04, AC-02…AC-07; done: unit factors/classification, power/energy/current/voltage/frequency/power-factor/apparent/reactive, period markers, freshness/offline/missing and exclusion tests pass.
- [x] T004 — Add counter aggregation, bucket/share rules and domain tests in `frontend/src/domain/power/overview.ts`, `overview.test.ts`; IDs: FR-05, AC-10, AC-11; done: kWh/Wh conversion, reset/gap/flat-zero/aggregated-last, partial buckets and contribution share/tail tests pass.
- [x] T005 — Add history orchestration in `frontend/src/composables/usePowerOverview.ts` with batched requests, range fencing, cancellation/release, per-sensor error/retry and offline behavior; IDs: FR-06/07, AC-08, AC-09, AC-12; done: `usePowerOverview.test.ts` 3/3 passes covering discovery/live/exclusions, failure/range cancellation/late reply, retry and offline/reconnect.
- [x] T006 — Implement Home `Power` lens and presentational gauges/bar chart/ring/sensor history in `frontend/src/components/home/PowerLens.vue`, `frontend/src/components/power/*`, `GroupDashboard.vue`, `router/index.ts`, `domain/default-view.ts`; IDs: FR-01, FR-03, FR-06, FR-08, AC-01…AC-15; done: `/power` redirect/tab/pin, responsive rows, adaptive gauges, bucket bar chart, contribution ring, on-demand line/bar sensor history, states and links implemented.
- [x] T007 — Add browser coverage in `frontend/e2e/PowerLens.spec.ts` and add `/groupdashboard?lens=power` to `frontend/e2e/layout.spec.ts`; IDs: AC-01…AC-15; done: generic gauges/summaries/charts/rows, exclusion persistence, failure retry, period/custom/sensor history, mobile geometry and desktop axe covered.
- [x] T008 — Bump version and update docs/status (`frontend/package.json`/lock to `3.28.0`, `specs/README.md`, `docs/improvement-plans/09-features.md`, `docs/improvement-plans/README.md`, spec/plan); IDs: NH-01/04; done: version/lock and documentation updated.

## Handoff

- [x] T009 — Run planned checks; gate: NH-05; done: targeted Jest 83/83, build, type-check:e2e and targeted lint pass; full Jest 1492 passed with 6 pre-existing failed suites; Playwright desktop PowerLens 3/3 + overview 6/6 + home lens 1/1, mobile PowerLens/layout 2/2, desktop axe 1/1 after contrast fix; exact commands recorded in `plan.md`.
- [x] T010 — Review diff and risks; IDs: AC-04, AC-07, AC-08, AC-13; done: no backend/API/storage/auth/dependency changes; only validated sensor-reference preferences persisted; contrast tokens fixed; remaining risks (history fan-out, per-browser exclusions, deferred cost/aggregate endpoint) recorded in plan.
- [x] T011 — Final spec/plan/task consistency and evidence; gates: NH-01/04/05; done: AC-01…AC-15 mapped to tests/manual states, actual results recorded without claiming maintainer approval.
