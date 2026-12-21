# Spec: Device groups for filtering and reusable room/group views

ID: 140 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Users want to organise devices into named groups such as “Attic” and “Living room”
and filter the Devices lens by those groups. The grouping should be reusable by
other surfaces (for example panels) rather than being trapped inside one page.

Selected direction (2026-12-20):

- **Dedicated device groups**, not a projection of Home dashboard cards.
- **One group per device**, with ungrouped devices remaining valid.
- **Manual names and manual assignments** by the user; no automatic room
  inference from device names or Home placements.

Proposed unified relationship (recommended):

- **Groups are the single source of truth for device allocation.**
  Group identity, name, ordering and the device-to-group assignment live once
  and are used by the Devices filter, device views, Home bindings and later
  panel views.
- **Home remains a curated presentation, not a group dump.**
  A Home block may reference a group for its stable identity, heading and
  order, but Home only renders the explicit cards placed in that block. Adding a
  device to a group or adding a group never automatically adds cards or a Home
  section. A group can exist with no Home block, and a Home area can show a
  chosen subset (or only certain exposes) of a group's devices.
- **Groups management is one master-detail surface.**
  Manage group creation, rename, deletion/reorder and per-device allocation in
  one place; entry points from Home and the Devices lens open the same surface
  rather than duplicating editing. Device pages may offer a quick assignment
  control backed by the same model.
- **Existing Home areas migrate without losing curation.**
  Suggested migration: create a group for each existing Home area using the
  same stable/display name; assign a device only when it appears in exactly one
  Home area, otherwise leave it ungrouped for manual resolution. Existing
  Home placements remain unchanged.
- **Deleting a group is non-destructive.** Devices return to Ungrouped; Home
  cards are preserved (a Home block that referenced the group keeps its cards
  and becomes an unbound layout block or is explicitly confirmed by the user).

Current code facts:

- `Home` already has named areas (`HomeBlock.kind === 'group'`) stored in the
  revisioned private `HomeLayout`, but they contain **card placements**
  (device+expose or integration cards), not a canonical device-to-room
  membership. A device can have cards in several areas or in no area, and
  removing a Home card removes that area link.
- Panel mode derives its room pages from those Home blocks/cards
  (`homePanelBlocks`, `homeDeviceGroup`) and the legacy `dashboardGroups`
  compatibility projection.
- The Devices lens has URL-backed filters `q`, `status`, `protocol`, `power` in
  `DeviceFilters`/`filterDevices` (`frontend/src/domain/network.ts`) and a shared
  `DeviceFilterBar`; adding a group filter is a natural extension once membership
  has an owner.
- Device settings are persisted separately per device; app-level settings are
  persisted in the hub app config. There is no existing dedicated device-group
  model.

In scope (implemented first slice):

- A named grouping of devices that the Devices lens filters by (cards and
  table toolbar), with **All groups** / **Ungrouped** and URL-backed filter
  state for deep links/reloads.
- One authoritative membership model with deliberate Home area bindings and a
  curated Home layout; Panel reuse is deferred.
- Accessible management of group creation/rename/removal/reorder and manual
  device membership; mobile and desktop layouts; empty-group behavior.
- Migration from existing Home areas without changing Home cards.

Out of scope:

- Changing device availability/automation semantics or using groups as an
  automation/command input.
- Replacing Panel room pages in this slice; the group model is reusable for a
  later Panel selection slice.
- Automatic room inference from device names or Home placements.

## Scenarios and acceptance

### US-01 — Filter Devices by group (P1)

- AC-01: Given devices grouped into “Attic” and “Living room”, when the user
  selects “Attic” in the Devices filter, then only devices in that group are
  shown and the filter is reflected in the URL so reload/back links keep it.
- AC-02: Given a device in no group, when “Ungrouped” is selected (if offered),
  then only ungrouped devices are shown; “All groups” restores the full list.
- AC-03: Search, status, protocol and power filters compose with the group
  filter; clear filters restores all defaults; the filter count/summary includes
  an active group filter.

### US-02 — Manage groups without duplicating device truth (P1)

- AC-04: Given the management surface, when a group is created, renamed, removed
  or a device membership changes, then all pages see the change after the
  accepted save and removing a group never deletes or disables a device.
- AC-05: Given a device name/ID change or a group rename, then membership
  survives because it is keyed by stable device/group identity, not labels.
- AC-06: Given a save failure or stale revision, then accepted state is kept,
  the user sees the error, and no partial membership is silently committed.
- AC-07: Given a user with no groups, then the Devices filter stays usable and
  existing filtering behavior is unchanged.

### US-03 — Reuse grouping in panels and Home (P1/P2)

- AC-08: Given the chosen source of truth, then Home areas, Devices filtering
  and Panel pages agree on device membership (or the deliberate difference is
  documented and visible).
- AC-09: Given existing Home areas/legacy dashboard groups, then the rollout
  preserves them without silently dropping placements or renaming rooms.
- AC-10: Given a group has devices not placed on Home, then the user can still
  find them in the Devices lens and, if enabled for panels, in the chosen
  panel grouping.

## Requirements and success

- FR-01: Define one authoritative group membership contract with stable IDs,
  ordered names, duplicate-name validation and device membership rules.
- FR-02: Extend `DeviceFilters`/`filterDevices` and the Devices toolbar with a
  group selector, URL query support and mobile filter panel support.
- FR-03: Provide management UI and persistence (separate save or existing
  settings boundary as decided), with revision/error handling matching existing
  patterns.
- FR-04: Document and, where appropriate, migrate the relationship to Home
  areas and Panel room pages.
- NFR-01: No device command/automation/availability behavior changes; no
  household identifiers added to logs/docs/fixtures.
- NFR-02: Accessible labels, keyboard operation, no colour-only status, no
  horizontal overflow at 360/390/1280 px.

## Entities and external interfaces

Candidate models:

- **A — Derive from Home areas:** `HomeLayout` groups remain the only source;
  derive `device_id` membership from device cards in each area. Minimal work,
  no new storage, but devices without Home cards cannot be grouped and deleting
  a dashboard card changes the filter.
- **B — Dedicated device groups:** persist named groups (e.g. hub app config or
  a revisioned layout endpoint) with stable group IDs and device IDs; Devices
  filter reads them; Home/Panel can later consume them or keep separate layouts.
  Clean ownership, needs a contract/migration and management UI.
- **C — Unified room/group model:** make groups the canonical source and have
  Home areas/panel pages reference group IDs. Best long-term reuse, highest
  migration/refactor cost because Home placements and panel visibility are
  card-level today.

## Questions and assumptions

Resolved:

- Q1 — Source of truth: resolved by user — **dedicated device groups** (option
  B), independent of Home card placements.
- Q2 — Membership: resolved by user — **one group per device** plus Ungrouped.
- Q3 — Assignment style: resolved by user — **manual group names and manual
  per-device assignment**; no automatic inference.

Resolved for the first slice:

- Q4 — Management entry point: one canonical master-detail **Groups** dialog
  opened from Home and the Devices lens. Mutations use the same authenticated
  session, CSRF marker and revision fence as Home.
- Q5 — Panel reuse: defer Panel changes; keep Panel on Home cards. The group
  data model is reusable for a later Panel selection slice.
- Q6 — Persistence shape: one private revisioned `DeviceGroupsLayout` aggregate
  in the settings cache (groups, ordered names, one-group-per-device
  assignments) served by `GET/PUT /api/groups`. Home blocks gain an optional
  `group_id`; group saves atomically sync bound Home names/bindings and clear
  deleted bindings while preserving cards.
- Q7 — Naming and limits: flat groups; case-insensitive unique, trimmed names,
  max 60 runes and no control characters; max 50 groups and 2,000 assignments;
  explicit `Ungrouped` and `All groups` filters.
- Q8 — Group deletion UX: confirm and state how many devices return to
  Ungrouped; Home cards are preserved and the bound block becomes an unbound
  local area.

First slice scope: revisioned group aggregate + migration from existing Home
areas, Home `group_id` binding and name/rename integration, Devices lens Group
filter with URL state, shared master-detail manual management dialog, and
frontend/backend tests. No Panel/automation/command behavior changes.

## Selected group management UX

A single master-detail **Groups** dialog, not scattered inline editing:

- Header: “Groups”, device/group counts, and Close. **New group** creates a
  group with inline validation in the left rail.
- Left rail: **All devices**, ordered groups with per-group counts and
  move up/down controls, then pinned **Ungrouped**.
- Detail pane: selected view title; for a group, rename inline and delete with
  confirmation showing how many devices return to Ungrouped; searchable device
  list with a single **Group** select per device (All groups/Ungrouped included).
  Changing a device’s select moves it atomically; errors revert visibly with a
  Reload action.
- Feedback: inline validation for duplicate/empty names, group delete
  confirmation, stale-revision reload message, busy state and aria-live status.
  Mobile stacks the group selector above the device list; every action is
  keyboard/button accessible, never drag-only.
- Entry points: a **Groups** button in the Home header and the same button in
  the Devices lens toolbar open the identical dialog.
- Home editor: New area creates the bound group as well as the Home block;
  renaming a bound Home area renames its group; deleting a Home area keeps the
  group. Home still shows only explicitly curated cards/tiles.
