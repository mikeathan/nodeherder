# Spec: Compact offline and restored indication

ID: 112 | Status: Implemented (local checks; automated review passed; maintainer review pending) | Owner: engineering | Updated: 2026-12-11
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Spec 111 made restored and offline devices distinguishable, but its Home tile
treatment is too heavy for a two-column phone grid. The current `not-reporting` tile
adds an amber gradient wash, an inset rail, a coloured border, a `LAST KNOWN` pill and
a wrapping `Not reporting · last known …` sentence. On a 360 px phone the status text
wraps to four lines and clips the value. The device card still reads mostly as online
because only the small status chip and footer age change.

The maintainer prefers the pre-#156 flat tile. The requested outcome is that flat
layout plus one clear, compact state cue: a tinted icon and a coloured status line for
restored/starting states, the `Offline` value for confirmed offline, and a tinted card
icon with the existing text-and-icon status chip for device cards. Long labels must not
break the layout.

In scope: `EntityTile` and `DeviceCard` presentation; compact status copy and icons;
single-line overflow behaviour for labels, values and status metadata; accessible
status text; text-safe status colours for small labels and icon glyphs; Jest/browser
coverage at phone and desktop widths with long labels.

Out of scope: presentation-state semantics, restore grace periods, backend
availability or persistence, command gating, HTTP/WS/MQTT/MCP contracts, status-filter
and attention behaviour, dialog and panel layouts, and the `DeviceStatusChip` labels
(the existing text-and-icon chip stays the authoritative status label).

## Scenarios and acceptance

### US-01 — Restored/offline states are visible without a card wash (P1)

Independent verification: `frontend/e2e/EntityTile.spec.ts` at desktop and phone widths.

- AC-01: Given a device with `availability=unknown` older than the restore grace, when
  Home renders, then the tile keeps the last known value, has no gradient/rail/border
  wash, has no `LAST KNOWN` pill, and shows a warning glyph plus one short amber age
  (`38 min ago`). The accessible text names **Not reporting**.
- AC-02: Given a restored device inside the grace, then the tile shows the last value
  and a blue **waiting** status line; the accessible text names **Starting** and
  “Waiting for first report”.
- AC-03: Given `availability=offline`, then the tile shows **Offline** as the value,
  a red icon, and the last-seen age; it is not greyed/desaturated and does not look
  online. If no usable timestamp exists, the line says **last seen unknown** instead of
  a dash. The accessible text names **Offline** and the last-seen state.
- AC-04: Given a restored device without a usable `last_seen`, then the tile shows
  `—` and **no updates**, with no fabricated value.
- AC-05: Given an online device, then the tile keeps the pre-#156 flat treatment and
  its existing freshness hint/age behaviour.

### US-02 — Long labels and narrow tiles keep their layout (P1)

Independent verification: `frontend/e2e/EntityTile.spec.ts` with a synthetic long
expose label at 360/390 px and the desktop project.

- AC-06: Given a long expose label, when the tile renders at 360 px and desktop widths,
  then the label truncates with an ellipsis, the full label remains available in the
  title/accessible name, and the value/status line stays on one line.
- AC-07: The tile does not create horizontal page overflow and its status cue remains
  visible at 360/390 px and desktop widths.

### US-03 — Device cards clearly show non-online state (P1)

Independent verification: `frontend/e2e/DevicesLens.spec.ts` (cards and table row) and
the existing restored/unknown card flow.

- AC-08: Given a not-reporting or starting device, then the card keeps its flat
  surface, tinted header icon, text-and-icon status chip and last-known footer; it does
  not use a gradient wash or look like an online card.
- AC-09: Given an offline device, then the existing overlay, status chip and red icon
  make the state explicit; values remain hidden and controls stay unavailable.
- AC-10: Given a disabled or missing device, then the existing disabled/removed value,
  icon and command gating remain unchanged; the duplicate disabled meta label is dropped
  so the tile stays compact, and the missing value uses the text-safe danger token.

### US-04 — Semantics and accessibility stay safe (P1)

Independent verification: existing presentation unit tests and browser command assertions.

- AC-11: Non-online devices cannot be controlled; the presentation helper, grace
  periods and accessibility labels for **Not reporting / Starting / Offline / Unknown**
  remain unchanged.
- AC-12: No backend or wire contract changes; no new timers beyond the shared clock.
- AC-13: Status is conveyed by text/shape as well as colour: warning glyph for
  not-reporting, visible `waiting`/`no updates`/`Offline` text, and text-and-icon chips
  on cards.
- AC-14: Small status text meets WCAG AA contrast (4.5:1) and meaningful tinted icon
  glyphs meet 3:1 for tiles and tinted card states in both light and dark themes.

## Requirements and success

- FR-01: Replace the `EntityTile` wash/pill/duplicated status sentence with the flat
  layout and a compact icon + status-age line; acceptance: AC-01…AC-05, AC-13.
- FR-02: Apply the same flat status treatment to `DeviceCard` header/icon while keeping
  the existing chip/overlay/footer semantics; acceptance: AC-08…AC-10.
- FR-03: Contain long labels, values and status text with single-line ellipsis and
  expose the full label through `title` and the accessible name; acceptance: AC-06/07.
- FR-04: Keep command gating, presentation states, grace periods and wire contracts
  unchanged; acceptance: AC-11/12.
- FR-05: Use text-safe status colours for compact labels and meaningful icon glyphs;
  acceptance: AC-14.
- NFR-01: No layout overflow at 360, 390 and 1280 px; status text does not wrap.
- NFR-02: No new timers, requests or bundle dependencies; reuse `useNow`,
  `RelativeTime`, `FreshnessLabel`, theme tokens and existing icons.
- SC-01: Browser coverage for not-reporting, starting, offline and unknown tile states,
  long labels at phone/desktop widths, and the not-reporting card; Jest remains green.

## Entities and external interfaces

No HTTP/WS/MQTT/MCP or storage changes. `presentationStatus` and its labels remain the
frontend source of truth. The only shared addition is a short visible detail map for
`starting` and `unknown`, used to keep the status line compact; it does not change
labels or availability semantics.

## Questions and assumptions

- Q1 — Selected visual direction. Resolved by the maintainer’s attached mock and reply:
  keep the pre-#156 flat tile, add a tinted icon + coloured compact status line, and do
  not reintroduce the amber card wash. Owner: maintainer; 2026-12-11.
- Q2 — Non-colour cue. The attached mock used a clock for all states. This spec keeps a
  visible warning glyph for **not-reporting** so the state is not colour-only (FE-04);
  the remaining states use explicit text (`Offline`, `waiting`, `no updates`) or the
  existing text/icon chip. Owner: engineering; validate in review.
- Q3 — Long labels. Truncate with ellipsis rather than wrap; full name is available in
  the title and accessible name. Owner: engineering.
- Q4 — Contrast. Use `--nh-warn-strong`, `--nh-info-strong` and `--nh-danger-strong`
  for compact text and icon glyphs; the raw status colours remain for soft backgrounds
  and borders. Owner: engineering; verify in light and dark themes.
