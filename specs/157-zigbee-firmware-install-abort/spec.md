# Spec: Zigbee firmware update install and abort

ID: 157 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: engineering (agent draft for maintainer review) | Updated: 2026-12-29
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Spec 156 added a read-only firmware overview and per-device checks. Operators can
see that an update is available but still have to open Zigbee2MQTT to start it.
This follow-up adds the narrowly-scoped, confirmation-guarded install and abort
actions in NodeHerder, with progress from Z2M reports and safeguards for battery
devices and concurrent updates.

In scope:

- `POST /api/zigbee/firmware/update` (`{"deviceId": "..."}`) publishing
  `bridge/request/device/ota_update/update` (`{"id":"<ieee>","transaction":"<tx>"}`)
  → `202 {"deviceId":"...","status":"requesting"}`.
- `POST /api/zigbee/firmware/update/abort` (`{"deviceId": "..."}`) publishing
  `bridge/request/device/ota_update/update/abort` → `202
  {"deviceId":"...","status":"aborting"}`.
- Accept/correlate only `bridge/response/device/ota_update/update` and
  `bridge/response/device/ota_update/update/abort`; reject/never publish
  schedule/unschedule/downgrade/custom URL/hex requests.
- Eligibility: Zigbee2MQTT device, online, OTA supported, no check in progress,
  firmware state `available`, no pending check, one active update hub-wide
  (pending request, abort, or any device reporting `updating`).
- Battery safeguard: battery-powered devices require a known battery level
  ≥ 70%; otherwise install is disabled/explained (and rejected by the backend).
- Bounded start-confirmation timeout (120 s) and abort timeout (60 s); sanitized
  failure categories; recovery when start times out or Z2M reports a different
  state. One check/update operation per device; queueing/auto-retry is never
  implicit.
- Transient device-update overlay `firmware.updateRequest {state, action?, error?}`
  (`requesting`/`aborting`/`failed`) broadcast on `deviceUpdated`, never persisted.
  Z2M device reports remain the source of updating/progress state.
- Confirmation before install (device, installed → target, duration/traffic/reboot
  and power-on warning, battery warning where applicable) and before abort.
- Settings → Devices → Firmware row gets Install update (when available) and
  Abort update (while updating), with progress/error feedback; device page remains
  read-only and reflects the same state.
- When a report changes `installedVersion`, the stale prior check result is cleared
  so "Up to date" cannot be shown beside an old "update available" check note.
- OpenAPI/WS docs, mock server simulation, Go/Jest/Playwright tests, MINOR bump.

Out of scope:

- Downgrades, scheduling/unscheduling for sleepy devices, custom OTA files/URLs/
  hex, changing OTA chunk settings, OTA history, batch install, automatic update
  on availability, notifications driven by firmware state, MCP/public exposure.
- Updating devices through non-Zigbee providers.

## Scenarios and acceptance

- AC-01: Given an eligible device with firmware state `available`, the Firmware
  row shows Install update beside Check for updates with the target version in
  the accessible label. Given a device not eligible (offline, unsupported,
  updating, checking, checking-in-progress, unknown/idle, battery <70% or unknown)
  the control is disabled or explained, and no update POST is made.
- AC-02: Activating Install update opens a confirmation naming the device and
  versions and explaining duration, network traffic, reboot/power-on behaviour,
  and battery requirements when relevant. Cancel sends nothing. Confirm sends
  one authenticated POST with the mutation header, and the row/device page shows
  requesting until a device report changes state; duplicate confirm/click is
  prevented.
- AC-03: Accepted update publishes one Z2M update request containing the IEEE
  address and unique transaction; startup confirmation clears when a device
  report leaves `available` (normally `updating`), a correlated success response
  arrives, or the 120 s timeout resolves. A timeout with the device still
  available clears the request and shows a retryable failure; a late response
  cannot complete a newer request.
- AC-04: A correlated Z2M error response or malformed response completes the
  pending request as failed with a sanitized category, broadcasts the transient
  failure overlay, and leaves the previous firmware summary intact. Unrelated
  responses/transactions are ignored.
- AC-05: While a device is `updating`, the row shows progress/remaining (already
  from spec 156) and an Abort update action. Activating it requires confirmation
  naming the device; cancel sends nothing; confirm sends one abort POST and
  shows aborting. Success clears aborting and waits for state reports; error/timeout
  clears aborting with a retryable failure while state remains `updating`.
- AC-06: Starting an update is rejected with bounded errors when a check is
  running, another update/pending request exists, the device is updating/offline
  /unsupported/not available, battery is below 70% or unknown, MQTT is
  disconnected, or the service is closed. Abort is rejected when not updating or
  no abort is possible. Rejected requests publish nothing and change no state.
- AC-07: Check requests are rejected while an update is pending/updating for that
  device; update requests are rejected while a check is in flight. Kill/shutdown
  stops all update/abort timers; no callbacks run after close.
- AC-08: When an accepted device `update` report changes `installedVersion`, any
  previous check result (`check`) is cleared in the persisted summary; partial
  reports and repeated reports keep existing spec-156 semantics.
- AC-09: Actions are keyboard operable with accessible names/focus, and the
  Firmware section fits 320/390/1280 widths. Offline/disconnected states explain
  why actions are unavailable and never queue.
- AC-10: OpenAPI/WS docs list the new routes/fields/limits; MQTT allow-list accepts
  only update/update-abort responses (plus prior check) and refuses schedule/
  downgrade/unschedule messages; mock server simulates progress/abort; tests cover
  backend/frontend/browser flows.

## Requirements and success

- FR-01: MUST provide guarded per-device install and abort actions with
  server-side eligibility, battery safeguards, one-update-at-a-time coordination,
  bounded message publication and sanitized state/failures; AC-01–07, AC-10.
- FR-02: MUST keep Z2M device reports authoritative for updating/progress and
  surface transient request/abort status truthfully without persisting it;
  AC-02–05, AC-08.
- FR-03: MUST clear stale check metadata when a firmware version changes and keep
  existing spec-156 behavior for other reports; AC-08.
- NFR-01: bounded timestamps/timeouts (start 120 s, abort 60 s), one pending
  check/update per device, one active update hub-wide, response payload ≤ 64 KiB,
  bounded error categories, no raw MQTT payload logs, no new credentials.
- NFR-02: additive contracts only (optional `updateRequest`), no DB migration,
  old clients ignore new field; device-store failures are reported without
  claiming persistence.
- SC-01: affected Go tests/build/vet/race, Jest tests, lint/build/e2e, OpenAPI
  valid.

## Contracts

`DeviceUpdate`/device `firmware` gains optional transient:
```json
"updateRequest": { "state": "requesting|aborting|failed", "action": "update|abort", "error": "timeout|device_error|invalid_response" }
```
`firmware.state` stays from reported `update.state`. `updateRequest` is never
written to `devices.db`.

HTTP routes mirror `/api/zigbee/firmware/check`: authentication, strict
`X-NodeHerder-Request`/Origin CSRF for cookie requests, strict JSON body,
no-store, error categories (`update_not_available`, `update_busy`,
`battery_low`, `abort_not_allowed`, `abort_in_progress`, plus spec-156 errors).

## Questions and assumptions

- Q-01 (resolved by requester 2026-12-29): implement install/abort now as the
  follow-up to spec 156; no downgrade/schedule/custom firmware.
- A-01: Zigbee2MQTT 2.14.4 accepts `{"id":"<ieee>","transaction":"<tx>"}` for
  update and abort; success/final response arrives on the matching response topic
  with transaction; device state reports drive progress.
- A-02: Battery percentage is read from the existing battery/battpercentage
  exposes via `Device.BatteryPercent`; unknown means blocked.
- A-03: One hub-wide update at a time is an acceptable safety constraint.
