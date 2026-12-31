# Spec: Decouple Home sections from Device groups

ID: 162 | Status: Draft | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: both

## Problem and scope

Home sections and Device groups are separate concepts but remain partially coupled: creating or
renaming a Home section also creates or renames a Device group, saving Device groups mirrors
name/icon onto Home, and group icons are editable only through the Device groups dialog. Home
sections already own explicit card placements and can contain devices, integrations and other
cards, so this coupling blocks mixed custom sections and creates surprising cross-screen edits.

In scope:

- Home sections are independent presentation groups owned by the Home layout: custom name, icon,
  order, arbitrary cards; create/edit/delete happen only in Home edit.
- Device groups remain the device assignment and All devices filtering concept; create/rename/
  icon/delete/assign happen only in the Device groups settings dialog and never mutate Home.
- Home section dialog gains an icon picker. Existing 12 room/group icons plus four general section
  tokens: `services`, `climate`, `weather`, `alerts`; unknown/missing tokens fall back to `home`.
- One-time migration keeps existing Home section names/icons unchanged and drops legacy Home
  section `group_id` bindings; initial Device-group bootstrap from legacy Home sections only seeds
  sections that contain devices.
- User-facing wording: Home says **sections**; Device group surfaces say **device groups**;
  Focus, Devices filter, Add tiles, delete confirms and Settings copy reflect the separation.
- Home integration placements become compact 6×1 device-style tiles: separate readings for weather
  current, High / Low, Rain chance and UV max; each bin collection; Air quality, PM2.5, PM10 and
  Pollen; Alerts and Fuel prices remain single compact status/headline tiles. Cards show short
  labels and values only (no descriptions or origin paragraphs); clicking opens the full result.

Out of scope:

- Adaptive/wider Home sections, arbitrary section-sized layouts, or integration card size controls.
- Changing Panel mode's detailed integration tile, which keeps its existing layout.
- Changing device assignment/filter semantics, Device group storage, or removing legacy
  DashboardGroup compatibility APIs.
- Labels, floors, favorites or generated Summary sections.

## Scenarios and acceptance

### US-01 — Home owns its sections (priority P1)

Independent verification: Go settings/API tests, Jest home/contracts/group tests, Playwright
Home + DeviceGroupsDialog specs.

- AC-01: Home → Edit layout exposes **New section**; creating a section saves only the Home layout
  (no Device group is created). The dialog edits name and icon; section creation/reordering/deletion
  and card add/move/drag continue to save through the Home layout revision fence.
- AC-02: Home section edit headers show the section's own icon; the pencil opens **Edit section**
  prefilled with name and icon; Save changes updates only Home. Delete confirm says **Delete
  section** and states devices, integrations, saved results and device groups are kept.
- AC-03: Home sections accept an optional bounded icon token with no group binding. Card blocks
  still reject icons. Section names remain unique case-insensitively. Wire parsing ignores legacy
  `group_id` on group blocks while preserving name/icon; card blocks reject one.
- AC-04: Existing Home section names/icons survive loading old persisted/wire layouts that contain
  `group_id`; subsequent Home saves omit `group_id`. Section icon picker offers the original 12
  group icons plus `services`, `climate`, `weather`, `alerts`, with accessible names/pressed state
  and default `home`.

### US-02 — Device groups are independent (priority P1)

Independent verification: Go settings/API tests, Jest domain/component tests, Playwright
DeviceGroupsDialog + Settings + DevicesLens specs.

- AC-05: Saving Device groups (name, icon, delete, assignments) never mutates Home sections or
  their cards/names/icons; saving Home never requires or normalizes against a Device group.
- AC-06: Device groups remain created/renamed/icon-changed/deleted only in the Device groups dialog;
  icons remain limited to the original 12 group tokens. Device group delete confirm states devices
  return to Ungrouped and Home sections/cards are kept.
- AC-07: Settings › Devices tab/section is **Device groups** with copy explaining it filters All
  devices and Home sections are separate, plus a pointer to Home → Edit layout. The All devices
  filter label is **Device group**, its shortcut is **Manage device groups**, and the dialog title,
  rail heading, help, footer and delete copy use Device groups terminology.
- AC-08: On a fresh bootstrap with no saved Device groups, initial groups derive only from Home
  sections that contain device references (devices assigned when present in exactly one such
  section); integration-only or empty sections do not become Device groups. Once derived, later
  Home edits never rewrite stored Device groups.

### US-03 — Home wording and context (priority P2)

- AC-09: Home subtitle says `N sections · M tiles`; edit hint/empty state use section wording;
  Focus says **Section focus** and **Edit section**; Add tiles dialog title uses the section name.
  Device-card layout, Focus grid, Edit grid and drag behavior remain visually unchanged; integration
  cards follow US-05.

### US-04 — Home add-tile picker improvements (priority P2)

Independent verification: Jest picker domain tests, Playwright Home add-tile flow (desktop/mobile).

- AC-10: The Add tiles source selector labels the integration source **Integrations** (not
  “Integration results”); help/empty copy uses integration cards and never says “Integration
  results” in the picker.
- AC-11: Integration results are selectable with checkboxes (not radio buttons), and selecting
  multiple results adds one independent card per selected result in one action.
- AC-12: The source selector is a searchable combobox with a styled listbox, source icons, search
  filtering/no-match feedback, keyboard navigation (Arrow/Home/End/Enter/Escape), outside-click
  close and a focus-visible state; live device reports do not clear an open search/choice. Inside
  a dialog, Escape closes the open source list first and only then the dialog.

### US-05 — Split integration readings into device-style Home tiles (priority P1)

Independent verification: Jest integration presenter / home domain tests, Playwright Home
add-tile + edit + Focus flows on the isolated Go hub.

- AC-13: Integration cards inside Home sections and Focus render as compact 6×1 (Focus 1×1)
  device-style tiles using the Quiet Grid card frame, label/value hierarchy and semantic tones.
  They show only short labels and values/units/tags (no description, prose, origin paragraph or
  status paragraph). The whole non-editing card is one link to the integration result; edit mode
  shows the same tile without navigation and keeps remove/move/drag controls.
- AC-14: One integration placement represents one reading: Weather current, High / Low, Rain
  chance and UV max are independent cards; each saved bin service is its own card; Air quality,
  PM2.5, PM10 and Pollen are independent cards; Alerts and Fuel prices stay one compact
  status/headline tile. Missing values render an explicit unavailable/missing state, never zero.
- AC-15: Add tiles → Integrations offers each eligible reading with its own checkbox and adds one
  independent placement per selected reading. Existing persisted integration references (`weather`,
  `air_quality`, `weather_alerts`, `fuel_prices`, `waste_summary`, `waste_service`) remain readable
  and render as compact tiles without migration; `waste_summary` is retained for old layouts but is
  no longer offered as a new picker choice. Backend capability source admission and frontend
  reference parsing accept the new reading kinds.
- AC-16: Panel mode keeps its existing detailed integration card and row layout. Standalone
  integration blocks still span their existing masonry block width, with the compact tile inset in
  the section grid; existing card move/transfer/remove and export/import behavior stays intact.

## Assumptions and resolved questions

- **Resolved:** Approved review mocks define the exact visible UI copy and the 4 extra section icon
  tokens (services, climate, weather, alerts) marked as new in the picker.
- **Resolved:** Device groups keep their own icon picker and 12-token set; Home sections have their
  own icon token and picker.
- **Resolved:** Legacy `DashboardGroup` WS/API compatibility remains for old clients and export/
  import; it continues to adapt Home placements but does not mutate canonical Device groups.
- **Resolved (2026-12-31):** Option 3 — split integration readings as compact device tiles — from
  the theme-aware mocks under `designs/home-redesign/integrations/`. Card descriptions were
  explicitly rejected: cards remain small, show only available labels/values, and full detail is
  reached by clicking the card.
- **Resolved:** New reading references use distinct capability-owned kinds (for example
  `weather_rain`, `air_quality_pm25`); bin services continue to use `waste_service` with
  `service_id`. No new persisted reference field is introduced.
