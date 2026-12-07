# Plan: Hub settings and performance hygiene

Spec: [spec.md](spec.md) | Status: Implemented (local checks; review follow-ups recorded) | Author: engineering | Updated: 2026-12-06
Constitutions: parent 1.0.0; backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Observed facts (verified on `main` at `96ee1137`):

- `HubConfig` has no timezone; `automations.ScheduleLocation` reads `HUB_TIMEZONE` on every call
  (`backend/internal/automations/scheduler.go:270-302`).
- `internal/mqtt/mqtt.go:42` hard-codes `zigbee2mqtt/`; `AddTopic`/`RemoveTopic` subscribe and
  unsubscribe one topic at a time; `subscribeTopics` iterates a mutable slice.
- `internal/api/routes.go:146-229` wraps global middleware per request and protected middleware per
  matched route; `CORS` already builds its origin map once (`internal/api/middleware.go:46-48`).
- `utils/logger.go:196-206` marshals `logging.LogMessage` to a map before broadcasting.
- Frontend history/date helpers use the browser zone; `listAllDevices` and `findDevice` are
  closure-returning Vuex getters.

### Bundle A — hub settings

1. **Settings model.** Add `HubConfig.Timezone string` and a top-level `AppConfig.MQTT *MQTTConfig`
   (`BaseTopic string`). `NewAppConfig` uses one constructor; `NewAppConfigCache` backfills missing
   values. Default resolution: `HUB_TIMEZONE` → `TZ` → `Europe/London`; base topic
   `MQTT_BASE_TOPIC` → `zigbee2mqtt`.
2. **Validation and persistence.** `AppConfigCache.SaveHubSettings(timezone, baseTopic)` validates
   with `time.LoadLocation` and a base-topic validator, saves a cloned candidate, then publishes the
   new values. `publicSnapshotLocked` copies the MQTT section.
3. **WS contract.** Add `saveHubSettings` to `ws.EventHub`; the controller parses the payload, saves,
   calls `automations.SetScheduleTimezone` and `automationEngine.Initialize()` to rebase schedules,
   and returns the app config for the existing `appConfig` broadcast.
4. **MQTT composition.** The hub composition root reads the saved base topic and passes it via
   `mqtt.WithBaseTopic`; `mqtt.TLSConfigFromEnv` builds a fail-closed `*tls.Config` from
   `MQTT_TLS_*` files and `WithTLSConfig` applies it. A missing/invalid configured file stops
   startup; no variables leaves TLS untouched.
5. **Frontend settings.** Add a "Hub & MQTT" settings section (timezone datalist + base-topic input),
   types/contracts defaults, a `hub/saveHubSettings` action and a `hub/timezone` getter. The base
   topic shows a restart notice.

### Bundle A — single wildcard subscription (PERF-05)

- `MqttService` keeps `baseTopic` (normalised, no trailing slash) and a known-topic set.
  `AddTopic`/`RemoveTopic` mutate that set only. `OnConnect` calls `subscribeWildcard`, which
  subscribes `<baseTopic>/#` QoS 1.
- `messagePubHandler`: strip the base prefix; record `bridge/state`; drop `/set`, `/get`, unknown
  `bridge/*`, and non-bridge names absent from the known-topic set. Known device/bridge messages
  reach the existing handler unchanged.
- Keep `AddTopic`/`RemoveTopic` in the interface so bridge registration/rename handlers and mocks do
  not change, and record the retained bookkeeping as debt (the broker no longer sees per-topic
  subscriptions).

### Bundle A — display timezone and calendar semantics (FEUI-07)

- Add `frontend/src/utils/display-time.ts`: one cached `Intl.DateTimeFormat` factory, a display-zone
  setter and a zone label. A store subscriber applies the committed `hub.timezone`; mutations stay
  pure so snapshot replay cannot change live formatting.
- Add `frontend/src/domain/datetime/zone-calendar.ts` for the inverse problem: start of day, add
  calendar days, hub wall time → instant and instant → `datetime-local`, including DST gaps and
  overlaps. Use `Intl` parts and candidate-offset matching; never `setHours`/`getTimezoneOffset` for
  zone math.
- `historyRange(period, now, zone, customFrom?, customTo?)` and `dailyHistoryStats(series, zone)`
  use the hub zone for Today/Yesterday, daily buckets and custom inputs. Custom inputs are labelled
  and shown as hub wall time; a nonexistent DST time is rejected visibly.
- `formatHistory*` gains an optional zone; chart options take the zone explicitly and the computed
  options depend on it, so `HistoryCanvas` re-renders ticks/tooltips on a zone change.
- Remaining household time surfaces (panel, spatial, banners, relative-time title, observation
  focus, chart ticks) use the same display formatter; UTC-only evidence and provider zones stay
  unchanged.

### Bundle A — MCP explicit ranges

- Add optional `from`/`to` strings to the MCP intent and tool schema. RFC3339 with an offset is
  exact; values without an offset and date-only values are interpreted in the saved hub timezone
  (date-only `to` means end of that hub day).
- Validate the pair, order, parseability and maximum range before querying; explicit ranges override
  `time_scope`. `today`/`yesterday` now use the hub timezone instead of UTC.
- Inject a timezone provider from the MCP server composition root (`configCache.HubTimezone()`), so a
  live settings change applies on the next query without restarting MCP.

### Bundle B — performance hygiene

- **PERF-07:** build the router's middleware chains once on the first request (`sync.Once`):
  protected middleware wraps non-public static/param routes, global middleware wraps the dispatcher.
  `CORS` is already constructed once; no change is needed there.
- **PERF-08:** `RemoteHook.Fire` broadcasts `logging.LogMessage` directly. Keep `LOG_STREAM_LEVEL`
  and the default all-level stream (spec 075's override); only the round-trip is removed.
- **PERF-09:** add `hub/devices` (cached array) and `hub/deviceMap` (cached object) getters, move the
  production call sites and their tests, and record the `vite build` chunk sizes. All imported font
  weights are referenced, so none are removed; the audit is reported.

Alternatives considered: live MQTT reconnect on base-topic save (rejected for this branch: it needs a
second lifecycle path and the restart notice is already an operational action); keeping per-topic
subscriptions (rejected because it leaves the reconnect race surface); removing
`AddTopic`/`RemoveTopic` (deferred to keep bridge handlers and mocks bounded); adding
`rollup-plugin-visualizer` (rejected: a new dependency for a one-off review; `vite build` reports the
same chunk sizes).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 092 records outcomes, then plan/tasks before code | PASS | pending |
| NH-02 | Settings do not touch device state; wildcard filtering drops only unknown/echo topics; no command semantics change | PASS (design) | pending |
| NH-03 | TLS key material stays in env; settings JSON and WS carry only timezone/base topic; no new public route; unknown traffic dropped before domain creation | PASS (design) | pending |
| NH-04 | New settings fields and WS event document producers/consumers; MQTT subscription contract documented; no ADR needed (additive settings, no persistence-format break) | PASS (design) | pending |
| NH-05 | Each AC maps to a Go/Jest/Playwright check below; regression tests in companion files; existing suites remain merge checks | PASS (design) | pending |
| NH-06 | Defaults are deterministic and documented; a failed save keeps prior values; no data deletion; restart requirement for base topic is explicit | PASS (design) | pending |
| BE-01 | Settings validation in the model/cache; controller adapts WS; MQTT transport stays in its package | PASS (design) | pending |
| BE-02 | No `DeviceLifetimeService` changes; inbound filtering happens before `Ingest` | N/A | N/A |
| BE-03 | Wildcard subscription removes per-topic reconnect iteration; known-topic set guarded by the existing mutex; `sync.Once` router build is read-only after first request | PASS (design) | pending |
| BE-04 | Settings remain additive JSON; old records load with defaults | PASS (design) | pending |
| BE-05 | New WS request validates and returns bounded errors; no route exposure change | PASS (design) | pending |
| FE-01 | New section uses the existing settings registry; display zone is a formatting preference set by the store | PASS (design) | pending |
| FE-02 | Type/contract additions match Go JSON; mock server need not change because it proxies app config | PASS (design) | pending |
| FE-03 | Save errors surface through `operationFailed`; no device command changes | PASS (design) | pending |
| FE-04 | Timezone/base-topic controls have labels and help; restart warning is visible text, not colour-only; mobile layout uses the existing settings rail | PASS (design) | pending |
| FE-05 | No TLS secret enters `VITE_*` or the bundle | PASS (design) | pending |

## Contracts, data, rollout

- App config adds `hub.timezone` and `mqtt.baseTopic`: additive JSON, MINOR release. Older hubs
  ignore unknown fields; older browsers see defaults.
- New WS request `saveHubSettings`; response is the existing `appConfig` broadcast. A correlated
  requester receives `operationFailed` on validation/storage failure.
- MQTT: one subscription `<baseTopic>/#`; publish topics unchanged. Existing broker ACLs that allow
  `zigbee2mqtt/#` continue to work; a custom base topic needs the corresponding ACL.
- Environment: `MQTT_TLS_*` is optional; configured-but-invalid fails startup. `MQTT_BASE_TOPIC`
  seeds a new settings record; saved settings win afterwards.
- Rollback: older code ignores the new settings fields and keeps `zigbee2mqtt/`; no data migration.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/FR-02, AC-01…AC-06 | `backend/models/settings`, `backend/internal/controllers`, `backend/internal/ws` | `go test ./models/settings/... ./internal/controllers/... ./internal/ws/...`; Jest settings tests | PASS: settings cache, controller integration, WS broadcast, validation keep-prior tests; invalid env/saved values now fall back |
| FR-03, AC-07…AC-09 | `backend/internal/mqtt`, `backend/internal/hub.go` | `go test ./internal/mqtt/...`; hub start with a missing CA file | PASS: TLS env table and cleartext rejection |
| FR-04, AC-10…AC-13 | `backend/internal/mqtt`, `backend/internal/controllers` | `go test -race ./internal/mqtt/... ./internal/controllers/...` | PASS: one wildcard, filtering, reconnect, race suite |
| FR-05, AC-14/AC-15 | `backend/internal/api`, `backend/utils` | `go test ./internal/api/... ./utils/...` | PASS: middleware-once and structured-log tests |
| FR-06, AC-16/AC-17 | `frontend/src/utils`, `frontend/src/domain/history`, history/presence components | `npm test -- --runInBand`; `TZ` variations; DeviceMetrics/Settings browser specs | PASS: history/panel/spatial/status surfaces use the hub zone with browser fallback |
| FR-07, AC-18 | `frontend/src/store/modules/hub-state`, hot composables | Jest store/composable suites | PASS: store/composable suites |
| FR-08, AC-20…AC-24 | `backend/internal/mcp/{intent,tools,timescope,server,resources}` | unit and tool-handler tests; MCP schema/prompt review | PASS: range parsing, paired validation, explicit precedence, hub-zone scopes |
| FR-09, AC-25 | `frontend/src/domain/datetime`, `domain/history`, `DeviceMetrics` | Jest zone/DST tests; browser custom-range flow | PASS: zone/DST tests and the non-hub `timezoneId` range test |
| FR-10, AC-26/AC-27 | `frontend/src/{components,composables,domain}` | Jest options tests; Playwright with non-hub `timezoneId` | PASS: options zone test; panel/home/wireless/settings history browser suites |
| AC-19 | `frontend` | `npm run build`; record chunk sizes; font-weight audit | PASS: build succeeded; sizes recorded in tasks T023 |
| SC-01 | `backend/internal/mqtt` | fake-paho subscription count after connect/reconnect | PASS: one `#` subscription per connect/reconnect |
| SC-02 | both | full commands below | PASS locally; review/CI pending |

Commands: backend `go test ./...`, `go build ./...`, `go vet ./...`, and
`go test -race ./internal/mqtt/... ./internal/controllers/... ./internal/api/... ./utils/...`;
frontend `npm ci`, `npm test -- --runInBand`, `npm run lint`, `npm run build`,
`npm run type-check:e2e`, and `npm run test:e2e -- --project=desktop` for Settings/DeviceMetrics/
History (add `--project=mobile` if the settings rail layout needs it).

## Debt, risks, exceptions

- The known-topic set remains in `MqttService`; broker subscriptions are gone, but the bookkeeping
  is not. Follow-up: derive known device names from the controller registry and delete
  `AddTopic`/`RemoveTopic`.
- A base-topic change needs a restart; live reconnect is deferred. The UI states it.
- The remote stream keeps every level by default (spec 075 override); PERF-08 does not change it.
- MQTT TLS has no settings UI by design (NH-03); operators use environment files.
- No exceptions requested. Approval is not claimed; review is pending.

## Review follow-ups

A post-implementation review found and fixed:

- The display-zone setter ran inside Vuex mutations that snapshot replay applies to a candidate.
  It now runs in a store subscriber, so replay cannot change live formatting.
- `MQTT_BASE_TOPIC` and saved timezone/base-topic values are validated before reaching the broker
  or `Intl.DateTimeFormat`; invalid values fall back with a warning.
- The optimistic hub-settings commit was removed; the authoritative `appConfig` broadcast drives
  the UI, and a rejected save no longer leaves a changed zone.
- Automations are reloaded only when the timezone actually changes.
- The known-topic set is a map under an `RWMutex`; the per-message scan and exclusive lock are gone.
- The settings form uses an explicit edited flag so another tab’s update can sync, its help copy
  matches the backend default, and its errors are linked with `aria-describedby`.
- Default base topic/timezone and zone-label fallbacks have single owners.
- Dead `formatSmartDate` was removed; TLS/remove-topic/base-topic tests are deterministic.

Also addressed in this scope: history calendar boundaries, daily buckets, custom ranges, MCP
explicit `from`/`to`, panel/spatial/status/chart date surfaces, and chart options that depend on the
display zone.

A second review pass found and fixed:

- The settings form showed “sent” as soon as the frame left the browser, so a rejected save
  looked applied. The status now appears only when the hub’s `appConfig` broadcast echoes the
  submitted payload, and the copy says “saved”.
- `startOfDate` fell back to UTC midnight for a date a zone skipped entirely (Samoa
  2011-12-30); it now resolves to the first instant of the next existing date.
- TLS is validated before the event hub starts, the invalid-zone warning is logged after the
  schedule lock is released, and an invalid MCP range is rejected before device resolution.
- Custom-range inputs are linked to the zone hint with `aria-describedby`, and duplicated or
  missing doc comments on the new zone parameters were corrected.
- The `ConnectionsPage` browser spec wrote screenshots to a hard-coded `/private/tmp`, so it
  failed on Linux for reasons unrelated to the app. It now uses `testInfo.outputPath` and runs
  green on any host.
- The logger disconnect browser test closed a socket handle that page mount could arm after the
  assertion reached it, so the disconnect silently no-opped. It now waits for the intercepted
  socket before closing it.
- CI's en-US locale exposed locale-dependent 12-hour labels in the shared display formatters; they
  now force the household 24-hour cycle, `formatLocalDateTime` included. The two new lint findings
  are cleared (unchecked test `Close`, and gosec G304 on the operator-supplied CA file).

Still deferred: the PERF-08 configurable level policy remains out of scope under spec 075’s
all-level default; router registration after the first request and dropped-topic `LastMessageAt`
semantics remain low-risk cleanup.

## Completion

All implemented acceptance scenarios have local evidence (see `tasks.md` T030–T033);
all acceptance scenarios implemented in this branch have local evidence; the PERF-08 level policy remains deferred by design:

- Backend: `go build ./...`, `go vet ./...`, `go test ./... -count=1` and the affected
  `-race` packages (`mcp`, `automations`, `settings`, `mqtt`, `controllers`, `api`, `utils`) pass. One earlier `internal/services` run failed transiently; the
  package and full suite passed on rerun.
- Frontend: `npm ci`, Jest (`175` suites / `1195` tests under Node 24), `npm run lint`
  (`0` errors), `vue-tsc`/`vite build`, and `npm run type-check:e2e` pass. Node 18 cannot
  run the File/ICU suites; the repository `.nvmrc` is 24.
- Browser: the full desktop suite passes 231 with 9 skipped and the full mobile suite passes 240,
  both with no failures. Settings (6 + 6) and DeviceMetrics (14 + 14, including the non-hub
  `timezoneId` range test) pass on both projects.
- Bundle evidence (AC-19): largest chunks are the app entry 458.1 kB / 152.6 kB gzip,
  GroupDashboard 250.7 / 85.2, chart 208.3 / 71.5, SpatialPanel 80.5 / 27.1 and DevicePage
  73.7 / 25.1. Every imported font weight is referenced, so none were removed.

Unresolved before merge: reviewer approval and CI execution are not claimed here. The
base-topic restart requirement and the retained in-memory known-topic set are recorded
debt in *Debt, risks, exceptions* above.
