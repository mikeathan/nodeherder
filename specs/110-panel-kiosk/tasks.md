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
  AC-01…AC-10; done: exact result, baseline failures noted.
- [x] T009 — Run `npm run lint`, `npm run build`, `npm run type-check:e2e`; IDs:
  NFR-01/02, AC-11; done: exact results.
- [x] T010 — Run `npm run test:e2e:desktop` for panel/home/automation/device coverage;
  IDs: AC-06…AC-13; done: exact results; mobile unrun with reason.
- [x] T011 — Final diff/constitution review; gates: NH-01/NH-03/NH-05, FE-04/FE-05;
  done: findings and any residual risk recorded.

## Results (2026-12-10)

- `panel-kiosk.test.ts`: 4/4 pass; full Jest under Node 24: 184 suites / 1271 tests
  pass; `npm run lint` 0 errors; `npm run build` and `npm run type-check:e2e` pass.
- Desktop browser suite: 248 passed / 9 skipped, including the new PIN, wake-lock and
  offline-shell cases; mobile: 95 passed. Existing manifest assertion updated for the
  new PNG/maskable icons.
- Unrun: a physical wall tablet/wake-lock check and installed-PWA update/rollback on a
  real device. The browser tests use a wake-lock stub and a `?sw=1` preview build.
