# Spec: Orphaned automation recovery and re-targeting

ID: 107 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 | Components: both

## Problem, scope, exclusions

Automations are keyed by their host device id (one recipe per device). A recipe is
persisted as `$DATA_DIR/automations/<device-id>.json` (spec 106) and is only exposed to
the UI after `Device.Configure` succeeds and the engine publishes it into `ready`. When a
device is replaced and re-paired under a new IEEE address, the stored recipe remains but
`Configure` fails with `bridge id <old> not found`; the engine logs the error and the
recipe silently disappears from the Automations list. There is no UI path to see, edit,
export or delete it.

Evidence:

- `backend/internal/automations/engine.go` `reload`/`publishAutomation` keeps only
  successfully configured generations in `ready`; `GetAllTriggers` returns that map.
- `backend/internal/automations/device.go` `Configure` resolves the host through
  `registrar.FindBridgeInfo(d.Id)`.
- `frontend/src/composables/useAutomationDraft.ts` falls back to `findDevice(id)`; when
  both the published automation and the device are absent, the editor shows
  "Automation not found".
- Observed live on v3.4.0 and reported in
  [#152](https://github.com/mikeathan/nodeherder/issues/152): a dimmer recipe vanished
  after the dimmer was re-paired under a different IEEE address.

In scope:

- A bounded inventory of every stored recipe, including recipes that cannot be
  configured, with a publication status and a short reason.
- A visible "device missing" state in the list and editor; such recipes never execute.
- Editing an orphan: choose a replacement host device, review the property mapping,
  and save the recipe under the replacement id.
- Delete and export from the orphaned state.
- Keeping intentionally disabled hosts retired (spec 075); they are not resurrected or
  listed by this change.

Exclusions:

- Duplicating an automation for a device that already has one, or changing the
  one-recipe-per-device identity model. Spec 071 records the decision to keep the model;
  re-targeting moves the existing recipe instead of copying it.
- Automatic mapping of trigger/condition properties between different device models.
  The user chose the replacement and reviews the fields; missing properties are errors.
- Repairing malformed JSON files: `JsonDiskStorage.Initialize` currently fails the whole
  scan on an unreadable file. That is recorded as separate debt, not widened here.
- Automation run history (spec 071) and the deferred manual-override latch (spec 068).

## Scenarios and acceptance

### US-01 — See an orphaned automation (priority P1)

Independent verification: engine and controller tests; browser spec against the Go
fixture with a seeded orphan recipe.

- AC-01: Given a stored recipe whose host device id is absent from the bridge inventory,
  when the Automations list loads, then the recipe appears with its stored name/content
  and a "Device missing" status and bounded reason.
- AC-02: Given the same recipe, when the hub receives device telemetry, a manual run or a
  sun timer, then no trigger executes and no device command is published.
- AC-03: Given a healthy automation, when the list loads, then it remains `ready` and its
  edit/run/enable/delete behaviour is unchanged.
- AC-04: Given an intentionally disabled host (spec 075), when the engine reloads, then
  the recipe is retired exactly as today and is not listed as an orphan.
- AC-05: Given an orphaned recipe, when the user deletes it, then the recipe file and
  inventory entry are removed and it does not reappear after restart (spec 106's legacy
  marker still prevents resurrection).
- AC-06: Given an orphaned recipe, when the user exports it, then the downloaded payload
  contains the full stored recipe.

### US-02 — Edit and re-target an orphan (priority P1)

Independent verification: engine tests for validation/move/rollback; browser spec for the
editor flow; persistence proven by reloading from the Go fixture.

- AC-07: Given an orphaned recipe, when the user opens it, then the editor loads the
  stored recipe (not "Automation not found"), shows the missing-source banner and offers
  a replacement-device picker.
- AC-08: Given the editor is open, when the user has not chosen a replacement source,
  then saving is blocked with a field error and no request is sent.
- AC-09: Given a replacement source is chosen, when a trigger property or expose
  condition does not exist on that device, then the editor shows the exact field error
  and saving is blocked.
- AC-10: Given a valid replacement source, when the user saves, then the recipe moves to
  the replacement id, the old id/file is removed, the saved recipe is disabled regardless
  of its previous enabled state, and the new id survives a restart.
- AC-11: Given the re-target succeeded, when the user explicitly enables the recipe and
  the replacement device reports its primary property, then the trigger executes against
  the replacement device.
- AC-12: Given the replacement device already has an automation, when the user tries to
  save, then the hub rejects the operation, both recipes remain unchanged and the UI
  explains that the device already has an automation.
- AC-13: Given the replacement id is absent, disabled or its action targets are invalid,
  when the user saves, then the hub rejects with a bounded error, the old orphan recipe
  remains and no partial new recipe is left behind.
- AC-14: Given two concurrent saves/re-targets for the same recipe, when they overlap,
  then at most one completes and the other reports that an automation update is already
  in progress; no half-written or duplicate file is observable.
- AC-15: Given a stored recipe whose host exists but another configured target is
  invalid, when the engine loads it, then it is listed as "Unavailable" with a bounded
  reason and still cannot execute.

### US-03 — Truthful status after recovery (priority P2)

- AC-16: Given the missing host returns with the same id, when the engine reloads, then
  the recipe becomes `ready` again and its orphan status disappears.
- AC-17: Given a recipe was re-targeted, when the list reloads in another tab or after a
  reconnect, then the old id is gone and the new id is present with status `ready` after
  configuration (or `missing-device` if the new source has since disappeared).

## Requirements and success

- FR-01: The automation inventory MUST include every stored recipe except intentionally
  disabled hosts, each with `status` (`ready`/`missing-device`/`unavailable`) and, when not
  ready, a bounded `issue`; acceptance: AC-01, AC-04, AC-15.
- FR-02: Execution MUST remain limited to `ready` generations. `HandleDevice`,
  `HandleManual`, sun timers and `Load` MUST NOT execute an unready recipe; acceptance:
  AC-02, AC-15.
- FR-03: Status MUST be refreshed on startup/reload, successful save, delete and
  re-target. Bridge registration already calls `AutomationEngine.Initialize`, so a live
  device removal/re-pair refreshes the inventory on the next `bridge/devices` event. A
  failed reload MUST NOT replace an already active generation; acceptance: AC-03, AC-15,
  AC-16.
- FR-04: Re-targeting MUST move a `missing-device` recipe from `fromId` to the recipe's
  new `id`, remove the old file/id, force `enabled=false`, and validate: target exists and
  is not disabled, target has no existing recipe, every device-trigger name and
  expose-condition name exists on the target, and every action still configures. Retired
  (`disabled`) and other `unavailable` sources are not movable; acceptance: AC-07…AC-13.
- FR-05: A rejected re-target MUST leave the old recipe and the target unchanged and MUST
  return a bounded error without payloads, credentials or household values; acceptance:
  AC-12, AC-13.
- FR-06: The list MUST show the status without colour-only meaning, hide Run/enable for
  unready rows, and keep Edit/Export/Delete available; acceptance: AC-01, AC-05…AC-07.
- FR-07: The editor MUST show the missing/unavailable reason, require an explicit source
  choice for an orphan, and warn that the recipe saves disabled; acceptance: AC-07…AC-11.
- NFR-01: The inventory MUST be O(recipes) under a read lock, add no goroutines/timers and
  hold at most one recipe copy per stored recipe; status reasons MUST be capped (proposed
  300 characters).
- NFR-02: No change to `AffectedBy`, trigger selection, execution ordering or the spec-068
  guard. Re-target only changes the host identity after validation.
- NFR-03: Issue text MUST NOT include MQTT payloads, device values, secrets or raw errors
  beyond a bounded provider/registry message.
- SC-01: A seeded orphan is visible after one `loadAutomations`; no device command is
  published for it over a 60 s observation; a valid re-target survives a restart with the
  old file absent and the new file present; `go test ./...`, `go vet ./...`,
  `go test -race ./internal/automations/... ./internal/ws/... ./internal/controllers/...`,
  `npm test -- --runInBand`, `npm run lint`, `npm run build` and the focused desktop/mobile
  browser specs pass.

## Entities and external interfaces

- `AutomationStatus`: `ready`, `missing-device`, `unavailable`. The first is the existing
  behaviour; the other two are additive inventory states.
- Inventory item: the existing automation object plus additive `status` and optional
  `issue`. Existing consumers ignore unknown fields; no route or storage format changes.
- WS `loadAutomations` now returns the inventory (ready + unready, excluding disabled
  hosts). A new `retargetAutomation` request carries
  `{fromId: string, automation: <full recipe with new id>}`. Success broadcasts the full
  `automations` inventory so every tab converges; failures use `operationFailed`.
- Stored identity remains the host device id: `<id>.json`. Re-target writes the new id and
  deletes the old file; there is no new persistence schema and no migration.
- `Retarget` clears the old id's retained run history (persisted since spec 115); the new id
  starts empty. History is not part of this contract.

## Questions and assumptions

- Q-01 (resolved for this spec): List all configure failures, not only missing hosts.
  Rationale: silent disappearance is the defect; a present-but-invalid recipe is equally
  unrecoverable from the UI. Consequence: a transient failure can show `unavailable`
  until the next reload; the reason and the retry-on-reload behaviour are explicit.
  Intentionally disabled hosts remain excluded per spec 075.
- Q-02 (resolved for this spec): Re-target always saves disabled. Rationale: NH-02 and the
  issue's mapping warning; a different model may interpret properties differently.
  Consequence: the user performs one explicit enable after reviewing the saved recipe.
- Q-03 (resolved for this spec): A target device that already has a recipe is rejected,
  not merged or overwritten. The user must delete/re-target that recipe first.
- Q-04 (assumption to validate in implementation): every device trigger name and expose
  condition name is a host-device expose name. The backend validates with
  `Device.GetExpose`; the frontend uses the same rule. If a legitimate event name is not
  an expose, the validation must be narrowed before merge.
- Q-05: Re-target is offered only for recipes that are not currently active. Moving a
  healthy automation is out of scope; use the normal editor and change the source only
  through a future decision.
