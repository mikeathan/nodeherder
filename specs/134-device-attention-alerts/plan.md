# Plan: Device attention alerts for low battery and offline recovery

Spec: [spec.md](spec.md) | ADR: [adr-001](adr-001-device-alert-policy.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths and current behavior:

- `backend/internal/notify/{notify.go,health.go,ntfy.go}`: one `Dispatcher`
  owns config reads, 60 s dedupe, status counters and the ntfy channel;
  `Watcher` polls system health and sends only on transitions, deciding under a
  mutex and sending outside it. `internal/notify` already imports settings and
  utils.
- `backend/models/settings/config.go`, `cache.go`: `hub.notify` has
  `enabled`, `serverUrl`, `topic`, `healthAlerts`; `DefaultNotifyConfig` is
  disabled with health alerts armed; `ValidateNotifyConfig`,
  `SaveNotifyConfig` (restore-on-failure) and `LoadNotifyConfig` own it;
  `cloneHubConfig` clones it for snapshots; missing record backfills default.
- `backend/internal/api/system_notify.go`: protected status/config/test routes;
  config request requires `enabled` and `healthAlerts` pointers and rejects
  unknown fields; response echoes saved projection.
- `backend/internal/services/device_lifetime.go`:
  - `Seed` sets availability online and emits `OnNewDevice`;
  - `Update` updates accepted state (`collectUpdate` / `acceptExposeReport`),
    restores availability online from an offline state, then filters live
    publication through `ObservationPublisher`;
  - `ApplyDeviceAvailability` emits `OnDeviceAvailabilityChanged` for broker
    online/offline transitions; local timeout emits the same callback;
    `ProviderOffline` emits the same callback.
- `backend/internal/controllers/hub-controller.go`: `createDeviceProcessor`
  wires `DeviceRequestEvents`; `handleDeviceUpdated`/`handleDeviceAdded`
  broadcast/store; `handleDeviceAvailabilityChanged` broadcasts/stores/notifies
  cache; `ProviderDeviceOffline` has a no-active-lifetime fallback path that
  updates availability and broadcasts directly; device removal and config
  listener paths exist.
- `backend/models/devices/device.go`: exposes are accessed through
  `GetExpose`/`ExposesSnapshot`; values are held in synchronized `EntityData`.
  The frontend reads `battery` then `battpercentage` and uses `LOW_BATTERY = 20`.
- `frontend/src/components/hub/settings/NotificationsSettings.vue`: current
  section uses `UiCard`/`UiField`/`UiToggle`/`UiButton` but raw `nh-set-row`
  rows; shared `UiSettingRow` is already used in Logger/Storage/Device settings.
- `frontend/src/services/notify.service.ts`, `types/settings.type.ts`,
  `contracts/settings.ts`, `store/modules/hub-state/index.ts` own the frontend
  config shape, runtime validation and fallback defaults.

Design:

1. **Settings/API contract (`models/settings`, `internal/api`, frontend types):**
   - Add `DeviceOfflineAlerts bool json:"deviceOfflineAlerts"` and
     `DeviceBatteryAlerts bool json:"deviceBatteryAlerts"` to `NotifyConfig`;
     `DefaultNotifyConfig` sets both false. No new validation rules.
   - `NotifyConfigRequest` adds pointer fields for both; omitted pointers keep
     the current saved value (loaded via `m.Config.LoadNotifyConfig`, default
     false if unavailable), while explicit booleans replace. Responses always
     include both fields. Existing required fields/validation and unknown-field
     rejection stay.
   - Frontend validation normalizes missing new booleans to false (additive
     compatibility) and rejects non-boolean values; saves send both explicitly.
     `createAppconfig`, hub-state getter fallback and draft/watcher/save logic
     include both.
2. **Device battery helper (`models/devices`):** Add an exported helper/method
   returning battery percentage with valid finite range (0–100) from expose
   `battery`, falling back to `battpercentage`, reading through synchronized
   entity data; invalid/missing values report unknown. Matches frontend key
   precedence and threshold policy.
3. **Accepted-state signal (`models/devices`, `internal/services`):**
   - Add optional `OnDeviceStateAccepted func(device *devices.Device, delta
     map[string]interface{})` to `DeviceRequestEvents` with builder method.
   - Invoke it from `DeviceLifetimeService.Update` after accepted state (and
     automation/metrics path) when `delta` is non-empty, before/alongside
     publication so filtered UI updates cannot hide battery transitions. Keep
     callbacks observational; no change to state, automation, metrics or
     broadcast ordering semantics.
   - `Seed`/`OnNewDevice` already provides the baseline device snapshot; no new
     seed callback is required.
4. **Device alert watcher (`internal/notify/device.go`, tests):**
   - `DeviceObservation` carries device ID, friendly name, availability,
     optional battery percent and disabled flag. The watcher reads config
     through a provider and owns per-device state under a mutex:
     `availabilityKnown/offline/offlineAlerted`,
     `batteryKnown/lowBattery/lowBatteryAlerted`.
   - Disabled channel: clear all state, no alerts. Disabled device: forget
     device state. `DeviceOfflineAlerts`/`DeviceBatteryAlerts` off: reset that
     hazard's state to the current observation with no alert, so enabling later
     does not alert existing conditions.
   - First valid observation per hazard sets a silent baseline. A fixed
     5-second startup settle window (`DefaultStartupSettleWindow`) treats
     retained state/availability replay in either order as baseline-only so a
     reconnect cannot emit a false offline alert. Offline onset queues one alert
     and marks armed; recovery queues one recovery only when armed; duplicate
     observations do nothing. Battery uses `<20` low and `>=20` recovery;
     missing/invalid values do not change state; a first observed low battery is
     baseline-only.
   - Message formatting is fixed and privacy-bounded: sanitize/collapse control
     whitespace in the friendly name, trim to a bounded rune count (fallback
     “Unnamed device”), include only the name and battery percentage. Suggested
     copy: title “Device offline” / body “<name> is offline.” (priority 4);
     “Device back online” / “<name> is back online.” (priority 3); “Low battery”
     / “<name> battery is low (18%).” (priority 3); “Battery recovered” /
     “<name> battery is back at 100%.” (priority 2). No IDs, addresses,
     payloads, topics or extra exposes.
   - Own one worker goroutine started by `Start(ctx)` and joined by `Wait()`
     (mirroring health watcher lifecycle). `Observe`/`Forget` lock briefly,
     evaluate transitions, format messages and enqueue to a bounded pending
     queue without network I/O; the worker drains serially through the shared
     `Dispatcher.Send` with the hub context. Queue overflow drops the newest
     alert with a bounded log; the transition is still recorded so repeated
     reports cannot spin, and recovery is armed only when the onset enqueue
     succeeded. Pending memory is bounded; no unbounded growth.
   - Remember: sends are synchronous and bounded by `SendTimeout` in the worker
     only; never inside device lanes.
5. **Controller/hub wiring (`internal/controllers`, `internal/hub.go`):**
   - Add optional `WithDeviceAlertObserver` option and controller helper that
     builds `DeviceObservation` from safe device getters/config cache and calls
     `Observe` or `Forget`.
   - Observe on device added, accepted-state updates, device updates and
     availability changes; resolve the device for `OnDeviceAvailabilityChanged`
     (store lookup). Hook the direct `ProviderDeviceOffline` fallback path and
     removal paths to `Forget`; config listener forgets disabled devices and
     re-observes stored devices on defaults changes so only devices whose
     effective disabled state changed clear their episode.
   - Create one `notify.NewDeviceWatcher(notifyDispatcher,
     store.AppConfig().LoadNotifyConfig, clock)` in `hub.go`, start it with the
     hub context, wire `OnConfigSaved` to `Reset`, join on cancel, and add a
     shutdown hook that calls `Shutdown()` and `WaitContext` before the store
     closes. Pass it into controller options. No new goroutine outside the
     watcher; no new subscription.
6. **UI/UX design (`NotificationsSettings.vue`, shared components):**
   - Keep the section heading “Notifications” and existing offline/not-ready
     notices. Update intro help to mention automation notifications,
     system-health problems and optional device alerts.
   - Single form with two `UiCard`s:
     - **Notification channel** (icon `bell`, heading level 3): `UiSettingRow`
       for “Send notifications”; `UiField` for ntfy server URL and Topic with
       existing validation/help; delivery status key/value block kept compact
       and readable.
     - **Alert types** (icon `warn`, heading level 3): three `UiSettingRow`
       switch rows using `UiToggle`: “System health problems” (help: MQTT,
       storage, integrations & Zigbee2MQTT degrade/recover), “Device goes
       offline” (help: alert when a device goes offline and comes back;
       already-offline devices are not alerted after a hub restart), “Low
       battery” (help: alert below 20% and when back at 20% or more; same
       threshold as Home attention). No duplicated visible label beside the
       toggle; labels are unique accessible names.
   - Action row below the cards inside the form: primary “Save notifications”,
     secondary “Send test”, saved/test feedback with icon + text (never
     colour-only). Keep all tabs/forms locked by existing offline/readiness
     gating and preserve saved-projection application.
   - Remove raw `.nh-set-row` markup from this section; rely on `UiSettingRow`
     spacing and tokens so mobile stacking matches Logger/Storage settings.
     Only minimal scoped styles for the action row/status if needed.
7. **Docs:** update `docs/api/openapi.yaml` `NotifyConfig`, `docs/setup.md`
   notifications, `docs/operations.md` troubleshooting, `specs/README.md`.

Significant decision: [ADR-001](adr-001-device-alert-policy.md) records the
in-memory transition policy, opt-in defaults, fixed threshold and worker/queue
boundary.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 134 with US/AC, FR/NFR, ADR and plan recorded before production edits | PASS (planning) | PASS after acceptance evidence |
| NH-02 | Alerts are observational: no device/automation/metrics/command mutation; accepted-state signal covers filtered publication; baseline/repeat/disabled behavior specified | PASS (design) | PASS (device-lifetime + controller tests) |
| NH-03 | Reuse authenticated settings/routes; config strict validation; messages bounded to name/percent; no IDs/payloads/topics in logs/errors | PASS (design) | PASS (watcher/API tests + review) |
| NH-04 | Watcher owns alert policy; notify dispatcher owns delivery; controller adapts device events; additive config fields/API; ADR records boundary/alternatives | PASS (design) | PASS |
| NH-05 | Traceability below maps every AC/FR to tests/manual checks; fake channel/server, race and browser checks recorded; real-device tests not run | PASS (plan) | PASS (local checks recorded; Node 24-only full suite noted) |
| NH-06 | In-memory state, bounded queue/worker, context cancel/join, legacy defaults/backup compatibility, disabled/removed cleanup, no destructive operation | PASS (design) | PASS (lifecycle/race/config tests) |
| BE-01 | Detection/formatting in `internal/notify`; device helper in model; transport/controller wiring thin; unit tests use fakes | PASS (design) | PASS |
| BE-02 | New accepted-state callback is observational and ordered after accepted state; repeated events, disabled/seed/update/availability paths separately tested; no automation read change | PASS (design) | PASS (device-lifetime tests) |
| BE-03 | Watcher has one owned worker, context cancellation, Wait join, bounded queue, mutex state; no network I/O on device lanes; race run on affected packages | PASS (design) | PASS (race + shutdown tests) |
| BE-04 | Additive config defaults/legacy load/backup round-trip; no schema/query/retention change; save failure restore preserved | PASS (design) | PASS (settings/API tests) |
| BE-05 | Existing protected routes; additive fields and backward-compatible omission semantics documented in OpenAPI; bounded errors unchanged | PASS (design) | PASS (handler/OpenAPI checks) |
| FE-01 | Existing Vuex hub-state and `notify.service.ts` own config; component owns presentation; no new store/service module | PASS (design) | PASS |
| FE-02 | `NotifyConfigType`, service validation/normalization and save payload match backend; existing appConfig snapshot carries fields; mocks/fixtures updated | PASS (design) | PASS (Jest + browser tests) |
| FE-03 | Offline/readiness gating, dirty/saved states, hub-reported save/test feedback preserved; no optimistic notification claims | PASS (design) | PASS (browser tests) |
| FE-04 | Shared `UiCard`/`UiSettingRow`/`UiField`/`UiToggle`, unique labels, keyboard/focus, non-colour status, desktop + 390px mobile verification | PASS (design) | PASS (e2e + axe/layout checks) |
| FE-05 | No secrets in bundle; topic field behavior unchanged; no new browser persistence/logging of household data | PASS (design) | PASS |

## Contracts, data, rollout

- Settings: additive optional `hub.notify.deviceOfflineAlerts` and
  `hub.notify.deviceBatteryAlerts`; JSON/default false; clone/persist/backup
  through existing config; no migration. Frontend ingress shares
  `parseNotifyConfig` between HTTP responses and hub snapshots.
- HTTP: `POST /api/system/notify/config` request accepts optional new booleans
  (omitted preserves current saved value); always returns both. Existing
  `/status` and `/test` responses unchanged. Auth/rate limits unchanged.
  `docs/api/openapi.yaml` uses a response schema requiring both new booleans
  while the request schema keeps them optional.
- WS/MCP: no new contract; existing `appConfig` snapshot naturally carries the
  new fields after save/broadcast.
- Device signals: new internal `DeviceRequestEvents` callback; no MQTT/HTTP
  input or device-state schema change.
- Rollout: backend and frontend deploy together; defaults off mean zero new
  egress on upgrade. Rollback removes source/spec diff and reverts new config
  keys (unknown fields on old code are ignored by persisted config loader; old
  settings UI cannot show them until upgraded).
- Recovery: failed config save restores previous config as today; failed ntfy
  sends are status-visible and retried only on a later transition; watcher
  restarts silent.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01..04 | `backend/models/settings/{config.go,cache.go}`, `internal/api/system_notify.go`, `docs/api/openapi.yaml`, `frontend/src/{services/notify.service.ts,types/settings.type.ts,contracts/{settings,notify,hub}.ts,store/modules/hub-state/index.ts}` | Backend settings/cache/handler tests (defaults, legacy, omit-preserves, round-trip); Jest `notify.service.test.ts`, `contracts/notify.test.ts`, hub-state tests; Playwright `Settings.spec.ts` desktop+mobile | PASS (local targeted + browser) |
| FR-02/03/AC-05..09 | `backend/internal/notify/device.go`, `internal/controllers/hub-controller.go`, `internal/hub.go`, `models/devices/requests.go`, `internal/services/device_lifetime.go` | Watcher transition table (baseline, startup settle/replay order, offline/online, duplicate, disabled/removed/option-off, dropped-onset recovery, concurrent reset/forget); controller tests/fake observer for new/update/accepted/availability/remove/disable/local-timeout/provider fallback; hub shutdown join | PASS (local race tests) |
| FR-04/AC-10..13 | `backend/models/devices/device.go`, `internal/services/device_lifetime.go`, `internal/controllers/hub-controller.go`, `internal/notify/device.go` | Battery helper tests (`battery`/`battpercentage`, invalid/out-of-range); lifetime accepted-state test with publication suppression; watcher threshold/recovery tests | PASS (local race tests) |
| FR-05/06/AC-14..16 | `backend/internal/notify/{device.go,notify.go}`, `internal/hub.go` | Fake slow/failing channel non-blocking + bounded queue + reset/disable cancel + shutdown/race tests; message copy/privacy sanitization tests; dispatcher status tests | PASS (local race tests) |
| FR-07/AC-02,03,15 | `backend/internal/api/system_notify.go`, `docs/api/openapi.yaml`, `docs/setup.md`, `docs/operations.md` | Handler tests and OpenAPI lint; docs review | PASS (valid with 127 pre-existing warnings; docs updated) |
| FR-08/AC-01..04,17,18 | `frontend/src/components/hub/settings/NotificationsSettings.vue`, shared `UiCard`/`UiSettingRow`/`UiField`/`UiToggle`; `frontend/e2e/Settings.spec.ts` | Jest service/config tests; Playwright Settings desktop (`@responsive`) and mobile viewport, keyboard/focus + no overflow; lint/build/type-check | PASS (12 browser cases desktop+mobile, targeted Jest, lint 0 errors, build/type-check) |
| NFR-01..03,SC-01..03 | affected backend/frontend paths | Backend explicit package test set, build, vet, race on notify/controllers/services/models/api; frontend targeted Jest, lint, build, `type-check:e2e`, Settings e2e desktop+mobile; no real devices. Full Jest in local Node 18 has 6 environment-only failures (repo requires Node 24); node--test server suite needs Node 24 WebSocket global | PASS for checks run; full Jest/server suite unrun under required Node 24 |

Actual verification (recorded 2026-12-20, local checks; maintainer review pending):

- Backend (`backend/`): `go test . ./configs/... ./internal/... ./mocks/...
  ./models/... ./repository/... ./store/... ./testing/... ./utils/...`,
  `go build ... .` and `go vet ... .` passed. `go test -race
  ./internal/notify/... ./internal/controllers/... ./internal/services/...
  ./models/settings/... ./models/devices/... ./internal/api/... -count=1`
  passed. Literal `./...` remains blocked by unreadable ignored runtime
  `data/device-providers`; no runtime data touched.
- Frontend (`frontend/`): targeted Jest `notify.service.test.ts`,
  `hub-state/index.test.ts`, `contracts/notify.test.ts`, `contracts/hub.test.ts`
  (31 tests) passed; `npm run lint` 0 errors (112 pre-existing warnings);
  `npm run build` and `npm run type-check:e2e` passed; Playwright
  `e2e/Settings.spec.ts --project=desktop --project=mobile` 16 passed. Full
  `npm test -- --runInBand` had 6 environment-only failures under local Node 18
  (`File`/`Intl`/`crypto` behavior; repo `.nvmrc` is 24), and `node --test
  tools/server/routes.test.mjs` requires Node 24's global `WebSocket`; no
  feature-related failure observed. OpenAPI Redocly lint validated with 127
  pre-existing warnings.

## Debt, risks, exceptions

- Risk: a bridge-wide outage can produce one offline message per device in
  addition to the system-health alert. Mitigation: per-device transitions plus
  dispatcher dedupe; batching/coalescing is a follow-up if real installs show
  noise. No real-device test in this change.
- Risk: hub restart forgets episodes and omits alerts for conditions already
  present. Mitigation: documented baseline policy and visible UI labels;
  opt-in help copy states it.
- Risk: bounded queue overflow drops a pending alert while state advances.
  Mitigation: fixed capacity, serialized worker, bounded log, dispatcher status
  remains truthful; tests cover non-blocking and no device-path impact.
- Risk: a real offline transition occurring during the 5-second startup settle
  window is treated as baseline. Mitigation: bounded short window, documented
  in UI/ADR; retained replay false-alert avoidance is higher value.
- Follow-up (not in v1): configurable battery threshold, cross-device batching,
  additional channels, ntfy token auth, backend inbox/audit.
- No exceptions requested; component constitutions remain proposals and no
  approval is claimed.

## Completion

Implemented and locally verified on 2026-12-20; maintainer review remains
pending. An independent reviewer reviewed the full diff and all findings were
addressed in the same change (queue slice clearing, startup retained-replay
settle baseline, synchronous shutdown/intake stop/state clear, reset/removal
pending+in-flight cancellation, hub ingress normalization, defaults-listener
scope, OpenAPI response schema, and added regression/browser coverage). No
unapproved exceptions or approval are claimed.
