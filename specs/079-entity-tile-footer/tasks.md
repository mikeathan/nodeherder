# Tasks: Entity tile footer shows only report age

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Locate the Home tile footer and freshness presentation; IDs: AC-01..05; done:
  `EntityTile.vue` `.nh-tile-meta` + `FreshnessLabel`.
- [x] T002 — Check FE rules in the plan; IDs: gate; done: PASS.

## Implementation

- [x] T003 — Remove the device name from the footer and its styles; IDs: AC-01, FR-01;
  paths: `frontend/src/components/entity/EntityTile.vue`; done: diff review.
- [x] T004 — Show a decorative clock icon, screen-reader "Last seen" context and the existing
  short `FreshnessLabel`; IDs: AC-02, AC-03, AC-05, FR-02, FR-03; done: template/style review.
- [x] T005 — Add the footer browser assertion; IDs: AC-01..05; paths:
  `frontend/e2e/EntityTile.spec.ts`; done: desktop + mobile pass.
- [x] T006 — Confirm no device/command/freshness logic changed; IDs: FR-04; done: diff shows
  presentation and test only.

## Verification

- [x] T007 — `npm run lint`, `npm run type-check:e2e`, `npm run build`; IDs: AC-04, NFR-01;
  done: 0 lint errors (existing warnings), type-check and build pass.
- [x] T008 — `npx playwright test e2e/EntityTile.spec.ts` desktop and mobile; IDs: SC-01;
  done: 2/2 each.
- [x] T009 — Run `e2e/home.spec.ts` desktop and mobile for layout regressions; IDs: AC-04,
  FE-04; done: 15/15 each.
- [x] T010 — Final diff review and record results; gate: NH-05/FE-04; done: presentation-only
  change; lint/type-check/build pass; browser specs pass.
