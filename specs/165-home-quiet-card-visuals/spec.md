# Spec: Home Quiet card visuals and clickable section headers

ID: 165 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

Home → Rooms Quiet cards are readable but visually flat, and a separate focus-icon button is the
only way to open a section's Focus panel. The approved Option 1 direction (selected mock:
`designs/home-redesign/card-styles/selected-scope.html`) gives cards subtle sensor-kind character
using live values only, with history reserved for the two trend-worthy readings. The same change
removes the standalone focus button: clicking the section header opens Focus.

In scope:

- Quiet device cards use the existing `--nh-kind-*` tokens for a subtle kind-tinted surface/icon
  treatment; integration, presence, overview and observation cards keep their current surfaces.
- Live percentage rings on Brightness and Humidity cards. Rings come from the current device-store
  value only; no history request. Unknown, offline, stale or non-numeric values never draw a ring.
- Sparklines only on online numeric Power and Temperature readings (`power`, `temperature`,
  `local_temperature`, `device_temperature`). Requests use explicit hourly rollups (`resolution:
  '1h'`, 24 points for 24 h), load once per visible chart-enabled card, refresh on the existing
  15-minute visible bucket, abort on unmount/target change, and degrade to value-only on failure.
  Phone Home cards and hidden tabs do not request history; phone Focus keeps its chart.
- Binary readings present state first with a semantic status dot/tint (ok, warn, danger, muted)
  while preserving the existing quick toggle, alert action, explicit status wording and history
  dialog.
- Stale/not-reporting readings keep a neutral card and show a compact age chip (`2 d`, `22 min`)
  in the card header instead of an amber whole-card wash. Section headers show a `N stale` badge
  for the same readings.
- The section focus icon button is removed. The whole section header is a single keyboard-
  accessible focus trigger (visible focus, pointer affordance) that keeps the existing Focus view.

Out of scope:

- Backend metrics/query contracts, storage, rollup scheduling, retention or a new persistent
  browser/backend history cache. The existing local bbolt rollup path already bounds the reads.
- Sparklines for Energy, CO₂, Pressure, Illuminance, Humidity, brightness or other readings; no
  invented energy bars, comfort bands or thresholds.
- Changes to All devices dense control cards, integration tiles, edit layout, Panel mode layout,
  or section ordering.
- Fetched page payload changes; `frontend/package.json` receives the MINOR bump for the new
  user-visible Home capability.

## Scenarios and acceptance

### US-01 — Quiet cards show live kind character without extra history (priority P1)

Independent verification: `frontend/src/__tests__/domain/home/quietReading.test.ts`,
`frontend/e2e/home.spec.ts`, `frontend/e2e/EntityTile.spec.ts`.

- AC-01: Online neutral Quiet device cards resolve border/background from `--nh-kind-*` and
  `--nh-surface` in each theme/mode; no page-specific hex values are introduced. Integration cards
  keep their existing surface.
- AC-02: Brightness and Humidity cards show a ring position derived from the live value
  (Brightness converted to 0–100 % via its range; Humidity clamped 0–100). Ring values do not
  trigger `/api/metrics/query`; missing/offline/stale values show no ring.
- AC-03: Binary cards show a semantic dot (safety active danger; contact open warn; normal active
  ok; clear muted), get a subtle binary tint, and keep the existing quick-toggle/action semantics.

### US-02 — Selective hourly sparklines stay bounded (priority P1)

Independent verification: `frontend/src/__tests__/composables/home/useQuietSparkline.test.ts`,
`frontend/e2e/home.spec.ts`.

- AC-04: A visible fresh online numeric Power or Temperature card (not the horizontal `wide`
  role) requests one 24 h series with `resolution: '1h'` and draws the returned polyline; a
  non-eligible reading (for example Energy, Humidity, CO₂, Illuminance, current or voltage) makes
  no request and renders no chart.
- AC-05: Phone Home and hidden tabs make no sparkline request; hiding/removing the card releases
  its history lease; failed/empty/single-point series leave the card value-only with no fake trend.
- AC-06: While visible, each chart-enabled eligible card reuses the existing 15-minute bucket
  refresh. Two active cards over 24 h therefore produce at most 192 requests and ~4,608 hourly
  rows, with no new writes or storage growth.

### US-03 — Stale status is a chip and a section badge, not a wash (priority P1)

Independent verification: `frontend/src/__tests__/domain/home/quietReading.test.ts`,
`frontend/e2e/EntityTile.spec.ts`, `frontend/e2e/home.spec.ts`.

- AC-07: A stale/not-reporting reading keeps its last-known value on a neutral card and shows a
  compact age chip (for example `22 min`, `2 d`) with a clock cue; it no longer uses the amber 4%
  card wash. The card's accessible status copy still says `Stale` and the existing detail dialog
  still opens.
- AC-08: A section containing one or more stale/not-reporting device placements shows `1 stale`
  / `N stale` in its header; fresh, online sections show no stale badge. Offline/disabled/unknown
  states are not counted as stale.

### US-04 — The section header opens Focus (priority P1)

Independent verification: `frontend/e2e/home.spec.ts` (desktop + mobile).

- AC-09: No `.q-focus-btn` or separate focus-icon button remains in Quiet section headers.
- AC-10: Clicking anywhere in a section header (icon, title, count, badge) or activating its
  `Focus <section title>` button with Enter/Space opens `/groupdashboard?focus=<id>` for that
  section; focus remains visible and the section heading is still a real `h2`/`aria-labelledby`
  target.

## Requirements and success

- FR-01: Device Quiet cards use token-based kind tints; integration/other surfaces unchanged.
  Acceptance: AC-01.
- FR-02: Rings use current live Brightness/Humidity only and never fetch history. Acceptance:
  AC-02.
- FR-03: Binary cards show semantic state and preserve controls. Acceptance: AC-03.
- FR-04: Only fresh online non-wide numeric Power/Temperature cards request 24 h
  `resolution: '1h'` history; existing 15-minute visible refresh and abort/degrade behaviour
  remain. Acceptance: AC-04–AC-06.
- FR-05: Stale readings keep neutral cards, show compact age chips and contribute to a section
  stale badge. Acceptance: AC-07, AC-08.
- FR-06: Remove the section focus icon button and make the whole header an accessible focus
  trigger. Acceptance: AC-09, AC-10.
- NFR-01: No new backend endpoints, writes, storage growth or persistent caches; 24 h Home with
  Power + Temperature visible stays around ≤192 history requests / 24 h (15-minute bucket) at
  24 hourly points per request. Acceptance: AC-06.
- NFR-02: No horizontal overflow or clipping at 320/390/1024/1280/1440/1680 px; coarse-pointer
  controls and header trigger preserve at least the existing touch height; themes derive all
  colours from `--nh-*` tokens. Acceptance: AC-01, AC-09, AC-10.
- SC-01: Selected-scope mock parity in browser: kind-tinted cards, Brightness/Humidity rings,
  Power/Temperature sparklines, state-first binary cards, stale chip + section badge, clickable
  headers. Verified by Playwright screenshots and geometry/computed-style assertions (not a
  pixel-baseline snapshot test).

## Entities and external interfaces

- `frontend/src/domain/home/quietReading.ts` owns pure classification: eligible sparkline exposes,
  ring percentage, value/unit split, stale classification, compact age label and binary state tone.
  No transport or store mutation.
- `frontend/src/composables/home/useQuietSparkline.ts` continues to own the bounded history
  lease, now with `resolution: '1h'`. Backend `QueryHistory` already validates and serves `1h`
  rollups and falls back to raw if rollups are unavailable; no contract change.
- `frontend/src/components/home/QuietReadingCard.vue` renders card visuals; existing
  `data-*`, `.nh-tile-body`, `.nh-tile-label`, `.nh-tile-value`, toggle and dialog hooks remain
  compatible.
- `frontend/src/components/home/QuietSections.vue` owns the clickable section header, stale badge
  and existing `focus` emit route to `?focus=<id>`.

## Questions and assumptions

- **Resolved (maintainer):** Option 1 selected; selective sparklines + no-fetch visuals approved,
  including explicit hourly sparkline history and removing the separate focus icon button.
- **Resolved (backend check):** Live device values already live in the hub/device store and Home
  reads them without history calls. `/api/metrics/query` is a local bounded read (24 h `1h` uses
  persisted hourly buckets with fallback); only in-flight requests are shared, with no persistent
  history cache. Hourly rollups make a 24 h visible Home negligible, so no new cache is added.
- **Assumption:** "Stale" on Quiet cards/sections means the card's existing stale presentation
  (`presentation === 'not-reporting'` or online freshness `stale`), not offline/disabled/unknown.
