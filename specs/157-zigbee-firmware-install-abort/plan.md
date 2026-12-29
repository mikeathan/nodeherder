# Plan: Zigbee firmware update install and abort

Spec: [spec.md](spec.md) | Status: Implemented locally — checks recorded; maintainer review pending | Updated: 2026-12-29
Constitutions: parent 1.0.0 (proposed); backend 1.0.0; frontend 1.0.0

## Context and design

Extends spec 156 (`internal/firmware`, `api/zigbee_firmware.go`, `FirmwareRow`,
`DeviceFirmware`, `contracts/firmware.ts`, `domain/zigbee/firmware.ts`).

### Backend

- `models/devices/firmware.go`:
  - Add transient `UpdateRequest *FirmwareUpdateRequest` to `FirmwareSummary`
    (`state`, `action`, `error`, omitted when nil), included in `Clone`; never
    assigned to `Device.Firmware` by service overlays. Add `WithUpdateRequest`
    style clone helper on summary for broadcast overlay.
  - In `applyFirmwareReport`, when `installed_version` changes to a different
    value, clear `Check` (old check belongs to prior image); keep versions/state.
- `internal/firmware/service.go`:
  - Add `RequestUpdate(deviceID)`, `RequestAbort(deviceID)`,
    `HandleUpdateResponse(payload)`, `HandleAbortResponse(payload)`.
  - Options: `List func() ([]*devices.Device, error)` (for hub-wide updating
    scan), `OnUpdateStatus func(deviceID, *devices.FirmwareSummary)`.
  - Sentinels: `ErrUpdateNotAvailable`, `ErrUpdateBusy`, `ErrBatteryLow`,
    `ErrAbortNotAllowed`, `ErrAbortInProgress`.
  - Track `pendingUpdate *pendingUpdateOp` (transaction, deviceID, timer, action)
    and `pendingAborts map[string]*pendingAbortOp`; one hub-wide `pendingUpdate`
    and one abort per device. Reserve under mutex, never call `Send` under lock
    (reuse the check pattern), roll back reservation on send failure, record
    timeouts via injected clock, cleanup with `Close`.
  - Eligibility helpers: Zigbee MQTT online, firmware exists/otaSupported, state
    available for start, state updating for abort, no check pending/in check,
    no pending update anywhere, no device in List with state updating, battery
    powered (`strings.Contains(strings.ToLower(PowerSource),"battery")`) requires
    `BatteryPercent()` ≥ 70.
  - Request timeout = 120 s: on expiry look up device; if latest state is still
    `available` → broadcast failed overlay (`action:"update"`, `error:"timeout"`)
    and clear; otherwise clear silently (report-driven state has superseded it).
  - Abort timeout = 60 s: broadcast failed abort overlay timeout; clear.
  - Response parser reads bounded envelope `{status, transaction, data?}`; match
    pending by transaction; error → failed overlay `device_error`; malformed
    correlated → `invalid_response`; success → clear overlay/pending; ignore
    unknown/mismatched.
  - Overlay broadcast helper constructs `Device` summary clone from lookup with
    `UpdateRequest` set/omitted; never mutates stored device firmware.
  - A check `Request` rejects when pending update/abort exists for that device
    or state updating; RequestUpdate rejects when check pending for device or
    device state is checking.
- `controllers/hub-controller.go`: add response cases
  `bridge/response/device/ota_update/update` and
  `bridge/response/device/ota_update/update/abort` forwarding to the service;
  add new controller file or extend `zigbee_firmware.go` handler.
- `mqtt/mqtt.go`: add both response topics to allow-list; add tests that
  schedule/unschedule/downgrade topics remain rejected.
- `api/zigbee_firmware.go`: generalize action handler for check/update/abort
  (`NewZigbeeFirmwareCheckHandler`, `NewZigbeeFirmwareUpdateHandler`,
  `NewZigbeeFirmwareAbortHandler`); same auth/CSRF/strict body/no-store and
  error mapping; CORS path allowlist for both new routes; register routes in
  `internal/hub.go`.
- `internal/hub.go`: pass `List: store.AllDevices` and `OnUpdateStatus` closure
  broadcasting `deviceUpdated` with overlay summary; `Send` chooses topic by
  action (`bridge/request/device/ota_update/update` or `.../update/abort`).
  Shutdown already calls `Close`.

### Frontend

- Types/contracts: `FirmwareUpdateRequest` type; parse optional `updateRequest`
  in `parseFirmwareSummary`; export contract helpers if useful.
- Service: `requestDeviceFirmwareUpdate`, `abortDeviceFirmwareUpdate` POST to
  `zigbee/firmware/update` / `zigbee/firmware/update/abort` with mutation header,
  bounded error messages (`update_not_available`, `update_busy`, `battery_low`,
  `abort_not_allowed`, `abort_in_progress`, plus existing).
- Domain: `firmwareBatteryPercent`, `isBatteryPoweredFirmwareDevice`,
  `firmwareUpdateAvailability`, `firmwareAbortAvailability`, overlay text helper;
  keep pure rules testable. Battery thresholds mirror backend (70%, missing blocks).
- `FirmwareRow.vue`: add Install update / Abort update actions with `confirm`
  dialogs, local busy/error, overlay statuses and disabled reasons. Keep Check
  action; no batch. Show overlay failures (`requesting`, `aborting`, `failed`) with
  accessible status.
- `DeviceFirmware.vue`: show overlay status/errors read-only; permission actions
  remain in Settings to keep device page read-only.
- Mock server: add POST update/abort fixtures, simulate progress to completion
  and abort resetting to available; extend reset timers.
- Tests: Go model/service/API/controller/mqtt tests; Jest contract/domain/service
  tests; Playwright update install/abort confirmation, battery/offline disabled,
  failure overlay; docs OpenAPI/WS updates; version MINOR bump.

## Constitution check (planned)

- NH-01/05: spec/plan/tasks + tests below.
- NH-02: Z2M reports remain truth; overlay transient and separate; confirmations
  and no queue offline/retry; progress truthful.
- NH-03: auth/CSRF reused; bounded sanitized payloads; no raw logs; battery safety.
- NH-04: existing device/service/controller/API/Vuex boundaries; additive
  optional contract only.
- NH-06: bounded timers/limits, shutdown cleanup, persistence unchanged except
  spec'd check clearing; failures preserve state and are retryable.
- BE-01..05/FE-01..05: ports/fakes, no lock during callbacks, race tests, Vuex
  single truth, contracts ingress validation, accessible controls/layouts.

## Verification

Proposed: `go test ./internal/firmware/... ./internal/api/... ./internal/controllers/...
./models/devices/... ./internal/mqtt/...`, `go test -race` affected; frontend Jest
contracts/domain/service/store/components, `npm run lint`, `npm run build`,
`npm run type-check:e2e`, desktop/mobile Playwright new/affected specs; OpenAPI
lint. Actual results recorded in tasks/completion when implemented.

## Debt/risks

- Z2M version differences in update/abort response timing; device reports remain
  authoritative; timeouts provide safe recovery.
- Sleepy battery devices may still fail when woken late; UI explains and blocks
  below 70%/unknown; Z2M schedule remains a future separate feature.
- No OTA history or notifications; not requested.

## Completion

Implemented locally on `feat/ota-install-and-permit-join` (MINOR bump to 3.34.0).
Checks run 2026-12-29: enumerated backend package sweep all `ok`; `go test -race`
affected packages pass; frontend lint 0 errors, production build and e2e
type-check pass; targeted Jest suites pass (full Jest retains the same 6 unrelated
Node 18 environment failures); Playwright desktop/mobile firmware update/abort,
battery confirmation, permit join placement/navigation/Panel reload, Settings,
mesh map and layout checks pass; OpenAPI lint valid. No live Zigbee2MQTT hardware
verification was performed.
