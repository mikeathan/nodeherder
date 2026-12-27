# Plan: Integrations list/card views and reusable inventory entries

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-27
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/integrations/connections/ConnectionsPage.vue` owns search,
  status/type filters, view toolbar, edit/hidden controls and the layout rail.
- `frontend/src/components/integrations/connections/ConnectionBoard.vue` groups
  entries by type and renders an `h2` group heading before each group.
- `frontend/src/components/integrations/entries/IntegrationEntry.vue` renders one
  row and includes all status/schedule/action/refresh presentation.
- `frontend/src/components/integrations/connections.css` provides shared
  `.connection-grid` and integration page styles.
- `frontend/src/components/ui/UiSegmented.vue` is the existing segmented control;
  `UiChip`, `UiButton`, `UiIcon` and `--nh-*` tokens are the shared primitives.

Design:

1. Domain helpers in `domain/integrations/connection-board.ts`:
   - `connectionProviderName(instance, catalog)` resolves catalog provider name.
   - `connectionIdentity(instance, typeTitle, providerName)` returns the primary
     title, one non-duplicate type label and optional distinct provider label.
   - `IntegrationBoardGroup` + `groupBoardInstances(entries, instances, catalog)`
     sort groups by existing type rank/title and preserve entry order inside a type;
     callers flatten groups to remove heading rows.
2. View preference: `domain/integrations/integration-view.ts` defines
   `IntegrationView = 'list' | 'card'`, default `list`, guard and stored-value
   parser; `composables/integrations/useIntegrationView.ts` owns one shared ref
   backed by `safeStorage` (key `nodeherder_integrations_view`; List removes key).
3. Shared entry pieces: `composables/integrations/useIntegrationEntry.ts` owns
   the computed widget/result, status presentation, schedule, continuous flag,
   identity, subtitle parts, link target, open label and refresh label. Under
   `components/integrations/entries/`: `IntegrationStatusPill.vue` owns the shared
   status pill, `IntegrationEntryActions.vue` owns edit move/hide and
   refresh/settings actions, `IntegrationEntryResult.vue` owns the current-result
   and schedule block, and `IntegrationTypeChip.vue` owns the type chip.
   `IntegrationEntry.vue` renders the flat list row using these pieces (keeping
   existing row CSS hooks); `IntegrationCard.vue` uses the same pieces for cards.
4. Shared primitive: extend `UiSegmented` options with optional `icon?: IconName`,
   render `UiIcon` before the label and keep existing text-only callers unchanged.
5. `ConnectionBoard.vue` accepts `view: IntegrationView`; renders the existing table
   shell with flat rows for List, or a token-styled responsive card grid of
   `IntegrationCard` for Card. Both get `first`/`last` per type group for edit arrows.
6. `ConnectionsPage.vue` uses `useIntegrationView` and adds a `UiSegmented`
   List/Card control in desktop and mobile toolbar metadata. Search/filter counts,
   empty states, layout editing and hidden panel stay unchanged. Type chip visibility
   follows `!typeFilter` as before.
7. Tests: Jest for domain identity/order/view preference and composable persistence;
   Playwright updates for old link names and group-heading assertions plus a new
   view-switch/multiple-weather test and responsive card/list checks.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 151 written before production edits | PASS (planned) | PASS — spec/plan/tasks recorded |
| NH-02 | Presentation-only; no device/event/command semantics change | PASS (planned) | PASS — no backend/device/contract files touched |
| NH-03 | Only view name in safeStorage; no household data/secrets | PASS (planned) | PASS — storage test asserts only `nodeherder_integrations_view`; existing household-persistence browser guard passes |
| NH-04 | Existing Vue/component/token boundaries; no new contracts/dependencies | PASS (planned) | PASS — existing components/tokens/UiSegmented extended, no dependencies added |
| NH-05 | Domain/composable Jest + Playwright + lint/build/type-check | PASS (planned) | PASS — see traceability; full Jest has 5 pre-existing env failures unrelated to touched paths |
| NH-06 | Existing refresh/layout/restore behavior preserved; storage fallback safe | PASS (planned) | PASS — ConnectionsPage browser suite 45/45 passes including edit/hide/restore/conflict |
| FE-01 | Page owns state/filters; shared composable owns view-model; components present | PASS (planned) | PASS — `useIntegrationView` owns shared ref; `useIntegrationEntry` maps presentation; components emit actions |
| FE-02 | No API/type payload changes | N/A | N/A — no contracts/API touched |
| FE-03 | Requested/confirmed actions unchanged across views | PASS (planned) | PASS — shared `IntegrationEntryActions` and same refresh/settings/edit handlers in both views |
| FE-04 | Grouped pressed view switch, labels, focus, mobile targets, no color-only status | PASS (planned) | PASS — UiSegmented group/aria-pressed/focus CSS; status pill has icon+text; mobile target check at 390/320 |
| FE-05 | Presentation-only local preference via safeStorage; helper renders no raw HTML | PASS (planned) | PASS — only `list`/`card` preference stored; unknown values fall back; no raw HTML |

## Contracts, data, rollout

No HTTP/WS/MQTT/API, persistence schema, provider config or dependency changes.
The only browser-stored value is the non-sensitive view preference; unknown values
fall back to List and clearing the preference removes the key. Rollback is the
frontend source/test/spec diff only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01–04 | `domain/integrations/connection-board.ts`, `ConnectionBoard.vue`, `IntegrationEntry.vue`, `IntegrationCard.vue` | Jest identity/group tests; Playwright flat list + two weather instances (desktop+mobile) | PASS — new domain tests plus browser test |
| FR-02/AC-05–08 | `integration-view.ts`, `useIntegrationView.ts`, `ConnectionsPage.vue`, `ConnectionBoard.vue` | Jest view persistence; Playwright default/switch/reload/edit-state/actions | PASS — new Jest files pass (12 cases) and connection-board adds 2 cases; browser test both projects |
| FR-03/AC-09–10 | `useIntegrationEntry.ts`, `IntegrationStatusPill.vue`, `IntegrationEntryActions.vue`, `IntegrationEntryResult.vue`, `IntegrationTypeChip.vue`, `UiSegmented.vue` | code review, ESLint, Vue TS build | PASS — lint 0 errors; `npm run build` passed |
| FR-04/AC-11–12 | entry/card/page styles, e2e | Playwright 1280/736/390/320 overflow, 390 target height, keyboard/aria via UiSegmented | PASS — new browser checks; ConnectionsPage 45/45 desktop+mobile |
| NFR-01/SC-01 | all touched paths | `npx jest` affected tests, `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, Playwright ConnectionsPage + home desktop | PASS for touched checks; full Jest: 204 suites/1510 tests pass, 6 suites/5 tests fail on pre-existing environment-sensitive date-format/File/crypto assertions unrelated to this diff |

Commands/results (2026-12-27):

- `npx jest src/__tests__/domain/integrations/integration-view.test.ts src/__tests__/composables/integrations/useIntegrationView.test.ts src/__tests__/domain/integrations/connection-board.test.ts --runInBand` — new view/identity/group tests pass; existing date-format assertion fails (`Sun, 25 Oct` vs `Sun 25 Oct`) in this environment.
- `npm test -- --runInBand` — 204/210 suites, 1510/1515 tests pass; failures are existing locale/date format tests, missing `File`, and `crypto.randomUUID` descriptor tests.
- `npm run lint` — 0 errors (113 existing warnings).
- `npm run build` — passed.
- `npm run type-check:e2e` — passed.
- `npx playwright test e2e/ConnectionsPage.spec.ts` — 45 passed (desktop + mobile); new test rerun after edit-mode assertion: 2 passed.
- `npx playwright test e2e/home.spec.ts --project=desktop` — 15 passed (updated board link assertion).

## Debt, risks, exceptions

- Risk: old e2e accepted names derive from the default type name while visible
  titles become provider names. Mitigation: keep accessible names using the visible
  identity and update affected browser assertions; layout/edit accessible names keep
  the instance name for existing operator context.
- Risk: view preference leaks across e2e tests. Mitigation: each browser context is
  fresh; tests explicitly verify default and persistence within one context.
- No exceptions claimed; component constitutions remain proposals.

## Completion

Implemented locally with version bump to `3.29.0` (MINOR: new user-visible view
switcher). Maintainer review remains pending. Pre-existing full-suite Jest failures
are recorded above with cause; no acceptance failure is known in touched paths.
