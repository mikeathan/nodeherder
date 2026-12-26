# Plan: Power consumption overview

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-26
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Current behavior (verified in tree)

- Home views are URL-selected lenses in `frontend/src/components/home/GroupDashboard.vue`
  (`rooms`, `devices`, `attention`); `/overview` redirects to `?lens=attention`
  (`frontend/src/router/index.ts`). `DefaultViewButton` and
  `domain/default-view.ts` pin `home`, `devices`, `devices-table`, `attention` and
  `panel`; an unknown GroupDashboard query previously fell back to `home`, so adding a
  lens without updating this module would mislabel the pin.
- Device history is deliberately one device per request:
  `backend/internal/metrics/services/history.go` (`ValidateHistory`) requires one
  device, 1–32 exposes, explicit dates, at most 31 days and ascending raw/rollup
  resolution; the frontend `HistoryRequest`/`decodeHistory` mirror that contract and
  `docs/history.md` states "History stays device-scoped".
- `frontend/src/services/history.service.ts` owns the shared queue, request
  deduplication, 10 s per-request abort and release on cancellation (32 queued cap).
- Existing energy helpers in `frontend/src/domain/history/energy.ts` reject
  distributing counter deltas across bucket edges and distinguish no-data from zero;
  `domain/exposes.ts` and `utils/units.ts` own labels/units. Fixtures contain power
  (W/kW) and energy (kWh/Wh) counters plus current/voltage diagnostics.

### Placement

Confirmed by maintainer instruction: **Home → `Power` lens** at
`/groupdashboard?lens=power`, `/power` redirect, default-view value `power`. Rejected:
new top-level nav item (nav kept compact), Settings section (maintenance not
household overview), `All devices` lens (inventory/actions), per-device History
(device-scoped contract). Per-sensor rows link to existing Device History with
`?tab=history&expose=<expose>`.

### Implemented design

1. **Pure generic sensor classification and live state —**
   `frontend/src/domain/power/sensors.ts`:
   - Unit tables classify numeric measurement exposes for power (W/kW/MW/mW and safe
     lowercase aliases), energy (Wh/kWh/MWh/GWh plus lowercase aliases), current,
     voltage, frequency, apparent power, reactive power and power factor (unitless/
     `%`/`PF`/ratio only when the expose name signals `power_factor`/`pf`). Config and
     diagnostic categories, non-numeric values and unknown/ambiguous units are
     excluded; canonical multipliers normalise values.
   - Deterministic discovery sorts enabled-device sensors; cumulative `energy` names
     become `counter`, reset period names (`today`, `yesterday`, `month`, `daily`,
     `period`, ...) become `period` (never summed), other quantities are `instant`.
   - `evaluateSensorReading` uses existing `presentationStatus` and
     `reportFreshness`/`freshnessPolicy` so only enabled online fresh finite readings
     are `live`; offline/quiet/stale/disabled/missing/invalid retain explicit states
     and last-known normalized values where finite.
   - `summarizeLiveQuantities` sums additive quantities and averages voltage/frequency/
     power factor, reports reporting/total counts and produces a gauge ceiling
     (`gaugeCeiling`, fixed 0–100% for power factor, nice 1/2/5×10ⁿ ceiling otherwise).
   - Versioned browser preference `nodeherder_power_excluded` stores validated
     `{v:1, excluded:[{deviceId,expose}]}` pairs only; parsing accepts early hydration
     before inventory exists and ignores malformed/unknown entries.
2. **Counter aggregation and chart data —** `frontend/src/domain/power/overview.ts`:
   - `counterConsumption` normalises counter history units to kWh, uses the last
     reading of aggregated rollups, sums observed same-range deltas, skips decreases
     (marked partial), preserves null gaps/missing endpoints/backend partial flags and
     treats flat complete counters as measured zero without cross-bucket distribution.
   - `summarizeEnergyCounters` combines observed totals with pending/error/partial
     coverage counts; `overviewChartBuckets` merges 12 fixed buckets summing only
     observed counter values and marking partial/missing contribution; no data stays
     `null`.
   - `contributionSlices` ranks positive observed meter consumption, caps named
     slices (default 6) and groups the remainder into `Other`, preserving partial
     flags and shares.
3. **History orchestration —** `frontend/src/composables/usePowerOverview.ts`:
   - Discovers sensors from `useHub()`, manages exclusions (persisting only known
     pairs), derives readings/gauges/energy inputs/chart buckets/slices.
   - Loads included cumulative counters from the existing `acquireHistory` service
     in batches of 16, tracks per-sensor loading/ready/error with range-key fencing,
     cancels/releases handles on range/inclusion/connection/unmount changes, ignores
     late replies, retries one failed counter without discarding others, and does not
     fetch while offline (preserving ready entries only for the same range).
   - No new backend route, store, persistence or polling loop.
4. **Presentation:**
   - `frontend/src/components/home/PowerLens.vue` hosts period controls (existing
     `HISTORY_PRESETS`/`historyRange`, hub timezone, 24 h default, max 31 days,
     invalid custom message), offline/invalid/all-excluded/empty states, energy
     summary, charts, sensor history and responsive sensor list. Device hierarchy is
     extended in `GroupDashboard.vue`, `/power` in `router/index.ts`,
     `power` in `domain/default-view.ts`.
   - `frontend/src/components/power/PowerGauge.vue`: accessible radial gauge per
     live quantity with scale, aggregate label and coverage.
   - `power/PowerBarChart.vue`: Chart.js bar chart (dynamic import, no new dependency)
     for 12 consumption buckets with distinct complete/partial colours, visible legend,
     accessible bucket table and theme/reduced-motion awareness.
   - `power/PowerContributionRing.vue`: CSS conic-gradient ring with explicit legend,
     values/shares and partial markers; empty message when no positive consumption.
   - `Sensor history` in `PowerLens.vue` uses existing `useHistoryQuery` and
     `NumericHistory` for instantaneous/period sensors, and `PowerBarChart` for
     cumulative counter consumption; only the selected sensor is queried.
   - `utils/units.ts` adds canonical `current`, `voltage`, `frequency`,
     `apparent_power`, `reactive_power` and `power_factor` quantity formatting.
   - `domain/power/preferences.ts` adds versioned browser-local period persistence
     (`nodeherder_power_period`): valid presets/custom hub-local bounds restore after
     reload, malformed/invalid values fall back to 24 h, and no readings are stored.
   - Signed live values are preserved: negative power/reactive aggregates use a
     symmetric signed gauge range (`min = -span`, `max = span`) and show the signed
     value/scale in `PowerGauge.vue` rather than clamping to zero.
   - `domain/global-search.ts`/`composables/useGlobalSearch.ts` add a `Pages` category
     with a `Power` candidate opening the Home Power lens; search dialog copy/tests updated.

### Alternatives considered

- **Server aggregate endpoint:** rejected for v1; would add HTTP/OpenAPI contract,
  service/query semantics and backend tests for a view expressible via existing
  per-device history. Deferred if very large sensor count makes queue latency matter.
- **Extend `/api/metrics/query` history to multiple `deviceIds`:** rejected for v1
  because history is intentionally one-device across backend/frontend; changing shared
  rollup/scan-budget semantics is a separate contract change.
- **Name-only / `energy`-only classification:** rejected; misses `total_energy`/Wh/
  kW/current/voltage/frequency/power factor/apparent/reactive sensors and risks
  summing resetting `energy_today` values. Unit tables plus name guard implement the
  generic behavior.
- **Top-level page or Settings section:** rejected per spec placement.

No ADR required: no new boundary, protocol, persistence schema, trust expansion or
dependency; browser preferences follow existing safe-storage preference handling and
store only sensor references and presentation period settings.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 149 records outcomes, placement decision, AC-01…15 and scope; plan/tasks trace them | PASS | PASS (spec/plan/tasks updated) |
| NH-02 | Read-only lens; no commands/optimistic state/automation changes; confirmed snapshot values and stored history only | PASS (design) | PASS (diff review) |
| NH-03 | Reuses authenticated history route; no new endpoint/auth; local storage limited to bounded `(deviceId, expose)` exclusion pairs and a validated period preset/custom range, never readings or household values | PASS (design) | PASS (diff/contract tests) |
| NH-04 | Frontend domain/composable/component split; existing history request/response and queue reused; global search `page` category added without altering existing ranking; no dependency/API/WS/storage change | PASS (design) | PASS (build/types/tests/diff) |
| NH-05 | Domain/composable Jest, Playwright desktop/mobile, layout axe/overflow and existing affected checks planned and recorded below | PASS (plan) | PASS for targeted checks; pre-existing full Jest failures recorded below |
| NH-06 | Units normalized explicitly; hub timezone/ranges; missing/stale/partial/reset never fabricated zero; measured zero preserved; no destructive action | PASS (design) | PASS (Jest/Playwright) |
| FE-01 | Pure rules in `domain/power`; lifecycle in composable; transport via `history.service`; view uses existing hub/clock/timezone composables and shared components | PASS (design) | PASS (diff) |
| FE-02 | No changed API/WS payload; existing history contract helpers reused; runtime validation of stored preference and readings | PASS (design) | PASS (types/tests) |
| FE-03 | Loading/empty/offline/partial/error/all-excluded/retry states implemented; no command retry; charts preserve units, hub timezone and gaps | PASS (design) | PASS (Jest/Playwright/axe) |
| FE-04 | Accessible names, keyboard-native controls, text state labels, shared tokens, mobile/desktop reflow; axe serious/critical clean | PASS (design) | PASS (PowerLens/Home/layout browser runs) |
| FE-05 | No secrets/bundle env changes; authenticated helper reused; storage only versioned sensor references and period preset/custom bounds with explicit purpose | PASS (design) | PASS (diff/domain preference tests) |
| BE-01..05 | No backend changes | N/A | N/A |

## Contracts, data, rollout

- **No backend/HTTP/WS/MQTT/MCP or persistence schema changes.** Existing
  `POST /api/metrics/query` history requests remain one device per request; tests use
  synthetic fixtures/routes.
- **Frontend URL/default view:** `/groupdashboard?lens=power`, `/power` redirect,
  additive `power` default view and additive global-search `page` category (`Pages`);
  existing routes/migrations/search categories remain unchanged.
- **Browser preferences:** `nodeherder_power_excluded` version 1 stores validated
  `(deviceId, expose)` pairs; `nodeherder_power_period` version 1 stores only an
  allowed preset or validated custom hub-wall-time bounds. Corrupted/unknown entries
  ignored; clearing site data or `Include all` removes the affected preference. No
  measurements are persisted.
- **Rollout/rollback:** static frontend change; rollback is a code revert; no
  migration or feature flag.
- **Version:** MINOR `3.28.0` in `frontend/package.json` and `package-lock.json`
  (new user-visible capability; record in PR).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01, AC-15 | `components/home/GroupDashboard.vue`, `router/index.ts`, `domain/default-view.ts`, `domain/global-search.ts`, `composables/useGlobalSearch.ts`, `PowerLens.spec.ts`, `GlobalSearchDialog.spec.ts`, `default-view.test.ts`, `useGlobalSearch.test.ts`, `global-search.test.ts` | Playwright `/power` redirect, tab, pin default, global palette Power page; Home lens URL test; Jest default view/global search mapping | PASS — PowerLens desktop 5/5 + mobile responsive 1/1; GlobalSearchDialog desktop 14 passed/1 skipped + mobile selected 4/4; overview desktop 6/6; home lens test 1/1 |
| FR-02, FR-03, AC-02…AC-05 | `domain/power/sensors.ts`, `components/power/PowerGauge.vue`, `PowerLens.vue`, `sensors.test.ts` | Jest unit-factor/classification/freshness/gauge/signed-negative tests; Playwright gauges for power/current/voltage/frequency/power factor and offline/stale/missing rows | PASS — targeted Jest 107/107 across 8 suites; PowerLens generic gauge assertions pass desktop/mobile; negative gauge range tests pass |
| FR-04, AC-06, AC-07 | `domain/power/sensors.ts`, `components/home/PowerLens.vue`, `PowerLens.spec.ts` | Jest exclusion preference validation/round-trip; Playwright row labels/links, exclude/include all, reload persistence, all-excluded/all combined | PASS — targeted Jest and PowerLens desktop exclusion/all-excluded tests |
| FR-05, AC-10, AC-11 | `domain/power/overview.ts`, `components/power/PowerBarChart.vue`, `PowerContributionRing.vue`, `overview.test.ts` | Jest counter unit/reset/gap/zero/bucket/share tests; Playwright bar chart table, ring legend and partial/empty paths | PASS — targeted Jest and PowerLens chart assertions |
| FR-06, AC-09, AC-12 | `composables/usePowerOverview.ts`, `domain/power/preferences.ts`, `PowerLens.vue` (`useHistoryQuery` + `NumericHistory`), `PowerLens.spec.ts`, `preferences.test.ts` | Jest period preference validation; Playwright on-demand sensor history (line for power, bars for counter), 7d/custom period reload, invalid custom message and period restoration after reload | PASS — preference tests 3/3; PowerLens desktop period/sensor/failure/persistence test |
| FR-07, AC-08, AC-09, AC-12, AC-14 | `composables/usePowerOverview.ts`, `PowerLens.vue`, `usePowerOverview.test.ts`, `PowerLens.spec.ts` | Jest fake transport batch/cancel/stale/retry/offline tests; Playwright error/retry, period/request isolation and offline snapshot no-history-request behavior | PASS — composable tests 3/3; Playwright failure/retry and offline tests |
| FR-08, AC-13, AC-14 | `components/power/*`, `PowerLens.vue`, `e2e/PowerLens.spec.ts`, `e2e/layout.spec.ts` | Playwright mobile 390 and desktop overflow checks; desktop axe serious/critical sweep including `/groupdashboard?lens=power` | PASS — PowerLens mobile responsive 1/1; layout mobile overflow 1/1; layout desktop axe 1/1 after contrast token fix (accent-strong/warn-strong/ok-strong) |
| NFR-01, NFR-02, SC-01 | Diff and all above | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`; focused e2e commands | `npm run build` PASS; `type-check:e2e` PASS; lint 0 errors/113 pre-existing warnings; full Jest 202 suites passed/6 pre-existing failed (details below); targeted 107/107 PASS |

### Checks run (from `frontend/`, Node v18.19.1)

- `npx jest src/__tests__/domain/power src/__tests__/composables/usePowerOverview.test.ts src/__tests__/domain/global-search.test.ts src/__tests__/composables/useGlobalSearch.test.ts src/__tests__/domain/default-view.test.ts src/__tests__/utils/units.test.ts --runInBand` — PASS, 8 suites/107 tests.
- `npm test -- --runInBand` — 202 suites passed, 6 failed; 1496 tests passed, 5 failed. Failures are pre-existing environment/baseline issues in unchanged files (date-format assertions expecting no-comma day labels, missing Node `File` global in two home export suites, and `globalThis.crypto` descriptor on Node 18), matching prior plan records; no new test failed.
- `npm run lint` — 0 errors, 113 pre-existing warnings; targeted lint on all touched files produced no output.
- `npm run build` — PASS.
- `npm run type-check:e2e` — PASS.
- `npx playwright test e2e/PowerLens.spec.ts --project=desktop` — PASS 5/5 (including exclusion persistence, failure retry, 7d/custom period reload persistence, all-excluded and offline states).
- `npx playwright test e2e/PowerLens.spec.ts e2e/overview.spec.ts --project=desktop` — PASS 9/9 (PowerLens 3 older cases + overview 6) before later additional PowerLens cases; final PowerLens run 5/5.
- `npx playwright test e2e/GlobalSearchDialog.spec.ts --project=desktop` — PASS 14, 1 skipped (mobile-only case), including new Power page search and axe.
- `npx playwright test e2e/GlobalSearchDialog.spec.ts e2e/PowerLens.spec.ts --project=mobile -g "global search finds|search finds the Power|Power lens|search dialog has no|mobile search sheet"` — PASS 4/4 selected responsive/axe tests.
- `npx playwright test e2e/home.spec.ts --project=desktop -g "Home lenses keep one page"` — PASS 1/1.
- `npx playwright test e2e/PowerLens.spec.ts --project=mobile` — PASS 1/1 (`@responsive` test).
- `npx playwright test e2e/PowerLens.spec.ts e2e/layout.spec.ts --project=mobile -g "Power lens|no horizontal overflow"` — PASS 2/2.
- `npx playwright test e2e/layout.spec.ts --project=desktop -g "no serious or critical"` — PASS 1/1 after fixing colour contrast tokens (initial run flagged new Power lens link/state colours; switched to `accent-strong`, `warn-strong`, `ok-strong` and re-ran clean).
- `npx playwright test e2e/layout.spec.ts --project=desktop` — overflow/hamburger/theme tests passed; final axe rerun clean as above.

## Debt, risks, exceptions

- **History request fan-out/latency:** one history query per included cumulative meter
  (plus optional selected sensor history) at the shared 4 req/s hub limit; bounded
  batches/cancellation/isolation are implemented, and a server aggregate endpoint
  remains deferred debt if large sensor counts make latency unacceptable.
- **Browser-local exclusions:** inclusion choices are per-browser, not synced; no
  measurement data is stored. Documented in spec/plan.
- **Classification limits:** only numeric measurement exposes with recognised units
  are eligible; ambiguous `%`/unitless values require a power-factor name; reset
  `energy_today/month` readings remain visible but never summed; renamed/reset
  provider-specific counters may need unit/name expansion in a future spec.
- **Cost/tariff deferred:** kWh only, no price/currency estimates.
- **Full Jest pre-existing failures** remain outside this change; CI toolchain is the
  merge gate for those. No approval/exception claimed; constitutions remain proposals.

## Completion

Implemented locally on 2026-12-26; placement confirmed by maintainer; version
`3.28.0`; spec/plan/tasks and plan-index/feature-plan/status rows updated, including
generic sensor/unit coverage, signed gauges, period preference persistence and the
command-palette Power page entry. Tests above record actual pass/fail states; manual
household/real-device checks were not run (synthetic fixtures only). Maintainer review
remains pending.
