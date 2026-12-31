# Tasks: Home humidity/CO₂ sparklines and last-known trends

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Implementation

- [x] T001 — Update domain eligibility/ring rules in `quietReading.ts` and unit tests.
- [x] T002 — Update `QuietReadingCard.vue` trend gating for stale/starting history.
- [x] T003 — Extend Option 1 desktop/mobile Playwright coverage for Humidity/CO₂ and stale chart.
- [x] T004 — Run focused Jest/lint/build/type-check/build:e2e + desktop/mobile Playwright + axe.

## Verification evidence

- **Focused Jest:** `quietReading.test.ts` + `exposes.test.ts` + `useQuietSparkline.test.ts` — 3 suites / 44 tests passed (Humidity/CO₂ eligibility, Brightness-only ring, online/starting/not-reporting allowed vs offline/disabled/unknown/missing excluded).
- **Static:** `npm run lint -- --quiet`, `npm run build`, `npm run build:e2e`, `npm run type-check:e2e` passed.
- **Browser:** desktop Home + EntityTile 33/33 passed; mobile Home + EntityTile 14/14 passed. Option 1 now verifies 5 hourly requests (`power`, `temperature`, `humidity`, `co2`, stale `power`), Humidity no ring/plain icon/chart, CO₂ chart, stale Power chart, non-eligible cards no chart, phone zero requests/no charts.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical tablet/phone soak.
