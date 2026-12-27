# Spec: Integrations list/card views and reusable inventory entries

ID: 151 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-27
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The Integrations board groups every entry under a type heading and then repeats that
type as the row title, provider metadata and sidebar count. Because most types have a
single entry, the same label appears three times. The board also offers only one
presentation, making dense scanning and card-style overview impossible to choose.

In scope:

- Remove per-type heading rows from the inventory. Render one flat ordered list
  grouped visually only by adjacent type order and a compact type chip.
- Use a provider-first display identity: default-named instances show the provider
  name as the primary title, with the type shown once as a chip and postcode as
  metadata; custom names stay primary and keep provider/type metadata. Multiple
  instances of one type (for example two Weather integrations) remain individual
  rows/cards with their own result, schedule, status and actions.
- Add a List/Card view switch in the inventory toolbar, defaulting to List and
  persisted as a presentation-only browser preference. Switching preserves search,
  filters, layout edit state, hidden entries and entry actions.
- Extract reusable presentation pieces shared by both views: entry view-model
  composable, status pill, entry actions, identity formatting helper and a generic
  card entry that reuses existing UiButton/UiChip/UiSegmented/tokens. Extend the
  shared `UiSegmented` primitive with optional icons for reuse elsewhere.
- Responsive card grid and flat list across desktop and narrow containers, with
  existing mobile toolbar/selects, edit-mode move/hide and navigation retained.

Out of scope:

- Backend/API/storage schema, integration type/provider definitions, scheduler,
  refresh semantics, detail/settings/help pages and Home/Overview layouts.
- New visual language or design tokens; new dependencies.
- Persisting household data; only the view name (`list`/`card`) is stored locally.

## Scenarios and acceptance

### US-01 — Flat inventory without repeated type headings (P1)

Independent verification: domain tests for identity/order and Playwright board checks.

- AC-01: Given configured visible integrations, when the board renders, then no
  per-type heading rows are rendered; each entry appears once with its type as a
  single chip when it differs from the title.
- AC-02: Given a default-named instance whose name equals its type title, when it
  renders, then its primary title is the catalog provider name (falling back to the
  instance name when the provider is unknown) and its metadata omits a duplicate
  provider/type.
- AC-03: Given a custom instance name, when it renders, then the custom name stays
  primary and the provider (when distinct) and type remain visible metadata.
- AC-04: Given two Weather integrations (different providers), when the board
  renders, then both appear as adjacent rows/cards, each with its own provider
  title, Weather chip, result/schedule, status and actions, and sidebar/count text
  reports the increased totals.

### US-02 — List/Card view switch defaults to List (P1)

Independent verification: domain/composable Jest tests and Playwright toggle checks.

- AC-05: Given no saved preference, when the Integrations page loads, then the
  List view is active and a grouped List/Card control shows List pressed.
- AC-06: Given the user selects Card, then cards replace list rows immediately,
  the control reflects Card, search/filter results and edit mode are preserved, and
  reloading the page keeps Card selected.
- AC-07: Given the user selects List, then list rows return, preference storage is
  cleared/removed, and an unsupported stored value falls back to List without error.
- AC-08: Given either view, then entry links, refresh/retry/check-status, settings,
  move and hide actions keep their accessible names and behavior; card and list
  entries lead to the same target.

### US-03 — Reusable components and consistent styling (P1)

Independent verification: code review, lint/type-check/build and browser checks.

- AC-09: Given list rows and cards, then both reuse the same entry presentation
  composable, status pill, type chip (`UiChip`) and actions component, and use
  existing `--nh-*` tokens rather than raw palette values.
- AC-10: Given `UiSegmented`, when options include an icon, then the icon renders
  with the label; existing callers without icons keep their current markup/behavior.

### US-04 — Responsive and accessible in both views (P1)

Independent verification: Playwright 320/390/736/1280 geometry/overflow checks.

- AC-11: Given a narrow container in List or Card view, then there is no horizontal
  overflow, controls meet the existing mobile target-height expectations, and the
  view switch remains reachable/operable.
- AC-12: Given keyboard use, then the view switch buttons are grouped with an
  accessible label, expose pressed state, have visible focus and switch with
  Enter/Space; status never relies on color alone.

## Requirements and success

- FR-01: MUST flatten the inventory and replace repeated type headings with a
  provider-first identity plus one type chip; acceptance AC-01–04.
- FR-02: MUST add the persisted List (default)/Card view switcher and render both
  views from the same ordered/filtered entries; acceptance AC-05–08.
- FR-03: MUST share entry data mapping, status, type chip and actions across views;
  acceptance AC-09–10.
- FR-04: MUST preserve responsive, keyboard and accessible behavior; acceptance
  AC-11–12.
- NFR-01: No contract/persistence/schema/device behavior change; only the
  non-sensitive view preference enters `localStorage` through `safeStorage`.
- SC-01: Jest, lint, build, e2e type-check and affected Connections browser specs
  pass locally with results recorded in the plan.

## Entities and external interfaces

- Existing `ConnectionInstance`, `ConnectionBoardEntry`, `ConnectionCatalog` and
  `IntegrationWidget` contracts are consumed unchanged.
- New pure helpers in `domain/integrations/connection-board.ts` format entry
  identity and group/order board entries; new domain/composable helpers own the
  valid view values and storage key.
- `UiSegmented` option gains an optional icon name; existing option shapes remain
  compatible.
- Browser storage key stores only `list` or `card` (default List removes the key);
  no provider payload, postcode, name or credentials are stored.

## Questions and assumptions

- Q1: View persistence mechanism. Resolved: browser-local preference via
  `safeStorage`, defaulting to List, consistent with other presentation-only
  preferences and avoiding URL/history churn.
- Q2: Multiple integrations of one type. Resolved: each instance is its own row or
  card, ordered adjacent by type rank and preserving board order within a type.
- Q3: Provider title when catalog is unavailable. Resolved: fall back to the
  instance name and suppress a duplicate type chip.
