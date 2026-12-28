# Spec: Positions history clarity, mobile layout and heatmap truth

ID: 152 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2026-12-27
Constitution: 1.0.0 (proposed) | Components: both (frontend primary; two backend read-side fixes)

## Problem, scope, exclusions

Device History → Positions (Player + Heatmap for recorded XY positions) works but is visually
noisy and desktop-first:

- The toolbar is a row of equal outline buttons that wraps into several rows on phones, and the
  shared View panel is expanded by default on Positions even though it is secondary.
- On a phone the canvas, range timeline and transport stack vertically with the transport far
  below the map, and dragging the map at 1× swallows vertical page scrolling.
- The player shows a clock and total distance but not the current recorded coordinates; a target
  near the sensor overlaps the Sensor label; there is no preview of the recording's path.
- The recordings rail rows omit position counts and do not reveal the selected recording when the
  selection changes outside the visible scroll area.
- The heatmap has no legend or visible loading state, keeps stale cells while a new range loads,
  refetches eagerly on mount and on every Player/Heatmap switch, and its tooltip calls stored
  movement-gated points "target-second samples".
- Correctness: the sessions endpoint truncates its oldest-first list to the *first* 500 entries,
  hiding the newest recordings; the browser deduplicates sample timestamps so multi-slot
  recordings undercount positions; the coverage headline counts capped payload samples instead of
  the recording's position count; switching views carries zoom across surfaces.

Outcome: a quieter Positions surface with the controls operators actually use (view, range,
play/pause, movement/recording stepping, speed, path, zoom/pan, grid/FOV/distance, recordings,
refresh), readable coordinates, a truthful heatmap, and a phone layout where the map and transport
stay together and page scrolling still works.

In scope:

- Positions toolbar, View panel default, layout/order, touch behaviour, mobile sizing;
- player coordinate readout, faint full-recording path preview, sensor label collision handling;
- recordings rail metadata and selection scroll;
- heatmap tooltip copy, legend, loading/stale handling, lazy loading, zoom reset/anchor;
- backend read-side truncation fix for sessions; browser sample-count and coverage-count fixes;
- unit and browser coverage for the changed behaviour.

Exclusions: recorder sampling/movement gate/retention; new API endpoints or query parameters;
skip-idle playback, export, deep links, dwell-weighted heat, zone occupancy playback, per-slot
filtering or heat-cell size selection (recorded as follow-ups, not implemented here).

## Scenarios and acceptance

### US-01 — Quiet, focused controls (P1)

Independent verification: browser spec at 1440×900, 768×1024 and 375/390 px widths.

- AC-01: Positions uses segmented controls for Player/Heatmap and 1h/24h/7d; Refresh is an
  icon button with the accessible name "Refresh"; all existing actions keep their accessible
  names (Play/Pause, Next movement, Previous/Next recording, Play all recordings, Recordings (N),
  Show/Hide recordings).
- AC-02: On Positions, the View panel starts collapsed at every width, shows its summary
  (`zoom · Grid · Drag to pan`), and opens via the "View controls" button to reveal Zoom, Grid,
  Field of view, Distance and Reset view.
- AC-03: At widths below 900 px the player orders canvas → empty-state text → transport →
  coverage timeline; the canvas height is bounded to a phone-friendly range; at 375 px and 390 px
  no horizontal page overflow occurs and coarse-pointer controls meet the 44 px touch target.
- AC-04: At 1440×900 the canvas stays 16–24 rem tall and the transport stays at most 60% of the
  canvas height; dragging with a mouse still pans and Reset view restores the fitted view.

### US-02 — Read the recording, not just watch it (P1)

- AC-05: While the player has a current track, a readout over the canvas names the slot, X,
  Y and distance from the sensor using formatted units; it is hidden before the first sample and
  exposes the same text to assistive technology.
- AC-06: The player draws the full recording's per-slot path as a faint preview behind the played
  trail; toggling Path hides both; preview styling does not change the existing trail/hop tests.
- AC-07: When a target marker is within the sensor marker's label clearance, the "Sensor" text is
  omitted so the two labels cannot overlap; the sensor marker itself remains visible.
- AC-08: Recording rail rows show time range and a second line with duration/sample, position
  count and slots; selecting a recording (including an automatic crossing) brings its row into
  view inside its own scroll container without scrolling the page.

### US-03 — Heatmap tells the truth and waits quietly (P1)

- AC-09: Heatmap cell titles say recorded samples, not target-seconds; a legend shows the low→high
  colour scale and the busiest cell's recorded-sample count; without cells no legend is shown.
- AC-10: The heatmap is requested only when Heatmap is opened (not on initial Player load or
  while staying in Player), is not re-requested when toggling Player↔Heatmap for the same range,
  and is re-requested on range change or explicit Refresh while stale.
- AC-11: While a heatmap request is in flight the canvas is visibly busy ("Loading heatmap…") and
  stale cells from a previous range/device are cleared; failure reports the existing alert and
  leaves an explicit empty state rather than old cells.
- AC-12: Switching Player↔Heatmap resets zoom to 1×; zooming in Heatmap after data arrives anchors
  on the heat-centre (never on cleared/previous-range cells).

### US-04 — Phones keep scrolling, maps keep panning (P1)

- AC-13: On a touch device, a 1× read-only map lets vertical swipes scroll the page; a zoomed map
  or an explicit pan tool captures touch movement for panning. Mouse panning works at every zoom.

### US-05 — Read-side accuracy (P2)

- AC-14: When more than 500 sessions match, the API returns the newest 500 in chronological order.
- AC-15: Sample timestamps with duplicates (two slots in the same frame) keep their position
  count in `SessionSegment.sampleCount`, while drawn range-timeline marks use unique times; the
  coverage headline's recorded-position count sums the summaries' `points`, not the capped
  `samples` length.

## Requirements and success

- FR-01: Implement the Positions toolbar/segmented controls and collapsed View panel (AC-01/02).
- FR-02: Implement mobile layout order, sizing and touch behaviour (AC-03/04/13).
- FR-03: Implement coordinate readout, path preview and label collision handling (AC-05/06/07).
- FR-04: Implement rail metadata and in-rail selection scrolling (AC-08).
- FR-05: Implement heatmap copy, legend, loading/stale state, lazy loading and zoom rules
  (AC-09/10/11/12).
- FR-06: Implement backend newest-session truncation and browser sample/coverage counts
  (AC-14/15).
- NFR-01: No new dependencies, endpoints, persistence, browser storage or household data leaves
  the hub; Position payloads/query contract unchanged.
- NFR-02: No horizontal overflow at 375 px, 390 px, 768 px and 1440 px; mobile initial view shows
  map and transport without scrolling past decorative panels.
- SC-01: Frontend Jest, lint and build pass; backend `go build ./...` and `go test ./...` pass;
  affected browser spec passes on desktop (and mobile where configured).

## Questions and assumptions

- Q-01: Mobile transport-first ordering keeps DOM order stable for screen readers because visual
  `order` only changes vertical placement, not reading order? Assumption: screen-reader order
  (canvas → timeline → transport) remains logical; visual order prioritises the map and controls.
  Accepted for this scope; no acceptance scenario depends on DOM order matching visual order.
- Q-02: Exact baseline colour scale from `heatCellColor` is reused for the legend; no new
  palette token is introduced.
