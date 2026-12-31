# Tasks: Home card footer age, cleaner group headers and binary readouts

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Implementation

- [x] T001 — Tests for binary labels and footer/no-button/header cleanup in `exposes.test.ts`,
  `EntityTile.spec.ts`, `home.spec.ts`; IDs: AC-01–AC-05.
- [x] T002 — Move stale age to muted footer and remove Open action in `QuietReadingCard.vue`;
  IDs: AC-01/AC-02/AC-04.
- [x] T003 — Remove section stale badge and chevron from `QuietSections.vue`; IDs: AC-03.
- [x] T004 — Update binary labels in `exposes.ts`; IDs: AC-05.

## Verification

- [x] T005 — Run focused Jest, lint, build, type-check:e2e, build:e2e; desktop/mobile Home +
  EntityTile; desktop/mobile axe checks for layout/GlobalSearch/EntityTile; record results below.

## Verification evidence

- **Focused Jest:** `history.service.test.ts` + `quietReading.test.ts` + `exposes.test.ts` + `useQuietSparkline.test.ts` — 4 suites / 50 tests passed (binary semantics incl Gas/Water leak alarm/Unknown, safety set, footer geometry/contrast, 429 retry + cancellation).
- **Static:** `npm run lint -- --quiet` passed; `npm run build`, `npm run build:e2e`, `npm run type-check:e2e` passed.
- **Browser:** desktop `e2e/home.spec.ts` + `e2e/EntityTile.spec.ts` 33/33 passed; mobile 14/14 passed. Covers muted transparent `.q-foot` age (geometry + 4.5:1 contrast), wide-role footer placement, no header age chip, fresh cards no footer, no section stale badge/chevron, active Water leak card showing full `Leak`, no `Open` button, not clipped and opening details, non-null unknown binary muted/no dot, header Focus click/keyboard.
- **Accessibility:** desktop `layout.spec.ts` main routes axe + `GlobalSearchDialog.spec.ts` axe passed; mobile `GlobalSearchDialog.spec.ts` axe passed.
- **Review follow-up:** fixed wide-role footer wrapping (with phone reset), shared `SAFETY_BINARY_SEMANTICS` across Quiet cards while leaving EntityTile unchanged to honor scope, added bounded one-retry handling for the four-per-second history rate limit, corrected Energy no-chart locator, expanded starting/disabled/offline/old-stale coverage, documented accepted footer row height growth, bumped MINOR to `3.41.0`, and updated kiosk docs/spec plans.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical tablet/phone soak.
