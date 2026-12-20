# Spec: Global search and command palette

ID: 136 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

### Problem

NodeHerder has separate search/filter controls on Devices, Automations and Integrations,
but no shared way to find a device, automation, configured integration or settings section
from another screen. Navigating to a record requires remembering which page owns it and
using that page's local filter. There is also no keyboard-first navigation shortcut.

### Outcome

- A signed-in operator can open one search palette from the application header (wide
  screens), the navigation drawer (narrow screens), or with `Ctrl+K`/`Cmd+K` on any
  non-panel screen.
- One query searches loaded devices, automations, configured integrations and all
  registered settings sections, with grouped, ranked, bounded results and explicit
  empty/loading/offline/error states.
- Choosing a result navigates to its existing owner route and closes the dialog.
- The feature is client-side only: it adds no backend endpoint, persistence, dependency,
  device command or automation execution. Queries are not stored.

### In scope

1. Shared search-palette open state, header trigger, narrow-screen drawer trigger and
   non-panel keyboard shortcut.
2. Pure matching/ranking/grouping in `frontend/src/domain/global-search.ts` across:
   - devices (friendly name, description, ID, protocol label and expose keys/descriptions);
   - automations (friendly name, description, ID and inventory diagnostic);
   - configured integrations (name, provider/type labels, provider key and postcode as
     searchable metadata, without exposing credentials);
   - registered settings sections (title, group label and section ID).
3. On-demand reuse of existing reads: request the automation inventory through the
   existing WebSocket `loadAutomations` request when connected and not initialized, and
   load integrations through the existing `integrations/load` store action when the catalog
   or instance list is not yet loaded. No new HTTP or WS contract.
4. Accessible modal command palette using the shared `UiDialog` focus trap, combobox/
   listbox semantics, arrow/Enter/Escape operation, result-count status and focus return.
5. Responsive desktop/mobile presentation and states: guidance when empty, no matches,
   loading notices, integration or automation load failure, offline notice and live result
   updates.

### Exclusions

- Panel mode and kiosk lock screens: no search trigger, shortcut or dialog, because search
  navigation would bypass the kiosk exit boundary.
- Server-side search/indexing, history/metrics/log queries, MCP/assistant queries,
  provider refresh, provider setup changes or writes of any kind.
- Persisting recent queries/searches in localStorage, URLs, logs or the hub.
- Searching live expose values or other time-series/household data; only already-loaded
  labels/metadata are indexed.
- Searching raw configuration files, automation JSON, backups or integration definitions.
- Fuzzy natural-language search or AI/LLM ranking.
- New search libraries, state frameworks or backend routes.

## Scenarios and acceptance

### US-01 — Find and open any household resource from one place (priority P1)

Independent verification: pure domain Jest tests, composable Jest tests, Playwright
desktop/mobile end-to-end tests with synthetic fixtures/mock responses.

- AC-01: Given a signed-in non-panel screen, when the operator activates the wide-screen
  header Search control, the narrow-screen navigation-drawer Search control, or
  `Ctrl+K`/`Cmd+K`, then the Search dialog opens with focus in its query input. In panel
  mode none of those triggers/shortcut/dialog exist.
- AC-02: Given loaded devices, automations, integrations and settings sections, when the
  operator types one or more tokens, then matching is case- and diacritic-insensitive and
  every token must match at least one searchable field from AC-01's scope.
- AC-03: Given matching entries, when results render, then they are grouped in the order
  Devices, Automations, Integrations, Settings; any title match ranks above description or
  keyword matches regardless of match type; no more than 8 results appear per category and no
  more than 24 total, with deterministic ordering.
- AC-04: Given an empty query, then guidance names the searchable categories. Given a
  non-empty query with no matches, then an explicit no-match state includes the query
  and no stale option is selectable.

### US-02 — Navigate safely with keyboard or pointer (priority P1)

Independent verification: Playwright keyboard/focus/navigation tests and domain tests.

- AC-05: Given a selected result, when activated by click or Enter, then the dialog
  closes and the router opens the owning route: device page for a device, automation
  editor for an automation, integration detail for an integration, and Settings with the
  canonical section query for a settings section (the first section keeps `/settings`).
- AC-06: Given results are shown, then ArrowDown/ArrowUp move the active option with
  wrapping, hovering updates the active option, Enter activates only the active option,
  and Escape/backdrop/close closes the dialog and returns focus to its opener. The input
  exposes combobox/listbox/active-descendant relationships, and changing the query resets
  the active option.
- AC-07: Given the hub is offline or a result is from loaded data, selecting a result
  performs no device command or mutation and navigates to the loaded target route.

### US-03 — Truthful loading, offline and failure states (priority P1)

Independent verification: composable Jest tests for dispatch/abort/cleanup and Playwright
tests with delayed/failed integration responses and mock WebSocket snapshots.

- AC-08: Given search opens while the WebSocket is connected and automations are not
  initialized, then the existing tracked `loadAutomations` WS request is issued once for
  that open/connection state. Given the integrations catalog or configured instance list
  is not loaded, then the existing `integrations/load` action is dispatched with an abort
  signal. If both catalog and instance list are already loaded, no integration read is
  repeated.
- AC-09: Given integration/automation reads are pending, then results update
  progressively, a loading notice is shown, and no provisional no-match state is presented
  until pending reads settle; given an integration or automation read fails, then a bounded
  failure notice is shown, loading clears and no synthetic rows appear; reopening retries.
  Given the dialog closes or unmounts while a read is pending, then pending integration
  requests abort, stale open state clears, and a late reply cannot change UI state.
- AC-10: Given the hub connection is not connected, then search shows an offline notice
  and still searches already-loaded devices/automations/integrations/settings; sources
  that were never loaded are omitted rather than fabricated.

### US-04 — Privacy, accessibility and responsive behavior (priority P1)

Independent verification: Jest tests, Playwright desktop/mobile layout, axe scan,
keyboard focus and touch-target checks.

- AC-11: Given any search interaction, then the query/results are not written to
  localStorage, sessionStorage, URL query, logs or the hub; no credentials or new API
  surface are introduced. Search displays only already-loaded labels/metadata, never
  device values or credentials.
- AC-12: Given the dialog is open on desktop or mobile, then it has an accessible name,
  the input has an accessible name and combobox semantics, options are named, result
  count/notices are announced through a polite status, focus stays within the shared
  dialog, the mobile sheet fills the viewport without horizontal overflow at 320/390 px,
  key controls/options meet the 44 px touch target on coarse/mobile screens, and an axe
  scan reports no serious or critical violations.

## Requirements and success

- FR-01: MUST provide the open-state/shared palette with header, narrow-drawer and
  `Ctrl+K`/`Cmd+K` triggers outside panel mode, and no trigger in panel mode (AC-01).
- FR-02: MUST index devices, automations, configured integrations and registered
  settings sections from existing frontend state/registries without new endpoints
  (AC-02, AC-08, AC-11).
- FR-03: MUST match case/diacritic-insensitively with multi-token AND semantics across
  only approved metadata fields (AC-02, AC-11).
- FR-04: MUST group and deterministically rank results with per-category and total
  bounds (AC-03).
- FR-05: MUST provide explicit guidance, no-match, loading, offline and error states
  (AC-04, AC-09, AC-10).
- FR-06: MUST navigate to existing owning routes and close the dialog on activation,
  with no mutations/commands (AC-05, AC-07).
- FR-07: MUST support combobox/listbox keyboard and pointer interaction with focus
  return and shared-dialog focus trapping (AC-06).
- FR-08: MUST load automations/integrations via existing reads only when needed, abort
  pending integration reads on close/dispose, and ignore late replies (AC-08, AC-09).
- FR-09: MUST not persist queries/results or expose secrets/household values/new trust
  boundaries (AC-10, AC-11).
- FR-10: MUST meet responsive, touch, accessible-name and axe requirements (AC-12).
- NFR-01: Filtering/ranking of already-loaded data MUST be synchronous and bounded to
  24 results, with no per-keystroke network requests or timers.
- NFR-02: Opened/closed dialog and listener/read lifecycles MUST clean up on close,
  unmount/logout, and never leak timers or stale network replies.
- SC-01: All new domain/composable Jest tests pass; Playwright desktop+mobile search
  flows pass; existing layout/accessibility checks remain green.

## Entities and external interfaces

- `GlobalSearchCandidate` (category, id, title, description, keywords, icon, route
  target) is frontend presentation/domain data; it is not persisted or sent to the hub.
- Search reads existing Vuex modules: `hub` devices, `automations` inventory, existing
  `integrations` catalog/instances, and the static settings section registry. It invokes
  only the existing WS `loadAutomations` request and existing store
  `integrations/load` action.
- Routes opened are existing route names (`DevicePage`, `Editor`, `Integration`,
  `Settings`); no new route, API, WS, MQTT or storage contract is added.

## Questions and assumptions

- Q1 (resolved assumption): Panel mode is excluded to preserve the kiosk exit boundary;
  decisions to allow search there would need separate review. Owner: maintainer.
- Q2 (resolved assumption): Integration search metadata excludes resource values and
  credentials, matching existing integration-list search. Owner: maintainer.
- Q3: No unresolved blocking questions; implementation proceeds on existing auth/data
  boundaries and synthetic fixtures.
