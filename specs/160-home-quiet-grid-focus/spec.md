# Spec: Home Quiet Grid sections and Group Focus

ID: 160 | Status: In progress — Quiet Grid/Focus UI + editor migration landed; browser verification pending | Owner: agent draft for maintainer review | Updated: 2026-12-30
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Home → Rooms currently renders every area with the same enclosing panel and the same tile grid.
All cards look equally important, card order decides which reading appears first, and the site
theme's kind/status colours are mixed with hand-picked hues. The approved replacement is the
theme-aware Quiet Grid v3 design in `designs/home-redesign/theme-aware/`:

- **Rooms (Home sections):** each group is an open section (heading + status badge on the canvas,
  no box around the group) with cards of mixed size/role on a 12-column grid.
- **Group Focus:** a panel-like drill-down showing one group's readings only, using the same
  type scale and card roles as Home (no zoomed-in billboard type).
- **Themes:** every colour, radius, shadow and control height comes from existing
  `--nh-*` tokens (`tokens.css` / `themes.css`); no hard-coded palette in the new UI.

In scope (full feature):

- Persist one optional per-card presentation size on device cards: `featured`, `tall`,
  `compact`, `wide`; omitted means auto. At most one `featured` card per group block.
- Resolve card roles in one pure domain module from the persisted size plus the reading's kind:
  featured graph card, tall short-value card, standard tile, safety trio, glance strip, integration
  cards. Dragging/reordering never changes a card's size.
- Edit-mode Size control alongside the existing placement dialog; moving a card preserves its size.
- Replace the Rooms read-only rendering with the token-based Quiet Grid sections; add the focus
  action on section headings and a `/groupdashboard?focus=<groupId>` focus view with a group
  switcher. Keep existing edit drag/drop and dialogs working; remove components replaced by the
  new section/card components once unused.
- Only token-based styles; verify light/dark and at least two themes in browser geometry checks.

Out of scope:

- Backend history/metrics APIs, new forecast/alert providers, changing device/expose truth.
- Changing Home layout version number or breaking existing v1 layouts/exports: `size` is optional.
- Panel mode layout changes beyond linking the focused group.
- The unrelated `specs/155-scenes-and-action-groups` worktree changes.

## Scenarios and acceptance

### US-01 — Size is explicit, persisted and order-independent (priority P1)

Independent verification: Go `models/settings` tests, frontend domain/contract/export tests and
`MoveCardDialog`/editor Jest tests.

- AC-01: Given a device card with `size` omitted, when read/saved, then the card remains valid and
  behaves as auto; existing layouts, local export/import and legacy migration need no changes.
- AC-02: Given a device card in a group, when the operator chooses `Featured`, `Tall`, `Compact`
  or `Wide` in the placement dialog and saves, then the size is persisted, survives reload/move,
  and a second `Featured` card in the same group is rejected by backend and frontend validation.
- AC-03: Given any non-device card or unknown size value, when submitted, then the layout is
  rejected as invalid; integration/presence/overview cards never carry a device size.
- AC-04: Given reordered cards or groups, then no card's resolved role/size changes solely because
  its index changed.

### US-02 — Quiet Grid sections replace boxed room tiles (priority P1)

Independent verification: new `domain/home/quiet` Jest tests and desktop Playwright Home geometry
in light/dark themes.

- AC-05: Each group renders as an open section with heading, count and status badge; no enclosing
  group panel radius/background remains in read-only Rooms view.
- AC-06: Featured/tall/compact/glance/status cards use the token-based Quiet Grid surfaces,
  Figtree typography and `--nh-kind-*` / `--nh-ok|warn|danger|info` colour roles; binary sensors
  never render charts.
- AC-07: Fresh online tiles do not show relative timestamps; stale/offline/not-reporting readings
  keep one compact warning chip. Critical alarm/leak/smoke states escalate visibly with non-colour
  cues and an alarm action where applicable.
- AC-08: Themes (Fleece light/dark, Graphite dark, Ember dark at minimum) change every surface,
  accent, status and kind colour without page-specific hex values; no horizontal overflow at
  390/1024/1280/1440/1680 widths.
- AC-09: Edit layout still supports reorder, transfer, add/remove, rename/delete, import/export and
  keyboard handling; replaced components are deleted rather than left as dead exports.

### US-03 — Group Focus shows one group only (priority P1)

Independent verification: Playwright focus flow and domain tests.

- AC-10: Every section heading exposes a labelled Focus action; activating it navigates to the
  focus view for that group (URL keeps the group), which renders only that group's readings, a
  back link to all rooms, and a switcher for the other groups.
- AC-11: Group Focus renders the focused group on a bounded 4-column grid (max ~65rem): featured
  spans 2×2, tall 1×2, wide 2×1, and compact/status/safety 1×1; compact cards use the same
  ~72px row and type scale as Home, not enlarged two-row billboards. On narrow screens the grid
  collapses to two columns with featured/wide spanning both.
- AC-12: Focus lists only the cards placed on Home for that group in their curated order; it does
  not append device-group-only or unplaced sensors. Canonical Device Group membership remains owned
  by the Device Groups dialog.
- AC-13: `Panel mode` from focus keeps the focused group; returning to Home restores sections.

### US-04 — Read-only layout parity and calm card colours (priority P1; follow-up 2026-12-30)

Independent verification: Playwright Home geometry/order checks in view and edit modes, theme checks.

- AC-14: Rooms view and Edit layout place the same blocks in the same order and columns at every
  supported width; switching Edit layout/Done does not move or resize a block. Non-panel
  integration tiles and standalone device cards fill their block width (no per-type
  `max-inline-size` cap), and integration cards use their natural height without reserving empty
  grid rows.
- AC-15: Card surfaces are neutral `--nh-surface` in both view and edit modes. Sensor-kind hues
  (`--nh-kind-*`) appear only as quiet icon glyphs and chart strokes; normal numeric/binary
  readings never wash the whole card. Stale/open readings use a very soft 4% amber wash and a
  footer note (no amber outline or pill); starting/unavailable stay neutral; active alarms keep a
  red border/chip and faint danger wash. Card status treatment follows the same rules on Home edit
  tiles, All devices cards and integration inventory cards; the safety trio is compact 1-row.
- AC-16: The same reading has the same surface treatment in Rooms and Edit layout, in light and
  dark modes across the standard themes.

## Assumptions and unresolved questions

- **Resolved:** card size belongs to the placement (not the source) and is optional in the v1
  layout DTO; default auto is computed, never written implicitly.
- **Resolved:** size changes are made in the existing move/placement dialog instead of a new
  dialog, to keep one accepted transaction and avoid extra edit chrome.
- **Resolved (superseded 2026-12-30):** Group Focus no longer appends every measurement expose of
  devices assigned to `group_id || block.id`; it shows only the cards placed on Home for that group.
  Canonical Device Group membership remains owned by the Device Groups dialog.
- **Resolved:** featured/focus numeric cards request one bounded 24h history series through the
  existing shared queue and degrade to value-only when history is missing or fails.
