# ADR-001: In-memory run history over a correlated WS contract

Status: proposed | Date: 2026-12-10
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending | Rules: NH-02, NH-04, NH-06, BE-03

## Context and options

Automation runs are currently observable only through logs: successes leave no record and
failures may be lost in the shared log buffer. The UI needs a bounded answer to "what ran,
when, and did it work?" without turning history into automation state or a new persistence
surface. Recipes are one-per-device under `$DATA_DIR/automations` (spec 106); the engine's
`ready` map is the execution source, and spec 068 limits which changes may start actions.

Options:

1. **In-memory recorder in the engine, WS read/clear plus a live event.** Bounded memory,
   no disk growth, restart loss is explicit. Matches existing in-memory diagnostics and
   automation patterns.
2. **Persisted per-automation history (file or bbolt).** Survives restarts but adds disk
   growth, retention/privacy decisions, migration and recovery semantics that are not
   required for the first slice.
3. **Reuse the log buffer as history.** Rejected: it is shared, level-filtered, has no
   execution outcome or origin, and cannot answer the question reliably.
4. **Poll an HTTP endpoint.** Rejected: no live update, another contract surface, and the
   existing WS correlation envelope already serves request/reply.

## Decision and consequences

Choose option 1.

- `RunHistory` is owned by `AutomationEngine`, protected by a mutex, capped at 100 records
  per automation and 1,000 globally, and records device, manual and sun origins. Errors are
  sanitized and capped at 500 characters.
- Recording is observational: it happens after trigger execution returns and never changes
  selection, ordering or error propagation. Dependency-only updates record nothing.
- The WS surface is additive: `loadAutomationHistory` → correlated `automationHistory`,
  `clearAutomationHistory`, and a best-effort `automationRun` broadcast. Reads are bounded
  snapshots; a closed dialog holds no subscription.
- History is in-memory only. A restart clears it and the UI says "since hub start".
  Persistence requires its own retention/privacy spec.
- Duplicate automation is not added: one recipe per device remains. Re-targeting an orphan
  (spec 107) moves the same recipe and does not require a second identity.

## Alternatives considered

- Option 2 is deferred, not rejected forever. A future spec can add persistence with
  retention, export/delete and migration if users need durable audit history.
- Option 3 cannot distinguish success/failure or origin; logs remain a diagnostic stream.
- Option 4 would add a new HTTP surface and polling; the WS contract already provides
  authenticated request/reply and fan-out.

## Consequences

- A success record means "completed without an execution error", not "a command was
  published"; conditions can intentionally block actions. UI copy and tests must preserve
  that distinction.
- History is keyed by the host device id. Deleting or re-targeting a recipe clears its
  history; the new id starts empty.
- Memory is bounded by the global cap; no goroutines, timers or disk writes are added.
