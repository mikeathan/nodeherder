# Spec: Home clean cards and custom group icons

ID: 161 | Status: Draft | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: both

## Problem and scope

Home Quiet Grid cards still carry visual noise rejected in review: a small sensor icon is repeated
in the card header as well as beside the value, every card shows a chevron even though the card
opens the panel, section headers show status pills such as "All good", and card footer status
notes compete with the reading. After a restart most cards show an issue, creating a patchwork of
outlines and labels. Group headers also always use the same Home glyph; operators want to choose
a representative icon per group in the Groups settings dialog.

In scope:

- Cards show the sensor name only in the header; one icon beside the value; no chevrons.
- Section headers drop status badges; issue state is communicated by a very faint card tint
  (4% amber for warning/transient/offline-style issues, 5% danger for an active alarm) plus a tiny
  non-text clock/alert glyph so status never relies on colour alone. Active alerts keep the Open
  action in the value row.
- Card header/value spacing increases so the label is not cramped against the reading.
- Canonical device groups gain an optional bounded icon token, editable in the Groups settings
  dialog; bound Home areas mirror it. Unknown or missing tokens fall back to the Home icon.
- Spec 160's section-badge and card-footer-note requirements are superseded for Home cards.

Out of scope:

- New icon assets beyond the built-in MDI-backed icon set; free-form uploads.
- Changing the Device Groups assignment model or Panel mode controls.
- Unrelated Home layout persistence or drag/drop semantics.

## Scenarios and acceptance

### US-01 — Clean, quiet reading cards (priority P1)

Independent verification: Playwright Home/EntityTile/panel suites + Jest domain/home.

- AC-01: Quiet cards render only the sensor label in the header (no `q-label-icon`), and exactly
  one icon beside the value. No chevron/arrow button is rendered on any card, and clicking any
  non-control part of the card opens the reading detail dialog.
- AC-02: Section headings render the group mark, name/title, count and Focus action only; no
  "All good" or issue status pill is rendered. Card footer status notes are removed.
- AC-03: Non-neutral readings get a faint 4% amber surface tint (including muted
  offline/unavailable/disabled/unknown states) or 5% danger tint for an active alarm, plus a small
  clock/alert/offline-style glyph in the header as a non-colour cue. Active alerts keep the inline
  Open action. Normal cards keep the neutral surface. Screen readers receive the status through
  the card accessible name and hidden status text.
- AC-04: Cards have a minimum height of 86px with at least 11px spacing below the header before
  the value row, and compact cards still fit without overflow at 360/390/1440 widths.

### US-02 — Custom group icons in Groups settings (priority P1)

Independent verification: Go settings/API tests, Jest groups/contracts, Playwright
DeviceGroupsDialog + Home reload.

- AC-05: A device group has an optional icon token validated at backend, contract and UI ingress
  (bounded lowercase slug); missing/unknown tokens fall back to `home`. The token round-trips
  through groups API, Home layout export/import and cache ETags.
- AC-06: The Groups dialog exposes an accessible icon picker for the selected group using the
  built-in group icon set; selecting an icon saves through the existing revision-fenced groups
  transaction and updates the group list/mark.
- AC-07: Saving a group icon propagates to bound Home areas (like group rename), so Home section
  headers, Focus header and switcher show the chosen icon after reload. Unbound/card blocks reject
  an icon and keep the Home default.
- AC-08: Group icon changes preserve existing devices, cards, assignments, ordering and names.

## Assumptions and resolved questions

- **Resolved:** Icon is chosen in the canonical Groups dialog (All devices → Manage groups /
  Settings → Groups); bound Home areas inherit it via existing backend `syncHomeGroups`.
- **Resolved:** Backend validates the icon as an empty or lowercase `[a-z][a-z0-9-]{0,31}` token;
  the frontend icon registry owns the token-to-glyph map and falls back to `home`.
