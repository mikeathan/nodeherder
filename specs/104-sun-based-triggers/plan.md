# Plan: Sun-based automation triggers with a place-picked hub location

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Current behaviour: one trigger type (`deviceTrigger`), automations keyed by
host device, `AutomationScheduler` handler owns enable/disable daily jobs
with Prepare/Activate/Rollback/Complete; hub settings save over WS
(`saveHubSettings` → `SaveHubSettings(timezone, baseTopic)`) with engine
reload on timezone change; weather setup already searches places via
Open-Meteo geocoding + postcodes.io (`searchselect` flow). Design (smallest
suitable, layered):

- **Settings (`models/settings`)**: `HubLocationConfig` + validation in
  `config.go`; `cloneHubConfig` clones it; `SaveHubSettings` gains a
  `location` parameter (nil = unchanged, empty label = clear) inside the
  existing candidate/clone/save discipline; `HubLocation()` accessor
  mirrors `LoadBackupConfig`.
- **Solar domain (`internal/automations/sun.go`)**: pure
  `solarEvent(lat, lon, date, zone, zenith)` (NOAA fractional-year), event
  zeniths (90.833 limb, 96 civil), `nextSolarFire(...)` day-scan helper,
  `SunTrigger` type + registry entry, `SunEvent` run input.
- **Timer handler (`internal/automations/sun_handler.go`)**:
  `SunTriggerHandler` implementing `AutomationHandler`, functional options
  for clock, location provider (`func() *settings.HubLocationConfig`),
  device lookup; registration/timer-chain types mirroring
  `scheduleRegistration`/`scheduleChange` ownership; timezone read from the
  existing `ScheduleLocation()` so the hub-controller reload path already
  rebases it; added to `DefaultAutomationHandlers` (options pass-through).
- **Selection (`device.go`, `trigger_dependencies.go`)**:
  `EvaluateScheduledTrigger(event, index)`; `EvaluateTrigger` unchanged for
  manual runs; sun name excluded from dependency index primary names.
- **Location search (`internal/hublocation`, `internal/api`)**: service
  with injectable base URLs + HTTP client; `POST
  /api/system/hub/location/search` handler (protected, rate-limited in
  `hub.go`), bounded errors.
- **Wiring (`hub.go`, `hub-controller.go`)**: handlers constructed with
  `store.AppConfig().HubLocation` provider + registrar lookup; search
  service constructed in `newRouter` scope; `OnSaveHubSettings` reloads
  engine when timezone *or location* changed.
- **Frontend**: `types/settings.type.ts` (+location), `policy.ts`
  `buildHubSettings(..., location)`, hub-state getter, GeneralSettings
  `HubLocationPicker.vue` + `services/location.service.ts` (validated
  ingress, mirrors `backup.service.ts`); automation types/contracts/domain
  (`sun` trigger, event/offset, summary, validation); `TriggerCard.vue`
  WHEN choice. Mock/e2e: Go-fixture backend is real; search upstream is
  intercepted in the browser spec.

Significant decision: ADR-001 (timer-primary selection; local NOAA;
picker-only location).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md US-01…04, AC-01…13, Q1–Q5 resolved | PASS (design) | pending |
| NH-02 | Sun never selects on device payloads; no missed-occurrence replay; manual path unchanged (ADR-001, AC-08/10/11) | PASS (design) | pending |
| NH-03 | Search route protected + rate-limited; upstream bodies never echoed; coords only in authenticated snapshot; query is user-typed at the settings surface | PASS (design) | pending |
| NH-04 | Settings/handler/service boundaries reused; ADR-001; additive trigger/route (MINOR) | PASS (design) | pending |
| NH-05 | Calculator table tests, handler fake-clock tests, cache/handler tests, Jest companions, desktop+mobile e2e | PASS (design) | pending |
| NH-06 | Location validation/failure leaves prior config intact; timers bounded (≤400-day scan, one chain per trigger), stopped on rollback/shutdown | PASS (design) | pending |
| BE-01 | Pure calc + handler in automations; search behind service/handler split; fakes for upstreams/clock | PASS (design) | pending |
| BE-02 | DeviceEvaluate untouched; dependency-index change test-covered; no DeviceLifetimeService change | PASS (design) | pending |
| BE-03 | Timer ownership via handler change lifecycle; fake-clock tests; race run on automations | PASS (design) | pending |
| BE-04 | New optional config field; legacy loads unset; clear semantics documented | PASS (design) | pending |
| BE-05 | New route documented in OpenAPI with auth/errors | PASS (design) | pending |
| FE-01 | Picker in settings section; transport in service module; Vuex untouched except read getter | PASS (design) | pending |
| FE-02 | Search/select payloads validated in service; contracts updated incl. mock flow | PASS (design) | pending |
| FE-03 | Search busy/empty/error + offline states inline; “Run now” semantics unchanged | PASS (design) | pending |
| FE-04 | Labelled controls, keyboard-pickable results, status not colour-alone; desktop+mobile e2e | PASS (design) | pending |
| FE-05 | No numeric coords rendered as editable household data beyond label; no browser persistence of picks beyond Vuex snapshot | PASS (design) | pending |

## Contracts, data, rollout

- Settings: additive `hub.location` (omitempty); older binaries ignore it,
  but *reject* automations containing `sun` triggers at load (registry) —
  rollback note in spec Entities.
- HTTP: `POST /api/system/hub/location/search` (protected).
- WS: `saveHubSettings` payload + AppConfig reply gain additive `location`.
- Deployment order: backend+frontend together (same image set); no restart
  needed for location/timezone (engine reload path), base topic unchanged.
- Recovery: bad location save is all-or-nothing (AC-02/FR-02); removing a
  location stops future sun fires at next publish/reload.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-04, SC-01 | `backend/internal/automations/sun.go` | `sun_test.go` table vs known times (London solstice/equinox, southern hemisphere, polar no-event) | PASS (local): sun_test/sun_handler_test incl. fake-clock fire/re-arm/rollback/cancel; Jest companions; e2e automations+Settings desktop (full desktop suite 243 passed) |
| FR-05/06/07, AC-05…11 | `sun.go`, `sun_handler.go`, `device.go`, `trigger_dependencies.go` | `sun_test.go` + `sun_handler_test.go` fake clock: fire once, re-arm, disabled skip, device-payload never selects, rollback stops timers | PASS (local): sun_test/sun_handler_test incl. fake-clock fire/re-arm/rollback/cancel; Jest companions; e2e automations+Settings desktop (full desktop suite 243 passed) |
| FR-01/02/08, AC-01…04 | `models/settings`, `hub-controller.go` | `cache_test.go`: save/change/clear/invalid-leaves-untouched; controller reload path | PASS (local): sun_test/sun_handler_test incl. fake-clock fire/re-arm/rollback/cancel; Jest companions; e2e automations+Settings desktop (full desktop suite 243 passed) |
| FR-03, AC-02 | `internal/hublocation`, `internal/api/system_location.go` | httptest upstreams: town, postcode, malformed, upstream-down → 502 | PASS (local): sun_test/sun_handler_test incl. fake-clock fire/re-arm/rollback/cancel; Jest companions; e2e automations+Settings desktop (full desktop suite 243 passed) |
| FR-09, AC-12/13 | frontend editor/settings | Jest companions; `e2e/automations.spec.ts`, `e2e/Settings.spec.ts` desktop+mobile | PASS (local): sun_test/sun_handler_test incl. fake-clock fire/re-arm/rollback/cancel; Jest companions; e2e automations+Settings desktop (full desktop suite 243 passed) |

Commands: backend `go test ./...`, `go build ./...`, `go vet ./...`, race on
`internal/automations`; frontend `npm test -- --runInBand`, lint, build,
`type-check:e2e`, desktop e2e (+mobile for editor/settings). No household
devices; upstreams are httptest/intercepted.

## Debt, risks, exceptions

- Host-device identity limitation (Q3) is accepted-for-v1 debt owned by
  spec 071's decision; UI help text states it.
- NOAA approximation neighbourhood ±2 min is acceptable for actuation with
  user offsets; documented, not a silent zero/gap (NH-06 missing-data rule:
  no-event days are skipped, never fabricated).
- No exceptions requested.

## Completion

Implemented 2026-12-09 (local checks; maintainer review pending). Evidence
recorded in tasks.md handoff after runs.
