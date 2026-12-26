# Tasks: Power lens summary clarity for sources and recorded periods

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Record source attribution and period-loading defects in `spec.md`; IDs:
  FR-01..03, NFR-01; done: spec 150 written before code.
- [x] T002 — Check applicable frontend/constitution rules in `plan.md`; depends: T001;
  done: NH/FE checks recorded; execution evidence pending.

## Coverage and implementation

- [x] T003 — Add domain source metadata regression in
  `frontend/src/__tests__/domain/power/sensors.test.ts`; IDs: AC-01, AC-03, AC-04;
  depends: T002; done: focused Jest tests pass with source metadata.
- [x] T004 — Extend `LiveQuantitySummary`/`summarizeLiveQuantities` in
  `frontend/src/domain/power/sensors.ts` and render sources in
  `frontend/src/components/power/PowerGauge.vue`; IDs: FR-01; depends: T003; done:
  domain test passes and accessible/visual caption includes source names.
- [x] T005 — Add included counter source links, Recorded consumption section/Period
  placement and pending-total hiding in `frontend/src/components/home/PowerLens.vue`;
  IDs: FR-02, FR-03; depends: T004; done: links use device-history route, pending shows
  `—`, live gauge copy separates current readings.
- [x] T006 — Update Playwright assertions and add delayed-history loading regression in
  `frontend/e2e/PowerLens.spec.ts`; IDs: AC-01..07; depends: T005; done: desktop 6/6
  and mobile 2/2 Power lens tests pass.

## Handoff

- [x] T007 — Run frontend checks; gate: NH-05; done: exact commands/results recorded in
  `plan.md`, including six unrelated full-Jest environment/date failures.
- [x] T008 — Review diff against FE-01..04 and responsive/accessibility behavior;
  IDs: AC-01..07; done: final evidence recorded without claiming maintainer approval.
- [x] T009 — Address follow-up review: hide Partial coverage while history is pending,
  cap visual gauge source lists at three names per group with a remaining count while
  keeping all names in the aria label, and refresh the spec index header; IDs: AC-04,
  AC-06; done: changed-file lint, targeted Jest 39/39, build/type-check and Power lens
  Playwright 8/8 pass.
