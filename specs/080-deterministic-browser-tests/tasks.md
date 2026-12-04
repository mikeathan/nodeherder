# Tasks: Deterministic browser tests

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Read plan 10 E2E-03…E2E-05 and the mock/timer code; IDs: FR-01; done: ws.mjs/routes.mjs/fixtures reviewed.
- [x] T002 — Check frontend rules in `plan.md`; IDs: gate; done: PASS.

## Coverage and implementation

- [x] T003 — Add e2e mode flag and connected-client registry; IDs: AC-01, AC-05; paths: `frontend/tools/server/{config,ws}.mjs`; done: `node --check`.
- [x] T004 — Add explicit `__test` push routes and versioned reset; IDs: AC-02…AC-04, AC-06; paths: `frontend/tools/server/routes.mjs`, `frontend/tools/server/routes.test.mjs`; done: route test covers every push and the versioned reset.
- [x] T005 — Make resets assert success and add push/readiness helpers; IDs: AC-06, AC-07, AC-13; paths: `frontend/e2e/support/fixtures.ts`; done: reset failures throw.
- [x] T006 — Replace periodic waits in home with explicit pushes; IDs: AC-02; paths: `frontend/e2e/home.spec.ts`; done: home dashboard spec green.
- [x] T007 — Replace `networkidle` and fixed sleeps; IDs: AC-12…AC-14; paths: Settings/layout/devices/ConnectionsPage specs; done: grep clean.
- [x] T008 — Add virtual time for confirmation, permit and ESPHome timers; IDs: AC-08…AC-10; paths: ExposeControl/StatusBanners/devices specs; done: targeted runs green.
- [x] T009 — Wait for the visible captured state in the spatial story; IDs: AC-11; paths: `frontend/e2e/devices.spec.ts`; done: devices suite green.
- [x] T013 — Remove unnecessary 60–90 s overrides; mark the 50-cycle leak case `test.slow()`; IDs: AC-12; paths: home/devices/EntityViewDialog specs; done: targeted runs green.

## Handoff

- [x] T010 — `node --check`, `npm run type-check:e2e`, `npm run lint`; done: pass.
- [x] T011 — Affected Playwright specs and full desktop suite; IDs: SC-01; done: full desktop suite green (see plan table).
- [x] T012 — Update plan 10, the improvement-plan index and `docs/ci.md`; gates: NH-01/05; done: statuses updated.
