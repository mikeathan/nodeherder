# Plan: Automation view switcher (Cards, List, Compact)

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/automations/AutomationList.vue`: owns search, filtering,
  row mapping, card rendering and history modal. Cards are the only presentation.
- `frontend/src/domain/automation.ts`: provides `describeTriggerParts` for the
  compact WHEN/THEN text already used by cards.
- `frontend/src/components/home/DevicesLens.vue`: precedent for URL-backed layout
  switching (`?layout=table`) and an accessible `role="group"` toggle.
- `frontend/src/components/ui/icons.ts`: semantic MDI registry.
- `frontend/e2e/automations.spec.ts`: existing card/list/search/orphan/history flow
  and mock many-automation fixture (`seedMockAutomations`).

Design:

1. Add `domain/automation-view.ts` with `AUTOMATION_VIEWS`, `AutomationView`,
   `DEFAULT_AUTOMATION_VIEW`, `isAutomationView`, `automationViewFromQuery` and
   `automationViewQuery` helpers. Invalid or missing values resolve to `cards`;
   building the next query drops `view` for `cards` and preserves all other keys.
2. Add shared presentation pieces under `components/automations/`:
   `AutomationViewSwitch.vue` (segmented Cards/List/Compact buttons with icons and
   state), `automation-row.ts` (typed row view-model), `AutomationMeta.vue`,
   `AutomationControls.vue`, and view item components `AutomationCardItem.vue`,
   `AutomationListItem.vue`, `AutomationCompactItem.vue`. `AutomationList.vue`
   keeps data ownership, row mapping, search, CRUD/run handlers and history modal.
3. Cards move the existing markup/styles into `AutomationCardItem.vue` without
   changing class hooks or content. List view is a flow lane: accent rail, identity,
   two step cards (`WHEN`, then arrow, `THEN`) and controls. Compact view is one
   surface shell of dense rows with icon/name, inline flow and controls; rows wrap
   at narrow widths.
4. `AutomationList.vue` reads `view` from `route.query`, renders the switcher in
   the toolbar for every non-empty inventory, swaps via `router.replace` and keys
   the view container for a reduced-motion-aware transition. Toolbar holds search
   only above four automations as before.
5. Extend `e2e/automations.spec.ts` with URL/default/invalid, switching, action
   preservation, responsive geometry/overflow and control-name checks in List and
   Compact views. Extend icon registry with `cards`, `compact`, `arrowRight`.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 132 scenarios and acceptance recorded before edits | PASS | PASS |
| NH-02 | Presentation only; no execution, device, availability or command changes | PASS | PASS |
| NH-03 | No new endpoints, secrets or household persistence; view query is non-sensitive | PASS | PASS |
| NH-04 | Pure URL helper; existing Vue/component/token boundaries; no new dependency | PASS | PASS |
| NH-05 | Domain Jest tests, Playwright view/responsive checks, lint, build, type-check | PASS (plan) | PASS (local checks below) |
| NH-06 | No persistence or destructive-behavior change; existing confirmations intact | PASS | PASS |
| FE-01 | List owns data/handlers; items present; view state derived from route query | PASS | PASS |
| FE-02 | No contract or type payload changes | N/A | N/A |
| FE-03 | Requested/confirmed toggle, run and history behavior unchanged across views | PASS | PASS |
| FE-04 | Grouped pressed buttons, labels, focus, visible On/Off, touch targets, responsive geometry | PASS (plan) | PASS (Playwright geometry/axe) |
| FE-05 | Only the non-sensitive `view` key enters the URL; no browser storage or logs | PASS | PASS |

## Contracts, data, rollout

No HTTP/WS/MQTT/API, persistence or configuration changes. The URL query `view`
is an optional presentation key; unknown values fall back to Cards. Existing card
selectors and accessible names stay intact so current browser tests remain valid.
Rollback is the frontend source/test/spec diff only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-02,03,05 | `frontend/src/domain/automation-view.ts`, `src/__tests__/domain/automation-view.test.ts` | Jest helper tests for default/invalid/other keys/round-trip | PASS (5 tests) |
| FR-02/AC-01..05 | `AutomationList.vue`, `AutomationViewSwitch.vue`, `e2e/automations.spec.ts` | Playwright default/switch/reload/direct-URL/search-preservation checks | PASS (26 automations browser tests, desktop + mobile) |
| FR-03/AC-06 | `AutomationCardItem.vue`, existing automation e2e | Existing card grid/layout assertions | PASS |
| FR-04/AC-07..12 | `AutomationListItem.vue`, `AutomationCompactItem.vue`, shared meta/enable/actions, e2e | Playwright list/compact content, unready, wrapping and control-name checks | PASS |
| FR-05/AC-13,14 | all view components + e2e | 320/390/768/1280 overflow, 44 px coarse targets, keyboard focus/reduced-motion review | PASS |
| FR-06/AC-15,16 | `AutomationActions.vue`, `AutomationCompactItem.vue`, `AutomationListItem.vue`, e2e | Playwright column-edge spread at 1280 px and 360/390 px mobile stacking/overflow review | PASS |
| NFR-01/02,SC-01 | affected frontend paths | Jest 194/1379, lint, type-check:e2e, build, Playwright automations + layout/axe 32/32 | PASS |

## Debt, risks, exceptions

- Risk: three templates could duplicate controls or diverge in accessible naming.
  Mitigation: shared `AutomationMeta.vue`, `AutomationEnable.vue` and
  `AutomationActions.vue`, plus e2e checks for each view.
- Risk: URL query update races with rapid switching. Mitigation: derive view from
  route query directly and use `router.replace`; verify with Playwright.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Spec, plan, tasks and spec index were updated with implementation and actual
local check results. Maintainer review remains pending.
