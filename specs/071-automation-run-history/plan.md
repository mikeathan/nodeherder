# Plan: Automation run history and duplication

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0; backend 1.0.0; frontend 1.0.0

## Context and current behaviour

- Execution boundary: `internal/automations/device.go` `Device.Evaluate` (device events),
  `EvaluateTrigger` (manual runs) and `EvaluateScheduledTrigger` (sun timers, spec 104).
  Failures are logged; successful executions leave no trace.
- Identity boundary: `AutomationEngine.HandleDevice` loads `device.Id`; recipes are stored
  one-per-device under `$DATA_DIR/automations` (spec 106). `ready` is the published read
  model. A second automation for one device cannot receive events (spec 071 Q-03).
- Frontend: `AutomationList.vue` exposes Run, enable and Delete; `useAutomations` wraps
  save/delete. `Automation.id` is also the device id in the editor fallback.
- Existing logs are a diagnostic stream, not an execution record: successes are absent and
  the buffer is shared/bounded independently.
- Sun triggers (spec 104) execute inside `SunTriggerHandler`, which calls the host
  automation's `EvaluateScheduledTrigger`; `notify` actions (spec 105) join normal action
  failures.
- Spec 107 (same bundle) adds an inventory for unready recipes; history is independent and
  keyed by the same automation id.

## Design: run history

### Recorder

Add `internal/automations/run_history.go` (companion `run_history_test.go`) with:

- `AutomationOrigin` (`device`, `manual`, `sun`), `AutomationOutcome` (`success`,
  `failure`) and `AutomationRun` (spec entities).
- `RunHistory`: owned by `AutomationEngine`; mutex-protected `map[string][]AutomationRun`
  plus a monotonic id counter. Limits default to 100 per automation and 1,000 globally;
  eviction is oldest-first. `Record`, `List(automationId)` (copy), `Clear(automationId)`
  and `ClearAll` are the only entry points.
- An injected `utils.Clock` for deterministic timestamps and an optional
  `RunObserver func(AutomationRun)` invoked after append, outside the lock. Error text is
  sanitized (control characters removed, 500 characters maximum) before storage.
- No goroutines, timers or disk writes. The map is bounded by the global cap.

### Recording points

- `Device` gains an unexported `runObserver` field and a `BindRunObserver` method, bound
  by the engine after `Configure` in `publishAutomation` (mirroring `bindNotifier` in
  `notify_action.go`). JSON clones lose the binding and are rebound on publish.
- `Device.Evaluate`: for each trigger selected by its primary property, after
  `trigger.Process(ctx)` returns, record `{origin: device, triggerName, outcome, error}`.
  A dependency-only selection records nothing (spec 068).
- `Device.EvaluateTrigger`: for each matching trigger in a manual run, record
  `{origin: manual}` with success/failure. A missing trigger name returns an error but
  records nothing because no trigger executed.
- `Device.EvaluateScheduledTrigger`: record `{origin: sun}` around the single indexed
  trigger. The sun handler continues to own timers and calls the same method; no handler
  coupling is added.
- Success means "the trigger completed without an execution error". Conditions may
  intentionally block actions; the UI copy must not claim that a command was published
  (NH-02).

### Engine and transport

- `NewEngine` creates the `RunHistory`; add `WithRunHistory`/`WithRunObserver` options for
  tests and the controller. `AutomationEngine` exposes `History`, `HistoryGeneration` and
  `ClearHistory` and clears history on delete and on a successful re-target (spec 107).
- WS (`internal/ws/eventhub.go`, `controllers/hub-controller.go`):
  - `loadAutomationHistory` `{automationId}` → correlated `automationHistory` payload
    (`{automationId, records, generation}`), bounded.
  - `clearAutomationHistory` `{automationId}` → broadcast `automationHistory` with
    `cleared: true` and the new generation.
  - `automationRun` broadcast after an append, carrying its generation. Authenticated
    sessions only; the record contains no payloads or secrets. The frontend appends only
    while the dialog is open and caps at 100.
- Controller wiring registers the three events in `registerEventHubEvents`; validation
  rejects a missing/oversized automation id with a bounded error.

### Frontend

- Store (`store/modules/automation/index.ts`): `history`, `historyLoaded`, `historyError`
  and an open-dialog registry; `automationHistory` merges snapshots by run id and clears
  the error, `automationRun` appends only while a dialog is open and enforces the 100 cap.
  Clear returns an empty snapshot with `cleared: true` so every open view replaces its
  copy. Add `loadAutomationHistory` and `clearAutomationHistory` to the WS `replyTypes` map
  (`automationHistory`/`operationFailed`).
- `useAutomationHistory(id)` requests on dialog open, exposes records/loading/error, retries
  on reconnect, and registers the open dialog so close/unmount drops its cache and stops
  live appends. It does not poll or retain a per-row subscription after close.
- `AutomationHistoryDialog.vue`: rows for time, trigger, origin, outcome, reason; empty
  state "since hub start"; loading/error; clear confirmation; keyboard focus and mobile
  sheet. A per-row History action opens it; the automation row itself stays the primary
  navigation.
- No Duplicate control is added (Q-03). Re-targeting an orphan is spec 107 and uses the
  normal editor.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec decisions resolved; plan/tasks; one spec for the history scope | PASS (artifacts) | PENDING |
| NH-02 | Recording is observational; execution order/selection untouched; success copy does not imply a command | PASS (design) | PENDING |
| NH-03 | Authenticated WS only; bounded/sanitized errors; no payloads, secrets or household values | PASS (design) | PENDING |
| NH-04 | One recorder in the engine; WS request/event through the existing correlation envelope; ADR-001 records durability/transport/identity | PASS (design) | PENDING |
| NH-05 | Recorder unit/race tests; engine origin tests; WS contract tests; composable/dialog tests; desktop/mobile browser spec | PENDING | PENDING |
| NH-06 | Bounded memory, explicit clear, documented restart loss; no persistence change | PASS (design) | PENDING |
| BE-01 | Recorder/engine stay in the domain; WS handlers adapt payloads; tests use fakes | PASS (design) | PENDING |
| BE-02 | No change to device update semantics, dedup, debounce or trigger selection | PASS (design) | PENDING |
| BE-03 | Mutex-owned recorder; no goroutines/timers; observer runs after the lock; race tests | PASS (design) | PENDING |
| BE-04 | No storage/query change; history is not persisted | N/A | N/A |
| BE-05 | New WS events document auth/errors/payloads; reads bounded | PASS (design) | PENDING |
| FE-01 | History state stays in the Vuex automation module; dialog/composable own presentation | PASS (design) | PENDING |
| FE-02 | Types/contracts updated; mock/Go fixture payloads match | PASS (design) | PENDING |
| FE-03 | Loading/empty/error/live states; no polling; clear is confirmed | PASS (design) | PENDING |
| FE-04 | Dialog has accessible name, focus handling, keyboard operation, mobile layout; outcome not colour-only | PASS (design) | PENDING |
| FE-05 | No history in browser persistence; standard auth; bounded text | PASS (design) | PENDING |

## Contracts, data, rollout

- WS additive: `loadAutomationHistory`, `clearAutomationHistory`, `automationHistory`,
  `automationRun`. No HTTP/MQTT/MCP surface changes. The development mock
  (`frontend/tools/server/ws.mjs`) returns an empty history snapshot; clear replies with
  `cleared: true`.
- No persistence or migration: history is in-memory and disappears on restart. Clear is
  immediate and only affects the in-memory recorder.
- Version: MINOR (additive WS/UI capability).
- Rollout: backend and frontend together; older clients ignore the new events. No new
  mount, port or configuration.
- Recovery: restart resets history (documented); a failed read/clear returns a bounded
  error and leaves the recorder unchanged.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01…03/12/13 | `internal/automations/run_history.go`, `device.go`, `engine.go` | `run_history_test.go`: success/failure/device/manual/sun, truncation, dependency-only no record; `engine_test.go` integration | PASS: `TestDeviceRecordsRunOutcomes` covers device success, manual failure and sun success; dependency-only paths call no recorder |
| FR-02/AC-05/06 | recorder + `automationHistory` clear | per-automation cap, global cap eviction, clear and clear-does-not-disable tests | PASS: `TestRunHistoryBoundsAndClear`, `TestRunHistoryGenerationAdvancesOnClear`; clear replies with `cleared: true` and a new generation; the automation remains enabled |
| FR-03/AC-08/09 | `eventhub.go`, `hub-controller.go` | `eventhub_test.go`: correlated snapshot, clear, live event; two sessions; race | PASS: `TestAutomationHistoryEvents` / `TestAutomationHistoryErrorReplies`; live browser append case; `-race` green |
| FR-04/AC-01…09 | `AutomationHistoryDialog.vue`, `AutomationList.vue`, `useAutomationHistory.ts`, store | Jest composable/store/dialog tests; browser spec desktop/mobile; keyboard/focus; open/close cleanup | PASS: store + composable Jest tests cover error, dedupe, open/close; desktop (7/7) and mobile (4/4) cases; dialog uses `UiDialog` focus trap and clears cache on unmount |
| FR-05/AC-10/11 | duplicate decision | browser assertion no Duplicate control; ADR-001 | PASS: no Duplicate action or identity change is implemented; ADR-001 records the decision |
| NFR-01…04 | recorder | bounded-memory/race tests; no-goroutine check; sanitized error test | PASS: cap/eviction and sanitized-error tests; mutex-owned recorder adds no goroutine or timer; race suite green; history merge dedupes by run id and drops older generations |
| SC-01 | all above | `go test ./...`, `go vet ./...`, `go test -race ./internal/automations/... ./internal/ws/... ./internal/controllers/...`, `npm test -- --runInBand`, `npm run lint`, `npm run build`, desktop/mobile browser specs | PASS locally: affected Go packages + `-race` green; Jest 182 suites/1262 tests; lint 0 errors; build/type-check green; automations desktop 7/7 and mobile 4/4. UNRUN: full `go test ./...` (pre-existing unreadable data dir), full desktop suite, CI lanes. |

## Debt, risks, exceptions

- In-memory history disappears on restart; deliberate and stated in the UI. Persistence
  would need retention/privacy decisions and its own spec.
- Error text can contain provider detail; sanitize and cap before storage. No payloads or
  credentials.
- The recorder must not become a second source of automation truth or alter spec 068
  selection. It is an observer after execution.
- A success record does not prove an action was published: conditions can intentionally
  block. The UI copy says "Completed", not "command sent".
- History is cleared when a recipe is deleted or re-targeted (spec 107); the new id starts
  empty.
- No exceptions requested; no maintainer approval claimed.

## Completion

Implemented locally on 2026-12-10: bounded in-memory recorder, device/manual/sun recording,
WS load/clear/live events, store/composable, history dialog and browser coverage. Full
`go test ./...` is blocked by the pre-existing unreadable `backend/data/device-providers`
directory; affected packages and race suites pass. Maintainer review and the full desktop
browser suite remain.
