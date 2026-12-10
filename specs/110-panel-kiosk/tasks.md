# Tasks: Panel kiosk controls

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate. Mark done only
with recorded evidence.

## Preparation

- [x] T001 — Resolve Q1–Q3 and record the design in `plan.md`; IDs: NH-01; done:
  decisions recorded 2026-12-10 (local PIN, opt-in e2e SW, wake lock default on).
- [x] T002 — Recheck the Constitution Check rows; IDs: NH-01…NH-06, FE-01…05;
  done: plan table updated.

## Implementation

- [x] T003 — Add the kiosk domain helpers and composables; paths:
  `frontend/src/domain/panel-kiosk.ts`, `frontend/src/composables/usePanelKiosk.ts`,
  `frontend/src/composables/useWakeLock.ts`; IDs: FR-01, FR-02, AC-01…AC-10;
  done: domain unit test passes.
- [x] T004 — Add the kiosk and exit dialogs and wire Panel mode; paths:
  `frontend/src/components/panel/PanelKioskDialog.vue`,
  `frontend/src/components/panel/PanelExitDialog.vue`,
  `frontend/src/components/panel/PanelMode.vue`,
  `frontend/src/components/ui/icons.ts`; IDs: FR-01, FR-02, NFR-01;
  done: panel e2e cases added.
- [x] T005 — Add PNG/maskable icons and manifest links; paths:
  `frontend/public/icons/*`, `frontend/public/manifest.webmanifest`,
  `frontend/index.html`; IDs: FR-03, AC-11; done: icons generated from the SVG
  geometry; manifest lists 192/512/maskable.
- [x] T006 — Add the static-only service worker and production registration; paths:
  `frontend/public/sw.js`, `frontend/src/utils/service-worker.ts`,
  `frontend/src/main.ts`; IDs: FR-04, AC-12…AC-15; done: bypass list reviewed.
- [x] T007 — Version bump and index updates; paths: `frontend/package.json`,
  `frontend/package-lock.json`, `specs/README.md`; IDs: versioning; done: 3.7.0 recorded.

## Handoff

- [x] T008 — Run `npm test -- --runInBand` (including the new domain test); IDs:
  AC-01…AC-10; done: 184 suites / 1271 tests under Node 24; Node 18 environment failures documented.
- [x] T009 — Run `npm run lint`, `npm run build`, `npm run type-check:e2e`; IDs:
  NFR-01/02, AC-11; done: exact results.
- [x] T010 — Run `npm run test:e2e:desktop` for panel/home/automation/device coverage;
  IDs: AC-06…AC-13; done: desktop 250 passed / 9 skipped; mobile 95 passed.
- [x] T011 — Final diff/constitution review; gates: NH-01/NH-03/NH-05, FE-04/FE-05;
  reopened after branch review; re-run below.
- [x] T012 — Require the current PIN to change/remove the exit lock, guard every route
  leave (internal links and browser back), and surface wake-lock/save errors; IDs:
  AC-04, AC-06, AC-10; done: panel e2e coverage added and passing.
- [x] T013 — Add JSDoc to the new exported functions/composables, salt the PIN digest
  with an FNV fallback, and version the service-worker cache by app version; IDs:
  NFR-01, AC-08, AC-12…AC-15; done: lint/build and offline test pass.

## Results (2026-12-10)

- `panel-kiosk.test.ts`: 4/4 pass; full Jest under Node 24: 184 suites / 1271 tests
  pass; `npm run lint` 0 errors; `npm run build` and `npm run type-check:e2e` pass.
- Desktop browser suite: 250 passed / 9 skipped, including current-PIN, route-guard,
  wake-lock and offline-shell cases; mobile: 95 passed. Existing manifest assertion
  updated for the new PNG/maskable icons.
- Fixed after review: settings PIN-change bypass, route/browser-back bypass, wake-lock
  request race/rejection reporting, salted PIN fallback, cache versioning, JSDoc and
  silent save failures.
- Unrun: a physical wall tablet/wake-lock check and installed-PWA update/rollback on a
  real device. The browser tests use a wake-lock stub and a `?sw=1` preview build.
