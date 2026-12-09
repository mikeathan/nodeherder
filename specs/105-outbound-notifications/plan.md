# Plan: Outbound notifications (ntfy) from automations and system health

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Current behaviour: actions are MQTT/provider only (`actionTypeRegistry`
trigger/step/preset, all device-bound via `Configure`); health aggregates
exist (`systemhealth.Collector`/`Monitor`, 5 s poll broadcasts WS) with no
outbound path; settings have backup-style config save/load pairs; engine
publish clones→`Configure`→handler prepare→publish (binding must happen on
the published generation, after clone). Design (layered, smallest suitable):

- **Settings (`models/settings`)**: `NotifyConfig` + `ValidateNotifyConfig`
  in `config.go`; `cloneHubConfig` clones it; `SaveNotifyConfig` /
  `LoadNotifyConfig` mirror the backup pair (restore-on-failure).
- **Notify domain (`internal/notify`)**: `Message`, `Channel` interface,
  `NtfyChannel` (bounded client, headers, discarded error bodies),
  `Dispatcher` (config provider func, clock, dedupe map with prune,
  status), `Watcher` (snapshot-func injection, owned timer loop like
  `systemhealth.Monitor`, transition table per component).
- **Automation action (`internal/automations/notify_action.go`)**:
  `NotifyAction` (`type:"notify"`), consumer-side `notificationSender`
  func type + `Notification` struct defined in this package; engine option
  `WithNotifier(...)`; `publishAutomation` binds after `Configure` via a
  small `bindNotifier` interface assertion on actions (Device forwards to
  its triggers' actions) — no registrar pollution, no globals, clone-safe.
- **Health (`internal/systemhealth`, `hub.go`)**: `Sources.Notifications`
  → `Snapshot.Notifications {Configured, LastError, LastSentAt}` (omitempty
  pointer); watcher/dispatcher wired in `hub.go` beside backup scheduler;
  controller option passes the sender into `NewEngine`.
- **HTTP (`internal/api/system_notify.go`)**: status/config/test handlers
  over a small maintenance struct (settings cache + dispatcher), routes
  registered protected + rate-limited in `hub.go` `newRouter`.
- **Frontend**: `services/notify.service.ts` (validated ingress, mirrors
  `backup.service.ts`); new `notifications` settings section
  (`NotificationsSettings.vue`, bell icon exists); automation types/
  contracts/domain `notify` action; `ActionCard` strategy map gains
  `NotifyAction.vue` editor with the device-target row hidden for notify.

Significant decision: ADR-001 (channel abstraction, sync bounded sends,
deferred token).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md US-01…04, AC-01…11, Q1–Q5 resolved | PASS (design) | pending |
| NH-02 | Notifications never actuate/confirm device state; dedupe prevents alert floods; failures join action failure reporting | PASS (design) | pending |
| NH-03 | All routes protected; topic never logged/error-echoed; health messages carry no household values; v1 token deferral recorded in ADR-001 | PASS (design) | pending |
| NH-04 | notify package owns delivery; automations depend on a consumer func type; additive contracts; ADR-001 | PASS (design) | pending |
| NH-05 | Dispatcher/channel/watcher/action/handler tests (httptest + fake clock), Jest companions, desktop+mobile e2e | PASS (design) | pending |
| NH-06 | Bounded attempts/timeouts, dedupe caps, owned watcher lifecycle, restore-on-failed-save config | PASS (design) | pending |
| BE-01 | Handler→service→channel layering; tests without network (httptest loopback only) | PASS (design) | pending |
| BE-02 | No device-lifetime change; action failure semantics preserved (joined errors) | PASS (design) | pending |
| BE-03 | Watcher goroutine/timer owned + joined; dispatcher mutex-guarded; race run on notify/automations | PASS (design) | pending |
| BE-04 | Additive optional config section; legacy loads disabled-default; documented | PASS (design) | pending |
| BE-05 | Routes documented (auth/errors/payloads) in OpenAPI | PASS (design) | pending |
| FE-01 | Service module owns transport; section component owns presentation; Vuex untouched | PASS (design) | pending |
| FE-02 | Status/config/test payloads validated in service; mock flows via real Go fixture backend e2e | PASS (design) | pending |
| FE-03 | Busy/error/offline states inline; test-send reports hub response, not optimism | PASS (design) | pending |
| FE-04 | Labelled inputs/buttons, grouped status text (not colour-alone); desktop+mobile e2e | PASS (design) | pending |
| FE-05 | Topic rendered only in the authenticated settings field; never in browser persistence/logs added by this change | PASS (design) | pending |

## Contracts, data, rollout

- Settings: additive `hub.notify` (omitempty). Snapshot health field
  additive (`notifications`, omitempty pointer).
- HTTP: `GET /api/system/notify/status`, `POST
  /api/system/notify/config`, `POST /api/system/notify/test` (protected;
  test rate-limited).
- Automation wire: additive `notify` action; older binaries reject actions
  of unknown type at load (existing behaviour) — rollback = stay/return to
  this version or remove notify actions.
- Rollout: backend+frontend together; notifications stay disabled until a
  human enables them (no surprise egress on upgrade).
- Recovery: failed config save restores previous in-memory config; failed
  sends are status-visible and retry only on the next configured event.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 | `models/settings` | `cache_test.go`: defaults, validation, failure-restores | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |
| FR-02/03, AC-01/02/05 | `internal/notify` | `notify_test.go`: httptest ntfy (headers/body), dedupe window, disabled sentinels, status categories | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |
| FR-05, AC-07…09 | `internal/notify/health.go` | `health_test.go`: transition table, recovery, repeat window, disabled no-op | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |
| FR-04, AC-04/06 | `internal/automations/notify_action.go`, `engine.go` | `notify_action_test.go`: validation, bind/execute, unbound loud failure, sibling action unaffected | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |
| FR-06/07, AC-03/10 | `internal/api/system_notify.go`, `systemhealth` | handler tests (400/409/502 bounded), snapshot section test | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |
| FR-08, AC-11 | frontend | Jest companions; `e2e/automations.spec.ts` + `e2e/Settings.spec.ts` desktop/mobile | PASS (local): notify/health/action/handler tests (httptest, dedupe, transitions); Jest service tests; e2e automations+Settings desktop |

Commands: backend `go test ./...`, `go build ./...`, `go vet ./...`, race on
`internal/notify`, `internal/automations`, `internal/api`; frontend
`npm test -- --runInBand`, lint, build, `type-check:e2e`, relevant e2e
desktop+mobile. No external network in tests (loopback httptest only).

## Debt, risks, exceptions

- Token auth deferred (Q3); topic-as-capability documented in UI + docs.
- Battery-low deferred (Q2) — needs collector signal + threshold policy.
- 10 s synchronous send can delay sibling actions (Q4) — bounded, accepted.
- No exceptions requested.

## Completion

Implemented 2026-12-09 (local checks; maintainer review pending). Evidence
recorded in tasks.md handoff after runs.
