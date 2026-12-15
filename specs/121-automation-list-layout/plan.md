# Plan: Automation list responsive card layout

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-15
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/automations/AutomationList.vue`: rows use a wrapping flex
  with `.nh-auto-main` and `.nh-auto-side`; statuses and actions share the side; at
  `max-width: 640px` the right-aligned side becomes a bordered footer; `pointer: coarse`
  sets only the toggle height to `2.5rem`, making it nearly square.
- `frontend/src/components/ui/UiToggle.vue`: 2.9rem × 1.6rem switch with a 1.2rem
  knob; vertical centering relies on static-position behaviour, and there is no
  expanded touch hit area.
- `frontend/e2e/automations.spec.ts`: covers list, orphan, history and responsive
  flows; add a focused layout regression tagged `@responsive`.

Design:

1. Restructure `AutomationList.vue` as a two-column card: a `.nh-auto-body` column
   containing the existing `.nh-auto-main` link and a `.nh-auto-meta` row (unready,
   scheduled, run-history chip), beside a `.nh-auto-side` action cluster. The action
   cluster contains `.nh-auto-enable` (visible On/Off label + `UiToggle`) and
   `.nh-auto-actions` (Run + overflow `<details>`).
2. On `max-width: 640px`, stack the card into one column and turn the action cluster
   into a footer with a top divider; keep enable on the left and actions right-aligned
   via `margin-left: auto`. Remove the stale side basis override.
3. Fix `UiToggle.vue` centering with explicit `top: 50%` and translated transforms,
   and add a coarse-pointer pseudo-element hit area extending the 46×26 switch toward
   44px height without changing its visual box. Use `--nh-touch-h` for small buttons
   and the run chip in the card's coarse-pointer rule.
4. Add a responsive Playwright regression covering 390px and 1280px geometry: no
   horizontal overflow, toggle aspect ratio, visible On/Off label, actions inside the
   card and separated from content.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 121 scenarios/ACs and Q-01 before edits | PASS | PASS |
| NH-02 | CSS/template only; no execution, device or state changes | PASS | PASS |
| NH-03 | No data, secret, network or payload changes | N/A | N/A |
| NH-04 | Existing Vue components/tokens only; no new dependency/boundary | PASS | PASS |
| NH-05 | Responsive Playwright regression plus existing Jest/lint/build/e2e | PASS (plan) | PASS (local checks; maintainer review pending) |
| NH-06 | No persistence/destructive behavior changes; existing confirmations untouched | N/A | N/A |
| FE-01 | Presentation stays in components; shared UiToggle owns switch geometry | PASS | PASS |
| FE-02 | No contract/type changes | N/A | N/A |
| FE-03 | Requested/confirmed toggle behavior and run flow unchanged | PASS | PASS |
| FE-04 | Accessible names preserved, visible On/Off state, 44px coarse targets, mobile/desktop geometry verified | PASS (plan) | PASS (Playwright/axe local checks; maintainer review pending) |
| FE-05 | No persistence/log/secret changes | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/API, persistence or configuration changes. Existing selectors and
accessible names remain; `.nh-auto-body`, `.nh-auto-meta`, `.nh-auto-enable` and
`.nh-auto-actions` are internal presentation hooks. Rollback is the CSS/template
diff only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01,03 | `frontend/src/components/automations/AutomationList.vue` | Playwright `automations.spec.ts` responsive card layout test | PASS (desktop+mobile) |
| FR-02/AC-02 | `frontend/src/components/ui/UiToggle.vue` | Playwright toggle geometry assertion; mobile/desktop screenshot review | PASS |
| NFR-01 | both components | Responsive test at 320/390/1280 + layout overflow spec | PASS |
| NFR-02 | existing suites | Node 24 Jest 187 suites/1301 tests; lint 0 errors; type-check:e2e; build; automations/ActivityFeed/overview/layout/DeviceDashboard e2e | PASS |

## Debt, risks, exceptions

No known risks; the pseudo-element hit area is transparent and only active for
coarse pointers. Axe serious/critical route scan remains the existing guard.

## Completion

Acceptance evidence, changed docs and recorded check results are recorded in tasks
and the final response. No new exception or approval is claimed.
