# Tasks: Wireless device detail page and distinguishing identifiers

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete locally (maintainer review pending)

## Preparation

- [x] T001 — Record scope, exclusions, and acceptance in `spec.md`/`plan.md`; IDs: NH-01; done: spec 128 written before production edits.
- [x] T002 — Confirm available snapshot fields (`key`, `kind`, `firstSeen`, `packets`) and component ownership; IDs: NH-04, FE-01/02; done: no backend/contract change needed.

## Coverage and implementation

- [x] T003 — Add `identityIdentifier` helper and Jest coverage in `presentation.ts`/`presentation.test.ts`; IDs: FR-02, AC-05..08; depends: T002; done: targeted Jest passes (7 suites / 193 tests including new cases).
- [x] T004 — Render full-width detail as main view with Back to devices/Escape and focus transfer in `WirelessViewer.vue`/`ObservationFocus.vue`; remove split layout and unused row/list selection props; IDs: FR-01, AC-01..04, AC-10; depends: T002; done: passed local build/type-check and Playwright desktop/mobile cases.
- [x] T005 — Show identifier in rows/details, raw key and First seen facts, accessible row names in `ObservationRow.vue`/`ObservationFocus.vue`; IDs: FR-02, AC-05..09; depends: T003/T004; done: Playwright assertions and Jest unit tests pass.
- [x] T006 — Update `wireless.spec.ts` navigation, identifier, focus, and responsive detail coverage; IDs: FR-01..03, AC-01..12; depends: T004/T005; done: Playwright wireless desktop 15/15, mobile 2/2 pass.
- [x] T007 — Bump frontend MINOR version to 3.14.0 and update `specs/README.md` index; IDs: versioning, NH-01; done: package metadata, lockfile root and index updated.
- [x] T010 — Expose additive optional `serviceUUIDs`/`appearance`/`appleType` from BLE decoder through model/snapshot/enrichment with bounded merge and tests; IDs: FR-04, AC-13/14, BE-01/03/04/05; done: Go targeted tests/vet/race pass.
- [x] T011 — Validate additive metadata in frontend contract, map to readable labels/hints/facts and update mock fixture/tests; IDs: FR-02/04, AC-05..09/13/14, FE-02/03; done: Jest contracts/presentation tests and Playwright wireless cases pass.
- [x] T012 — Polish UI/UX: human-readable identifier wording, compact beacon IDs, responsive facts grid, un-stretched class badge, readable metadata facts, focus scroll below sticky header; IDs: FR-01..04, AC-05..13, FE-04; done: visual capture + responsive Playwright checks pass.
- [x] T013 — Refine detail signal trace and range gauge visuals; add `signalTrace` unit coverage (bounded smoothing, finite boxes) and Playwright trace/gauge wiring assertions; IDs: AC-15, AC-16, FE-04; done: Jest presentation 72/72, lint/build/type-check pass, wireless desktop 15/15 + mobile 2/2, visual capture checked, independent reviewer findings addressed.

## Handoff

- [x] T008 — Run targeted Jest, full frontend tests, lint, build, type-check:e2e, and wireless Playwright checks; IDs: NH-05, FE-04; done: actual results recorded in plan (full Jest has 6 unrelated environment failures; other checks pass).
- [x] T009 — Review final diff against constitutions/rules and record limitations/checks; IDs: NH-01/03/04/05, FE-01..05, BE-01..05; done: acceptance evidence and unrun checks recorded; no real-device tests run.
