# Plan: Power lens summary clarity for sources and recorded periods

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-26
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed behavior:

- `summarizeLiveQuantities` in `frontend/src/domain/power/sensors.ts` counts reporting
  and total included sensors per quantity but drops device names.
- `PowerGauge.vue` displays counts and scale only.
- `PowerLens.vue` places Period above Live electricity; live gauges derive only from
  store devices/readings and `now`, never from range.
- Period changes reload included counter history through the shared serialized history
  queue. `energyValue` currently formats `energy.totalKwh` even while counters are
  pending, so ready counters produce interim partial totals while the status says
  loading.

Design:

1. Extend `LiveQuantitySummary` with deterministic source metadata: key, combined
   `deviceName · expose label`, and whether that included sensor is live. Populate it
   in `summarizeLiveQuantities` from the same liveness check used for aggregation.
2. Update `PowerGauge.vue` to render reporting and non-reporting source names in the
   caption and include them in its accessible label, preserving count and scale text.
3. In `PowerLens.vue`, derive included counter sensors and render them as device-history
   links in the Energy consumption card. Move Period controls into a Recorded
   consumption section below Live electricity with explicit copy separating current
   live readings from recorded-period data.
4. Compute `energyValue` as `—` while `pendingCount > 0`, leaving settled partial/error
   totals unchanged and clearly labelled.
5. Add domain tests for source metadata and Playwright regressions for source names,
   exclusions, Period section placement, live-gauge stability and delayed-history
   loading. Run frontend unit, lint, build, type-check:e2e and affected browser tests.

Alternatives rejected:

- Tooltip-only source names: inaccessible on touch/keyboard and hidden in summaries.
- Duplicating aggregation in `PowerLens.vue`: domain owns liveness/membership; extend
  its summary to keep one source of truth.
- Making live gauges period-scoped: they are current electricity readings; only
  recorded consumption/charts/history use the period.
- Changing the shared history queue concurrency: would alter app-wide rate-limit and
  cancellation behavior outside this presentation fix.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 150 records both defects, scope and acceptance before code | PASS | PASS (spec/plan/tasks present) |
| NH-02 | Presentation only; aggregation, freshness, inclusion and device semantics unchanged | PASS (design) | PASS (domain and browser tests) |
| NH-03 | No new entry point, network call or household-data persistence | PASS (design) | PASS (diff review) |
| NH-04 | Domain summary remains pure/testable; UI consumes typed output; no contract/dependency change | PASS (design) | PASS (build/type-check) |
| NH-05 | Domain Jest + Playwright regressions plus standard frontend checks planned | PASS (plan) | PASS with recorded unrelated full-Jest failures |
| NH-06 | No retention/lifecycle/background work changes | N/A | N/A |
| FE-01 | Presentation stays in PowerGauge/PowerLens; source derivation stays in domain helper | PASS (design) | PASS (diff review) |
| FE-02 | No API/WS contract change; source links reuse typed router shape | PASS (design) | PASS (build/type-check) |
| FE-03 | Pending state no longer shows partial totals as settled; existing errors/units/zero semantics unchanged | PASS (design) | PASS (delayed-history browser regression) |
| FE-04 | Source names visible and in gauge aria-label; section headings/copy explicit; responsive wrap; no colour-only cue | PASS (plan) | PASS (desktop/mobile Playwright, no overflow) |
| FE-05 | No secrets or new browser storage | N/A | N/A |

## Contracts, data, rollout

No external contract, persistence or configuration changes. `LiveQuantitySummary` gains
an internal additive `sources` array consumed only by `PowerGauge.vue` and tests.
Rollback is a source revert; no migration required.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01 / AC-04 | `frontend/src/domain/power/sensors.ts`, `frontend/src/components/power/PowerGauge.vue`, `frontend/src/__tests__/domain/power/sensors.test.ts` | Domain source/order/liveness assertions and gauge visible/aria checks | PASS — source metadata/order tests and desktop+mobile browser assertions pass |
| FR-02 / AC-02 / AC-03 | `frontend/src/components/home/PowerLens.vue`, `frontend/e2e/PowerLens.spec.ts` | Playwright source links, exclusion persistence and omission assertions | PASS — included-counter links render and excluded counter is removed |
| FR-03 / AC-05..07 / SC-01 | `frontend/src/components/home/PowerLens.vue`, `frontend/e2e/PowerLens.spec.ts` | Playwright Period section placement, gauge stability and delayed-history loading assertions; desktop/mobile overflow | PASS — desktop 6/6, mobile 2/2; pending history shows `—` and live gauge remains stable |
| NFR-01 | affected frontend paths | targeted Jest, lint, build, type-check:e2e, affected Playwright desktop/mobile | PASS — targeted Jest 39/39; lint 0 errors (113 pre-existing warnings); build/type-check/build:e2e pass; full Jest has 6 unrelated failing suites recorded below |

## Debt, risks, exceptions

- Gauge captions show up to three names per reporting group and summarize excess as
  `+N more in Sensors below`; the lower Sensors card lists every source and the gauge
  accessible name retains all source labels.
- Counter history remains serialized by the existing shared queue; while loading, the
  total is intentionally shown as `—` instead of partial interim numbers and the
  Partial coverage chip waits until pending counters settle.
- No exceptions or approval claimed; constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-26; maintainer review remains pending.

Checks run from `frontend/`:

- `npm test -- --runInBand src/__tests__/domain/power/sensors.test.ts src/__tests__/domain/power/overview.test.ts src/__tests__/composables/usePowerOverview.test.ts` — PASS (39 tests).
- `npm run lint` — PASS (0 errors, 113 pre-existing warnings).
- `npx eslint` on changed source/test/e2e files — PASS (no output).
- `npm run build` — PASS.
- `npm run build:e2e` and `npm run type-check:e2e` — PASS.
- `npm run build:e2e && npx playwright test e2e/PowerLens.spec.ts` — PASS (8/8: desktop 6, mobile 2).
- `npm test -- --runInBand` — FAIL in six unrelated suites: 4 calendar date-label spacing failures (`Sun 25 Oct` vs `Sun, 25 Oct`), `File is not defined` in two Home export/import tests, and `globalThis.crypto` undefined in `unique.test.ts`; power tests pass.

No real devices were used. The full Playwright matrix was not run; only the changed Power lens spec ran on desktop/mobile.
