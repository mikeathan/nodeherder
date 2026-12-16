# Spec: Device automation editor usability (sentence builder)

ID: 123 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-16
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The device automation editor (`/editor/:id`, `frontend/src/components/automations/editor/`)
is functionally complete but reads as a long technical form: every trigger is expanded,
a common device event repeats the same property in a separate condition, action types and
timing options are exposed up front, and settings/status/payload are spread across the
main column, side cards and save bar. The owner selected the sentence-builder design
(`docs/design/device-automation-editor-review.md`, concept A).

In scope (frontend-only, existing wire payload):

- Restructure `AutomationEditor.vue` into a full-width page header, a main column with a
  plain-language Rule summary and sentence-style WHEN / Only if / Then blocks, and one
  right-hand rail with Rule settings, Health and an `Advanced & payload` disclosure;
  sticky save bar with clear saved/unsaved state.
- Make the common device trigger event-first: choosing a trigger property on an empty
  trigger creates its matching expose condition automatically; the WHEN block edits that
  condition's property/operator/value once instead of repeating property and value as an
  extra condition row. Existing non-matching conditions stay in Only if and round-trip
  unchanged.
- Move Description, on/off and daily schedule into Rule settings; add plain-language
  explanations for on/off and scheduling, keep the accessible `Automation on` switch.
- Replace the Check card with an inline Health card: readiness/error/warning summary and
  last-run summary from the existing store getter. Keep the page-header History button
  (for stored automations) opening the existing run-history dialog, and keep truthful
  per-trigger `Run now` where existing manual-run eligibility allows it (sun triggers or
  triggers without expose conditions; no dry-run).
- Move Delete into Advanced & payload (existing confirmation retained) and keep the save
  bar to state, Discard and Save.
- Collapse uncommon set-values options (wait, send mode) behind a disclosure with a
  summary of current settings; improve action type and help wording without removing any
  action/condition/field.
- Make the layout and labels self-explanatory and responsive at 320, 390, 768 and
  1280 px, preserving keyboard/accessible names where practical.

Exclusions:

- Backend automation engine, storage, JSON recipe schema, WS/HTTP/MCP contracts, run
  history persistence, orphan/retarget semantics and MQTT/device behavior (no backend
  changes).
- Integration triggers/conditions and multi-device/standalone automation identity; those
  controls are not added in UI until the hub supports them.
- A dry-run/simulation mode; new dependencies/theme tokens; changing the automations
  list/card grid (specs 121–122) or creator layout.

## Scenarios and acceptance

### US-01 — A common device rule reads clearly and takes fewer steps (P1)

Independent verification: frontend domain Jest tests and Playwright `automations.spec.ts`.

- AC-01: Given a new automation, when the user chooses a property in the WHEN block, then
  a matching expose condition with that property and an empty value is created in the
  draft, the WHEN block shows property, operator and value controls for it, and the Only
  if list does not duplicate it; selecting a binary value offers On/Off (no command
  values) and the Rule summary sentence reflects the chosen values live.
- AC-02: Given an existing automation with a matching expose condition, when it is opened
  without edits, then no condition is added/reordered/rewritten; saving unchanged sends
  the same payload minus the existing zero-wait omission (`spec 007 AC-14`). Existing
  recipes without a matching condition show `changes` and keep all conditions in Only if.
- AC-03: Given a recipe with sun trigger, notification action, step/preset action or
  orphan status, when it opens in the redesigned editor, then all existing fields and
  flows (sun event/offset, notify fields, action switching, replacement source and move
  confirmation) remain available and persist as before.
- AC-04: Given an event condition is present, editing its operator/value updates that
  condition in place; removing a different condition, changing action targets/properties
  or switching action types keeps the existing typed-value reset behavior.

### US-02 — Settings and status are easy to find and understand (P1)

Independent verification: Playwright `automations.spec.ts` and manual wording review.

- AC-05: Given the editor, then Description, `Automation on` toggle and daily enable/
  disable fields sit together in Rule settings with explanatory copy; the save bar shows
  New automation / Unsaved changes / All changes saved with Discard and Save.
- AC-06: Given the editor, then the Health card reports validation readiness/inline
  errors and the last-run summary when the store has one (or a truthful no-runs/not-saved
  message); the page-header History button (for stored automations) opens the existing
  run-history dialog; `Run now` remains on triggers eligible under existing manual-run
  rules (sun triggers or triggers without expose conditions) and is not labelled as a
  dry-run/test.
- AC-07: Given Advanced & payload, then it shows the payload sent to the hub and a
  Delete automation action with the existing confirmation; deleting still navigates to
  the automations list.
- AC-08: Given a set-values action, then wait and send-mode fields are collapsed behind a
  disclosure whose summary describes their current state, and all values remain editable
  when opened; action type labels and inline help use plain language.

### US-03 — The editor stays usable on phones and with assistive tech (P1)

Independent verification: Playwright responsive geometry/axe checks and keyboard review.

- AC-09: Given 320, 390, 768 and 1280 px viewports, when the editor opens with a trigger
  and actions, then there is no horizontal overflow, the side rail stacks after the main
  column at narrow widths, controls wrap inside their blocks, and the save bar remains
  usable.
- AC-10: Given keyboard or screen-reader use, then controls keep accessible names/roles
  and visible focus, status/errors are not conveyed by colour alone (text + icon), and
  the automation toggle still exposes the name `Automation on`.

## Requirements and success

- FR-01: `AutomationEditor.vue` MUST render a full-width header (title, device context,
  readiness/new chip, History when stored), a main column with Rule summary plus trigger
  editor blocks, `Add trigger`, and a right rail with Rule settings, Health and Advanced
  & payload; acceptance: AC-05..07.
- FR-02: Add pure event-condition helpers in `domain/automation.ts` (matching condition
  lookup and device-property alignment) with companion Jest tests; TriggerCard MUST use
  them so property selection on an empty trigger creates the matching condition and
  WHEN edits it in place without mutating recipes on load; acceptance: AC-01..04.
- FR-03: Existing condition/action editors MUST retain all payload fields; set-values
  wait/send options MUST be collapsed by default with a descriptive summary; action type
  and help labels MUST be plain language; acceptance: AC-03, AC-04, AC-08.
- FR-04: Rule settings MUST contain Description, on/off explanation and daily schedule
  explanation; Health MUST use existing validation/run-summary state; the header History
  action (stored automations) MUST open `AutomationHistoryDialog`; Advanced MUST include
  raw payload and confirmed Delete; acceptance: AC-05..07.
- FR-05: Wording and layout MUST be self-explanatory: no unlabelled jargon for action
  types, no false dry-run claims, and helper text for scheduling/trigger conditions;
  acceptance: AC-05..08.
- FR-06: Layout MUST be responsive and accessible at the specified widths with keyboard
  operation, visible focus, labelled controls and preserved shared controls/tokens;
  acceptance: AC-09, AC-10.
- NFR-01: No backend/HTTP/WS/MQTT/MCP/storage/configuration changes; no new dependency,
  theme token or payload conversion on load; unchanged save stays payload-equivalent
  apart from existing zero-wait omission; acceptance: AC-02, AC-03.
- NFR-02: Frontend build/lint/type-check:e2e and Jest suites pass; updated Playwright
  automation flows pass on desktop and mobile; acceptance: AC-01..10.

## Entities and external interfaces

`Automation`, `AutomationTrigger`, `AutomationCondition`, `AutomationAction`, validation
paths and the WS `saveAutomation`/`deleteAutomation`/history payloads are unchanged.
Store getters `automations/runSummary` and `automations/history` already exist; the editor
uses them read-only. The design reference is
[`device-automation-editor-review.md`](../../docs/design/device-automation-editor-review.md)
(concept A mock: `docs/design/mocks/device-automation-editor.html`).

## Questions and assumptions

- Q-01 (resolved 2026-12-16, owner): Implement concept A (sentence builder) with
  self-explanatory layout/design/wording; frontend-only, backend frozen.
- Q-02 (resolved): Integration/another-device source controls are omitted from the
  production UI until hub support exists; no planned/dead controls ship.
- Q-03 (resolved): `Run now` keeps its existing real-execution meaning; no dry-run in
  this phase.
- Assumption: Existing recipes with non-matching conditions are valid legacy recipes;
  the UI shows `changes` rather than adding a condition on open. Auto-adding applies only
  when the user selects a property on a trigger with no conditions.
