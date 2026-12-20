# Plan: Global search and command palette

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: agent draft for maintainer review | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A (no backend source changes)

## Context and design

### Observed codebase facts

- `frontend/src/components/shell/AppShell.vue` renders the signed-in shell; panel mode (`meta.layout === 'panel'`)
  is a separate branch that deliberately removes the header/sidebar.
- `frontend/src/components/shell/AppHeader.vue` holds global header actions and
  `NavSidebar.vue` owns the responsive navigation drawer (`Open navigation` at <=960px).
- `frontend/src/components/hub/settings/sections.ts` is the single settings-section registry
  and canonical query helper (`sectionQueryValue`), with group labels and icons.
- Devices are in `hub` Vuex state; automations arrive over the existing WS snapshot request
  `loadAutomations` (`useAutomationsLoader` shows this pattern); integrations live in the
  `integrations` store and load through `integrations/load` (`useConnections`).
- `UiDialog.vue` provides the shared modal focus trap, Escape/backdrop close, focus return
  and full-screen mobile sheet. `UiButton.vue` accepts `to`, `icon`, `label`.
- No backend changes are needed: all searchable metadata is already loaded or obtainable via
  existing protected, read-only endpoints.

### Design

1. **Pure domain** — `frontend/src/domain/global-search.ts`
   - `GlobalSearchCategory = 'device' | 'automation' | 'integration' | 'setting'` with fixed
     group order/labels and candidate/group types.
   - Tracks title matches as the top priority tier before description/keyword evidence,
     with deterministic ranking by title quality/count, secondary fields, title,
     category and id; per-category cap 8 and total cap 24.
   - `groupSearchResults` groups in the fixed category order, dropping empty groups.
2. **Shared open state** — `frontend/src/composables/useGlobalSearchPanel.ts`
   - Module-level `open` ref analogous to `useNotificationPanel`, exposing `open`, `show`,
     `hide`; one palette instance in the app shell.
3. **Source/search adapter** — `frontend/src/composables/useGlobalSearch.ts`
   - Builds a reactive candidate list from `hub/devices`, automations map, integrations
     state (`catalog`/`instances`) and `SETTINGS_SECTIONS` with `sectionQueryValue`.
   - Device metadata: friendly name, description, id, protocol label and expose
     keys/descriptions; automation: friendly name, description, id and status/issue diagnostic
     (not trigger names/type); integration: instance name, provider/type title, provider
     key/postcode keywords, disabled status; setting: title, group label, id. Icons come
     from existing device/integration/settings helpers.
   - On open/start: if connected and automations are not initialized, issue the existing
     tracked `ws/request` `{event:'loadAutomations'}` and track its success/failure; if the
     integration catalog or instance list is not loaded (`instancesLoaded` set only by a
     successful instance read), dispatch existing `integrations/load` with an owned
     `AbortController`. On close/dispose abort the integration request, reset loading
     states, invalidate the automation request token and clear the shared open state on
     the dialog's unmount; late resolutions/rejections check signal/ownership. Watches
     connection status/automation initialization while active. Connects to `onScopeDispose`
     for cleanup; no timers or persistence.
4. **Dialog component** — `frontend/src/components/shell/GlobalSearchDialog.vue`
   - Mounted only in the non-panel shell branch (`v-if="!isPanel"`), owns the global
     `Ctrl+K`/`Cmd+K` listener while mounted, and unregisters on unmount.
   - Wraps `UiDialog` (`title="Search"`, wide, fullscreen-mobile). Search input is a
     combobox (`aria-controls`, `aria-expanded`, `aria-activedescendant`) over one listbox;
     groups use `role="group"` with labels and options `role="option"`.
   - Active index resets on query change and clamps on result changes; ArrowDown/Up wrap,
     Enter navigates via `router.push`, click/hover activate options, Escape/backdrop uses
     dialog close; `scrollIntoView({block:'nearest'})` keeps the active option visible.
   - Displays empty guidance, `UiEmpty` no-match state, loading guidance while pending
     sources could still add results, and polite status notices (loading integrations/
     automations, integration/automation load failure, integration availability, offline
     data notice), and footer keyboard/touch hints. Query clears on close and the shared
     open ref resets on unmount; no persistence.
5. **Triggers**
   - `AppHeader.vue`: icon-only `Command palette` button (`icon="search"`, `label="Command palette"`) visible
     above 960px; opens shared palette.
   - `NavSidebar.vue`: `Search` row visible at <=960px inside the drawer; opens palette while
     leaving the drawer behind the dialog so closing returns focus to that visible control.
   - `AppShell.vue`: mounts `<GlobalSearchDialog v-if="!isPanel" />` alongside existing hosts.
6. **Styling** — scoped styles in the dialog/header/sidebar use existing tokens, touch sizes
   and media queries; options min-height 44px on coarse/mobile and full-width rows; 16px input
   text avoids iOS focus zoom; mobile footer uses a tap hint; no horizontal overflow; no new
   dependency.

### Alternatives considered

- **Backend search endpoint** — rejected: unnecessary for the existing dataset size, would
  add a trust boundary/contract and duplicate client-loaded state; spec limits to loaded
  metadata.
- **Per-page search only / extending existing filters** — rejected: does not solve finding
  records from other screens or keyboard navigation.
- **Separate new global search page** — rejected: modal palette supports navigation from any
  screen without route churn; shared dialog already solves focus/escape/mobile behavior.
- **Indexing live values or metrics** — rejected: privacy/complexity and no need for
  navigation; values are time-series and not stable identifiers.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 136 records problem/outcomes/ACs, scope/exclusions and resolved assumptions before code. | PASS (spec) | Pending review |
| NH-02 | Search only navigates and reads existing data; no device command, automation execution or feedback-loop path. Panel excluded. | PASS (design) | Pending code/tests |
| NH-03 | No new endpoint/auth boundary; uses existing authenticated reads; no secrets/household values exposed; no persistence. | PASS (design) | Pending tests/scan |
| NH-04 | Pure domain, composable adapter, shell component boundaries; no backend/HTTP/WS/storage contract changes or new dependencies. | PASS (design) | Pending tests |
| NH-05 | Jest domain/composable tests map ACs; Playwright desktop/mobile + axe/focus/touch checks; existing suites rerun. | PASS (spec/plan) | PASS: 20 new domain/composable Jest tests + integrations readiness test, GlobalSearchDialog desktop 12/1 skipped + mobile 3/1 skipped, layout desktop 2 + mobile 2; full Jest had 6 pre-existing Node-18 environment failures noted below |
| NH-06 | No persistence; pending integration reads abort on close/dispose; failure/offline/loading states truthful; no timers. | PASS (design) | PASS: composable abort/late-reply tests and offline/failure e2e passed |
| FE-01 | Shared state via Vuex adapter composable and module-level panel state; presentation in shell component; no new framework. | PASS (design) | PASS: domain/composable/component ownership reviewed in final diff |
| FE-02 | Uses existing store contracts/registries and typed candidates; no changed API/WS payloads. | PASS (design) | PASS: no contract/API edits; existing store selectors/actions only |
| FE-03 | Empty/loading/failure/offline/no-match states visible; no fake rows; no command mutation. | PASS (design) | PASS: e2e loading/failure/offline/no-match and composable tests |
| FE-04 | Shared `UiDialog`/`UiButton`, labels, keyboard paths, focus return, mobile sheet, 44px touch, axe scan. | PASS (design) | PASS: desktop/mobile Playwright keyboard/focus/touch/dialog box, 320px + coarse-pointer tablet targets, and desktop/mobile axe scans; layout a11y passed |
| FE-05 | No `localStorage`/URL/log query persistence; only loaded metadata shown; no HTML injection/secret handling. | PASS (design) | PASS: source grep found no storage/log/HTML writes; query cleared on close |
| BE-01…05 | N/A: no backend code/contract changes; only existing read actions are invoked. | N/A | N/A |

## Contracts, data, rollout

- **HTTP/WS/MQTT/MCP:** unchanged. Existing calls: WS `loadAutomations` request (existing
  reply `automations`) and existing `integrations/load` action (`GET /api/integrations/catalog`
  and `/instances`); no new producer/consumer or payload shape.
- **Storage/settings/routes:** no backend/persisted storage, route or settings contract change.
  Search dialog and its shared open state are session-only UI state inside the non-panel shell;
  the existing integrations Vuex module now records session-only `instancesLoaded` readiness so
  a catalog-only Help read cannot hide configured instances. Settings links reuse `?section=`
  canonical query; appearance stays `/settings`.
- **Dependencies:** none added (existing Vue/Vuex/Router/shared UI/icons).
- **Compatibility/rollback:** additive frontend feature; no migration. The component is
  imported statically by the shell but mounted only in the non-panel branch, so panel mode
  has no trigger/hotkey/dialog; removing it reverts to prior shell behavior. No backend
  upgrade required.
- **Versioning:** new user-visible capability → MINOR bump of `frontend/package.json`
  (`3.19.0` from `3.18.0`) and matching lockfile metadata.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, FR-02, FR-03, FR-04, AC-01…AC-04 | `frontend/src/domain/global-search.ts`, `useGlobalSearch.ts`, `useGlobalSearchPanel.ts`, `GlobalSearchDialog.vue`, `AppHeader.vue`, `NavSidebar.vue`, `AppShell.vue` | `frontend/src/__tests__/domain/global-search.test.ts`, `frontend/src/__tests__/composables/useGlobalSearch.test.ts`, `frontend/src/__tests__/store/modules/integrations/index.test.ts`, `frontend/e2e/GlobalSearchDialog.spec.ts` desktop+mobile flow | PASS — 20 new domain/composable Jest tests + integrations readiness test passed; GlobalSearchDialog e2e desktop 12 passed/1 mobile-only skipped, mobile 3 passed/1 desktop-only skipped |
| FR-05, FR-06, FR-07, AC-04…AC-07, AC-10, AC-12 | `GlobalSearchDialog.vue`, `useGlobalSearch.ts`, shared `UiDialog`/`UiButton`, `AppHeader.vue` | Playwright keyboard/arrow wrap/hover/Enter/Escape/focus-return, mobile drawer trigger/sheet 390 + 320px, coarse-pointer tablet, no-match/offline/error flows, desktop+mobile axe | PASS — keyboard/wrap/reset/hover/active-Enter/focus, settings/device/automation/integration navigation, mobile 390+320 sheet + 44px targets + 16px input + drawer focus return, coarse tablet header/close 44px, unmount/panel reset, offline/failure/loading/no-match and desktop+mobile axe tests passed; layout desktop 2/2, mobile 2/2 |
| FR-08, FR-09, NFR-02, AC-08…AC-11 | `useGlobalSearch.ts` (abort/ownership/watch/dispose), `store/modules/integrations` (`instancesLoaded`), pure builder functions | Composable/integrations Jest tests for dispatch/retry/abort/late replies, catalog-only readiness, automation failure; search persistence/leak checks; grep no storage writes; e2e mock delayed/failed integrations, unmount reset | PASS — composable/readiness dispatch/abort/retry/late-reply/automation-error/loaded-state-wins tests passed; delayed/failed integration e2e, loading guidance and panel unmount reset passed; source grep found no storage/log writes |
| FE-04, NFR-01, SC-01 | All touched frontend files | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, targeted Playwright desktop/mobile + layout/axe; record actual results | PASS for new scope: lint 0 errors (112 pre-existing warnings); build and `type-check:e2e` passed; `npm test` new scope tests pass; full run 1402 passed / 5 failed / 6 suites failed in pre-existing Node-18 environment checks (Intl date commas, global `File`, `crypto` absent; `.nvmrc` is 24, local Node is 18.19.1) |

### Planned checks

From `frontend/`: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
`npm run type-check:e2e`, targeted `npx playwright test GlobalSearchDialog.spec.ts` desktop
and mobile (built bundle), plus existing `layout.spec.ts`/relevant smoke. Backend untouched
(no Go tests required; run only if a backend file changes). No household devices.

## Debt, risks, exceptions

- **Risks:** header space at small widths (mitigated by header trigger only >960px and
  drawer trigger below); loading integrations from a non-Integrations page could fire on
  first open (bounded to existing read-only action, aborted on close; no provider I/O);
  accessibility of custom combobox (mitigated by shared dialog + explicit roles/tests/axe);
  stale late replies (mitigated by abort/ownership checks).
- **Debt/follow-ups:** global search could later include Home layout areas or observation
  identities if needs are demonstrated, but that needs a new spec/contract review; no
  hidden storage or backend search is added now.
- **Exceptions:** none requested; constitutions remain proposed and maintainer review is
  not claimed.

## Completion

Implemented and verified locally on 2026-12-20:

- *Spec/plan/tasks and code*: `spec.md`, `plan.md`, `tasks.md`, pure search domain, shared panel/source composables, accessible responsive dialog, header/drawer triggers and non-panel mounting; version bumped to `3.19.0` (MINOR user-visible capability) and docs indexes updated.
- *Checks run*: 20 new domain/composable Jest tests + integrations readiness test passed; `GlobalSearchDialog.spec.ts` desktop 12 passed/1 mobile-only skipped + mobile 3 passed/1 desktop-only skipped; `layout.spec.ts` overflow desktop 1/1, desktop axe 1/1, mobile 2/2; `npm run lint` 0 errors (112 pre-existing warnings); `npm run build` passed; `npm run type-check:e2e` passed; `git diff --check` clean; source grep found no query storage/log writes.
- *Full Jest environment note*: `npm test -- --runInBand` ran 1407 tests: 1402 passed; 5 failed and 1 suite failed to load in 6 unrelated pre-existing environment-sensitive suites (Node 18.19.1 vs `.nvmrc` 24: Intl date formatting commas, global `File`, `globalThis.crypto` absent). New tests and touched behavior passed.
- *Independent review*: initial review findings (unmount open-state reset, title-tier ranking, automation metadata scope, catalog-only instance readiness, provisional no-match while loading, automation failure state, public JSDoc/dead export, 44px coarse targets, coverage/doc gaps), re-review findings (explicit tablet baseURL, integration readiness/ownership postconditions, comments/docs counts) and final edge case (loaded integrations clear an earlier failure while active) were addressed; final independent review returned no findings — clear to create PR.
- *Unrun*: full Playwright suite and backend `go test ./...` (no backend edits); the changed shell/dialog specs and responsive/axe checks above were run. Maintainer review pending.
