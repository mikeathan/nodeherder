# Plan: Automation list compact card grid

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-15
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/automations/AutomationList.vue`: renders one full-width
  row per automation; left `.nh-auto-body` contains icon, name, description and
  `describeTrigger` sentence plus chips; right `.nh-auto-side` contains toggle and
  actions. Search appears only above four automations. The page has no bounded
  content column, unlike Settings (`56rem` body), Home attention (`62rem`) and
  Device configuration (`62rem`).
- `frontend/src/domain/automation.ts`: `describeTrigger` builds the full sentence
  used by the editor; `describeAction`/`describeCondition` already own value and
  target formatting. No structured `WHEN`/`THEN` helper exists for the list.
- `frontend/e2e/automations.spec.ts`: covers list, responsive card geometry,
  run-history, failure indicator and orphan flows; currently asserts the old row
  body/side geometry.
- `frontend/tools/server/routes.mjs` + `e2e/support/fixtures.ts`: Node mock fixture
  and automatic cleanup fixtures used by UI layout checks. A synthetic-many seed
  endpoint and cleanup fixture can verify the >4 search/grid path without touching
  production contracts.

Selected design (option D):

1. Add `describeTriggerParts(automation, trigger, lookup)` in
   `domain/automation.ts` returning `{ when, then }`:
   - no trigger: `when: 'No triggers yet'`, `then: ''`;
   - sun trigger: `the sun sets` (plus existing offset phrase) and conditions if
     present; device trigger: `lower(name) changes`, shortened to the condition
     text when a single expose condition targets the same property (e.g.
     `contact = Open`);
   - actions use compact target/action text (trigger action values, step formula,
     preset cycling, notify as request), joined with `, then `;
   - keep `describeTrigger` untouched for editor/trigger cards.
2. In `AutomationList.vue`, keep `UiPageHeader` full width and wrap search/content in
   `.nh-auto-content { max-width: 72rem; }` (left-aligned; no auto margins).
   Card markup: header (icon + name link + `.nh-auto-enable` visible state/toggle),
   `.nh-auto-flow` with `WHEN` and `THEN` rows, optional issue text, then
   `.nh-auto-side` footer with `.nh-auto-meta` (unready chip, scheduled/run-history/
   more-trigger metadata) and `.nh-auto-actions` (Run/overflow). Keep existing
   accessible names, aria labels, history dialog and confirmation flows.
3. Grid CSS: `.nh-auto-list` is a two-column grid; `.is-many` (total automations
   > 4) uses `repeat(auto-fill, minmax(min(100%, 20rem), 1fr))`; content column
   `max-width: 72rem`; description no longer rendered; flow values wrap; footer
   pinned with `margin-top: auto`; narrow viewport collapses to one column.
   Search toolbar shows search + live count (`N automations · sorted A–Z` or
   `N of M shown`) only when total > 4; keep description in filter predicate.
4. Preserve spec 121 responsive requirements: toggle stays compact, coarse-pointer
   Run/overflow target min 44px, `.nh-auto-enable` min-height touch target, no
   overflow at 320/390/1280; add coverage for 768 and many-card layout.
5. Update Playwright automations spec and mock fixture seeding for >4 cards; add
   Jest tests for `describeTriggerParts` covering conditions, actions, sun,
   notify, step/preset and empty states.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 122 scenarios/ACs and resolved Q-01..03 recorded before edits | PASS (plan) | PASS |
| NH-02 | Presentation-only; no execution/device/state/command changes | PASS | PASS |
| NH-03 | No data, secrets, network or payload changes; synthetic mock fixture only | N/A | N/A |
| NH-04 | Existing Vue/shared components/tokens; one new pure domain helper; no dependency | PASS | PASS |
| NH-05 | Jest helper tests, Playwright responsive/many/layout checks, lint/build | PASS (plan) | PASS (local checks below; maintainer review pending) |
| NH-06 | No persistence/destructive behavior; confirmations/history unchanged | N/A | N/A |
| FE-01 | Presentation in component; pure formatting in domain; existing state/composables | PASS | PASS |
| FE-02 | No contract/type changes | N/A | N/A |
| FE-03 | Toggle/run/history semantics and pending states unchanged | PASS | PASS |
| FE-04 | Accessible names/roles, visible On/Off, keyboard focus, coarse 44px targets, responsive geometry, axe check | PASS (plan) | PASS (Playwright geometry/axe local checks; maintainer review pending) |
| FE-05 | No persistence/log/secret changes; synthetic fixture data | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP/API, persistence or configuration changes. Existing selectors
and accessible names remain where practical; `.nh-auto-flow`, `.nh-auto-flow-row`,
`.nh-auto-toolbar`/`.nh-auto-count` are internal presentation hooks. The only
test-support change is a synthetic automation seed/cleanup route in the Node mock
server used by browser layout tests. Rollback is the frontend component/domain/test
diff only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01 | `AutomationList.vue` | Playwright `automations.spec.ts` grid/alignment geometry (1600px, 72rem cap, 3 columns, title alignment) | PASS |
| FR-02/AC-02,AC-07 | `AutomationList.vue` | Playwright card content/unready/history/failure assertions + description absence | PASS |
| FR-03/AC-02,AC-03 | `domain/automation.ts`, `__tests__/domain/automation.test.ts` | Jest `describeTriggerParts` tests; responsive wrap check | PASS (domain 30 tests; full Jest 187 suites/1306 tests) |
| FR-04/AC-04,AC-05 | `AutomationList.vue`, mock seed fixture, e2e spec | Playwright many seed/search/filter/empty/count and stable-width checks | PASS (12 seeded + 2 fixture cards) |
| FR-05/AC-06,AC-08 | `AutomationList.vue` | Playwright 320/390/768/1280 geometry + coarse targets + axe/layout | PASS (automations + layout specs, desktop + mobile) |
| NFR-01/02,SC-01 | affected frontend paths | `npm test -- --runInBand`, lint, build, type-check:e2e, Node mock route tests, targeted Playwright | PASS (automations 18, layout/axe 6; Node 24; see tasks T007) |

## Debt, risks, exceptions

- Risk: compact `THEN` text must not lose action meaning for step/preset/notify
  targets. Mitigation: reuse existing action/condition formatters, add unit coverage
  and keep `describeTrigger` unchanged for the editor.
- Risk: `.nh-auto-meta`/`.nh-auto-side` tests from spec 121 expect old geometry;
  update responsive assertions to the card header/flow/footer geometry and verify
  the new layout at phone/tablet/desktop widths.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Acceptance evidence, changed docs and actual check results are recorded in tasks
and the final response after implementation.
