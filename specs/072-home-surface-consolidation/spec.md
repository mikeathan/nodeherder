# Spec: Home surface consolidation

ID: 072 | Status: Implemented (review recorded) | Owner: engineering | Updated: 2026-12-02
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The household has four ways into the same data and three of them answer overlapping questions.

Observed 2026-12-02 in `frontend/src`:

- **Overview** (`/overview`, `components/overview/OverviewPage.vue`) judges: verdict, three ranked
  actions, health line, activity. Its own copy says “What needs you, in order”.
- **Home** (`/groupdashboard`, `components/home/GroupDashboard.vue`) controls: editable areas and
  tiles. It already computes `overviewIssues(...)` for a status strip that links to Overview
  (`GroupDashboard.vue:97–114`). Both pages therefore rank the same issues.
- **Devices** (`/devicedashboard`, `components/dashboards/DeviceDashboard.vue`) and **Device list**
  (`/devicelist`, `components/device-list/DeviceList.vue`) are the same inventory in two layouts,
  each with its own header and a “Cards / Device list” round trip.
- **Panel** (`/panel`, `components/panel/PanelMode.vue`) already renders `home.layout` through
  `homePanelBlocks`/`homePanelItems`; it is a wall-scale display of Home, but navigation, Home's
  header and the default-view list treat it as a peer destination.
- Navigation lists Overview, Home and Devices separately (`shell/navigation.ts:22–24`) and Panel
  sits in the sidebar footer. Nine routes can be pinned as a default view
  (`domain/default-view.ts:4–7`), including both device layouts and Panel.

The cost is not one bad screen; it is that the user must remember **which page owns the truth for
a given question**, and the app answers “is the house OK?” in two places with different levels of
actionability.

**Goal:** reduce the primary surface set from four destinations to **one landing with views plus a
display mode**, without removing capability, without changing device truth, and without making
the wall panel feel like the desktop app squeezed onto a tablet.

**In scope:** routing and redirects, navigation, Home page structure, the Overview content as a
view, device cards/table as one view, Panel entry/exit and naming, default-view options, mobile
layout of the affected screens, tests and mocks.

**Out of scope:** device/entity semantics, freshness policy, command routing, automation engine,
notifications, integrations, Assistant, Settings sections, Panel night/essentials tuning, and any
backend contract.

## Scenarios and acceptance

The direction is selected ([ADR-006](adr-006-home-surface-consolidation.md)): **A — one Home, three
lenses**. Acceptance below describes A; B/C remain recorded alternatives.

### US-01 — One landing (P1)

Independent verification: browser specs for Home and each lens; direct URL navigation.

- AC-01: Given a signed-in user with no pinned start view, when they open `/`, then they land on
  the Home page with the **Rooms** view and a single `<h1>`.
- AC-02: Given the Home page, when they switch to All devices or Needs a look, then the content
  changes without a full reload and the URL records the view (`?lens=devices|attention`).
- AC-03: Given a lens URL, when it is opened directly or reloaded, then the same lens and filters
  render.
- AC-04: Given the attention view is open, then the verdict appears once (not twice), and the
  page's other status/progress elements do not repeat it.

### US-02 — One device inventory (P1)

Independent verification: unit tests for filter/sort/URL mapping; browser specs for cards, table
and filters.

- AC-05: Given the All devices lens, when the user switches between cards and table, then the same
  filtered, sorted devices render and the layout is stored in the URL (`layout=cards|table`).
- AC-06: Given `?lens=devices&status=offline`, then the status filter is preselected and the count
  reflects it; `q` search behaves the same.
- AC-07: Given an ESPHome management or add-device action, then it remains available from the
  devices lens with the same dialogs and behaviour.
- AC-08: Given the old `/devicedashboard` or `/devicelist` URL, then it redirects to the equivalent
  lens, preserving `status`, `q`, `protocol` and `power` where present.

### US-03 — Attention stays visible without a separate page (P1)

Independent verification: browser specs for the attention lens and tab badge; unit coverage of
issue counts already exists in `domain/overview`.

- AC-09: Given issues exist, then the Needs a look tab shows the count and the attention lens
  shows the verdict and breakdown; Rooms and Devices show no duplicate status banner. Given zero
  issues, the attention lens shows one all-clear sentence with snapshot time.
- AC-10: Given more than three issues, then the attention view shows three ranked items and a
  “show N more” path; ordering matches the existing `overviewIssues`.
- AC-11: Given `/overview` or a notification link to it, then it lands on the attention view
  without a 404.
- AC-12: Given the user was on a Device page opened from attention, then Back returns to the
  attention view, not the Rooms view.

### US-04 — Panel becomes a mode (P1)

Independent verification: existing panel browser suite adapted; direct `/panel` link.

- AC-13: Given Home or a room, when the user chooses Panel mode, then the wall display opens on the
  same room/area and returns to the originating view on exit.
- AC-14: Given `/panel` is opened directly, then it still renders the wall display, including
  night, essentials, status page and large targets.
- AC-15: Given the default-view chooser, then Panel is one start-view option and is not listed twice for the
  same screen.
- AC-16: Given the sidebar, then Panel mode is not a primary destination; it is reachable from the
  Home header, which carries the return context.

### US-05 — Mobile and keyboard (P1)

Independent verification: 390/360 browser specs; keyboard walkthrough; reduced motion.

- AC-17: Given 390 px, then the lens selector scrolls or wraps without horizontal page scroll, the
  attention tab and count do not push rooms below a full viewport, and the menu still reaches all destinations. In the All devices lens, search and filter controls are collapsed by default behind a
  labelled summary; deep links with active filters open them.
- AC-18: Given keyboard-only use, then the lens tabs are operable (arrow keys optional, Tab works),
  the active tab is announced, and focus stays visible after a lens switch.
- AC-19: Given `prefers-reduced-motion`, then lens and panel transitions do not animate.
- AC-20: Given the attention view on mobile, then the three actions and counts render without
  horizontal scrolling.

### US-06 — Start view and old defaults (P2)

- AC-21: Given a stored default view of Overview, Home, Devices, Device list or Panel, then it
  resolves to the nearest new destination (attention, rooms, devices, devices table, present) and
  the stored value is migrated once.
- AC-22: Given an invalid or blocked storage value, then the app falls back to Rooms and navigation
  still works.

## Requirements and success

- FR-01: MUST make Home the single primary landing with Rooms, All devices and Needs a look views;
  acceptance AC-01–04.
- FR-02: MUST unify device cards and table behind one route/view with URL-addressable layout and
  filters; AC-05–08.
- FR-03: MUST preserve the existing issue ranking; the attention tab badge and lens are the only
  Home-level status entry; AC-09–12.
- FR-04: MUST present the existing Panel as a display mode of Home, with `/panel` compatibility;
  AC-13–16.
- FR-05: MUST support mobile/keyboard for the new views, including a compact All devices filter
  control on phones; AC-17–20.
- FR-06: MUST migrate stored start views and keep old deep links working; AC-21–22.
- NFR-01: View switching MUST be client-side only (no new HTTP/WS subscriptions) and MUST not
  refetch device state.
- NFR-02: The change MUST NOT add a runtime dependency, change device command semantics, or
  duplicate the issue/filter derivation.
- NFR-03: Layout MUST meet the existing no-horizontal-scroll suite at 320/390/768/1280 and keep
  Panel targets and night behaviour unchanged.
- SC-01: The existing Overview, Devices, Panel, Home and layout suites pass after adaptation, with
  new cases for lens URLs and redirects; exact commands and results recorded in the plan.

## Affected surfaces

`router/index.ts`, `types/router.ts`, `shell/navigation.ts`, `shell/NavSidebar.vue`,
`ui/DefaultViewButton.vue`, `domain/default-view.ts`, `components/home/GroupDashboard.vue`,
`components/home/HomeAttention.vue`,
`components/home/DevicesLens.vue`, `components/panel/PanelMode.vue` (entry/exit only),
`components/device/DevicePage.vue` (fallback back link), e2e `overview`, `devices`, `panel`, `home`,
`layout`, `DeviceDashboard` suites, and `useDefaultView`/navigation unit tests. The former
`OverviewPage.vue`, `DeviceDashboard.vue` and `DeviceList.vue` were removed after their content
moved into the Home lenses.

## Entities and external interfaces

No backend entity or transport change. Browser contracts: routes and query parameters
(`lens`, `layout`, `status`, `q`), `nodeherder_default_view` storage, and existing
`nodeherder_panel_room`/night/essentials keys — all presentation-only. `/panel` remains an alias so
wall-bookmarks keep working. No household data is added to storage.

## Questions and assumptions

- **Q-01 (resolved 2026-12-02):** A — one Home with Rooms, All devices and Needs a look, and
  Panel mode as the wall-tablet display. Evidence: selection mocks (removed after the decision); decision:
  [ADR-006](adr-006-home-surface-consolidation.md). A pulse variant and C (room-first) remain
  recorded alternatives if A proves too heavy or rooms become dominant.
- **Q-02 (resolved for implementation):** the attention view is labelled “Needs a look”; the word
  “Overview” survives only in the `/overview` compatibility redirect.
- **Q-03 (resolved for implementation):** Devices is not a navigation item; it is the All devices
  lens of Home. Device detail keeps the Home item active.
- **Q-04 (resolved for implementation):** `/panel` remains the canonical wall route and the “Panel mode” label
  was restored after review; entry/exit and the return context changed, night/essentials did not.
- **Q-05:** room-first C would need a room identity/URL; deferred with C.

## Implementation result (2026-12-02)

Follow-up: the Home pulse banner was removed after owner review; the Needs a look tab badge is the
only Home-level entry, avoiding a duplicate status block on Rooms and Devices. The All devices
filters now collapse behind a summary row on phones and open automatically for filtered deep links.

Implemented as A with three recorded adjustments: `/groupdashboard` stays canonical with `/home`
as an alias; start views include `attention` and `devices-table`; and Panel mode returns to the
exact Home lens that opened it via a validated `returnTo` query. Old routes redirect, and the
affected Jest/Playwright suites, build, lint and type-checks pass. See the
[plan traceability](plan.md#traceability-and-verification) and the recorded verification above.
