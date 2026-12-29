# Spec: Zigbee firmware/OTA overview and manual update checks

ID: 156 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: engineering (agent draft for maintainer review) | Updated: 2026-12-29
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

### Problem

Zigbee2MQTT (Z2M) already tracks OTA firmware state and can check a device for a
newer image, but NodeHerder neither displays nor requests it. An operator must open
the Z2M frontend to learn which devices have updates, what version is installed, or
whether an update is in progress.

Observed facts in the current tree:

- `backend/models/devices/bridge.go` parses `definition.supports_ota`, `model_id`,
  `manufacturer`, `date_code` and `software_build_id`, but they are not surfaced to
  the device or UI.
- Z2M publishes OTA state as a top-level `update` object on the device topic:
  `{"update":{"state":"available"}}` or
  `{"update":{"state":"updating","progress":13.37,"remaining":219}}`.
  States documented by Z2M are `idle`, `available`, `scheduled` and `updating`;
  the object may also carry `installed_version` and `latest_version`.
- `backend/models/devices/device.go` `CreateEntityFromExpose` accepts only
  `numeric`, `binary` and `enum` exposes. The `update` composite expose and its
  `text` features are skipped, and `TestRegisterBridgeSkipsUnsupportedExposeTypes`
  asserts unsupported expose types are not imported.
- `backend/internal/services/device_lifetime.go` `collectUpdate` keeps only payload
  keys that match an existing expose, so the nested `update` object is discarded
  without affecting device state, automations, metrics or observations.
- `backend/internal/mqtt/mqtt.go` and
  `backend/internal/controllers/hub-controller.go` allow only selected
  `bridge/response/*` topics (rename, remove, interview, permit_join, networkmap);
  no `ota_update/*` response is accepted.
- Settings sections are registered in
  `frontend/src/components/hub/settings/sections.ts`; Zigbee network diagnostics
  live in the `zigbee-network` section and device metadata is rendered in
  `frontend/src/components/device/DeviceAbout.vue`.

### Outcome

An authenticated operator can open **Settings → Devices → Firmware** to see the
last-known firmware/OTA summary for Zigbee devices and can trigger a manual
update check for one device at a time. The view distinguishes unknown, stale,
up-to-date, update-available, scheduled and updating states, shows progress for an
active update, and presents the last check result (including source, release
notes and downgrade flag when supplied by Z2M). No firmware update can be started,
scheduled, aborted or downgraded from NodeHerder.

### Scope

In scope (Phase 1):

- Ingest and sanitize the Z2M device `update` object as a side channel that never
  changes expose values, availability, last-seen, automations, metrics,
  observations or spatial state.
- Ingest `supports_ota`, manufacturer and model metadata from bridge devices into
  the per-device firmware summary.
- Persist a bounded, versioned last-known firmware summary on the existing device
  record in `devices.db` (included in backups/restores), including last report and
  last check metadata.
- A Settings section under **Devices** (`firmware`) listing Zigbee devices with
  summary counts, filters, state/progress/version/check details, and links to the
  device page.
- A read-only Firmware block on the device page for Zigbee devices.
- A per-device **Check for updates** action through an authenticated HTTP POST;
  the hub publishes one Z2M `ota_update/check` request, correlates the response
  by transaction/device, bounds concurrency/timeouts/rate, and broadcasts updates.
- Live updates through the existing `deviceUpdated` WebSocket event carrying the
  optional firmware summary; initial hub-state device payloads carry persisted
  state.
- `release_notes`, `source` and `downgrade` from the check response, rendered as
  untrusted bounded text, with only safe `http(s)` sources shown as links; no
  server-side fetch of sources or release notes.
- Mock-server support, API/WebSocket docs, tests and a MINOR version bump when
  implemented.

Exclusions (later specs or out of scope):

- Starting, scheduling, unscheduling, aborting or downgrading firmware updates, or
  exposing `bridge/request/device/ota_update/update|schedule|unschedule|update/abort`
  and downgrade topics.
- Custom firmware files, URLs, hex uploads, custom OTA indexes, or changing OTA
  settings.
- Batch "Check all"; checks are per device only.
- Automatic or periodic checks/polling from NodeHerder, and automatic background
  refresh beyond device reports.
- Notifications, automation triggers/conditions or attention alerts driven by
  firmware state.
- OTA history, audit log, MCP/public exposure, or firmware UI for non-Z2M devices
  (including ESPHome).
- Fetching or previewing release-note/source URLs.

## Scenarios and acceptance

### US-01 — See Zigbee firmware status in Settings (P1)

Independent verification: Go model/store/controller tests, frontend contract/domain/
store Jest tests, and Playwright tests against the isolated Go fixture.

- AC-01: Given Zigbee devices with no firmware report yet, when opening
  Settings → Devices → Firmware, then the section explains the feature and lists
  Zigbee devices with an explicit **Unknown** firmware status (never "up to date"),
  shows a non-OTA-capable state where bridge metadata says unsupported, and shows
  summary counts that match the listed devices.
- AC-02: Given a device reports `update` state `idle`, `available`, `scheduled` or
  `updating` with optional installed/latest versions, progress and remaining time,
  when the report is accepted, then the list shows the installed and latest
  versions as opaque text, the state, progress (0–100%) and remaining time only
  while `updating`, and the summary/list update live without a reload.
- AC-03: Given persisted firmware state loaded after a hub restart, when opening
  the section (or a device page), then the last-known values are shown with their
  last-reported time and identified as last-known/stale rather than live-confirmed;
  an in-flight check from before the restart is not shown as checking; an offline
  device is marked offline/stale and does not claim a current status.
- AC-04: Given a successful check response containing `update_available`, source,
  release notes and/or `downgrade`, when displayed, then the last check result is
  shown with its checked time, release notes render as bounded plain text (line
  breaks preserved, no HTML), source renders as text with a link only for
  `http(s)` URLs, and downgrade is labelled without offering a downgrade action.
- AC-05: Given the firmware list, when the operator filters by state (for example
  updates available, updating/checking, unknown/not supported, offline) or searches
  by device name, then the visible rows and counts follow the selected filter, the
  filter state is reflected accessibly, and selecting a device opens that device
  page.
- AC-06: Given malformed, partial, oversized or unrecognised fields inside
  `update` or an unrecognised state, when a report is processed, then the safe
  fields are merged, unknown fields are ignored, the device update/expose path is
  unaffected, and the UI shows an honest unknown/other state without breaking the
  list or other devices.

### US-02 — Check one device for updates (P1)

Independent verification: Go firmware-service tests with fake MQTT/clock/store and
race detection, API/controller tests, frontend service/store tests and Playwright.

- AC-07: Given an authenticated operator opens a device with OTA support that is
  online and idle/unknown, when **Check for updates** is activated, then one
  authenticated POST is sent, the action becomes busy/disabled, the hub publishes
  one `bridge/request/device/ota_update/check` request containing the device's
  IEEE address and a unique transaction, and every open client shows checking
  state through the normal device update broadcast.
- AC-08: Given a matching successful response arrives, then the last check result
  is recorded (update available or not, checked time, optional source, release
  notes, downgrade), persisted with the device, broadcast to clients, and the
  checking state clears; a response with a mismatched transaction/device is
  ignored, and a malformed or error response clears checking with a sanitized,
  actionable failure category.
- AC-09: Given no matching response arrives within the bounded timeout, then the
  check ends as failed with a timeout message, checking clears, the failure is
  broadcast, and the operator can retry after the rate limit; the device's
  last-reported firmware state and versions are preserved.
- AC-10: Given a check is already in flight for that device, more than the
  bounded hub-wide checks are active, the same device was checked within the rate
  limit, the device is offline, not OTA-capable, or already `updating`, when the
  operator activates Check, then the control is disabled/explained or the POST is
  rejected with a conflict/rate-limit response and no MQTT request is published
  for rejected cases.
- AC-11: Given the browser WebSocket/HTTP connection is down or MQTT is
  disconnected, when Check is activated, then it is unavailable with an
  explanation, no request is queued or retried automatically, and the state
  recovers truthfully after reconnect.
- AC-12: Given a device report says `updating` (with progress/remaining), when a
  stale or concurrent check response arrives, then the device-reported state,
  progress and remaining time are not overwritten by the check result, and Check
  remains disabled until the device leaves `updating`.

### US-03 — Firmware details on the device page (P2)

Independent verification: component/domain Jest tests and Playwright device-page
checks on desktop and mobile.

- AC-13: Given a Zigbee device page, when opened, then a read-only Firmware block
  shows the same last-known state/versions/progress/check summary and last report
  time (or an honest unknown/not-supported state) and links to the Firmware
  settings section; non-Zigbee/ESPHome device pages are unchanged.
- AC-14: Given the device page is open, when a new firmware report or completed
  check arrives, then the block updates live without reload.

### US-04 — Persistence, validation, safety and contracts (P1)

Independent verification: Go store/backup/parser/API/MQTT tests and frontend
contract/store tests.

- AC-15: Given a device record written before this feature (no firmware field),
  when loaded, then it behaves as unknown without migration; after firmware state
  is accepted, the bounded summary round-trips through `devices.db`, is included
  in live/offline backups and restored with the device; removing the device drops
  it; no separate history or second store exists.
- AC-16: Given values in `update`, check responses or bridge metadata, then only
  allowlisted bounded fields are accepted (bounded version strings; enum state;
  finite progress 0–100; bounded remaining; bounded source, release notes,
  manufacturer/model); over-limit values are truncated or rejected, logs contain
  no raw payloads or secrets, and NodeHerder makes no outbound HTTP request for
  firmware data.
- AC-17: Given the MQTT allow-list, then only the OTA check request/response topic
  is added for this feature; update/schedule/unschedule/abort/downgrade request
  or response topics are not published or accepted; the check POST requires an
  authenticated session, `X-NodeHerder-Request` and cookie CSRF Origin checks,
  rejects malformed bodies, is rate limited, and sets no-store caching.
- AC-18: Given keyboard-only use and 320/390 mobile or 1280 desktop widths, then
  the Settings Firmware section, check control, filters and device Firmware block
  have accessible names, visible focus, logical order, text/icon status (not
  colour alone), and no horizontal page overflow.

## Requirements and success

- FR-01: MUST ingest, validate, merge and persist a bounded per-device Zigbee
  firmware summary from Z2M `update` reports and bridge OTA metadata without
  changing existing device-update semantics; acceptance AC-01–06, AC-15–16.
- FR-02: MUST expose the Settings → Devices → Firmware section and read-only
  device-page block with live updates, honest unknown/stale/offline states,
  filters, release notes/source/downgrade display and one-device checks;
  acceptance AC-01–06, AC-13–14, AC-18.
- FR-03: MUST support an authenticated, rate-limited per-device manual check with
  one in-flight check per device, bounded hub concurrency, timeout, correlated
  MQTT response, sanitized failures and truthful broadcast state; acceptance
  AC-07–12, AC-17.
- FR-04: MUST NOT add update installation, scheduling, abort, downgrade, batch
  checks, automatic polling or external fetches; acceptance AC-10, AC-12, AC-16,
  AC-17 and exclusions.

- NFR-01 (bounds): version strings ≤ 64 runes each; state is one of `idle`,
  `available`, `scheduled`, `updating`, `unknown`; progress finite 0–100;
  remaining ≤ 604800 seconds; source ≤ 2048 runes; release notes ≤ 4000 runes;
  manufacturer/model ≤ 120 runes each; at most 1 in-flight check per device and 4
  hub-wide; minimum 10 s between accepted checks for the same device; check
  timeout 60 s.
- NFR-02 (isolation/performance): firmware handling is O(1) per report with no
  extra polling or timers except check timeouts; an unchanged firmware report
  produces no persistence write or broadcast; normal device updates, automations,
  metrics and observations are unchanged in result and ordering (BE-02).
- NFR-03 (storage/recovery): additive optional device JSON field; older records
  load as unknown; no migration; transient `checking` state is never persisted and
  clears on restart; persisted state is display-only and never authorizes device
  actions.
- NFR-04 (security): external payloads validated before state changes; no raw
  payload logging; release notes never rendered as HTML; source links limited to
  `http(s)` with `rel="noopener noreferrer nofollow"`; no new public route or
  MCP exposure.
- SC-01: Go tests/race for affected packages, frontend Jest, lint, build,
  type-check and affected Playwright desktop/mobile checks pass locally with
  actual results recorded in the implementation plan.

## Entities and external interfaces

Persisted device firmware summary (optional additive field `firmware` on the
device JSON, version 1):

```json
{
  "firmware": {
    "version": 1,
    "otaSupported": true,
    "manufacturer": "IKEA",
    "model": "TRADFRI bulb E27",
    "state": "available",
    "installedVersion": "2.3.093",
    "latestVersion": "2.3.095",
    "progress": null,
    "remainingSeconds": null,
    "reportReceivedAt": "2026-12-29T10:00:00Z",
    "check": {
      "status": "idle",
      "checkedAt": "2026-12-29T10:05:00Z",
      "updateAvailable": true,
      "downgrade": false,
      "source": "https://example.invalid/firmware.ota",
      "releaseNotes": "Fixes ..."
    }
  }
}
```

- `state`, versions, progress and remaining come only from device `update`
  reports; `check` holds the latest check outcome plus transient `checking` or
  sanitized `failed` status. A check result never overwrites device-reported
  state/progress. `checking` is memory-only and clears on restart. Missing fields
  mean unknown, not zero/false.
- Bridge metadata supplies `otaSupported`, manufacturer and model; when bridge
  metadata is absent the summary may still exist from device reports, with check
  disabled if OTA support is not known to be true.

Browser/backend contracts (additive):

- Existing `deviceUpdated` WS event / hub-state device payloads gain optional
  `firmware`; malformed firmware is rejected at frontend ingress without
  corrupting the device. No new WS request handler or broadcast type is required.
- `POST /api/zigbee/firmware/check` (authenticated, `X-NodeHerder-Request: 1`,
  JSON `{"deviceId":"<device id>"}`) → `202` `{"deviceId":"...","status":"checking"}`.
  Errors: `400` malformed/unknown body, `401` unauthenticated, `403` CSRF/Origin,
  `404` unknown or non-Zigbee device, `409` device offline, already
  checking/updating or not OTA capable, `429` rate-limited, `503` MQTT unavailable.
- MQTT: publish `bridge/request/device/ota_update/check` on the configured base
  topic with `{"id":"<ieee address>","transaction":"<id>"}`; accept and correlate
  `bridge/response/device/ota_update/check` by transaction and device id. No other
  OTA topics are allowed. Response `data` may contain `id`, `update_available`,
  `source`, `release_notes`, `downgrade`; `status` non-ok is a sanitized failure.
- No new settings value, persistence file, backup source, MCP resource or public
  route is added.

## Questions and assumptions

Resolved with the requester (2026-12-29):

- Q-01: UI location is a Settings section under **Devices** (not an All devices
  layout).
- Q-02: Persist the bounded last-known firmware summary on the device record so it
  is visible after restart and in backups, with timestamps and stale handling
  (rationale in [ADR-001](adr-001-firmware-on-device-record.md)).
- Q-03: Device `update.state` is the primary live state; the check response is a
  separate last-check result with source/release notes, not an override of live
  state/progress. Availability is never derived by comparing version strings.
- Q-04: No batch check; per-device checks only.
- Q-05: Include check-response `release_notes`, `source` and `downgrade` in this
  work.

Assumptions to validate during implementation (non-blocking):

- A1: Z2M publishes `update` as a top-level JSON object on the device topic and
  returns check responses on `bridge/response/device/ota_update/check` as
  documented; optional fields may be omitted and future state strings may appear.
  Verify against the Z2M version in the deployment fixture; tolerate absence.
- A2: `definition.supports_ota` from `bridge/devices` is a reliable eligibility
  signal; if absent/false, Check stays disabled while reports are still displayed.
- A3: Using the IEEE address in the check request is accepted by Z2M and survives
  friendly-name renames.
- A4: Release notes/source are displayed from the check response only, bounded and
  untrusted; no markdown/HTML rendering or server fetch.
