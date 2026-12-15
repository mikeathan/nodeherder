# Spec: Automation list responsive card layout

ID: 121 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-15
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The automations list row mixes status chips and actions in one right-aligned side
cluster, leaves a large empty action bar on mobile, and renders an unlabelled toggle
whose coarse-pointer override stretches its height without adjusting its width or
knob. The result reads as broken on phones and visually unbalanced on desktop.

In scope:

- Reorganize each automation row into a content column (identity, description,
  summary, status/history metadata) and a stable action cluster.
- Fix shared toggle geometry and provide a usable touch hit area without distorting
  the visual switch.
- Give the enable switch a visible On/Off state label while preserving the existing
  control name.

Out of scope:

- Automation execution, enable/run payloads, run-history semantics, exports and
  backend/API/WS contracts.
- Redesigning the automation editor or creator.

## Scenarios and acceptance

### US-01 — Automation cards are readable and controlled at any width (P1)

Independent verification: Playwright automations spec at mobile and desktop widths.

- AC-01: Given a phone-width viewport (390×844), when the automations list loads,
  then each card stacks content above actions, metadata chips sit with the card
  content, actions fit within the card with no overlap or horizontal overflow, and
  the enable state is visibly labelled On or Off.
- AC-02: Given any supported viewport, when a card is rendered, then the toggle keeps
  its compact pill proportions (not stretched taller) while its coarse-pointer hit
  area remains usable.
- AC-03: Given desktop width (1280×800), then the content/meta column and action
  cluster are aligned on opposite sides of the card with controls right-aligned and
  inside the card bounds.

## Requirements and success

- FR-01: `AutomationList.vue` keeps status chips and the run-history button in a
  metadata row under the summary, and groups the enable switch with a visible
  On/Off label plus Run and overflow actions. Acceptance: AC-01, AC-03.
- FR-02: `UiToggle.vue` centers its knob at all sizes; automation rows do not
  override toggle height/width; coarse-pointer toggles expose an expanded hit area
  while preserving the visual track. Acceptance: AC-02.
- NFR-01: No horizontal overflow at 320, 390 and 1280 px; primary touch controls
  provide at least a 44×44 px target on coarse pointers; existing accessible names
  remain unchanged. Acceptance: AC-01..03.
- NFR-02: No contract, state, execution or payload changes. Acceptance: existing
  Jest/Playwright suites unchanged behavior.

## Entities and external interfaces

`Automation`, run summaries and history dialog contracts are unchanged. The row
keeps `.nh-auto`, `.nh-auto-name`, Run button, switch, overflow summary and history
buttons for existing consumers/tests.

## Questions and assumptions

- Q-01 (resolved): Keep metadata (Scheduled, failure/last-run, unready status) as
  compact chips in the content column; actions stay in the right cluster/footer.
- Assumption: Existing shared chips/buttons/tokens remain the visual primitives; no
  new dependency or styling library is needed.
