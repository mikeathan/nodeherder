# Tasks: Restored and offline device presentation

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm Q1–Q4 (5 min mains / 1 h battery, “Not reporting”, offline hides
  tile value, no backend change) and record them in `spec.md`; IDs: NH-01; done: approval
  recorded 2026-12-10.
- [x] T002 — Recheck the Constitution Check rows; IDs: NH-01…NH-06, FE-01…05;
  depends: T001; done: plan table updated.

## Implementation

- [x] T003 — Add the pure presentation helper and exported grace constants; paths:
  `frontend/src/domain/devices/presentation.ts`, `frontend/src/composables/useHub.ts`;
  IDs: FR-01, AC-01…AC-05; done: unit tests for all six states.
- [x] T004 — Update the tile, card, dialog and status chip; paths:
  `EntityTile.vue`, `DeviceCard.vue`, `EntityViewDialog.vue`,
  `DeviceStatusChip.vue`, `EntityReadout.vue`, `EntityAdjustment.vue`; IDs: FR-02,
  AC-01…AC-08, AC-12; done: browser assertions.
- [x] T005 — Add not-reporting to summary, overview attention and filters; paths:
  `domain/network.ts`, `domain/overview.ts`, `HomeAttention.vue`,
  `DeviceFilterBar.vue`, `DevicesLens.vue`, `GroupDashboard.vue`; IDs: FR-02,
  AC-09…AC-11; done: unit + browser filter tests.
- [x] T006 — Apply the presentation status to panel surfaces; paths:
  `PanelMode.vue`, `PanelButton.vue`, `PanelDeviceSheet.vue`, `domain/panel.ts`;
  IDs: FR-02; done: panel e2e.
- [x] T007 — Add accessibility/status text and ensure no colour-only signals; paths:
  status components; IDs: FR-04, AC-12; done: labels/roles checked.

## Handoff

- [x] T008 — Run frontend unit tests and type/build/lint checks; IDs: SC-01, NFR-01/02;
  done: exact results.
- [x] T009 — Run desktop and mobile browser suites for Home, Devices, dialog and panel;
  IDs: AC-01…AC-12; done: exact results.
- [x] T010 — Final diff/constitution review; gates: NH-01/NH-02/NH-05, FE-03/FE-04;
  done: findings and residual risks recorded.

## Results (2026-12-10)

- `presentation.test.ts`: all six states and both restore graces pass.
- Network/overview tests cover not-reporting counts, attention ordering, filters and
  no duplication with stale/offline.
- Jest: 185 suites / 1278 tests pass.
- `npm run lint`: 0 errors (115 pre-existing warnings); build and type-check pass.
- Browser suites: desktop 254 passed / 9 skipped; mobile 96 passed. New coverage:
  restored tile/card/dialog, not-reporting filter, panel card/sheet, unknown wording.
- Backend untouched; no backend test rerun (no backend source change).
- Residual: physical tablet wake-lock/PWA checks and maintainer review remain.
