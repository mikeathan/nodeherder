# Spec: Energy tariff settings and Power-lens cost estimates

ID: 153 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-28
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Home → Power reports observed kWh but cannot answer what that consumption costs. Households
enter the same rates on paper or in a supplier app, and common UK tariffs (flat, day/night or
EV windows, standard variable/default tariffs that track the Ofgem price cap) are not
represented anywhere in the hub. The Power lens is read-only and history stays device-scoped
(`specs/149-power-consumption-overview/spec.md` explicitly deferred cost/tariff/currency).

Outcome: a hub-level electricity tariff, managed in **Settings → Hub → Energy tariff**, lets
the Power lens show an estimated cost for the selected period and per included cumulative
counter, while keeping missing/partial data distinct from measured zero and clearly stating
where the prices came from.

In scope:

- A hub-wide tariff config saved in hub settings (shared by every session and included in
  backups): three-letter currency, optional standard unit rate, standing charge per day, and
  optional time-of-use bands (days, start/end hub-local time, rate). Flat pricing is the
  no-bands case; bands override the standard rate on covered days/times.
- Manual entry plus an **editable** UK price-cap preset selector (effective period, region or
  GB average, payment method) for single-rate electricity. Preset data is bundled, dated and
  attributed; selecting it fills the fields and saving records its source label. Editing a
  preset-filled value turns the source into Manual.
- Settings section id `energy` in the Hub category at `/settings?section=energy`; global
  search includes it; Settings → Hub tabs and tests include it.
- Authenticated save/remove routes and an `appConfig` convergence broadcast so every tab and
  the Power lens update without reload. Removing a saved tariff requires confirmation.
- Power lens estimated cost when a valid tariff exists: observed energy cost, standing charge,
  total for the selected period, per-sensor energy cost, tariff/source text, and explicit
  partial/mixed-price notes. Without a tariff, a quiet “Set up tariff” link to Settings; no
  cost is ever invented. Offline keeps the last saved tariff and loaded history snapshot.
- Cost rules: deltas from validated cumulative-counter history only; counter resets, gaps,
  missing boundaries, backend partial flags, pending/failed counters stay partial and are not
  zero. Time-of-use cost prices each delta by a duration-weighted average over hub-local bands
  and marks intervals that span different rates as mixed/estimated. Standing charge is shown
  separately and uses elapsed days in the selected range.

Out of scope:

- Any external price fetching, supplier APIs (including Octopus), automatic refresh, live
  dynamic half-hourly prices or scraped supplier tariffs.
- Historical tariff versions by effective date: the currently saved tariff prices the selected
  period; preset effective dates are provenance only, and the UI labels costs as estimates.
- Gas, export/SEG payments, VAT transformation, currency conversion, cost budgets/alerts,
  automation/MCP signals, a server-side cost aggregate endpoint, backend history changes, or
  persisting tariff/preferences in browser storage.
- Making the tariff an Integrations-board item; provider adapters remain a future extension of
  the tariff source model.

## Scenarios and acceptance

### US-01 — Configure a tariff in Settings (priority P1)

Independent verification: settings Jest tests, backend settings/handler tests, and desktop +
mobile `e2e/Settings.spec.ts`.

- AC-01: Given a signed-in hub, when the operator opens `/settings?section=energy`, then the
  Settings Hub category and Energy tariff tab are active, the page has one `Energy tariff`
  section heading and a form with source, currency, standard unit rate, standing charge and
  optional time-of-use bands; global search finds the section.
- AC-02: Given the operator chooses the UK price cap source, then period, region (including GB
  average) and payment method selectors fill the editable rates from the bundled dated
  figures, and the UI discloses the effective period and that it is an editable estimate for
  single-rate electricity (not a supplier-specific or fixed tariff).
- AC-03: Given valid manual or preset values, when the operator saves, then the hub persists
  the normalized tariff, broadcasts the updated app config to every session, the form shows
  the saved source label, and reloading restores the same values.
- AC-04: Given invalid input (non-3-letter currency, negative/non-numeric rate, band with no
  days, equal or malformed times, overlapping bands), then inline validation explains the
  problem, Save is disabled or rejected without changing saved settings.
- AC-05: Given offline or not-yet-loaded hub state, all tariff controls are disabled and Save
  cannot overwrite the stored tariff. Given an external app-config update while the operator
  has not edited the form, the draft follows the saved tariff; a dirty draft is preserved.
- AC-06: Given a saved tariff, when the operator removes it (after a confirmation explaining
  scope), the hub clears it, broadcasts the updated app config, and the form returns to empty
  defaults without leaving stale cost values.

### US-02 — Trustworthy cost on Home → Power (priority P1)

Independent verification: `domain/power/tariff.test.ts` Jest tests and desktop + mobile
`e2e/PowerLens.spec.ts`.

- AC-07: Given no saved tariff, the Power lens shows observed kWh/charts as today plus a
  “Set up tariff” link to `/settings?section=energy`, and shows no currency amount.
- AC-08: Given a flat tariff, then the energy card shows estimated cost for the observed total
  (observed kWh × unit rate), the standing charge for elapsed days, their total, and the
  saved source label/rates. Per included cumulative-counter rows show that sensor's cost;
  periodic/instant sensors do not.
- AC-09: Given a time-of-use tariff, then cumulative-counter deltas are costed at the band rate
  for their hub-local time; when a delta interval spans more than one rate, its cost is the
  duration-weighted rate and the summary discloses that some pricing was estimated across a
  price change.
- AC-10: Given pending, failed, missing or partial counter coverage, the kWh total and cost
  are marked incomplete/partial and missing/reset data is never counted as zero; if no valid
  counter delta exists no invented cost is shown. Standing charge remains separately visible.
- AC-11: Given offline status after a snapshot loaded, the last saved tariff and loaded
  history cost remain visible with the existing offline notice; changing period uses retained
  history only as the existing Power lens does.
- AC-12: Given a tariff saved/changed/removed in another tab, the Power lens updates from the
  app-config broadcast; narrow (375/390 px) layouts have no horizontal overflow and controls
  keep accessible names/focus.

### US-03 — Contracts and persistence (priority P1)

Independent verification: Go model/handler tests, OpenAPI lint, frontend contract/service
tests and mock-server route tests.

- AC-13: `POST /api/system/energy-tariff` is protected, rate-limited, bounded-body JSON with
  unknown fields rejected; it validates fully before persisting, returns the saved normalized
  tariff (200), and maps failures to bounded categories (`invalid_energy_tariff`,
  `energy_tariff_unavailable`, `energy_tariff_save_failed`, `too_many_requests`).
- AC-14: `DELETE /api/system/energy-tariff` clears the saved tariff (204) under the same
  protection/broadcast; an invalid saved tariff on startup is cleared with a warning rather
  than blocking startup. Existing settings records without a tariff load as unset.
- AC-15: `AppConfig.hub.energyTariff` round-trips in backups; the frontend runtime-validates
  it at ingress and rejects malformed payloads without corrupting store state; the mock server
  supports save/remove and convergence for local UI development/tests.

## Requirements and success

- FR-01: Persist, validate, normalize, clear and load `hub.energyTariff` through the settings
  cache and protected HTTP routes; broadcast app config on change; update OpenAPI.
- FR-02: Add the Energy tariff settings section, form modes, bundled dated UK price-cap
  presets (14 regions + GB average × Direct Debit/standard credit/prepayment), validation,
  offline/ready gating and confirmation before removal.
- FR-03: Implement typed browser contract/validation and Power-lens flat/time-of-use cost
  summary with per-sensor cost, source/rate text and partial/mixed-price states.
- FR-04: Update mock server, settings/search registry, docs and tests (Go unit, Jest, e2e).
- NFR-01: No cost is computed from missing/partial data as if complete; all money/rates use a
  single formatter and major-currency storage, with rates non-negative finite and bounded.
- NFR-02: Tariff config is hub-shared encoded settings only (no secrets, no household
  readings); no browser persistence, no external network calls, no new dependencies.
- NFR-03: Cost computation is O(history deltas × affected local days), bounded by the
  existing 31-day/10k history limits; no new timers/goroutines/background work.
- SC-01: Backend `go test ./...`, `go build ./...` (affected packages race) pass; frontend
  Jest, lint, build, type-check:e2e pass; affected Playwright specs pass desktop/mobile where
  tagged; real-device or external-provider tests are not required and are not run.

## Entities and external interfaces

- `settings.EnergyTariffConfig` (`hub.energyTariff`): `currency` ISO-4217 uppercase,
  `unitRate` major currency/kWh (default rate outside bands), `standingChargePerDay` major
  currency/day, optional `bands[]` (`days` ISO 1=Mon..7=Sun, `start`/`end` hub-local HH:MM,
  end<=start wraps past midnight, `rate` major currency/kWh), and `source` provenance
  (`kind` manual|uk-price-cap, `label`, optional region/payment/effective dates). Nil means
  no tariff configured. Stored inside the existing app-config settings record/backups.
- HTTP: `POST /api/system/energy-tariff` request/response = tariff object; `DELETE` = 204.
  Session-protected; failures use existing `{error: category}` envelope.
- Browser: `hub/energyTariff` getter, `hub/setEnergyTariff` mutation, app-config snapshot and
  WS broadcast consumer; `services/energy-tariff.service.ts`; domain helpers in
  `domain/power/tariff.ts` and `domain/power/uk-price-cap.ts`.
- Preset data source: Ofgem default-tariff cap rates for single-rate electricity
  (1 Oct–31 Dec 2026 and 1 Jan–31 Mar 2027), bundled as dated frontend data; not live-fetched.

## Questions and assumptions

- Q-01 (resolved): Tariff belongs in Settings, not Integrations — hub-scoped, no external
  provider setup required for manual/preset use, consumed by Power. Recorded in ADR-001.
- Assumption A-01: Pricing the selected history period with the currently saved tariff and
  labelling it an estimate is acceptable for v1; historical tariff versions are future work.
- Assumption A-02: UK preset figures are an editable starting point, not supplier-specific
  quotes; users on fixed, EV or other tariffs enter their own rates/bands.
