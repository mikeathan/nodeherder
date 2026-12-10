# Plan: Orphaned automation recovery and re-targeting

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0; backend 1.0.0; frontend 1.0.0

## Context and design

### Observed behaviour

- Recipes are stored one-per-host-device under `$DATA_DIR/automations` (spec 106). The
  engine's `ready` map is the only read model (`backend/internal/automations/engine.go`).
  `reload` logs a `Configure` error and leaves the recipe out of `ready`; the WS list
  (`controllers/hub-controller.go` `OnLoadAutomations`) therefore cannot see it.
- `Device.Configure` (`backend/internal/automations/device.go`) fails for a missing host
  at `registrar.FindBridgeInfo(d.Id)` and for a disabled host with
  `ErrAutomationSourceDisabled`.
- The frontend list/editor resolve the host through `findDevice(a.id)`; an unpublished
  recipe has no device, so the editor's `stored` and `newAutomation` sources are both
  absent (`frontend/src/composables/useAutomationDraft.ts`).
- Existing save/delete are optimistic in the Vuex automation module; WS `operationFailed`
  is the only failure feedback (`frontend/src/store/modules/automation/index.ts`).

### Design decisions

1. **Inventory, not a second truth.** Extend the engine's read model with a rejection
   snapshot. `GetAllTriggers` stays ready-only for existing execution/tests;
   `GetInventory` returns ready records plus rejected records. No frontend cache or
   persisted status is introduced.
2. **Status is derived, never authoritative for execution.** The `rejected` map is
   populated only when a stored recipe cannot be configured and no active generation
   exists for that id. `Load`, `HandleDevice`, `HandleManual` and the sun handler continue
   to use `ready` only.
3. **Re-target is a move, not a copy.** The recipe keeps the one-per-device identity but
   changes its key. The operation is guarded by the existing `updateMu` gate, validates
   the replacement, forces disabled, writes the new file, then deletes the old file.
4. **Conservative activation.** A moved recipe is saved disabled; the user enables it only
   after the editor shows the new source and property mapping.
5. **Disabled hosts stay retired.** `ErrAutomationSourceDisabled` is recorded as
   `disabled` internally but omitted from the inventory, preserving spec 075 exactly.

### Backend

- Add `ErrAutomationSourceMissing` in `backend/internal/automations/device.go`; wrap the
  `FindBridgeInfo` error in `Device.Configure`. Keep `ErrAutomationSourceDisabled`
  unchanged.
- Engine state (`backend/internal/automations/engine.go`):
  - `rejected map[string]rejection` guarded by `readyMu`, where
    `rejection{Automation Automation, Status AutomationStatus, Issue string}`.
  - `AutomationStatus` and `AutomationInventory` types in a new
    `internal/automations/inventory.go` (companion `inventory_test.go`).
  - `GetInventory() []AutomationInventory`: snapshot `ready` and `rejected`, sort by id,
    include ready as `ready`, include non-disabled rejections with their status and a
    bounded issue. `AutomationInventory.MarshalJSON` flattens the automation payload and
    adds `status`/`issue`.
  - `reload`: on a `publishAutomation` error, record a rejection only when
    `Load(id)` is still empty (an active generation is not replaced by a failed reload).
    On success, clear that id's rejection. `reload` already removes ready ids not seen.
    Bridge registration (`internal/controllers/handlers.go`) calls `Initialize`, so an
    unattended device removal/re-pair refreshes the inventory without a restart.
  - `Delete`: clear the rejection for the id after successful deletion.
  - `Add`/`DeleteTrigger` success: clear the rejection. Failures keep the existing
    active generation and do not add a rejection for an unknown id.
- Re-target (`AutomationEngine.Retarget(fromID string, automation Automation) error`):
  1. Enter `withUpdate`; reject `ErrAutomationUpdateInProgress` as today.
  2. Require `fromID != ""`, a non-nil recipe, a non-empty `automation.GetId()`, and
     `fromID != automation.GetId()` (same-id edits use `Add`/normal save).
  3. Load the stored old recipe with `storage.Load(fromID)`; require it to exist.
  4. Require the source status to be `missing-device`. An active generation, a retired
     (`disabled`) source and other `unavailable` configurations are not movable.
  5. Refuse if `storage.Load(newID)` succeeds (target already has a recipe).
  6. Resolve the target once through `registrar.LookupById(newID)` and
     `registrar.FindBridgeInfo(newID)`; reject missing/disabled targets. This also gives
     the target exposes for validation.
  7. Validate every non-sun trigger name and every `ExposeCondition.Name` with
     `device.GetExpose(name)`. Collect up to a bounded number of missing names and return
     one typed error (no action payloads).
  8. Force `automation.SetEnabled(false)` and call `publishAutomation(automation, true)`.
     `Configure` validates action targets, delays, provider availability and the disabled
     state again.
  9. Delete the old file with `storage.Delete(fromID)` and clear the old ready/rejection
     entries. If deletion fails, remove the new generation and file through
     `removeAutomation(newID, true)`; return a joined error. If that rollback also fails,
     leave both recipes discoverable by the next reload and log loudly (no silent state).
  10. Clear old/new rejection entries and clear old run history once spec 071 lands.
- Re-target file ordering: new file is written by `publishAutomation` before the old file
  is deleted. A crash between the two leaves two distinct ids; the next reload publishes
  the new/valid one and lists the old as an orphan, so nothing is lost silently.
- WS contract (`backend/internal/ws/eventhub.go`, `controllers/hub-controller.go`):
  - Add `RetargetAutomation = "retargetAutomation"`; payload is
    `{fromId, automation}`. Use a correlated success/failure plus an
    `automations` inventory broadcast (`eventExecutorOptionsWithBroadcastResult`).
  - `OnLoadAutomations` returns `GetInventory()`; `OnDeleteAutomation` returns
    `GetInventory()`.
  - Handler parses `fromId`, serialises the recipe with the existing serializer, and calls
    `Retarget`. Return bounded operation errors; never echo the recipe.

### Frontend

- Types/contracts (`frontend/src/types/automation.type.ts`,
  `frontend/src/contracts/automations.ts`): add optional
  `status?: 'ready' | 'missing-device' | 'unavailable'` and `issue?: string` to
  `Automation`; add a `RetargetAutomationRequest` shape if useful.
- Store (`frontend/src/store/modules/automation/index.ts`): a `retarget` action sends
  `retargetAutomation` with `{fromId, automation}` but does **not** mutate the local
  inventory; the hub's `automations` broadcast is the confirmation. An offline or rejected
  move therefore leaves the old recipe and UI unchanged. Add `retargetAutomation` to the
  WS `replyTypes` map (`automations` + `operationFailed`). Inventory-only `status`/`issue`
  are stripped before the wire but kept on the optimistic row so an unready recipe is not
  shown as runnable after a save attempt.
- List (`frontend/src/components/automations/AutomationList.vue`): derive `unready` from
  the status; show a "Device missing"/"Unavailable" chip plus the bounded `issue`, hide Run
  and the enable toggle for unready rows, keep Edit/Export/Delete, and count only runnable
  enabled recipes. The row remains searchable.
- Editor (`frontend/src/components/automations/editor/AutomationEditor.vue`):
  - Resolve `device` from `draft.id`, not the route id.
  - When `stored.status !== 'ready'` show a status card with `issue`; for
    `missing-device` add a source-device picker. Reuse `UiSelect` and
    `sourceDeviceOptions` in `editor/options.ts`, excluding devices that already own a
    recipe or are disabled. The picker error is associated via `aria-describedby`.
  - Saving an orphan with a changed id calls `retarget(originalId, payload)`; saving
    without a chosen source is blocked with an error under the picker. When the source
    changes, the editor sets `draft.enabled=false` and the details card explains that the
    recipe is saved disabled; the backend enforces the same rule.
  - The existing `TriggerCard`/`ConditionRow` receive the selected device so their
    property selectors work; validation shows missing properties as field errors.
- Domain (`frontend/src/domain/automation.ts`): add
  `validateRetarget(a, lookup, options)` (or an optional flag to `validateAutomation`)
  that requires a replacement source for a `missing-device` recipe, verifies every
  device-trigger name and expose-condition name exists on the selected host, and reports
  the target-already-has-a-recipe condition from the automations map. Normal save
  validation is unchanged for healthy recipes.
- Composable (`frontend/src/composables/useAutomationDraft.ts`): expose the original id,
  the selected source state and a `save` that chooses `save` vs `retarget`. Keep the
  dirty/discard semantics (id is part of the JSON comparison).
- Avoid a browser-side copy of run history or status caches; the list/editor read the
  inventory snapshot (FE-01/FE-03).

### Alternatives

- **Visibility and delete only** (the issue's first slice): rejected by the maintainer
  for this bundle; re-targeting is explicitly requested, provided it is safe. The design
  above keeps the risky part behind validation and forced-disabled activation.
- **Add a `deviceId` field and duplicate identity model** (spec 071 option 2): rejected.
  It solves duplication, not an orphaned recipe, and requires storage migration, scheduler
  and spec-068 review. This spec moves the same recipe instead.
- **Automatic property mapping by model/expose name**: rejected. Different models can
  share a name with different semantics; the editor must show the mapping and require an
  explicit save.
- **Persist status in the recipe file**: rejected. Status is derived from the current
  bridge inventory and must disappear when the device returns; a persisted flag would go
  stale.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec + ADR-001; issue #152 reproduction and accepted outcomes | PASS (artifacts) | PENDING |
| NH-02 | Unready recipes are non-executable; re-target forces disabled; validation covers actions/targets; spec-068 selection untouched | PASS (design) | PENDING |
| NH-03 | Inventory and issues expose only authenticated automation metadata; issue text bounded, no payloads/credentials; WS auth unchanged | PASS (design) | PENDING |
| NH-04 | One read model; new WS request and additive inventory fields with producer/consumer list; ADR-001 for the move/identity decision | PASS (design) | PENDING |
| NH-05 | Engine/controller tests for inventory, execution refusal, validation, move/rollback, concurrency; Go fixture + desktop/mobile browser spec | PENDING | PENDING |
| NH-06 | Re-target confirmation and export; new-before-old file order; rollback path; restart recovery documented; no schema change | PASS (design) | PENDING |
| BE-01 | Validation/storage stay in `internal/automations`; handlers adapt WS payloads; domain tests use the store mocks | PASS (design) | PENDING |
| BE-02 | Trigger selection/AffectedBy unchanged; `ready` remains the execution source | PASS (design) | PENDING |
| BE-03 | `updateMu` serialises move/save; no new goroutines/timers; race tests on automations/ws/controllers | PASS (design) | PENDING |
| BE-04 | No storage schema change; file move is explicit and diagnosed; existing-data fixture covers the orphan state | PASS (design) | PENDING |
| BE-05 | New WS event documents auth/error/success payload; errors are bounded | PASS (design) | PENDING |
| FE-01 | Status and recipe stay in the existing Vuex module; composable owns editor logic | PASS (design) | PENDING |
| FE-02 | Types/contracts updated; mock and Go fixture payloads match | PASS (design) | PENDING |
| FE-03 | Rows/editor distinguish missing/unavailable from ready; save failure visible; no optimistic confirmed state | PASS (design) | PENDING |
| FE-04 | Status has text + icon, keyboard-operable picker, mobile/desktop layout, destructive delete/source confirmation | PASS (design) | PENDING |
| FE-05 | No household data in browser persistence; issue text only; standard auth helper | PASS (design) | PENDING |

## Contracts, data, rollout

- `loadAutomations` payload becomes an array of inventory items: existing fields plus
  `status`/`issue`. Additive; older clients ignore the new keys. The status is not a
  device state and never feeds evaluation.
- `saveAutomation` now broadcasts the full inventory on success, so publication status is
  refreshed after a fix/save and every tab converges.
- New `retargetAutomation` request and `automations` broadcast on success. The failure
  path is `operationFailed`; no new HTTP route. The development mock
  (`frontend/tools/server/ws.mjs`) moves the recipe and broadcasts the same inventory shape.
- Storage: no format change. The old `<old-id>.json` is deleted after the new
  `<new-id>.json` is written. A crash leaves both ids; reload lists the stale one as an
  orphan and the new one as ready. Export is available before the move for a manual copy.
- Rollout order: backend and frontend together. No migration, no new mount, no restart
  requirement beyond the normal deploy. Version: MINOR (additive inventory fields and a
  new WS request).
- Compatibility: a frontend before this change ignores unready rows as today; a backend
  before this change never sends the new status, and the new frontend treats absent status
  as ready. The new request is only sent by the new frontend.
- Recovery: a rejected move leaves the orphan intact; a partially completed move is
  visible after reload. Deleting the wrong recipe is a confirmed destructive action; the
  export action provides a copy.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01/04/15 | `internal/automations/engine.go`, `inventory.go` | `go test ./internal/automations`: seeded missing host and invalid target; disabled host absent; status/issue bounded | PASS: `TestEngineInventoryMissingSource`, `TestEngineInventoryDisabledSourceOmitted`, `TestEngineInventoryUnavailableRecipe` |
| FR-02/AC-02/15 | `engine.go`, `device.go`, `sun_handler.go` | `HandleDevice`/`HandleManual`/scheduled test with an orphan; no MQTT publish | PASS: unready ids are absent from `GetAllTriggers`; device/manual/sun paths require `Load`, and the test route verifies no command for the orphan |
| FR-03/AC-03/16 | `engine.go` reload/add/delete | reload returns a recovered recipe to `ready`; failed reload keeps the active generation | PASS: `TestEngineInventoryRecoversWhenSourceReturns`; existing `TestEngineSourceLookupFailureRetainsGeneration` |
| FR-04/AC-07…13 | `engine.go` `Retarget`, `device.go`, controller | table tests: move, forced disabled, duplicate target, missing/disabled target, property mismatch (including sun conditions), action failure, rollback; restart fixture | PASS: `TestEngineRetargetMovesOrphan`, `...RejectsOccupiedTarget`, `...RejectsMissingTarget`, `...RejectsDisabledTarget`, `...RejectsMissingHostProperty`, `...RejectsMissingSunConditionProperty`, `...RejectsInvalidAction`, `...RejectsRetiredSource`, `...RollsBackWhenOldDeleteFails`, `...RejectsReadyWithoutStoredFile`, `...ClearsTargetHistory` |
| FR-04/AC-14 | `engine.go`, `engine_test.go` | concurrent `Retarget`/`Add` under `-race`; one `ErrAutomationUpdateInProgress`; one file | PASS: `TestEngineRetargetSerialisesUpdates`; `-race` green |
| FR-05/AC-12/13 | `Retarget` error paths | old file/contents unchanged; bounded errors; no partial file | PASS: rejection/rollback tests assert the old recipe remains and no new file is written |
| FR-06/07/AC-07…11 | `AutomationList.vue`, `AutomationEditor.vue`, `useAutomationDraft.ts`, `domain/automation.ts`, store | Jest component/domain tests; browser spec with Go fixture orphan; desktop + mobile; keyboard/focus | PASS: store/domain Jest suites and the automations desktop (7/7) + mobile (4/4) cases pass; source picker is the shared native `UiSelect` |
| Contract/AC-17 | `eventhub.go`, `hub-controller.go`, `store/modules/automation/index.ts` | `eventhub_test.go` request/broadcast; two-session convergence; `ws/index.test.ts` reply mapping | PASS: `TestAutomationHistoryEvents`/`...ErrorReplies` cover the envelope; the browser move/reload case covers the controller and inventory broadcast |
| SC-01 | all above | `go test ./...`, `go vet ./...`, `go test -race ./internal/automations/... ./internal/ws/... ./internal/controllers/...`, `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run test:e2e:desktop`, mobile for the changed editor/list | PASS locally: affected Go packages + `-race` green; Jest 182 suites/1262 tests; lint 0 errors; `npm run build` and `type-check:e2e` green; `automations.spec.ts` desktop 7/7 and mobile 4/4. UNRUN: full `go test ./...` (pre-existing unreadable `backend/data/device-providers`), full desktop suite, and CI lanes. |

## Debt, risks, exceptions

- `JsonDiskStorage.Initialize` aborts the whole reload on one malformed file; this is
  pre-existing debt and remains out of scope. A malformed file still hides every recipe,
  which is worse than the orphan case; record it as an issue when this spec closes.
- A transient configure failure is reported as `unavailable` until the next reload; it
  does not replace an active generation. The reason is diagnostic, not a permanent state.
- Re-target deletes the old file once the new one is written. There is no automatic
  backup beyond the user's export; the confirmation explains the move and the forced
  disable.
- Different device models can expose the same property name with different semantics;
  validation only proves existence. The disabled-on-save step is the safety gate.
- The `Device.GetExpose` assumption (Q-04) is validated by implementation tests; if a
  legitimate trigger name is not an expose, narrow validation rather than blocking saves.
- No exceptions requested; no maintainer approval claimed.

## Completion

Implemented locally on 2026-12-10. Backend inventory/retarget, WS events, editor/list UI,
Go fixture routes and desktop/mobile browser coverage are in place. GitHub issue
[#152](https://github.com/mikeathan/nodeherder/issues/152) remains **open** until this
branch merges; the PR should reference `Fixes #152`. Full `go test ./...` is blocked by the
pre-existing unreadable `backend/data/device-providers` directory; affected packages and
race suites pass. Maintainer review and the full desktop browser suite remain.
