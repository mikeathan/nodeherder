# ADR-001: Capability-owned signal catalog with publication-primary evaluation

Status: proposed | Date: 2026-12-19
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: none recorded |
Rules: NH-02, NH-03, NH-04, NH-06, BE-01, BE-03, BE-05, FE-02.

## Context and options

Integrations publish versioned resources owned by capability adapters, while automations own
recipes keyed by a host device. The two boundaries have not met: automations cannot read any
integration value, and the editor has no shared description of what an integration can offer.
Three broad approaches exist:

1. **Generic JSON paths over the stored resource.** Expose arbitrary dot paths/expressions such as
   `hourly[0].temperature`. Flexible, but couples every consumer to capability payload internals,
   bypasses capability validation/vocabulary, makes freshness/type validation weak, and risks
   exposing fields intended only for setup/private presentation.
2. **Hard-code capability fields in the automation engine and editor.** Quick for one capability,
   but repeats resource decoding in `internal/automations` and every new capability or field
   requires edits in automation/frontend code. It also violates capability ownership of its
   contract and makes stale/missing semantics inconsistent.
3. **Capability-owned signal catalog (chosen).** Each capability optionally declares a bounded
   set of scalar signals and extracts their typed values from its projected resource. The runtime
   owns instance lookup, enabled/readiness freshness checking and catalog projection; the
   automation engine consumes resolved signal values through a narrow interface; the editor reads
   a sanitized catalog from the backend and never parses provider/resource payloads.

## Decision and consequences

Choose option 3.

- **Signal definition:** a signal is a bounded scalar (`number` or `enum`) derived from a
  capability's validated, projected resource. Descriptors carry a stable id, label, kind,
  unit/labels, enum options and optional order ranks. Nullable/missing fields resolve to
  `unavailable`, never zero/empty. Time-relative/calendar signals and generic expressions are not
  part of v1.
- **Ownership:** capability packages own descriptors and extraction; the capability registry
  exposes optional signal methods beside existing `SourceProvider`; `internal/automations` and
  `frontend` know only descriptors and resolved values. New capabilities add an adapter interface
  implementation and tests, not automation/editor branches.
- **Freshness/trust boundary:** every trigger/condition/interpolation read goes through the
  runtime's bounded signal read, requiring an existing, enabled, ready instance with a fresh
  projected resource. Missing, stale, unknown, disabled or failed data is ineligible and never
  silently passes. Catalog/errors/logs/history carry no credentials, provider inputs, raw payloads
  or device payloads; notification text is plain text.
- **Primary-input and feedback-loop boundary:** an `integration` trigger is an equal primary input
  beside device telemetry and the sun timer, parallel to spec 104's timer-primary addition:
  `AffectedBy` always returns false, its names are excluded from the device dependency index, and
  only the runtime's post-commit publication dispatcher or the manual-run path can execute it.
  This preserves spec 068's rule (only a trigger's primary input or a manual run starts actions)
  and adds no device-state selection/cache. The spec-068 and architecture addenda record it.
- **Evaluation model:** the runtime emits one publication event after a committed snapshot write
  (never previews/tests, 304 unchanged checks, failed/fenced writes, disabled/deleted instances or
  local read-time providers). The hub dispatches events FIFO per instance through a bounded owned
  lane; the automation engine seeds a per-trigger memory baseline on first fresh observation
  without firing, fires once when a fresh typed value changes, and evaluates conditions against
  the triggering snapshot overlay plus current projected snapshots for other references. No
  replay after restart; no durable signal history. Device-hosted automation identity is unchanged.
- **Notification interpolation:** `notify` title/message accept the strict placeholder
  `{{integration:<instanceId>:<signal>}}`; placeholders resolve through the same run context at
  execution, format with descriptor labels/units as plain text, and fail the action without
  sending if unavailable/overlong. This keeps template/resolution logic inside the existing
  notify action boundary and avoids exposing interpolation to device-command actions.
- **Compatibility:** additive trigger/condition types, origin value, route and optional template
  syntax → MINOR version. No persistence migration; recipes remain JSON and history keeps its
  store. Older binaries reject unknown recipe kinds; older frontends reject the new run origin, so
  rollback requires removing integration recipe parts or staying on this release.

Alternatives rejected: generic JSON path/expression evaluation (unsafe/leaky and capability-blind);
per-capability branches in automations/frontend (duplicated decoding/validation and drift);
durable publication queue or signal history (larger storage/retention/lifecycle scope than v1
needs); time-relative built-in state in v1 (would require a new timer evaluation model separate
from publication events).

## Supersession

None. If standalone device-less automations are authorized by a future identity spec, or a
capability requires date/time-relative signals, revisit the host-device and publication-only
boundaries in a new spec/ADR rather than widening this one silently.
