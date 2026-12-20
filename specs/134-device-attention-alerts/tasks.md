# Tasks: Device attention alerts for low battery and offline recovery

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | ADR: [adr-001](adr-001-device-alert-policy.md) | Status: complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and includes
paths, dependencies and completion evidence. Mark done only after evidence is recorded.

## Preparation

- [x] T001 — Confirm scope, legacy defaults, fixed 20% policy and baseline
  semantics in `spec.md`, `adr-001` and `plan.md`; IDs: NH-01, NH-04, FR-01,
  FR-04; depends: none; done: artifacts reviewed with no unresolved blocking
  question and implementation task order agreed.
- [x] T002 — Verify current wiring for accepted state, availability callbacks,
  provider-offline fallback, removal/disable hooks and frontend notification
  settings shapes; IDs: NH-04, BE-01, BE-02, FE-01/FE-02; depends: T001; done:
  exact paths confirmed in `hub-controller.go`, `device_lifetime.go`,
  `NotificationsSettings.vue`, `notify.service.ts` and contracts before edits.

## Backend: config, model signal and API

- [x] T003 — Add `deviceOfflineAlerts`/`deviceBatteryAlerts` to
  `settings.NotifyConfig` defaults/validation/clone/load/save and update
  `models/settings` tests for legacy missing fields, false defaults and
  save/load failure restore; IDs: FR-01, NFR-02; depends: T002; done:
  `TestNotifyConfigDefaultsValidationAndFailureRestore` and invalid-record test
  cover legacy/default/round-trip/failure restore.
- [x] T004 — Update `api/system_notify.go` request/response for optional new
  booleans with omitted-preserves-saved semantics and add handler tests for
  explicit save, legacy omission, invalid types and response fields; IDs:
  FR-01, FR-07, AC-02, AC-03, BE-05; depends: T003; done:
  `TestNotifyConfigHandlerSavesAndEchoes` /
  `TestNotifyConfigHandlerDeviceAlertsPreserveUpdateAndRejectInvalidTypes` pass.
- [x] T005 — Add device battery helper in `models/devices/device.go` with tests
  for `battery` then `battpercentage` precedence, accepted numeric forms,
  missing/invalid/out-of-range values and synchronized reads; IDs: FR-04,
  AC-10, AC-11; depends: T002; done: `TestDeviceBatteryPercentPrecedenceAndValidation`
  passes.
- [x] T006 — Add optional accepted-state callback to
  `models/devices/requests.go`, invoke it from
  `services/device_lifetime.go` after accepted state updates, and add lifetime
  tests proving battery deltas fire even when publication filtering suppresses
  the live update and that automation/metrics/broadcast semantics are unchanged;
  IDs: FR-02, FR-04, AC-09, AC-12, BE-02; depends: T002, T005; done:
  `TestAcceptedStateCallbackObservesFilteredBatteryTransition` passes.

## Backend: alert watcher and wiring

- [x] T007 — Implement `internal/notify/device.go` with bounded per-device
  transition state, silent startup settle/replay baseline, offline/recovery and
  low-battery/recovery policies, option-off/disabled reset/queue cancellation,
  message sanitization/copy and bounded pending queue + owned worker lifecycle;
  IDs: FR-02..FR-06, AC-05..16, NFR-01, BE-03; depends: T003, T005; done:
  transition/baseline/option-off/invalid/sanitize tests and race run pass.
- [x] T008 — Add watcher delivery/backpressure tests with a fake slow/failing
  channel proving `Observe` does not wait for network I/O, queue capacity is
  bounded, reset/disable/forget/option-off clear pending and cancel active
  sends, dropped onsets do not arm recovery, failure status is visible through
  dispatcher status, and shutdown clears/joins; IDs: FR-05, AC-14..16, NFR-01,
  BE-03; depends: T007; done: `TestDeviceWatcherDoesNotBlockAndJoinsOnShutdown`,
  `TestDeviceWatcherResetAndDisableClearQueueAndCancelActive`,
  `TestDeviceWatcherOptionOffDropsHazardAlertsAndCancelsActive`,
  `TestDeviceWatcherShutdownStopsIntakeAndClearsState`,
  `TestDeviceWatcherDroppedOnsetDoesNotArmRecovery`,
  `TestDeviceWatcherConcurrentObserveResetForget` and status tests pass with race.
- [x] T009 — Wire controller observation/forget hooks in
  `internal/controllers/hub-controller.go` for device added, accepted-state
  update, device update, availability changes, provider-offline fallback,
  disable/config changes and removal; add controller tests/fake observer cases;
  IDs: FR-02, AC-05..09, BE-01, BE-02; depends: T004, T006, T007; done:
  `TestControllerWiresAcceptedStateAvailabilityDisableAndRemovalToAlertObserver`
  and `TestControllerWiresLocalTimeoutAndProviderOfflineFallbackToAlertObserver`
  pass; defaults edits re-observe stored devices instead of resetting unrelated
  episodes.
- [x] T010 — Create/start/join the device watcher in `internal/hub.go` beside
  the health watcher, wire config-save reset and synchronous shutdown hook, pass
  it to the controller option, and verify hub lifecycle/shutdown and full
  backend package checks; IDs: FR-02, FR-05, AC-15, AC-16, NFR-01, BE-03;
  depends: T009; done: `internal` package tests and explicit backend package
  test/build/vet/race runs pass.

## Frontend: contract and settings UX

- [x] T011 — Extend `NotifyConfigType`, `contracts/{settings,notify,hub}.ts`,
  `store/modules/hub-state/index.ts` and `services/notify.service.ts` for both
  booleans with shared missing-field normalization, validation at HTTP and
  hub-snapshot ingress and explicit save payloads; update/add Jest tests; IDs:
  FR-01, FR-08, AC-02, FE-02, NFR-02; depends: T004; done:
  `notify.service.test.ts`, `contracts/notify.test.ts`,
  `contracts/hub.test.ts` and hub-state tests pass.
- [x] T012 — Refactor `NotificationsSettings.vue` into the planned channel and
  Alert types cards using `UiCard`/`UiSettingRow`/`UiField`/`UiToggle`/`UiButton`,
  add the two switches with honest help copy, preserve offline/ready gating,
  dirty/watch/save/test behavior and responsive/accessible labels; IDs: FR-08,
  AC-01..04, AC-17, AC-18, FE-03, FE-04; depends: T011; done: lint 0 errors,
  build/type-check pass, keyboard and responsive behavior verified in browser
  tests.
- [x] T013 — Extend `frontend/e2e/Settings.spec.ts` (tagged desktop/mobile as
  appropriate) for alert-type visibility, defaults, save/reload persistence,
  offline gating, other-tab convergence without overwriting an active edit and
  no horizontal overflow; update mock/fixture data if required; IDs: FR-07,
  FR-08, AC-01..04, AC-17, AC-18, FE-02, FE-04; depends: T012; done: Playwright
  Settings spec desktop+mobile 16 passed; Node mock preserves/broadcasts
  additive notification settings.
- [x] T014 — Update `docs/api/openapi.yaml` NotifyConfig/NotifyConfigSaved and
  description, `docs/setup.md`, `docs/operations.md` and `specs/README.md`;
  IDs: FR-07, NH-01, NH-04, BE-05; depends: T004, T012; done: OpenAPI lint valid
  (127 pre-existing warnings), docs updated and spec index updated.

## Documentation and handoff

- [x] T015 — Run and record backend verification: explicit package set for
  `go test`, `go build`, `go vet`; race on `internal/notify`,
  `internal/controllers`, `internal/services`, `models/settings`,
  `models/devices`, `internal/api`; note `data/device-providers` permission
  caveat if still present; IDs: NH-05, BE-01..05; depends: T010; done: all
  passed; see `plan.md` verification section.
- [x] T016 — Run and record frontend verification: targeted Jest, `npm run lint`,
  `npm run build`, `npm run type-check:e2e`, Settings e2e desktop+mobile; note
  local Node 18 environment deviations from `.nvmrc` 24; IDs: NH-05,
  FE-01..05; depends: T013, T014; done: targeted Jest 31, lint 0 errors, build
  and type-check passed, Playwright 16 passed; full Jest had 6 environment-only
  failures and server node--test requires Node 24 WebSocket global.
- [x] T017 — Independent reviewer reviewed the full diff; apply findings and
  review final diff against NH-02/NH-03/NH-04/NH-06, BE-02/BE-03 and
  FE-02/FE-03/FE-04/FE-05; confirm no device commands or real-device tests;
  record limitations and acceptance evidence; IDs: NH-01..06; depends: T015,
  T016; done: fixed slice reset/queue clearing, startup retained-replay settle
  baseline, synchronous shutdown/intake stop/state clear, reset/in-flight
  cancel and config-lock ordering, hub-snapshot ingress validation, defaults
  listener scope and OpenAPI response schema; added regression tests; no
  unresolved findings; maintainer approval not claimed.

Add discovered work; update spec/plan and reopen affected tasks for scope changes.
