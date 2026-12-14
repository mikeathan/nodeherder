# Spec: Persistent automation run history and failure inbox

ID: 115 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Spec 071 shipped bounded automation run history (100 per automation, 1,000 global), live WS
updates, a history dialog and clear semantics, but deliberately kept the recorder in memory:

- `internal/automations/run_history.go` states the recorder "never persists data"; a hub
  restart loses every automation outcome. The dialog says "History is in memory and clears
  when the hub restarts."
- Repeated failures are only visible if the user opens the automation's history dialog.
  `automationRun` is broadcast over WS, but the frontend only appends it while a dialog is
  open and the notification inbox has no automation failure producer.
- Operators cannot tell from the inbox that an automation failed while they were elsewhere,
  and cannot inspect what failed after a restart.

In scope:

- Persist automation run history under `DATA_DIR` with the existing bounds and clear/delete
  semantics, including backup/restore integration and safe shutdown.
- Keep recording observational and non-blocking for device processing (NH-02/BE-03).
- Create one bounded, deduplicated notification inbox item for an automation run failure,
  even when the history dialog is closed, with a link to the automations view.
- Update the history dialog copy to reflect persistence and verify the existing live history
  contract remains intact.

Out of scope:

- Automation duplicate/import (still blocked on the one-automation-per-device identity model,
  spec 071 Q-03).
- Long-term audit retention, per-device history, changes to trigger selection/execution
  semantics or spec 068's feedback-loop guard.
- New HTTP/WS request types or changes to `automationHistory` / `automationRun` wire shapes.
- Other stores' compaction or new notification channels.

## Scenarios and acceptance

### US-01 — Run history survives a hub restart (priority P1)

Independent verification: Go recorder/store/controller tests with temporary `DATA_DIR`;
existing history dialog browser spec.

- AC-01: Given recorded runs with device/manual/sun origins, success/failure outcomes,
  sanitized error text and history generations, when the hub closes cleanly and reopens, then
  `loadAutomationHistory` returns the same bounded records, generation and monotonic run IDs.
- AC-02: Given an open history view or a newly started hub, when a later run is recorded, then
  its run id is greater than every persisted run id and its generation matches the persisted
  history generation; clearing a history increments and persists the generation.
- AC-03: Given the user clears one automation's history, when the hub restarts, then no records
  return and the cleared generation is preserved; given an automation is deleted or re-targeted,
  then its persisted run history is removed and later runs under that id start empty.
- AC-04: Given the persisted store contains more than 100 records for one automation or more
  than 1,000 globally, or a corrupt/unreadable entry, when the hub loads it, then the existing
  caps are enforced deterministically, valid entries survive, corrupt entries are skipped with
  a log line, and automation execution still starts normally.
- AC-05: Given a run is recorded, when persistence succeeds or fails, then trigger execution,
  ordering, result and error propagation are unchanged. Persistence writes happen off the
  device lane; clean shutdown flushes pending records, and an unclean stop may lose at most the
  bounded flush window (default 1 second, same durability model as devices/metrics).
- AC-06: Given a backup is prepared and restored, then `automation-history.db` is included and
  contains flushed pending records; a missing or corrupt history database never prevents hub
  startup or automation evaluation.

### US-02 — Automation failures are visible in the inbox (priority P1)

Independent verification: `ws` store tests; `NotificationBell.spec.ts` desktop/mobile;
existing `automations.spec.ts`.

- AC-07: Given a valid `automationRun` frame with `outcome: "failure"` arrives while no history
  dialog is open, then the notification inbox gains one unread error item in category
  `automation`, naming the known automation/trigger (falling back safely when no inventory is
  loaded), with the bounded error text and an action linking to the automations view.
- AC-08: Given a successful `automationRun`, a malformed payload, or an unknown event, then no
  notification is created; given repeated unread failures for the same automation and trigger,
  then the existing inbox dedupe updates one item rather than creating a stack; after the item
  is read, a later failure may create a new item.
- AC-09: Given the history dialog is open, then live appends and clear behavior remain unchanged;
  the empty and list views state that history is saved on the hub and bounded, instead of
  saying it clears when the hub restarts. Existing notification clear/logout cleanup still
  removes inbox rows.

## Requirements and success

- FR-01: Persist run history in `DATA_DIR/automation-history.db` using the established storage
  boundary and bounded JSON entries; include per-automation generation and next-id metadata.
  Acceptance: AC-01, AC-02, AC-03.
- FR-02: Load/validate persisted state at startup, enforce existing caps, ignore corrupt/missing
  data safely, clear on delete/retarget, and flush/close cleanly with backup snapshot support.
  Acceptance: AC-03, AC-04, AC-05, AC-06.
- FR-03: Route `automationRun` failures into the existing durable notifications module with a
  stable dedupe key and action link, using runtime validation at the WS ingress. Acceptance:
  AC-07, AC-08.
- FR-04: Update history dialog copy and empty state for persistence; keep existing WS contracts
  and live updates unchanged. Acceptance: AC-09.
- NFR-01: Recording does not perform disk I/O on the device lane; one ownership goroutine per
  recorder when persistent, bounded dirty/copy memory, no new timers beyond the flush ticker,
  and clean shutdown joins it.
- NFR-02: No unbounded disk or memory growth: per-automation/global caps remain 100/1,000; no
  new wire fields or new HTTP/WS endpoints; no secrets or device payloads added beyond the
  already bounded/sanitized error string.
- NFR-03: Persistence failures are logged and retried without failing runs; backup snapshot
  flushes pending writes before opening its read transaction.
- SC-01: Reopening a persistent recorder in unit tests restores all records/generations and
  enforces caps; an injected write failure leaves execution and memory history intact; a
  failure `automationRun` frame creates one inbox row with action; changed browser specs pass
  on desktop and mobile.

## Entities and external interfaces

- Existing `AutomationRun`, `AutomationHistory` and WS events (`loadAutomationHistory`,
  `clearAutomationHistory`, `automationHistory`, `automationRun`) remain the only contract.
- New internal persistence `RunHistoryStore` (automations package) owns
  `DATA_DIR/automation-history.db` (bbolt root bucket `automation_history`), storing one JSON
  entry per automation `{records, generation}` plus internal meta `{nextId}`. Root keys are
  internal; no route exposes the file. Backup source name is `automation-history.db`.
- `RunHistory` gains optional persistent mode (`NewPersistentRunHistory`), `Flush`, `Close`,
  `Remove` and dirty-batch write-behind; in-memory `NewRunHistory` behavior is unchanged.
- `HubController` accepts `WithAutomationHistoryStore`; production `hub.Register` opens the
  store in `DATA_DIR`, passes it to the controller, adds the backup source, and logs and falls
  back to in-memory recording if opening/loading fails.
- Frontend notification input stays the existing `AppNotification` shape; `category:
  "automation"`, `severity: "error"`, action `{label: "View automations", to: {name: viewer}}`.

## Questions and assumptions

- Q-01 (resolved): Persistence durability is write-behind with a one-second default flush and
  synchronous flush on clear/delete/close/backup snapshot, matching devices/metrics. An unclean
  crash can lose at most the current unflushed window; documented in the plan/UI copy only as
  "saved on the hub".
- Q-02 (resolved): Store one JSON entry per automation plus meta, rather than one global
  document, so clears/deletes are bounded and per-automation; load enforces caps and tolerates
  corrupt entries. No migration from spec 071 because its history was memory-only.
- Q-03 (resolved): Failure notification dedupe key is
  `automation-failure:<automationId>:<triggerName>`; unread repeats update the same row, and a
  new failure after read can create a fresh event via existing inbox behavior. Action link
  points to the automations list (works even if the automation is missing).
