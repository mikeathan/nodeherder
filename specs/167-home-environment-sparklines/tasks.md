# Tasks: Home humidity/CO₂ sparklines and last-known trends

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Implementation

- [x] T001 — Update domain eligibility/ring rules in `quietReading.ts` and unit tests.
- [x] T002 — Update `QuietReadingCard.vue` trend gating for stale/starting history.
- [x] T003 — Extend Option 1 desktop/mobile Playwright coverage for Humidity/CO₂ and stale chart.
- [x] T004 — Run focused Jest/lint/build/type-check/build:e2e + desktop/mobile Playwright + axe.

## Verification evidence

- **Focused Jest:** `history.service.test.ts` + `quietReading.test.ts` + `exposes.test.ts` + `useQuietSparkline.test.ts` — 4 suites / 50 tests passed (Humidity/CO₂ eligibility, Brightness-only ring, online/starting/not-reporting allowed vs offline/disabled/unknown/missing excluded, 24 h recency skip, 429 retry).
- **Static:** `npm run lint -- --quiet`, `npm run build`, `npm run build:e2e`, `npm run type-check:e2e` passed.
- **Browser:** desktop Home + EntityTile 33/33 passed; mobile Home + EntityTile 14/14 passed. Option 1 verifies 6 hourly requests (`power`, `temperature`, `humidity`, `co2`, stale `power`, starting `humidity`), Humidity no ring/plain icon/chart, CO₂ chart, stale/starting charts, old-stale/offline/disabled no chart/request, non-eligible cards no chart, phone zero requests/no charts.
- **Review follow-up:** added bounded 429 retry (1.1 s) in shared history service, skipped history windows older than 24 h, fixed wide-role stale footer layout, added footer/contrast/wide/unknown/starting/old-stale/offline/details-open browser regressions, centralized safety semantics, bumped MINOR to `3.41.0`, and updated docs.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical tablet/phone soak.
