# Spec: Power consumption overview

ID: 149 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-26
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The hub records per-device electrical readings and history, but the UI only exposes
them inside one device at a time (`DevicePage` → History; `docs/history.md`: "History
stays device-scoped"). A household cannot answer "how much power is the house using
now, how much energy did the selected meters consume over this period, and which
sensors/rooms contribute most?" without opening each device separately. Devices and
providers report related quantities under different names and units (`power` W/kW,
`energy` kWh/Wh, current, voltage, frequency, power factor, apparent/reactive power),
so a name-only or `energy`-only view would exclude valid household setups.

### Placement — confirmed

**Home lens `Power` at `/groupdashboard?lens=power`**, with `/power` redirecting to
it and existing default-view pinning extended to `power`. Home is the cross-device
dashboard surface; this is a read-only overview, not configuration or a per-device
detail. Alternatives rejected: a new top-level navigation item (five-entry nav was
deliberately kept compact), a Settings section (configuration/maintenance), inside
the `All devices` inventory lens, and overloading the intentionally device-scoped
History tab. Per-sensor rows link to each device's existing History tab.

### In scope

- A Home `Power` lens with:
  - **Generic electricity sensor discovery** for enabled devices' numeric measurement
    exposes with recognised units:
    - power: W, kW, MW, mW
    - cumulative energy: kWh, Wh, MWh, GWh (and resetting period energy readings such
      as `energy_today`, `energy_yesterday`, `energy_month`, daily/period names)
    - apparent power: VA, kVA, MVA; reactive power: var, kvar, Mvar
    - current: A, mA, kA; voltage: V, mV, kV; frequency: Hz, kHz
    - power factor: unitless ratio/`PF`/`%` only when the expose name signals
      `power_factor`/`pf` (ambiguous `%` is never assumed)
  - **Adaptive radial gauges** for every live quantity present among included
    sensors: additive quantities (power, current, apparent/reactive power) show
    totals; voltage/frequency/power factor show labelled averages; power factor uses
    a fixed 0–100% scale; other gauges use a nice rounded ceiling; every gauge shows
    value, aggregate meaning, reporting coverage and scale. Signed values (for example
    solar export or negative reactive power) preserve their sign and use a symmetric
    signed gauge range rather than being clamped or converted to absolute values.
  - **Live freshness rules:** only enabled, online/fresh sensors with finite numeric
    readings contribute to live gauges; quiet/stale/offline/disabled/missing/invalid
    readings are labelled last known/unavailable and excluded from current totals;
    coverage counts remain visible.
  - **Period energy consumption** from included cumulative `energy` counters over
    the existing hub-timezone history presets (1 h, 6 h, 24 h, 3 d, 7 d, 30 d, Today,
    Yesterday, Custom; default 24 h; maximum 31 days). Counters in Wh/kWh/MWh/GWh
    normalise to kWh; resets/decreases, null gaps, mismatched endpoints, backend
    partial flags and pending/failed meters remain partial/incomplete rather than
    measured zero; flat complete counters report measured zero; aggregated rollups
    use the bucket's last counter reading.
  - **Period consumption bar chart** across fixed buckets with complete/partial/no
    data distinction, visible legend and accessible bucket table.
  - **Consumption by sensor ring chart** with sorted shares, combined `Other` tail,
    partial markers and a text legend/aria summary; measured-zero/no-positive data
    shows an explicit message.
  - **On-demand sensor history chart:** choose any discovered sensor to chart its
    recorded history for the selected period. Instantaneous/period numeric sensors use
    the established line/period chart; cumulative counters show consumption bars.
    Only the selected sensor fetches history when selected.
  - **Per-sensor list** with device link to existing Device History, canonical live
    value/state, period consumption/partial/error, retry and an include toggle.
  - **Sensor-level inclusion** (not merely device-level) so overlapping/upstream
    meters can be excluded independently; exclusions persist browser-locally as
    versioned `(deviceId, expose)` pairs only, ignoring malformed/unknown entries;
    `Include all` restores defaults; an explicit all-excluded state replaces totals.
  - **Explicit states** for loading, no eligible sensors, no history for period,
    invalid custom range, offline snapshot retention, all excluded, partial coverage,
    per-sensor errors/retry and no positive consumption; default-view pinning for
    `power` while preserving all existing defaults/migrations.
- **Browser-local period preference:** the selected preset (or valid custom wall-time
  bounds) is restored after reload; malformed storage, unknown presets, invalid custom
  times/ranges fall back to 24 h; no measurements/timestamps are persisted.
- **Command palette entry:** the global search palette includes a `Pages` group entry
  for `Power` that opens `/groupdashboard?lens=power`.
- Reuse existing per-device history requests (`POST /api/metrics/query`,
  `history:true`) through the shared frontend history queue with bounded batches
  (16), generation/cancellation, release on range/inclusion/unmount/logout and
  per-sensor retry; no new backend endpoint.

### Out of scope

- Backend, HTTP/OpenAPI, WebSocket, MQTT, MCP, storage/rollup, retention, auth or
  dependency changes. No server-side aggregate endpoint in v1.
- Cost, tariff, currency or billing estimates.
- Device commands, automation triggers/actions, alerts/notifications or control from
  power values; the lens is strictly read-only (NH-02).
- Panel mode, Home layout cards/tiles, a new top-level navigation item.
- Treating resetting period readings (`energy_today`/`energy_month`) as cumulative
  counters or summing them into period totals.
- Multi-hub aggregation, per-user/hub-synced preferences, or caching measurements in
  browser storage.

## Scenarios and acceptance

### US-01 — Find the overview and read a trustworthy summary (priority P1)

Independent verification: frontend domain/composable Jest tests and Playwright
`e2e/PowerLens.spec.ts` against synthetic fixtures (no household devices/broker).

- AC-01: Given a signed-in hub, when Home renders, then the lens tabs include
  `Rooms`, `All devices`, `Needs a look` and `Power`; activating Power sets
  `/groupdashboard?lens=power`; `/power` redirects there; reload/back/forward keep
  the lens; pinning Power stores/restores the `power` default view. Searching `power`
  in the global command palette shows a Pages result that opens the Power lens.
- AC-02: Given included devices exposing multiple supported quantities, then a gauge
  renders for each present live quantity with its value, total/average label,
  reporting coverage, scale and accessible name; additive quantities sum fresh
  readings (units normalised) and voltage/frequency/power factor show averages;
  power factor is scaled 0–100%; negative power/reactive readings preserve their
  signed values and render a symmetric signed scale; loading never shows a misleading
  zero total.
- AC-03: Given no enabled device has a supported sensor, an empty state explains the
  accepted measurements/units and links to the device list; no `0 W`/`0 kWh` total is
  shown.
- AC-04: Given included sensors that are offline, disabled, quiet/stale or missing,
  live gauges include only fresh online finite readings; rows label last-known/
  unavailable states; missing/partial history is not rendered as zero.

### US-02 — Generic sensors, inclusion controls and failure isolation (priority P1)

Independent verification: domain/composable Jest and Playwright `PowerLens.spec.ts`.

- AC-05: Given enabled devices with power (W/kW), energy (kWh/Wh), current, voltage,
  frequency, power factor, apparent/reactive power, period energy and unsupported or
  config/diagnostic exposes, discovery includes only numeric measurements with
  supported units, applies the power-factor name guard, marks cumulative counters vs
  period energy vs instantaneous sensors, and sorts deterministically; disabled
  devices are excluded.
- AC-06: Given the sensor list, each row shows device, sensor label/quantity, canonical
  live value/state, period consumption (counters only), partial/error state, a device
  History link with the expose query, and an include toggle; period readings are
  labelled not summed and never affect totals.
- AC-07: Excluding one sensor removes it from relevant gauges/totals/charts and
  persists only versioned `(deviceId, expose)` pairs browser-locally; malformed/unknown
  entries are ignored; reload retains choices; `Include all` restores and clears the
  preference; all-excluded shows explicit state with include-all rather than zero.
- AC-08: One failed/timed-out sensor shows inline retry/error while others render;
  the energy total is marked incomplete; changing range/inclusion/connection cancels
  and releases prior handles and ignores late old-range replies; offline retains the
  last snapshot, skips history refresh and reloads after reconnect.

### US-03 — Period, units, charts and sensor history (priority P1)

Independent verification: domain Jest counter/bucket/share tests and Playwright
period/chart/history scenarios.

- AC-09: Period selector offers existing presets with 24 h default; custom invalid or
  over-31-day ranges show the existing validation message and send no query; valid
  changes use hub timezone boundaries and reload included counters plus only the
  selected sensor-history request. The chosen preset or valid custom bounds are
  restored after reload, invalid/malformed stored period data falls back to 24 h, and
  no readings are stored in that preference.
- AC-10: Counter aggregation normalises units to kWh, uses the last reading of
  aggregated rollups, sums observed same-range deltas, treats flat complete counters
  as measured zero, marks resets/decreases/null gaps/missing endpoints/partial series
  without negative values or cross-bucket delta distribution, and never fabricates
  zero for missing data.
- AC-11: The consumption bar chart renders fixed buckets with complete/partial/no-data
  distinctions, an accessible table and non-colour legend; the contribution ring
  lists sorted shares with `Other` tail and partial markers; no positive observed
  consumption shows an explicit message.
- AC-12: Selecting a sensor in Sensor history fetches only that sensor: instantaneous
  and period numeric sensors chart with the existing history line/period view;
  cumulative counters chart consumption bars; loading/error/no-history states are
  explicit; selecting a sensor does not re-query all counters.

### US-04 — Responsive, accessible and compatible with existing navigation (priority P2)

Independent verification: Playwright desktop/mobile geometry, keyboard, axe and
existing Home/default-view/layout suites.

- AC-13: At 360/390 px and desktop widths the lens has no horizontal page overflow,
  sensors reflow into readable rows, controls have accessible names/keyboard
  operation/visible focus, status is not colour-only, and desktop axe has no
  serious/critical violations.
- AC-14: Loading/empty/offline/partial/error/retry/all-excluded/invalid-range states
  use visible status/alert semantics; the sidebar main navigation keeps its existing
  entries; `/panel` behavior is unchanged.
- AC-15: Existing default views `home`, `devices`, `devices-table`, `attention`,
  `panel` and legacy migrations keep working; `power` is additive and pin-able.

## Requirements and success

- FR-01: Home MUST offer `Power` at `/groupdashboard?lens=power`, `/power` MUST
  redirect there, the global search palette MUST expose a `Power` page result opening
  that lens, and default-view `power` MUST round-trip without changing existing views;
  acceptance: AC-01, AC-15.
- FR-02: Discovery MUST classify numeric measurement sensors by the documented unit
  tables and power-factor name guard, normalise canonical units and assign
  counter/period/instant roles; acceptance: AC-05, AC-06, AC-10.
- FR-03: Live gauges MUST aggregate only fresh online enabled included readings,
  label totals vs averages, coverage and scale, preserve signed negative values with
  a symmetric signed scale, and exclude stale/missing values from totals; acceptance:
  AC-02, AC-04, AC-05.
- FR-04: Per-sensor rows and sensor-level exclusions MUST support the documented
  states, history links, local versioned persistence, include-all and all-excluded
  handling; acceptance: AC-06, AC-07.
- FR-05: Counter summaries/charts MUST implement the documented unit, reset, gap,
  partial, measured-zero and share rules; acceptance: AC-10, AC-11.
- FR-06: On-demand sensor history MUST fetch only the selected sensor and choose line
  vs consumption-bar chart by sensor role; acceptance: AC-09, AC-12.
- FR-07: Loading/error/offline/partial/retry/cancellation/range and browser-local
  period-preference behavior MUST reuse the bounded history service and isolate
  failures; acceptance: AC-08, AC-09, AC-12, AC-14.
- FR-08: The lens MUST remain responsive/accessible at desktop and phone widths and
  preserve navigation/panel compatibility; acceptance: AC-13, AC-14.
- NFR-01: No backend/API/WS/MQTT/MCP/storage/auth change, no new dependency, no new
  device command and no device control; browser storage contains only versioned
  exclusion sensor references and period preferences (no measurements).
- NFR-02: History reads MUST reuse existing queue/cancellation with bounded batch
  size and no polling loop; verified by composable tests/code review.
- SC-01: Domain Jest tests cover classification, unit factors, freshness/gauges,
  exclusions, counter semantics, buckets and shares; composable tests cover batching,
  cancellation, retries, offline and persistence; Playwright desktop/mobile covers
  lens navigation, generic displays, exclusion persistence, period/sensor history,
  failure retry, overflow and axe; results are recorded in the plan.

## Entities and external interfaces

- **Frontend view:** `components/home/PowerLens.vue` hosted by `GroupDashboard.vue`
  for `lens=power`, with presentational `components/power/*` and pure logic in
  `domain/power/sensors.ts` and `domain/power/overview.ts`; no backend entity/schema.
- **Existing transport:** `POST /api/metrics/query` with `history:true`, one request
  per included cumulative counter (`exposes: ['energy']`-like sensor expose) and one
  on-demand request for the selected sensor history; response shape unchanged.
- **URL contract:** `/groupdashboard?lens=power`; `/power` redirect; `DefaultView`
  adds `power` without changing existing values/migrations.
- **Browser preference:** versioned `nodeherder_power_excluded` stores only validated
  `(deviceId, expose)` pairs; versioned `nodeherder_power_period` stores only an
  allowed preset or validated custom wall-time bounds; neither stores readings,
  timestamps, units or totals; storage failures leave in-memory session state.
- **Global search contract:** `GlobalSearchCategory` adds `page` (`Pages`), and the
  candidate list adds a `Power` navigation target to the Home lens query; existing
  categories/ranking and other results are preserved.
- **Authorization:** existing authenticated session/history route only (NH-03).

## Questions and assumptions

- **Q1 — Placement:** Resolved by maintainer instruction on 2026-12-26: proceed with
  the Home `Power` lens and implement a generic power overview.
- **A1 — Label:** working label is **Power** (covers live W/A/V/Hz/PF and period kWh);
  copy may later change to Energy without behavior change.
- **A2 — Inclusion default:** all eligible sensors included by default with a visible
  note to exclude overlapping/upstream meters; exclusions are per browser and
  sensor-level.
- **A3 — Counter scope:** only cumulative `energy`-unit measurements (excluding reset
  period names such as today/yesterday/month/daily/period) are summed into period
  consumption; other electrical quantities are live gauges/readings or chartable
  history.
- **A4 — Cost/backend aggregation:** deferred; v1 uses existing per-device history.
  If very large sensor counts expose queue latency, a server aggregate query can be
  specified separately with its own contract/ADR.
