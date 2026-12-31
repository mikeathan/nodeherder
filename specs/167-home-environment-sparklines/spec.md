# Spec: Home humidity/CO₂ sparklines and last-known trends

ID: 167 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

Temperature/Power cards already show a compact 24 h sparkline, while Humidity uses a percentage
ring and CO₂ has no trend. Humidity should use the same plain sensor icon + value treatment as
Temperature and gain the same sparkline; CO₂ should gain the same sparkline. Users also noticed
that stale/starting Humidity/Temperature cards lack graphs even when the last report was recent
(for example 39 minutes ago). A historical sparkline remains useful for last-known readings.

In scope:

- Remove the Humidity percentage ring; render Humidity with the standard left icon circle like
  Temperature and add its sparkline using the existing `useQuietSparkline` path.
- Add CO₂ to the sparkline allowlist (`power`, `temperature`, `local_temperature`,
  `device_temperature`, `humidity`, `co2`).
- Keep sparkline history for numeric readings whose presentation is fresh online, starting, or
  not-reporting/stale (last-known value). Keep rings restricted to fresh online Brightness only;
  offline/disabled/unknown/missing cards make no history request and show no sparkline.
- Keep the existing 24 h hourly (`resolution: '1h'`) request, visible 15-minute refresh, shared
  queue/abort behavior, hidden-tab/phone suppression and existing card layout/positions.
- Add at most one bounded retry in the shared frontend history queue after an HTTP 429, waiting
  past the backend's one-second four-request limiter window, so a Home sparkline burst does not
  leave cards chart-less until the next 15-minute refresh.

Out of scope: new backend/API/cache/persistence, charts for Energy/Pressure/Illuminance/Battery,
new thresholds, or layout redesign beyond replacing the Humidity ring with the normal icon and
sparkline area.

## Scenarios and acceptance

- AC-01: Fresh online Humidity shows the same left icon treatment as Temperature, no `.q-ring`,
  and one 24 h hourly sparkline; CO₂ shows one 24 h hourly sparkline; Brightness keeps its ring.
- AC-02: Starting/not-reporting/stale numeric Power/Temperature/Humidity/CO₂ cards still request
  and draw their historical sparkline (while keeping their existing status cue/footer age); live
  ring stays absent on stale/starting cards; offline/disabled/unknown/missing cards do not fetch.
- AC-03: No new backend/API/write/storage path; each added visible chart follows the existing
  bounded hourly request/15-minute visible refresh budget, with at most one retry only after a
  429 response.

## Requirements and success

- FR-01: Humidity and CO₂ use the existing sparkline pipeline; Humidity has no ring.
  Acceptance: AC-01.
- FR-02: Historical sparkline eligibility covers online, starting and not-reporting/stale numeric
  readings; excludes offline/disabled/unknown/missing and non-allowed readings. Acceptance: AC-02.
- NFR-01: No layout redesign or extra backend reads beyond one bounded request per visible
  eligible card per 15-minute visible bucket (plus at most one 429 retry); light/dark,
  desktop/mobile and axe checks stay green. Acceptance: AC-01–AC-03.

## Questions and assumptions

- **Resolved (maintainer):** Humidity uses icon like Temperature, no percentage-progress ring;
  CO₂ gets the sparkline; stale/starting last-known values should keep their sparkline; keep reads
  light and avoid extra sensors beyond these.
