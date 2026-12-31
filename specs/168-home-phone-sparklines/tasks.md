# Tasks: Show Quiet card sparklines on phone Home

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Implementation

- [x] T001 — Remove phone chart suppression/prop gate in `QuietSectionCards.vue` and
  `QuietReadingCard.vue`.
- [x] T002 — Update phone Playwright assertions in `home.spec.ts` for visible charts, requests,
  row growth and 320/390 px containment.
- [x] T003 — Bump MINOR to `3.42.0`; run focused Jest/lint/build/type-check/e2e/axe and record
  evidence below.

## Verification evidence

- **Static:** `npm run lint -- --quiet`, `npm run build`, `npm run build:e2e`, `npm run type-check:e2e` passed (version `3.42.0`).
- **Browser:** desktop `e2e/home.spec.ts` + `e2e/EntityTile.spec.ts` 33/33 passed; mobile 14/14 passed. Phone synthetic layout awaits visible charts/requests before measuring, confirms tall/featured Power charts render and tall row is taller than the chartless row, wide remains chartless, chart bounds stay inside cards, and two-column widths/320px containment hold; Option 1 phone block confirms 7 charts / 7 hourly requests, stale footer and ring behavior, plus Focus/mobile geometry. Phone coarse-pointer sparkline margin clears the toggle pseudo hit area without changing touch-tablet spacing.
- **Jest:** focused `history.service.test.ts` + `quietReading.test.ts` + `exposes.test.ts` + `useQuietSparkline.test.ts` — 4 suites / 50 tests passed.
- **Accessibility:** desktop `layout.spec.ts` main routes axe + `GlobalSearchDialog.spec.ts` axe passed; mobile `GlobalSearchDialog.spec.ts` axe passed.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical phone/tablet soak.
