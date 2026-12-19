# Spec: Spatial firmware drafts survive live device updates

ID: 130 | Status: Draft — implemented locally; checks recorded; review pending | Owner: agent draft for maintainer review | Updated: 2026-12-19
Constitution: 1.0.0 (Proposed) | Components: frontend

Follows: [040](../040-spatial-presence-engine/spec.md), [129](../129-wireless-label-draft-stability/spec.md).

## Problem, scope, exclusions

### Problem

Spatial → Firmware settings keeps per-role numeric/switch drafts, but its immediate watcher reads a
getter that builds a fresh nested array from every mapped setting and live reading with `deep: true`.
Any live `deviceUpdated` replaces the device object, recomputes that array, and reruns the watcher,
which overwrites every mapped field with the currently reported value while the operator is editing.
The same fresh-array watch-source pattern exists in the spatial zone off-delay input and the binary
history focus reset.

### Scope and exclusions

In scope: prevent unrelated live device updates from resetting spatial firmware draft inputs; still
seed inputs when a mapping or mapped reported value actually changes; replace comparable fresh-array
watch sources in `SpatialFirmwarePanel`, `SpatialZoneDevice`, and `StateHistory` with value-compared
sources. Exclusions: no command/acknowledgement change, new settings persistence, spatial math,
history query behavior, or visual changes.

## Scenarios and acceptance

### US-01 — Edit firmware settings while telemetry updates (P1)

Independent verification: Playwright `frontend/e2e/devices.spec.ts`.

- AC-01: Given a mapped numeric firmware setting, when the operator enters a value and an unrelated
  device update arrives (including one that replaces the device object), then the draft value stays
  in the input instead of reverting to the reported reading.
- AC-02: Given a mapped firmware entity whose reported value or mapping changes, then the input seeds
  from the new reading/mapping; default firmware command planning and Apply behavior remain unchanged.
- AC-03: Given an open zone off-delay input or binary history chart, unrelated live updates or object
  replacements do not trigger resets; an actual off-delay reading or history series identity change
  still updates the dependent control/focus.

## Requirements and success

- FR-01: Firmware setting watchers MUST compare the mapped role/entity/reading values, not a fresh
  array/object reference, so unrelated device updates do not overwrite drafts; acceptance: AC-01/02.
- FR-02: Other newly audited array-returning watch sources MUST use individual getter sources so Vue
  compares each scalar value; acceptance: AC-03.
- NFR-01: No new dependency, transport contract, persistence, or browser storage; existing explicit
  Apply and command confirmation behavior stays unchanged; acceptance: AC-02.
- SC-01: A browser regression that sends an unrelated `deviceUpdated` while a firmware draft is
  present fails before the fix and passes after it.

## Entities and external interfaces

No external interface or data-shape change. Existing device state, `deviceUpdated` payloads, and
`deviceSetValue` command messages are unchanged.

## Questions and assumptions

- Q1: Should live reports overwrite an operator's unsaved firmware draft for the same entity? Assumed
  no while editing; seeding occurs only when the mapped entity or its reported value changes. Resolved
  for this fix.
