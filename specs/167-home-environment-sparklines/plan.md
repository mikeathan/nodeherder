# Plan: Home humidity/CO₂ sparklines and last-known trends

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md) | Status: Complete (local checks; maintainer review pending) | Updated: 2026-12-31
Constitutions: parent 1.0.0; frontend 1.0.0

## Context and design

- `frontend/src/domain/home/quietReading.ts`: add `humidity` and `co2` to
  `QUIET_SPARKLINE_EXPOSES`; remove `humidity` from `QUIET_RING_EXPOSES` (Brightness remains the
  only ring). Add a pure eligibility helper for presentation states so component gating is
  testable: online/starting/not-reporting numeric allowed exposes may trend; offline/disabled/
  unknown/missing do not.
- `frontend/src/components/home/QuietReadingCard.vue`: compute sparkline eligibility from the
  pure helper (not only `liveNumeric`), keep ring eligibility on fresh online numeric; existing
  footer/status/icon layout handles Humidity without the ring. No new CSS/layout positions.
- Tests: update `quietReading.test.ts` (ring/eligibility/presentation cases), Option 1 Playwright
  (Humidity no ring + chart, CO₂ chart, stale/starting Power chart + stale request, live ring
  only Brightness, fresh cards no footer, phone no requests). Update docs/spec evidence.
- No backend/query contract/cache/storage change: existing hourly rollup + 15-minute visible
  refresh already bounds requests.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks define the approved follow-up and cost bounds. | PASS | PASS |
| NH-02 | Presentation/history only; no commands/state semantics changed. | PASS | PASS |
| NH-03 | No new network/auth/persistence; history stays user-initiated page reads. | PASS | PASS |
| NH-04 | No contracts/storage; domain helper owns eligibility. | PASS | PASS |
| NH-05 | Unit + desktop/mobile Playwright + axe/lint/build/type-check planned. | PASS | PASS |
| NH-06 | Missing/offline never becomes data; stale/starting historical series is clearly historical and fails value-only. | PASS | PASS |
| FE-01 | Existing composable/component/domain ownership. | PASS | PASS |
| FE-02 | No payload shape changes. | PASS | PASS |
| FE-03 | Hidden/phone tabs no fetch; 1h rollups; failure leaves value-only. | PASS | PASS |
| FE-04 | Ring replaced by accessible value + chart with existing labels; status cues unchanged. | PASS | PASS |
| FE-05 | No secrets/bundles/persistence. | PASS | PASS |

## Contracts, data, rollout

Frontend-only; rollback is revert. Existing backend supports `resolution: '1h'` for all numeric
exposes; the shared frontend history queue retries at most once after a 429, waiting past the
one-second four-request limiter window. Version bumps MINOR `3.40.0` → `3.41.0` for the
user-visible Humidity/CO₂ sparklines.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01 | `quietReading.ts`, `QuietReadingCard.vue`, unit + Home e2e | Humidity no ring/chart; CO₂ chart | PASS: Option 1 Humidity has plain icon + chart/no ring; CO₂ chart; unit ring tests |
| AC-02 | `quietReading.ts`, `QuietReadingCard.vue`, unit + Home e2e | Starting/stale chart allowed; offline/disabled/unknown no fetch | PASS: pure presentation eligibility tests; stale Power chart/request in Option 1 |
| AC-03/NFR-01 | above | focused Jest/lint/build/type-check/build:e2e + desktop/mobile Playwright + axe | PASS: see tasks.md evidence; full suites/physical soak unrun |

## Debt, risks, exceptions

- Additional visible stale/starting humidity/CO₂ cards consume the same bounded hourly request
  budget; only eligible readings are requested and hidden/phone tabs stay off. Batching multiple
  exposes per device remains an optional future optimization; no approved exceptions.
