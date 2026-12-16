# Spec: Integrations inventory layout and two-step setup

ID: 124 | Status: Implemented (local checks passed; maintainer review pending) | Owner: NodeHerder contributors | Updated: 2026-12-16
Constitution: proposed 1.0.0 | Components: frontend

## Problem, scope, exclusions

The Integrations board currently renders every configured integration as a card in a flat grid inside each type group. It has search and coarse status filters, but no page-level health summary, no explicit attention strip, no compact type rail, no row-level action layout, and hidden integrations are managed inside the Add integration dialog. The approved design exploration in [integrations-redesign.html](../../docs/design/mocks/integrations-redesign.html) selects Option C (Inventory) for desktop with a refined mobile card layout.

Out of scope: backend/API, storage or provider YAML changes; Home/Overview/detail page redesign; new relative-time semantics; device control or automation semantics; a new visual language. Timestamps continue to use the capability widget's provided checked label.

## Scenarios and acceptance

### US-01 — Page health is visible before scanning (priority P1)

Independent verification: unit tests for status/attention helpers and browser checks on the Integrations page.

- AC-01: Given configured visible integrations, when the page loads, then the header subtitle reports total, ready, needs-attention and disabled counts using the same coarse status rules as filters.
- AC-02: Given one or more stale or errored integrations, when the page renders, then an attention section names the affected integrations and its Review action sets the status filter to Needs attention.
- AC-03: Given a status filter is changed, then counts remain based on the configured visible set, while the result summary reports the filtered count and offers Clear filters.

### US-02 — Desktop inventory is scan-friendly (priority P1)

Independent verification: browser checks at desktop widths and existing refresh/open flows.

- AC-04: Given visible integrations on desktop, then a type rail lists each present type with its visible count and attention marker; selecting a type filters the table and All integrations restores all types.
- AC-05: Given the inventory table, then each row shows name, provider and postcode, current widget result, schedule, status pill, recorded reason when failed, checked value, and consistent settings/refresh actions.
- AC-06: Given a continuous integration, then no Refresh action is rendered; given a disabled integration, then Refresh is not offered; given an errored refreshable integration, then Retry is offered; given an admitted operation, then the refresh control reads Check status.
- AC-07: Given a row is focused, then its link is keyboard operable, its focus ring is visible, and all row actions remain reachable above the stretched link.

### US-03 — Mobile is a clean card inventory (priority P1)

Independent verification: browser checks at 390 px and a narrow 320 px layout check.

- AC-08: Given the page container is narrower than 900 CSS px, then the type rail and desktop toolbar are replaced by compact Type and Status selects with counts and a Hidden control; the attention section hides its long detail line while keeping Review.
- AC-09: Given the narrow layout, then each integration renders as a standalone card with type included in the subtitle when no type filter is active; group headings and table column headers are not rendered.
- AC-10: Given a narrow viewport from 320 px upward, then there is no horizontal page or row overflow and interactive controls are at least 44 px tall where touch-sized.

### US-04 — Search, filters and empty states are actionable (priority P1)

Independent verification: domain search tests and browser checks for no-results, empty and hidden-only states.

- AC-11: Given a search query, then matching covers name, type title, provider key and catalogue provider display name, postcode and widget result values; clearing filters restores the full list.
- AC-12: Given configured integrations but no filter matches, then an empty state explains the filter mismatch and offers Clear filters.
- AC-13: Given no configured integrations, then an empty state offers Add integration; given only hidden integrations, then an empty state offers Show hidden and explains that hidden integrations remain configured.
- AC-14: Given loading or a request failure, then existing loading/error feedback and reload behavior remain available without hiding cached content.

### US-05 — Layout editing and hidden entries stay explicit (priority P1)

Independent verification: layout composable tests and browser checks for hide/save/cancel/restore.

- AC-15: Given edit mode, then header actions become Cancel and Save layout, an instruction describes reordering within a type and hiding from the page, and row actions offer earlier, later and Hide.
- AC-16: Given a hidden entry saved to the layout, then it disappears from the page, remains configured, is listed in the Hidden panel with its identity, and can be shown again.
- AC-17: Given the Hidden panel while editing, then Show on page updates the draft; saving persists it and cancelling restores the accepted layout. Outside edit mode Show on page persists through the existing board API.
- AC-18: Given an edit save conflict, then the draft and hidden membership are retained for retry and the existing error feedback is shown.

### US-06 — Add integration is a two-step dialog (priority P1)

Independent verification: browser checks for both steps, back/close, search, unavailable provider and reload.

- AC-19: Given Add integration is opened, then step 1 shows search and type cards; choosing a type advances to step 2 titled `<Type> · choose a provider` and exposes Back.
- AC-20: Given step 2, then provider rows show region, credential and refresh policy, origin and availability; an unavailable provider remains visible but disabled with Unavailable; refreshable local and remote providers use the consistent Set up action.
- AC-21: Given step 2 on a non-local provider, then Configure operations remains available to the existing provider editor route; Reload providers remains in the dialog footer.
- AC-22: Given the Add dialog, then hidden integrations are not listed there; they are managed on the page. Back returns to step 1, Escape/close still dismisses, and focus trapping is preserved.

## Requirements and success

- FR-01: MUST render the page header health summary, attention section and Review filter (AC-01–03).
- FR-02: MUST render the desktop type rail and inventory table with the specified row status/action semantics (AC-04–07).
- FR-03: MUST render the narrow-layout selects, compact attention section and standalone card rows without horizontal overflow (AC-08–10).
- FR-04: MUST expand search matching to provider display names and render actionable filter/empty states (AC-11–14).
- FR-05: MUST move hidden-integration management to the page and preserve layout draft/save/cancel/restore behavior (AC-15–18).
- FR-06: MUST make Add integration a two-step type then provider flow and keep provider editor/reload actions (AC-19–22).
- FR-07: MUST preserve accessible names, keyboard operation, focus visibility, status text plus icons and 44 px narrow-layout targets (AC-07, AC-10, AC-22).
- NFR-01: Layout MUST fit 320, 390, 768, 1024, 1280 and 1440 px without horizontal overflow; status/info text MUST remain readable in both modes.
- NFR-02: No backend route, persistence schema, provider contract or configuration change; no secrets or household data added to browser storage/logs.
- SC-01: Existing Integrations page browser flows pass with updated selectors; unit tests cover new domain/composable behavior; lint, type-check/e2e type-check and build pass.

## Entities and external interfaces

- Existing `ConnectionInstance`, `ConnectionBoardEntry`, `ConnectionCatalog`, `ConnectionCatalogProvider`, `IntegrationWidget` and presenter contracts are consumed unchanged.
- Existing board read/save and restore endpoints (`frontend/src/services/integrations.service.ts`) remain the only persistence path.
- Frontend display-only state adds an entry state (`ready | stale | error | disabled | pending`) and attention summary; it does not alter automation, device, schedule or persistence semantics.
- No new public route or HTTP/WS/MQTT/MCP contract.

## Questions and assumptions

- Q1: Breakpoint for compact inventory layout. Resolved for this change: use the page container width (`900px`) rather than viewport so narrow content columns keep readable cards.
- Q2: Checked timestamps. Resolved: keep capability-provided checked labels; no new relative-time model in this change.
- Q3: Provider action wording. Resolved: use Set up consistently in the two-step provider list; local providers still add directly through the existing composable.
- Q4: Hidden entries. Resolved: manage them from the page Hidden panel in both edit and normal modes; remove them from the Add dialog.
