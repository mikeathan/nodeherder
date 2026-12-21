# Spec: Grouped settings navigation with section tabs

ID: 145 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-21
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

### Problem

The Settings page (`/settings`) is a single flat rail of 13 sections under only two
very broad captions, **This browser** and **Hub** (`frontend/src/components/hub/settings/sections.ts`,
`frontend/src/components/hub/settings/Settings.vue`). The Hub group contains 11
peer entries of mixed purpose — MQTT configuration, device defaults, group
management, protocol managers, health, storage, logs, MCP, assistant and
notifications — so operators must read the whole list to find anything.

The problem is visible in three concrete places:

- **Groups is a top-level entry with one button.** `GroupsSection.vue` only opens
  the shared `DeviceGroupsDialog`; it has no settings of its own. It sits beside
  unrelated Hub rows even though groups exist to filter devices and bind Home
  areas, and spec 144 already described this as a "future Devices category"
  signal if the rail became too long.
- **A category rail is not actually categorised.** "Hub" repeats the hub scope
  for almost everything, and **Data & cleanup** is browser-scoped even though it
  links to hub maintenance; the group captions do not help distinguish
  device configuration from hub infrastructure or auxiliary services.
- **Every section is always visible.** On desktop the rail grows with each new
  section; on phones it is a single horizontal scroller containing all 13
  entries (spec 059 AC-17, spec 144 added three more rows).

### Goal and outcome

Make Settings navigable in two levels: a small set of purpose-based categories,
and a horizontal set of tabs for the sections inside the selected category.
**Groups** is a tab under **Devices**, not a standalone category. Every section
that exists today stays reachable, all `?section=` URLs keep working, and the
section contents/dialogs are unchanged.

Proposed category map (13 sections, balanced 2/4/4/3):

| Category | Sections (tabs) |
| --- | --- |
| **This browser** | Appearance, Data & cleanup |
| **Devices** | Device defaults, Groups, ESPHome devices, Zigbee network |
| **Hub** | Hub & MQTT, System health, Storage & retention, Logs & diagnostics |
| **Services** | Notifications, MCP server, Assistant |

Category order keeps **This browser** first, so `/settings` still renders
Appearance as the default section (the existing clean-URL contract).

### Scope

In scope (frontend navigation/presentation only):

- Replace the flat section rail with a two-level registry and navigation:
  category links (vertical rail on desktop, horizontal scroller on mobile) and
  a section tab strip for the selected category above the section body.
- Group sections into the four categories above; move **Groups** into
  **Devices**.
- Preserve all existing section ids, `?section=` links, aliases, canonical clean
  URL and lazy section loading.
- Update the global search palette's setting descriptions/keywords to use the
  new category labels.
- Update the settings registry unit tests and affected browser suites.

### Exclusions

- Backend, HTTP, WebSocket, MQTT, MCP or persistence changes; no API payload,
  auth, storage key or route contract changes.
- Changing any section's fields, save behavior, validation, dialogs, loading/
  error states, or lazy component ownership (including the Groups dialog and
  Home area binding behavior).
- Adding a new settings index/landing page, a settings search field, new
  sections, or new group/section settings.
- Changing the shell's primary navigation or the mobile hamburger menu.
- Adding dependencies or migrating to another component/UI library.

## Scenarios and acceptance

### US-01 — Find a setting by category first (priority P1)

Independent verification: `frontend/e2e/Settings.spec.ts` and
`frontend/src/__tests__/components/hub/settings/sections.test.ts`.

- AC-01: Given `/settings`, when the page renders, then the category navigation
  exposes exactly four labelled categories in order — **This browser**,
  **Devices**, **Hub**, **Services** — and does not render all 13 sections as
  peer entries.
- AC-02: Given a category is active, when its section tabs render, then they
  contain only that category's mapped sections in the order listed above; the
  category labels and section titles remain visible without opening another
  menu.
- AC-03: Given the operator activates a different category, when it is
  selected, then its first section opens and the URL records that section (except
  Appearance, which keeps the clean URL); activating a section tab switches to
  that section and updates the URL and active states.
- AC-04: Given **Groups** in the navigation, then it is a tab inside
  **Devices**, not a standalone category entry; opening it from
  `/settings?section=groups` marks both **Devices** and **Groups** active and
  still opens the existing Manage groups dialog with unchanged behavior.

### US-02 — Keep links, search and accessibility intact (priority P1)

Independent verification: `frontend/e2e/Settings.spec.ts`,
`frontend/e2e/DeviceGroupsDialog.spec.ts`, `frontend/e2e/GlobalSearchDialog.spec.ts`,
`frontend/e2e/layout.spec.ts`, and the settings registry/search unit tests.

- AC-05: Given any existing section URL (`?section=appearance`, `cleanup`,
  `general`, `device-defaults`, `groups`, `esphome`, `zigbee-network`, `system`,
  `storage`, `logger`, `mcp`, `assistant`, `notifications`), when opened or
  reloaded, then the matching category and tab are active and the existing
  section heading renders exactly once. Retired ids still resolve (`history` →
  Storage & retention, `mcp-server` → MCP server), unknown ids still fall back
  to Appearance, and `/settings` remains clean.
- AC-06: Given the global search palette, when the operator searches a section
  title or category label, then every registered section is still found, its
  result description names the new category, and selecting it opens the correct
  category/tab/section.
- AC-07: Given keyboard-only operation, when the operator tabs through the
  category navigation and section tabs, then every control is a reachable link
  with an accessible name, visible focus and a current-state indicator; Enter
  navigates. Active state is not conveyed by colour alone (text/shape plus
  `aria-current`).
- AC-08: Given a 360/390 px viewport, when Settings renders, then categories and
  section tabs each fit in compact horizontal scrollers, the active entries are
  visible/reachable, page width does not overflow horizontally, and no control
  overlaps. Given desktop, the category rail stays beside the section body with
  a single row of section tabs above it.
- AC-09: Given any section, when it renders in the new host, then no card is
  nested in another card, the layout/axe sweeps stay clean for serious/critical
  violations, and existing section interactions (including Cleanup links to
  Storage/Logs and TriggerCard's Hub & MQTT link) still open the right section.

### US-03 — Reduce rail noise without losing information (priority P2)

Independent verification: `frontend/e2e/Settings.spec.ts` and section suites.

- AC-10: Given a section selected, when the navigation renders, then category
  and section labels use icons/titles without the old one-line status captions
  under every rail row; transient operational values remain visible in the
  section body as before (for example health status, storage retention, MCP
  status, logger state). No settings control or explanatory copy is removed.

## Requirements and success

- FR-01: The settings registry MUST define the four categories and assign every
  section to exactly one category; category order and section order match the
  map above, with **Groups** under **Devices**; acceptance: AC-01, AC-02, AC-04.
- FR-02: `Settings.vue` MUST render a category navigation and a section tab
  strip for the active category; selecting a category MUST open that category's
  first section and the active section MUST determine the active category;
  acceptance: AC-01…AC-03.
- FR-03: All existing section ids, `?section=` resolution, aliases and the clean
  `/settings` default MUST remain compatible; acceptance: AC-05.
- FR-04: The Groups section MUST remain reachable at `/settings?section=groups`
  inside **Devices → Groups** and MUST reuse the existing dialog and behavior;
  acceptance: AC-04, AC-09.
- FR-05: Global search setting candidates MUST derive their description and
  keywords from the new category labels without dropping any section;
  acceptance: AC-06.
- FR-06: Category links and section tabs MUST be route-navigation links with
  accessible names, visible focus, `aria-current` state and keyboard operation;
  acceptance: AC-07.
- FR-07: The navigation MUST remain usable at desktop and 360/390 px mobile
  widths with no page-level horizontal overflow; acceptance: AC-08, AC-09.
- FR-08: Section content, dialogs, lazy loading and existing save/validation
  behavior MUST remain unchanged; acceptance: AC-04, AC-09, AC-10.
- NFR-01: No new dependency, backend/API/WS/storage contract or new persistence;
  verified by diff/build.
- NFR-02: Settings first-paint behavior remains lazy per section and adds no
  polling or extra hub reads; the only reads for the navigation are the
  registry's static titles/labels. Verified by code review and bundle/build.
- SC-01: Registry unit tests assert all 13 sections are grouped once and in
  order; `Settings.spec.ts` verifies categories, tabs, deep links and keyboard;
  `layout.spec.ts` passes desktop axe and desktop/phone overflow sweeps for all
  sections; affected browser suites pass with results recorded in `plan.md`.

## Entities and external interfaces

No backend entities, API/WS/MQTT/MCP schemas or persistence change. Frontend
interfaces affected:

- `frontend/src/components/hub/settings/sections.ts` is the single registry:
  category definitions/labels, section→category assignment, grouped ordering,
  section resolution/aliases and query values. The public `SettingsSection`
  shape keeps its stable `id`, `title`, `icon`, `content`; the category field
  gains category ids (`browser`, `devices`, `hub`, `services`).
- `frontend/src/components/hub/settings/Settings.vue` renders the category
  navigation and section tabs from the registry and keeps `?section=` as the
  only selection state.
- `frontend/src/composables/useGlobalSearch.ts` reads category labels for
  setting result descriptions/keywords; no transport or result ranking change.
- `frontend/src/components/hub/settings/*Section.vue` content components and
  dialogs (`GroupsSection.vue`, `DeviceGroupsDialog.vue`, etc.) are reused
  without behavior changes.
- URL contract: `?section=<id>` values stay unchanged; Appearance remains the
  clean-URL default; no aliases are removed.

## Questions and assumptions

- Q1 — Is the proposed four-category map the right balance? Resolved by
  maintainer choice: **This browser** (2), **Devices** (4), **Hub** (4),
  **Services** (3), with Notifications remaining under Services.
- Q2 — Should **Groups** be only a **Devices** tab, or should its single button
  move into **Device defaults**? Resolved by maintainer choice: keep a
  **Groups** tab under **Devices** so existing `/settings?section=groups` links,
  discoverability and spec 144's canonical manager remain intact while removing
  it as a standalone top-level row.
- A1: Dropping the old rail's per-section status captions (AC-10) is acceptable
  because those values remain in each section body; this is a navigation
  simplification, not an information removal.
- A2: Category labels are user-visible and will become global-search setting
  descriptions (`"Devices settings"`, etc.); update those tests rather than
  preserving the old two labels.
- A3: The new hierarchy is navigation only; no migration/recovery is needed
  because no data is stored.
