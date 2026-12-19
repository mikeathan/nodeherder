# Spec: Wireless operator-label draft survives live snapshots

ID: 129 | Status: Draft — implemented locally; checks recorded; review pending | Owner: agent draft for maintainer review | Updated: 2026-12-19
Constitution: 1.0.0 (Proposed) | Components: frontend

Follows: [064](../064-wireless-observations/spec.md), [128](../128-wireless-device-detail-and-identifiers/spec.md).

## Problem, scope, exclusions

### Problem

On the Wireless observation device detail, typing a friendly name in the Operator label
field clears the draft while the operator is still typing. Live observation snapshots
replace the selected identity object on every broadcast; `ObservationFocus` watches a
getter that returns a fresh `[key, label]` array, so Vue treats every snapshot replacement
as a watched-value change and resets the draft from the unchanged identity label.

### Scope and exclusions

In scope: keep the Operator label draft stable across observation snapshot updates that do
not change the selected identity or its saved label; still reload the draft when the
selected identity changes or its confirmed label changes. No change to explicit Save,
triage decisions, persistence, WebSocket contracts, or backend behavior.

Exclusions: autosave/debounce, inline list renaming, optimistic persistence, label
validation rules, and any change to range, classification, or visualization behavior.

## Scenarios and acceptance

### US-01 — Type a label without it clearing (P1)

Independent verification: Playwright `frontend/e2e/wireless.spec.ts`.

- AC-01: Given the detail view for a stable device, when the operator types a draft label and
  another observation snapshot arrives for the same key and unchanged label, then the draft
  text remains in the input until the operator saves or changes it.
- AC-02: Given the operator changes the selected device, when detail renders, then the input
  shows the newly selected device's confirmed label rather than the previous draft.
- AC-03: Given the operator saves a label and the confirmed snapshot carries it, then the
  detail heading and list show the saved label; Escape while editing still keeps the detail
  open and preserves the draft (existing behavior preserved).

## Requirements and success

- FR-01: MUST sync the Operator label draft only when the selected identity key or its confirmed
  label value changes, not when an unrelated snapshot replaces the identity object; acceptance:
  AC-01..AC-03.
- NFR-01: No new dependency, contract, persistence, or browser storage; existing Save/pending
  and Escape behavior remain unchanged; acceptance: AC-03.
- SC-01: A browser regression that broadcasts an observation snapshot while a draft is present
  fails before the fix and passes after it.

## Entities and external interfaces

No external interface or data-shape change. The existing `observations` snapshot and
`saveObservationIdentity` message remain unchanged.

## Questions and assumptions

- Q1: Should labels save automatically while typing? Assumed no; the existing explicit Save
  control remains the confirmation point. Resolved for this fix.
