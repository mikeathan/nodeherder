# Spec: Entity tile footer shows only report age

ID: 079 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: frontend Home entity tiles

## Problem, scope, exclusions

Entity tiles on the Home dashboard repeat the device's friendly name in their footer next to the
report age. The name is already truncated at most card widths (`Living roo…`, `TV power s…`), so
it adds noise without identifying anything useful, and it competes with the age for space.

Scope: `EntityTile.vue` footer only — remove the name and present the report age on its own,
cleanly. Exclusions: other Home cards, device tables, and the entity dialog keep their device
names.

## Scenarios and acceptance

- AC-01: Given a Home entity tile, then its footer never renders the device's friendly name.
- AC-02: Given a tile with a known `last_seen`, then the footer shows a clock icon and the
  relative report age ("just now", "3 min ago", …); hovering the age still reveals the exact
  timestamp.
- AC-03: Given a quiet or stale device, then the age keeps its warning/danger colour and suffix;
  given a device with no `last_seen`, the footer shows "No updates yet".
- AC-04: Given a phone-width viewport, then the footer fits without truncation or horizontal
  overflow, and the tile value is unchanged.
- AC-05: Given a screen reader, then the footer's age is announced with "Last seen" context, not
  as a bare time string.
- AC-06: Given a device that has been removed, then the tile shows no footer age line (no lone
  clock icon), keeping the existing "Device removed" value.

## Requirements and success

- FR-01: The tile footer MUST NOT include `friendly_name` or the device id.
- FR-02: The footer MUST keep `FreshnessLabel` as the single source of freshness state/colour.
- FR-03: The clock icon MUST be decorative (`aria-hidden`) and sized to the footer text.
- FR-04: No device state, command, freshness calculation or dialog behaviour may change.
- NFR-01: The tile's existing height/layout grid must not grow; footer stays one line.
- SC-01: The Home entity-tile browser spec passes on desktop and mobile.
