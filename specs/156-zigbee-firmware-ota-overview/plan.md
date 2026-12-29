# Plan: Zigbee firmware/OTA overview and manual update checks

Spec: [spec.md](spec.md) | ADR: [adr-001-firmware-on-device-record.md](adr-001-firmware-on-device-record.md)
Status: Implemented locally — checks recorded; maintainer review pending | Author: engineering (agent draft for maintainer review) | Updated: 2026-12-29
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Observed facts (verified in the current tree)

- `backend/models/devices/bridge.go` `BridgeInfo` parses `definition.supports_ota`,
  `definition.model`, `model_id`, `manufacturer`, `date_code` and
  `software_build_id`; `RegisterBridge` (`backend/internal/services/device_registrar.go`)
  does not copy any of them into the device firmware-visible fields.
- `backend/models/devices/device.go` `CreateEntityFromExpose` accepts only
  `numeric`, `binary`, `enum`; composite/text exposes are skipped
  (`TestRegisterBridgeSkipsUnsupportedExposeTypes`).
- Device MQTT state reaches `DeviceProcessor.CreateOrUpdateDevice`
  (`backend/internal/services/device_processor.go`) and then
  `DeviceLifetimeService.Update` -> `collectUpdate`
  (`backend/internal/services/device_lifetime.go`), which iterates payload keys
  and ignores any key without an existing expose. A top-level `update` object is
  therefore dropped. `Update` returns early when no expose delta/live output is
  produced; liveness/availability and automation/metrics/observation paths run
  only from expose reports.
- Device updates are persisted via `broadcastAndStoreDevice` /
  `store.StoreDevice` to `devices.db` (`backend/internal/controllers/hub-controller.go`,
  `backend/repository/device_file.go`, spec 102) and `devices.db` is a backup source
  (`backend/store/store.go`). `ws.DeviceUpdated` carries
  `devices.UpdatePackage`; the frontend `hub-state` module owns the device map
  (`frontend/src/store/modules/hub-state/index.ts`).
- `backend/internal/mqtt/mqtt.go` has a fixed bridge-topic allow-list;
  `hub-controller.go` `responseHandler` routes bridge responses. Neither knows
  `bridge/response/device/ota_update/check`.
- Closest pattern for an on-demand Z2M request: mesh map spec 137
  (`bridge/request/networkmap`, correlated response, timeout, broadcast, POST
  refresh route with CSRF/Origin/`X-NodeHerder-Request`, per-route rate limiting).
- Settings sections live in `frontend/src/components/hub/settings/sections.ts`
  (Devices group includes Zigbee network and ESPHome); the Settings route reads
  `?section=`. Device About renders `deviceAboutRows` in
  `frontend/src/domain/devices/page.ts`.
- Z2M documented OTA API: device state `update` object with states `idle`,
  `available`, `scheduled`, `updating` (plus `progress`/`remaining`, optional
  `installed_version`/`latest_version`); manual check request
  `bridge/request/device/ota_update/check` `{"id":"<ieee or friendly_name>"}`;
  response on `bridge/response/device/ota_update/check` with `status`, optional
  `error`, `transaction` and `data: {id, update_available, source?,
  release_notes?, downgrade?}`. Exact response shape is assumption A1 in the spec
  and must be verified against the deployed Z2M version during implementation.

### Backend design (smallest suitable)

1. **Model** — new `backend/models/devices/firmware.go`:
   - Exported `FirmwareSummary` (version, otaSupported, manufacturer, model,
     state, installedVersion, latestVersion, progress, remainingSeconds,
     reportReceivedAt, `Check *FirmwareCheck`) and `FirmwareCheck` (status
     idle/checking/failed, checkedAt, updateAvailable, downgrade, source,
     releaseNotes, error category). JSON tags are a stable additive contract;
     nil fields omit/mean unknown.
   - Parsing/normalization helpers accept the raw `update` object only (bounded
     type checks, recognized states, finite 0–100 progress, bounded remaining,
     bounded version strings) and the check response fields; unknown extra fields
     are ignored; malformed entries never panic or leak raw payload text. A merge
     helper preserves previously known fields on partial reports and clears
     progress/remaining when the state is not `updating`. `check.status="checking"`
     is never persisted.
   - `Device` gains `Firmware *FirmwareSummary \`json:"firmware,omitempty"\`` plus
     thread-safe accessor/clone methods guarded by the existing device mutex.
     `UpdatePackage` gains `Firmware *FirmwareSummary \`json:"firmware,omitempty"\``
     and firmware counts as live output for the normal publish/store path
     (`HasData` stays expose-only if that avoids semantic changes; add an explicit
     firmware-output path, see step 2).
2. **Device update side channel** — `DeviceLifetimeService.Update` /
   `collectUpdate` (`device_lifetime.go`):
   - Read the top-level `update` key from the raw payload before/alongside expose
     iteration; pass it to the firmware parser and update `device.Firmware`
     through the mutex. If the merged summary changed, publish/store it through the
     existing device update path (`UpdatePackage.Firmware`, `OnDeviceUpdated` ->
     broadcast + `StoreDevice`) without including it in expose `Data`.
   - Firmware-only payloads MUST NOT add expose deltas, trigger automations, enter
     metrics/observations, or change availability/last-seen (an `update` object can
     come from Z2M's cache/check rather than a device report). Unchanged firmware
     payloads produce no write/broadcast. Device creation (`createExposeFromBridge`)
     and bridge reconciliation ignore `update` as an expose; bridge metadata
     updates (`RegisterBridge`) set otaSupported/manufacturer/model and persist when
     changed.
   - Add focused tests in `backend/internal/services/device_lifetime_test.go` and
     `backend/models/devices/device_test.go` (new firmware companion tests) for
     repeated/unchanged, partial, malformed, disabled, offline, seed and
     firmware+expose combined payloads, preserving existing BE-02 behavior.
3. **Check coordinator** — new `backend/internal/firmware` package:
   - `Service` owns bounded in-memory pending checks and per-device minimum
     interval state: mutex-protected map[deviceID]pending{transaction, deadline,
     timer}, hub-wide in-flight cap 4, 10 s per-device interval, 60 s timeout via
     injected `utils.Clock`. Constructor options inject a device lookup, a
     request-publish closure, and an apply/broadcast callback so the package stays
     free of MQTT/controller details (BE-01).
   - `Request(deviceID)` validates eligibility (Zigbee/MQTT device exists, online,
     OTA supported, state not `updating`, not already checking, hub quota/rate),
     generates a transaction, calls publish, records pending, starts one timer and
     returns accepted/typed sentinel errors. Publish failure leaves no pending
     state/timer.
   - `HandleResponse(payload []byte)` validates a bounded envelope, ignores
     unknown/mismatched transactions or device ids, correlates the pending check,
     stops its timer, parses `status`/`data`/sanitized error, and calls apply with
     a completed result. `Timeout` marks a sanitized `failed` result. `Close()`
     stops all timers and prevents later callbacks; callbacks run outside the lock.
     Tests in `backend/internal/firmware/service_test.go` (+ parser tests in the
     package or `models/devices`) cover success/error/malformed/mismatched/duplicate/
     concurrent/race, timeout, rate limit, quota, publish failure, shutdown.
   - Hub wiring in `backend/internal/hub.go` constructs the service (real clock;
     publish closure rejects when MQTT disconnected and calls
     `mqtt.Publish("bridge/request/device/ota_update/check", ...)`; apply closure
     updates the device check fields, stores via the normal device store and
     broadcasts `deviceUpdated`), passes it to the controller/router and registers
     `Close()` on shutdown.
4. **MQTT** — `backend/internal/mqtt/mqtt.go` adds
   `bridge/response/device/ota_update/check` to the accepted bridge response list
   only. `hub-controller.go` adds a response handler calling
   `Service.HandleResponse` and dispatches it from `responseHandler`; errors are
   logged without payload contents. No request path for update/schedule/abort/
   downgrade exists.
5. **HTTP API** — new `backend/internal/api/zigbee_firmware.go`:
   - `POST /api/zigbee/firmware/check` registered in `routes.go`; requires an
     authenticated context, `X-NodeHerder-Request: 1`, cookie CSRF Origin check
     (`allowedOriginsMap()`), JSON body `{"deviceId":"..."}` only (strict,
     bounded); responses `202` accepted or `400/401/403/404/409/429/503` JSON
     `{"error":"<category>"}`; `Cache-Control: private, no-store`. Rate limiting
     and concurrency decisions live in the firmware service (the existing
     `ratelimiter` pattern may guard request flood as well). Update
     `api/middleware.go` CORS conditional headers for the new POST path if the
     existing path list requires it. Add `zigbee_firmware_test.go` (registered
     in `routes_test.go`) covering auth, CSRF/header, malformed body, mapping of
     service errors, and unaffected neighbours.
   - No `GET` route is needed: firmware is part of the device payloads already
     delivered by the authenticated hub-state load; updates arrive on
     `deviceUpdated` with the optional `firmware` field. `docs/api/openapi.yaml`,
     `docs/api/README.md` and `docs/api/websocket-events.md` are updated for the
     new field/route.
6. **Frontend**:
   - Types/contracts: extend `frontend/src/types/device.d.ts` (`FirmwareSummary`,
     `FirmwareCheck`, optional `Device.firmware`, `DeviceUpdate.firmware`) and add
     `frontend/src/contracts/firmware.ts` with a strict runtime parser (known
     states, bounds, finite numbers, timestamp strings; drops/degrades malformed
     firmware without corrupting the device). Apply it at device ingress: hub-state
     device payload commit and `updateDevice` (WS) path.
   - State: extend `hub-state`'s `updateDevice` mutation to merge a validated
     `firmware` field (and preserve it when absent from other updates), keeping it
     the single device truth (FE-01). No separate firmware Vuex module/store.
   - Service: `frontend/src/services/zigbee-firmware.service.ts` POSTs
     `{deviceId}` via `fetchWithAuth` with `X-NodeHerder-Request: 1`, maps error
     categories to messages and never retries automatically or queues offline.
   - Domain: `frontend/src/domain/zigbee/firmware.ts` classifies states
     (available/updating/checking/idle/unknown/not-supported/offline/stale),
     summary counts, filtering/sorting, progress/remaining/version/time labels,
     last-check precedence (device state vs check info kept separate), and safe
     source classification (`http(s)` link vs plain text); no version comparison.
   - UI: register a new Settings section id `firmware`, title **Firmware**, group
     **Devices** in `frontend/src/components/hub/settings/sections.ts` (new
     `FirmwareSection.vue` under `components/hub/settings/`, plus small row/detail
     component(s) as needed), reading `hub-state` devices. It shows summary
     counts, search/state filters, per-device state/versions/progress/check
     details, release notes as plain text with line breaks, safe source link,
     downgrade label, honest unknown/stale/offline/not-supported states, and a
     per-device Check button with busy/error/disabled explanations and link to the
     device page. No "Check all" or any update/install control.
   - Device page: add a read-only Firmware block (`DeviceFirmware.vue` or a section
     in `DeviceAbout.vue` via `domain/devices/page.ts`/a new helper) for Zigbee
     devices, linking to `Settings?section=firmware`; non-Zigbee devices unchanged.
     Reuse existing cards/typography/buttons; add a suitable icon only if no
     existing icon fits.
   - Mock server: add firmware fixtures to `frontend/tools/server/state.mjs` and a
     route/WS update in `frontend/tools/server/routes.mjs` (player check accepted,
     simulated completion) so `npm run test-server` + `npm run dev` cover the
     section; keep the mock partial-coverage note.
7. **Tests and docs**:
   - Go: model parser/merge/bounds and JSON round-trip; `device_lifetime`
     side-channel isolation/repeat behavior; firmware service concurrency/timeouts
     with fake clock (`go test -race`); controller/MQTT response routing and
     allow-list; API auth/CSRF/errors; backup/restore round-trip and old-record
     compatibility.
   - Frontend: contract parser, domain classification/counts/source safety,
     `hub-state` firmware merge, service POST error handling, Settings section and
     device-page component/Playwright flows (desktop + mobile, keyboard/axe), no
     batch-check assertion; mock server tests.
   - Docs: OpenAPI/WS docs, settings section references in README/help if
     applicable; spec index row 156. Version: MINOR bump in
     `frontend/package.json` when implemented (new user-visible capability).

### Alternatives considered

- Put firmware in exposes/metrics: rejected because composite/text exposes are
  unsupported and would change automation/metrics/observation semantics.
- Separate firmware store/event like mesh map: rejected; per-device display state
  belongs on the device record and would create competing truth (ADR-001).
- Trigger update installation in the same spec: rejected; long-running/risky
  Z2M lifecycle (reboot, re-interview, reporting config changes, no rollback)
  needs its own spec and confirmation design.
- Derive "update available" from version inequality: rejected; versions are opaque
  and downgrades/custom sources make comparison wrong.

## Constitution Check

Planned design checks (not execution results). Before merge, each row must record
the actual command/result in the traceability table.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 156 resolves location, persistence, precedence, batch and notes scope; questions resolved with requester | PASS (spec) | pending |
| NH-02 | Firmware is a display-only side channel; never changes expose deltas, availability, last-seen, automations, metrics or observations; reports vs check result vs persisted stale state distinct; check request never shown as confirmed without WS evidence | PASS (design) | pending |
| NH-03 | Existing authenticated route + CSRF/Origin + request header; inbound MQTT payloads validated/bounded; untrusted release notes rendered as text; source links restricted to http(s); no secrets/raw payload logs; no public/MCP exposure | PASS (design) | pending |
| NH-04 | Device record additive optional field (ADR-001); existing controller/service/repository/contract/Vuex boundaries; HTTP/WS/MQTT contracts listed; no new dependency | PASS (design) | pending |
| NH-05 | Every AC maps to Go/Jest/Playwright checks; fake MQTT/clock/store; no household devices; affected suites, race, lint, build, OpenAPI lint and E2E passed locally (results in Completion) | PASS (implemented) | pending |
| NH-06 | Bounded fields/concurrency/timeouts; backup inclusion via devices.db; old records unknown without migration; transient checking not persisted; shutdown clears timers; failures preserve last known state | PASS (design) | pending |
| BE-01 | New `internal/firmware` coordinator uses injected lookup/publish/apply ports; parsing/normalization in model; API validates/delegates; no live broker in domain tests | PASS (design) | pending |
| BE-02 | Side-channel parsing leaves `collectUpdate` expose/delta/seed/availability semantics intact; repeated/unchanged/disabled/offline/seed/combined tests required | PASS (design) | pending |
| BE-03 | Pending timers/maps owned by service mutex; callbacks outside lock; bounded timeouts; clock injection; `Close()` cleanup; race tests planned | PASS (design) | pending |
| BE-04 | No metrics/query change; additive JSON persistence with old-record fixtures and backup coverage; device store writes only on changed firmware | PASS (design) | pending |
| BE-05 | Route auth/errors/cache documented in OpenAPI; no MCP changes; no public access expansion | PASS (design) | pending |
| FE-01 | `hub-state` remains single device truth; settings component presentational; service handles transport; domain helpers pure | PASS (design) | pending |
| FE-02 | `types/` + `contracts/firmware.ts` runtime parser at device ingress; WS/HTTP/mock producers and consumers covered | PASS (design) | pending |
| FE-03 | Check shows requested/checking vs last completed result; disconnected/offline/error states explained; no auto-retry; no queue; stale/timeout distinct from no-update | PASS (design) | pending |
| FE-04 | Shared controls/theme; accessible names, keyboard, focus, text status; desktop 1280 and mobile 320/390 Playwright/axe checks; no destructive action | PASS (design) | pending |
| FE-05 | Fetch via existing auth helper; no secrets or household firmware metadata beyond display in browser storage; untrusted notes not HTML | PASS (design) | pending |

## Contracts, data, rollout

See spec Entities. Summary of external changes:

- **Persistence**: optional `Device.firmware` JSON object (version 1) in existing
  `devices.db` records; additive only, old records load as unknown; included in
  backups automatically. No new file/DB or migration. Rollback to an older hub
  ignores the field; no data loss.
- **HTTP**: new authenticated `POST /api/zigbee/firmware/check` with strict body,
  request header/CSRF/Origin, error categories (`400`, `401`, `403`, `404`, `409`,
  `429`, `503`), 202 accepted, no-store. Documented in `docs/api/openapi.yaml`
  and `docs/api/README.md`.
- **WebSocket**: existing `deviceUpdated` payload and hub-state device payload
  gain optional `firmware`; malformed firmware is ignored client-side while the
  rest of the device update applies. Documented in
  `docs/api/websocket-events.md`.
- **MQTT**: publish `bridge/request/device/ota_update/check` (base topic prefixed,
  `{"id":"<ieee>","transaction":"<id>"}`); accept/route only
  `bridge/response/device/ota_update/check`; no OTA update/schedule/abort/downgrade
  topics. If the deployed Z2M does not echo transactions or requires friendly
  names, adjust the correlation/id assumption in the spec before merging
  (validate against the supported Z2M fixture, not household hardware).
- **UI**: new Settings section id `firmware` (`/settings?section=firmware`) and
  device-page block; no route/file rename.
- **Rollout**: backend/API contract first or together with frontend (additive
  fields ignored by old clients); mock-server fixtures updated in the same PR;
  MINOR version bump. No deployment config change.

## Traceability and verification

Proposed checks (unrun; record exact command/output at implementation in a new
`tasks.md`/completion log). From `backend/`: `go test ./...`, `go build ./...`,
`go vet ./...`, `go test -race ./internal/firmware/... ./internal/services/...
./internal/controllers/... ./internal/api/...`. From `frontend/`:
`npm ci`, `npm test -- --runInBand`, `npm run lint`, `npm run build`,
`npm run type-check:e2e`, affected Playwright desktop/mobile projects per
AGENTS.md.

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01–06, AC-15–16 | `backend/models/devices/{device,firmware}.go`, `backend/internal/services/device_lifetime.go`, `device_registrar.go` | `device_test.go`, `firmware_test.go`, `device_lifetime_test.go`, `device_registrar_test.go`, backup/round-trip tests (table cases: missing/partial/malformed/oversized/unknown state/merged fields, no expose/automation/metrics/availability side effects, old record load) | pending |
| FR-02 / AC-01–06, AC-13–14, AC-18 | `frontend/src/contracts/firmware.ts`, `domain/zigbee/firmware.ts`, `store/modules/hub-state/index.ts`, `components/hub/settings/FirmwareSection.vue`, `sections.ts`, `components/device/DeviceFirmware.vue`, `domain/devices/page.ts` | Jest contract/domain/store tests; Playwright settings + device page desktop/mobile (+ keyboard/axe), live update, filters, source safety, unknown/stale/offline states | pending |
| FR-03 / AC-07–12 | `backend/internal/firmware/*`, `backend/internal/api/zigbee_firmware.go`, `routes.go`, `hub-controller.go`, `internal/hub.go`, `internal/mqtt/mqtt.go`; frontend service | `go test -race` coordinator tests with fake clock/MQTT/store (success, error, malformed, mismatch, duplicate, timeout, quota, rate, publish failure, shutdown); API auth/CSRF/errors; Playwright check flow disabled/offline/updating/success/failure | pending |
| FR-04 / AC-10, AC-12, AC-17 | same as FR-03 plus allow-list/routes | Assert no update/schedule/abort/downgrade publisher/route, no batch control, no polling; race test | pending |
| SC-01 / all | whole change | Backend Go test/build/vet/race; frontend test/lint/build/type-check/e2e; mock server tests; OpenAPI lint | pending |

## Debt, risks, exceptions

- Z2M API/version drift: `update` object fields/states and check response shape may
  vary or be async/absent for sleeping devices (check can time out even though Z2M
  later publishes state). Mitigate with optional-field parsing, bounded timeout,
  retryable failure state, and fixture-verified assumptions A1–A3. No hard minimum
  Z2M version is added; unknown fields/states degrade safely.
- Release notes are untrusted text and can be long/markdown-like; bounded display
  as plain text avoids HTML injection. `source` can be a local path (shown as
  text, not a link). No server-side fetch, so no SSRF surface.
- Persisted firmware state can be stale after restarts/offline periods; UI must
  show last-reported rather than current, which needs manual/Playwright coverage.
- Not included and remains debt for a later spec: installing/scheduling/aborting/
  downgrading firmware, batch checks, notifications/automation on updates,
  OTA history, ESPHome firmware display.
- No exceptions requested; all constitution checks are planned PASS, execution
  evidence pending.

## Completion

Implemented locally on `feat/156-zigbee-firmware-ota-overview` (MINOR bump to
3.33.0). Deliverables: spec, plan, tasks, ADR-001, backend model/coordinator/API/
MQTT wiring, Settings → Devices → Firmware section and device-page block, mock
server fixtures and browser tests.

Checks run (2026-12-29):

- Backend: equivalent full package sweep excluding unreadable `backend/data` and
  `third_party` — all packages `ok`; `go test .` `ok`; `go build .` and package
  builds pass; `go vet` on affected packages passes; `go test -race
  ./internal/firmware/... ./models/devices/... ./internal/services/...` passes.
  `go test ./...` itself is blocked by the environment's unreadable
  `backend/data/device-providers` permission, so packages were enumerated
  individually.
- Frontend: `vue-tsc --noEmit --project tsconfig.build.json` passes; `npm run
  build` and `npm run type-check:e2e` pass; `npm run lint` reports 0 errors (113
  existing warnings); targeted Jest suites (contracts, domain, service, hub-state,
  sections, global search) pass 53 tests. Full `npm test -- --runInBand`: 214
  suites pass, 6 pre-existing suites fail under the environment's Node 18 (repo
  `.nvmrc` is 24) in date/File/crypto utilities unrelated to this change.
- Browser: `npm run build:e2e` passes; new `e2e/ZigbeeFirmware.spec.ts` desktop
  4/4 and mobile 1/1 pass; existing `Settings.spec.ts` 14/14, `devices.spec.ts`
  12/12 and `layout.spec.ts` desktop horizontal-overflow case pass.
- Docs: `npx @redocly/cli@2.92.0 lint docs/api/openapi.yaml` reports the document
  valid (134 warnings, none treated as errors).
- Not run: complete desktop/mobile Playwright suites; live Zigbee2MQTT hardware
  verification (not available and not allowed in automated tests).
- Review links: none yet (PR to be opened).
