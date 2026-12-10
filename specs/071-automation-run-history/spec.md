# Spec: Automation run history and duplication

ID: 071 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Automations can fail silently unless the failure happens to reach the log buffer. The UI can
start a manual run but cannot answer "what ran, when, and did it work?". Separately,
"Duplicate automation" is offered in design discussions but the engine has no identity that
permits a second automation for the same device.

Evidence:

- `internal/automations/device.go` `Evaluate`/`EvaluateTrigger` execute triggers and only
  log errors; no run record is retained.
- `internal/automations/engine.go` `HandleDevice` loads the automation by `device.Id`, and
  `ready` is the published read model. One device maps to one automation.
- Recipes are stored under `$DATA_DIR/automations/<device-id>.json` (spec 106); the
  frontend `Automation.id` is both the automation key and the device key
  (`useAutomationDraft` falls back to `findDevice(id)`).
- Sun triggers (spec 104) execute through `SunTriggerHandler` and are equally invisible in
  history; `notify` actions (spec 105) can fail at run time.

**In scope:**

- Bounded execution history per automation: timestamp, trigger name, outcome, failure
  reason, and origin (`device`, `manual` or `sun`).
- Read and clear history from the automations UI, including live updates for an open history
  view.
- A recorded decision not to add duplicate automation under the current identity model.

**Excluded:** automation-editor redesign, long-term audit retention, cross-hub aggregation,
duplicating a device itself, and moving an orphaned recipe to a replacement device (spec
107). Duplicate remains absent; the plan records why and keeps the identity model unchanged.

## Scenarios and acceptance

### US-01 — See what an automation did (P1)

Independent verification: Go recorder/engine tests; browser history dialog.

- AC-01: Given an automation runs successfully from a device update, when the user opens
  History, then one record shows time, trigger name, `device` origin and success.
- AC-02: Given a trigger fails, then the record shows failure and the bounded error text,
  without exposing secrets, device payloads or raw provider payloads.
- AC-03: Given a manual run, then the record is marked `manual` and remains distinguishable
  from a device-triggered run.
- AC-12: Given a sun trigger fires, then the record is marked `sun` with that trigger's
  name/index and the same success/failure fields.
- AC-13: Given a condition-dependency-only device update, when no action may start, then no
  run record is created (spec 068's selection guard is unchanged).
- AC-04: Given no runs, then an explicit empty state explains that history is in-memory and
  resets when the hub restarts.

### US-02 — History stays bounded and clearable (P1)

- AC-05: Given more than the retention limit, then only the newest N records remain per
  automation and the global cap is enforced across automations.
- AC-06: Given the user clears history, then records disappear and the action is confirmed;
  clearing does not disable the automation.
- AC-07: Given a restart, then history is gone and the UI says so rather than implying
  durability.

### US-03 — Live history for an open view (P2)

- AC-08: Given the history dialog is open and the automation runs, then a new record appears
  without a page reload and without stealing focus.
- AC-09: Given the dialog is closed, then no per-row subscription, timer or unbounded cache
  remains.

### US-04 — Duplicate automation (decision-gated)

- AC-10: Given the approved current identity model, then no Duplicate action is shown and
  no automation is copied.
- AC-11: Given a future identity model is approved through its own ADR/spec, then a
  duplicate action may be added; it is not implemented here.

## Requirements and success

- FR-01: Record every executed trigger at the engine/trigger boundary with outcome and
  origin (`device`/`manual`/`sun`); do not record dependency-only evaluations or runs
  blocked before execution; acceptance: AC-01…AC-03, AC-12, AC-13.
- FR-02: Bound retention per automation (100 records) and globally (1,000), and expose a
  confirmed clear action; acceptance: AC-05, AC-06.
- FR-03: Expose history through an authenticated WS read/clear contract and a live event;
  acceptance: AC-08, AC-09.
- FR-04: UI history dialog with empty, loading, error and live states; acceptance: AC-04,
  AC-08.
- FR-05: Duplicate remains absent until a new identity/routing model is approved; duplicate
  is not required for re-targeting an orphan (spec 107); acceptance: AC-10, AC-11.
- NFR-01: No unbounded memory growth; no per-automation goroutines or timers.
- NFR-02: Recording MUST NOT change execution ordering, trigger selection or error
  propagation (NH-02/spec 068).
- NFR-03: History reads MUST NOT block device event processing; the read is a bounded
  snapshot.
- NFR-04: Error text is sanitized and capped (proposed 500 characters); no device payloads,
  credentials or household values.
- SC-01: A failed run is visible from the automation UI within 1 s of completion; memory
  stays bounded under sustained runs; the full backend/frontend/browser checks named in the
  plan pass.

## Entities and external interfaces

`AutomationRun`:

- `id`: monotonic opaque record id.
- `automationId`: host device id / automation key.
- `triggerName`: the executed trigger's name; for a sun trigger, its configured name.
- `at`: RFC3339 timestamp from the injected clock.
- `origin`: `device` | `manual` | `sun`.
- `outcome`: `success` | `failure`.
- `error?`: bounded, sanitized reason.

Success means the trigger completed without an execution error. Conditions may intentionally
block actions and are not reported as a failure; the UI must not imply that a command was
published.

Transport: WS request `loadAutomationHistory` with `{automationId}` → correlated
`automationHistory` snapshot (`{automationId, records, generation}`); `clearAutomationHistory`
with `{automationId}` → broadcast `automationHistory` with `{records: [], generation,
cleared: true}` so every open view replaces its copy; server event `automationRun` after a
record is appended, carrying the generation so pre-clear frames are dropped. History is
in-memory and is not device state; it must never feed automation evaluation.

## Questions and assumptions

- Q-01 (resolved): In-memory history, cleared on restart. Rationale: no disk growth,
  privacy and retention decisions; the UI states "since hub start". Persistence gets its
  own spec if requested.
- Q-02 (resolved): WS request/response plus an `automationRun` event, matching the existing
  automation load/save patterns. The read is authenticated by the existing session; no new
  HTTP route.
- Q-03 (resolved): Keep one automation per device; do not add duplicate. Re-targeting an
  orphan (spec 107) moves the same recipe and does not require the duplicate identity
  model. A future duplicate feature needs its own ADR/spec and a storage/routing migration.
- Q-04 (resolved): Retention is 100 per automation with a 1,000 global cap, evicting the
  oldest record first.
