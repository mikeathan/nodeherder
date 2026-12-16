# Plan: Device automation editor usability (sentence builder)

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-16
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/automations/editor/AutomationEditor.vue` renders a two-column
  page header/main/sidebar layout with Details, TriggerCards, Check/Schedule/Payload and a
  sticky save bar. The header sits inside the main column.
- `TriggerCard.vue` renders WHEN/IF/THEN blocks; the device trigger shows a fixed source
  chip + property select and conditions are added separately. `ConditionRow.vue` owns
  expose/time condition controls; `ActionCard.vue` selects a strategy from `actions/`.
- `SetValuesAction.vue` always shows wait and send-mode controls; `NotifyAction.vue`,
  `StepAction.vue`, `PresetAction.vue` own their fields.
- `domain/automation.ts` owns description, validation and trigger/condition/action
  helpers; `ScheduleCard.vue` owns enabled toggle and daily enable/disable times.
- `AutomationHistoryDialog.vue` is the existing run-history dialog; `AutomationList.vue`
  opens it via `historyFor`. Store getter `automations/runSummary(id)` returns the
  bounded inventory run summary; `formatAutomationRunTime` formats timestamps.
- `frontend/e2e/automations.spec.ts` and `e2e/support/ui.ts` cover editor creation,
  sun/notify, unchanged round-trip, orphan retarget, run history and list checks.

Smallest suitable design (concept A, frontend-only):

1. **Pure helpers** in `domain/automation.ts`:
   - `matchingEventCondition(trigger)` returns the first expose condition whose name
     equals the trigger name (empty name never matches), with its array index, or
     undefined. Read-only for display; does not mutate.
   - `setDeviceTriggerProperty(trigger, property)` updates the trigger name and, if a
     matching event condition existed, renames/resets that condition to the new property
     (`equality:'='`, `value:null`); otherwise when the trigger has no conditions at all
     and the property is non-empty, appends a new expose condition for the property.
     With other non-matching conditions present, only the trigger name changes so legacy
     recipes keep their conditions and show `changes`.
   - Exported functions include JSDoc; companion tests in
     `src/__tests__/domain/automation.test.ts` cover matching/reset/append/no-op cases.
2. **Editor structure** (`AutomationEditor.vue`):
   - Full-width `UiPageHeader`: title, subtitle `Device automation for [device link]` /
     new wording, status chip (Device missing / Needs attention / Not saved yet / Ready)
     and History button when stored. Keep source-missing card and retarget flow above
     the editor grid.
   - Main column: `Rule summary` card (one numbered `describeTrigger` sentence per
     trigger, class `.nh-sentence`, empty helper) + TriggerCards + `Add trigger`
     button.
   - Right rail: new `RuleSettingsCard.vue` (replaces `ScheduleCard.vue`) with on/off row
     (`Automation on` toggle + explanation), daily schedule rows/add buttons + timezone/
     reset-on-change explanation, and Description textarea; Health `UiCard` (validation
     status, error list when save attempted, last-run summary, hint that Run now where
     eligible executes actions); `Advanced & payload` details (payload JSON, Delete
     automation with existing confirmation). Header History action opens the dialog.
   - Sticky save bar: state text (`New automation · not saved yet` / `Unsaved changes` /
     `All changes saved`), Discard, Save. Delete moves to Advanced.
   - History dialog state mirrors `AutomationList.vue` (`historyFor` ref +
     `AutomationHistoryDialog`), opens for stored automation.
3. **TriggerCard**:
   - Header: collapse toggle, Trigger N, Run now when runnable, move/delete tools.
   - WHEN block: `UiSegmented` kind choice with `This device changes` / `Sun or twilight`
     (label `What starts this trigger`). Device mode shows source chip + property select
     (`Property that starts this trigger`) + when event condition exists, operator select
     from comparison labels, value input (`Trigger value`) bound to the matching
     condition, plus help explaining the hub checks it; otherwise a `changes` note with a
     clear legacy hint. Sun mode keeps event select and offset input/labels, with clearer
     help. Errors for trigger name and event condition value render inline.
   - Only if block: render condition entries excluding the event condition position, keep
     ConditionRow labels/roles (`Property`, `Comparison`, `Compare with`) and move/remove
     by mapping display indexes to actual condition slots without moving the event
     condition; add buttons `Add value condition` / `Add time window`; empty-state notes
     explain no extra checks (event present) or needing a condition for automatic runs
     (legacy device trigger).
   - Then block: ActionCards + `Add action`.
4. **Condition/Action editors**:
   - `ConditionRow.vue`: keep controls/labels; restyle as compact pill-like card with
     clear `Time window`/`Device value` kind label and friendlier comparison option
     labels in `options.ts` (`is`, `is below`, `is at most`, `is above`, `is at least`).
   - `ActionCard.vue`: plain labels (`Set values`, `Change a number`, `Cycle through
     presets`, `Send notification`), keep `Action N type`/`Action N device` labels,
     place selector/body in a clearer sentence layout.
   - `SetValuesAction.vue`: move wait input/unit and send-mode segmented control into a
     `<details>` disclosure with summary describing current wait/send state; keep field
     labels/accessible names. `StepAction`/`PresetAction`/`NotifyAction`: improve helper
     text only, preserve fields.
   - Shared editor CSS in `AutomationEditor.vue`: concept-A card/step/pill styles, rail,
     save bar, responsive breakpoints, no horizontal overflow, preserved tokens.
5. **Tests/docs**: update companion domain Jest tests; update Playwright `ui.ts` helpers
   and `automations.spec.ts` flows for the new labels/roles, add editor responsive/a11y
   assertions, verify unchanged payload/sun/notify/orphan flows; update spec/plan/tasks
   and `specs/README.md` entry.

Alternatives considered: B (flow blocks + palette) and C (outline + search) were rejected
by the owner in favour of A for the default editor; backend identity/refactor options
were deferred because they add risk without UX payoff for this phase.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 123 scenarios/ACs and resolved Q-01..03 recorded before edits | PASS (spec) | PASS (implementation evidence recorded in tasks) |
| NH-02 | Presentation/UI only; no device/event/command semantics changes; Run now wording truthful | PASS (plan) | PASS (no engine/command changes; editor uses existing APIs) |
| NH-03 | No payload/network/secret changes; existing synthetic fixtures only | N/A | N/A |
| NH-04 | Existing Vue/shared components/tokens; pure domain helpers; no dependency/contract changes | PASS | PASS (only frontend components/domain/tests/docs changed) |
| NH-05 | Companion domain Jest tests; updated Playwright desktop/mobile flows; lint/build/type-check | PASS (plan) | PASS (full Jest 1314; lint 0 errors/116 pre-existing warnings; build/type-check pass; Playwright desktop 16 + mobile 8 pass) |
| NH-06 | No persistence changes; Delete keeps confirmation/navigation; history reads existing store | PASS | PASS (confirm dialog verified; no storage changes) |
| FE-01 | Presentation in components; pure logic in domain; existing Vuex getters/composables | PASS | PASS (pure helpers in domain; runSummary via useAutomations; no direct new state) |
| FE-02 | No API/WS handler/schema changes; ingress unchanged | N/A | N/A (no contract/type changes) |
| FE-03 | Toggle/save/run/history behavior and error/offline states unchanged; truthful run wording | PASS | PASS (Run now/History reuse existing endpoints/store; wording says actions execute) |
| FE-04 | Accessible labels/roles, keyboard/focus, text+icon states, responsive 320/390/768/1280, shared controls | PASS (plan) | PASS (Playwright 320/390/768/1280 no overflow; axe route scan; labels/roles preserved) |
| FE-05 | No browser persistence/log/secret changes; synthetic fixtures only | N/A | N/A (no persistence/secret code touched) |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP/API, persistence or configuration changes. Recipe JSON remains the
source; event-condition creation happens only on explicit user edits and unchanged save
remains payload-equivalent (existing zero-wait omission preserved). Internal CSS class
hooks move to the new layout; existing Playwright page-object selectors are updated for
changed labels. Rollback is the frontend component/domain/test/doc diff only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-05..07 | `AutomationEditor.vue`, `RuleSettingsCard.vue`, `AutomationHistoryDialog.vue` | Playwright editor settings/health/history/delete flows; manual wording review | PASS — editor groups settings/health/advanced; History dialog opens; Delete confirmation shown; wording reviewed in screenshots |
| FR-02/AC-01..04 | `domain/automation.ts`, `TriggerCard.vue`, `ConditionRow.vue` | Jest `automation.test.ts`; Playwright event-first/round-trip/sun/notify/orphan flows | PASS — 38 domain tests (incl. event helpers, duplicate-property rename and folding); automation Playwright desktop+mobile flows pass; unchanged payload deep-equal passes |
| FR-03/AC-03,AC-08 | `ActionCard.vue`, `actions/*.vue`, `options.ts` | Playwright action editing/disclosure flows; review | PASS — actions keep fields/typed reset; wait/send details disclosure verified; plain labels |
| FR-04/AC-05..07 | `AutomationEditor.vue`, `RuleSettingsCard.vue` | Playwright editor flows; History dialog open/close; Delete confirmation | PASS — settings/schedule/description, health/run summary, payload+confirmed delete exercised in browser |
| FR-05/FR-06/AC-09,AC-10 | editor components/styles, `e2e/support/ui.ts`, `e2e/automations.spec.ts` | Playwright 320/390/768/1280 geometry + axe/layout run; keyboard/manual check | PASS — editor width loop no overflow; layout.spec route overflow + axe scan pass; labels/roles inspected |
| NFR-01/NFR-02/SC-01 | affected frontend paths | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, targeted Playwright desktop + mobile `automations.spec.ts` | PASS — Jest 187 suites/1314 tests; lint 0 errors/116 pre-existing warnings; build + type-check:e2e pass; Playwright desktop automations+layout 16 passed, mobile automations 8 passed; backend untouched |

## Debt, risks, exceptions

- Risk: auto-creating the matching condition on property selection could surprise legacy
  recipes or duplicate conditions. Mitigation: helper only appends when the trigger has
  no conditions and no matching condition exists; existing recipes are never mutated on
  load; tests cover matching/non-matching/empty cases and unchanged round-trip.
- Risk: reordering/removing conditions when the event condition is visually folded into
  WHEN could move the wrong index. Mitigation: map display entries to actual condition
  indexes while keeping the event condition in place; verify with tests/e2e and review.
- Risk: collapsed set-values wait/send options could hide a stored non-default value.
  Mitigation: disclosure summary names active wait/send settings; fields stay editable
  and payload fields remain unchanged.
- Risk: moving Delete out of the save bar changes affordance; mitigation: keep
  destructive action in Advanced with existing confirmation and navigation behavior;
  verify via e2e/manual.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Implemented frontend changes, updated tests/mocks/docs and recorded actual check results
in `tasks.md`; maintainer review pending.
