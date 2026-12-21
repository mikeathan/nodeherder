# Spec: Zigbee mesh map readability and focus

ID: 143 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-21
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

### Problem

The mesh map is informative but hard to read in a realistic mesh. The attached
screenshot shows a 16-node mesh with 68 links and 25 weak links where:

- many links (including reciprocal/directed Zigbee2MQTT link records) are drawn
  as separate straight lines across the same dense core;
- thick orange dashed weak links dominate the entire canvas, competing with
  labels and healthy links;
- the radial layout groups nodes only by BFS depth, so end devices are not placed
  near their strongest parent and isolated nodes share the same rings;
- every node label is rendered with a fixed offset and 18-character truncation,
  with no collision handling or priority, so names overlap lines/nodes/each other
  and several useful names are cut off (`Attic room temper...`,
  `Living room prese...`);
- selecting a node only recolours its incident links; there is no focus mode,
  dimming, exact-link trace or label de-cluttering.

Zoom/pan/centre (spec 142) helps inspect a small area but does not reduce the
overview clutter or help trace one device/weak link.

### Outcome

An operator opening the map can:

- read a calmer overview where reciprocal link records become one visual
  connection, weak links remain distinguishable without taking over, names are
  placed legibly and the layout reflects parent relationships;
- focus one node or one weak link so its connections and neighbours stand out
  while unrelated topology recedes, then clear the focus easily;
- inspect the same truthful map data, counts, LQI values, request states, node
  details, node list and device links as before.

### Scope

In scope (frontend presentation only):

- a display connection model that groups raw link records by unordered node pair
  for the map, summary counts and weak-link diagnostics, while retaining both
  directional LQI values for inspection;
- a deterministic, parent-aware layout for routers/end devices and isolated
  nodes, preserving the coordinator-centred radial model;
- collision-aware label placement with priority, focus-revealed labels and full
  names in details/accessibility names;
- focus/trace state with dimming of unrelated nodes/links, highlighted incident
  or traced connections, non-colour emphasis, and clear-focus interactions;
- visual hierarchy/z-order changes and regression coverage (domain, browser,
  desktop/mobile accessibility).

### Exclusions

- Backend/API/WebSocket/MQTT contract changes, new map requests, route tables,
  persistence or map history.
- Changing the 50-LQI weak-link definition or inventing connectivity certainty.
- Manual node dragging, saved positions, new layout/zoom dependencies, map
  export, a general search/filter builder or new navigation.
- Changing request/loading/error/stale behaviour or existing zoom/pan/centre
  limits; spec 142 remains authoritative for those controls.

### Current-code evidence (observed facts)

- `frontend/src/domain/zigbee/mesh-map.ts` lays out nodes in equal BFS-depth
  rings and returns one `MeshLayoutLink` per raw link; it does not group
  reciprocal records or consider link strength for placement.
- `frontend/src/components/zigbee/ZigbeeMeshMap.vue` renders every raw link as a
  `<line>`, always shows labels for maps up to 60 nodes, and only changes the
  stroke of selected incident links. Labels are separate `<text>` elements with
  a fixed `y="-18"` offset and `shortNodeLabel` truncation.
- `backend/internal/meshmap/parser.go` preserves each raw link entry with its
  directed source/target/LQI; the frontend contract must stay compatible with
  that payload.

### Assumptions

- A1: Zigbee2MQTT raw maps commonly contain reciprocal observed links between
  the same pair; one physical connection may therefore appear twice in
  `map.links`. Grouping for presentation does not assert radio certainty.
- A2: The existing 50-LQI threshold remains the only weak-link classification.
- A3: Grouped connection counts are presentation semantics; the API/WS payload
  remains the validated raw directed list.
- A4: Focus/trace is transient view state only and is not persisted.
- A5: No new runtime dependency is needed; the existing pure domain helpers and
  SVG renderer remain sufficient.

## Scenarios and acceptance

### US-01 — Read a dense map overview (priority P1)

Independent verification: `frontend/src/__tests__/domain/zigbee/mesh-map.test.ts`
and `frontend/e2e/ZigbeeMeshMap.spec.ts` with a dense fixture containing
reciprocal links, weak links and long names.

- AC-01: Given raw links contain `A→B` and `B→A` (or duplicate entries for the
  same pair), when the map overview renders, then one visual connection is drawn
  for that unordered pair, it is weak when either direction is below 50 LQI, and
  both directional LQI values remain discoverable in diagnostics/details. Counts
  and weak-link ordering are deterministic regardless of raw link order.
- AC-02: Given a map with a coordinator, routers and linked end devices, when it
  lays out, then the coordinator is centred, each end device is placed near its
  strongest linked router/coordinator parent, and unlinked/isolated nodes are
  grouped apart from linked clusters; reversed input order produces the same
  layout. Missing/multiple coordinators retain a deterministic fallback.
- AC-03: Given a dense map in the default overview, when no node is focused,
  then base links are visually subdued, weak connections remain identifiable by
  dash/colour/width, and labels avoid overlapping node markers and already
  placed labels/viewBox edges where a candidate position exists. Selected or
  focused labels are always shown; full names remain available in details,
  accessibility names and focused state.

### US-02 — Focus and trace connections (priority P1)

Independent verification: domain focus/label helpers and browser interaction
tests in `ZigbeeMeshMap.spec.ts`.

- AC-04: Given no selection, when the operator selects a node from the map or
  node list by pointer or keyboard, then the selected node and its neighbours
  stay fully legible, incident connections are highlighted, unrelated
  nodes/connections recede, non-focused labels are hidden or de-emphasised, and
  a clearly labelled clear-focus action is available. Existing node details and
  neighbour list remain usable.
- AC-05: Given a focused node, when the operator clears focus by activating the
  clear action, clicking empty canvas space or pressing Escape, then the overview
  restores. Pan drags and zoom/pan controls do not accidentally select or clear
  nodes; focus stays anchored while zooming/panning. A new snapshot keeps focus
  only when the selected node still exists.
- AC-06: Given the operator activates a weak-link row, when its connection is
  visible on the map, then the map focuses its source node and distinctly marks
  that exact connection even when the source has many other links; the row's
  directional LQI stays readable. Selecting another node/connection or clearing
  focus removes the trace.
- AC-07: Given keyboard-only use, a screen reader or a 390 px viewport, then the
  map remains focusable with instructions, node selection/focus/clear works
  without a pointer, status is not conveyed by colour alone, focus rings and
  controls remain visible, there is no horizontal overflow and no serious or
  critical automated accessibility violation.
- AC-08: Given idle, requesting, failed-with/without-map, stale, zoomed/panned
  or failed-request states, when map presentation changes, then all existing
  request actions, error/stale text, zoom/pan/centre limits, node details, node
  list, weak-link list, unmatched-node list and device-page navigation behave
  as before.

### Requirements and success

- FR-01: The frontend MUST build a deterministic display-connection model by
  unordered node pair, preserving all directional LQI values, grouping summary
  and weak-link diagnostics consistently, and retaining the validated map as
  the only data source; acceptance: AC-01, AC-06, AC-08.
- FR-02: The layout MUST be deterministic and parent-aware, keeping the
  coordinator centred, placing linked end devices near their strongest
  router/coordinator parent and separating isolated nodes, with fallbacks for
  missing/multiple coordinators; acceptance: AC-02, AC-08.
- FR-03: The map MUST place labels with collision/edge awareness and priority
  (selected/focused first), always show focused labels and provide full names
  through details/accessibility; acceptance: AC-03, AC-04.
- FR-04: Selecting a node or weak-link row MUST provide a transient focus/trace
  state with unrelated elements de-emphasised, focused/traced connections
  drawn clearly above base connections, and clear interactions that preserve
  zoom/pan and drag safety; acceptance: AC-04, AC-05, AC-06.
- FR-05: Weak links MUST remain distinguishable without dominating the default
  overview and MUST retain a non-colour indicator (dash) in focused/traced
  states; base/focused/traced layers MUST be ordered so labels and selected
  connections stay readable; acceptance: AC-03, AC-04, AC-06, AC-07.
- FR-06: Existing map states, controls, accessible names, keyboard operation
  and device navigation MUST be preserved; acceptance: AC-07, AC-08.
- NFR-01: Display aggregation, layout, label placement and focus calculations
  MUST stay pure/deterministic in domain helpers, bounded by the existing map
  limits (500 nodes/5000 links), with no new network calls, timers, storage or
  runtime dependency; acceptance: AC-01, AC-02, AC-08.
- NFR-02: Focus/clear controls and non-colour cues MUST meet accessible naming,
  keyboard and visible-focus requirements at desktop and 390 px widths;
  acceptance: AC-07.
- SC-01: Domain helper tests cover reciprocal grouping, parent-aware/fallback
  layout, deterministic ordering and label collision priority; browser tests
  cover dense overview, focus/trace/clear, drag/zoom interactions and mobile
  accessibility; lint/build/type-check and affected Playwright suites pass.

## Entities and external interfaces

- **Validated mesh map** (`ZigbeeMap` from spec 137): unchanged immutable input
  with nodes and raw directed links; no API/WS/MQTT shape changes.
- **Display connection model** (frontend domain, owned by
  `frontend/src/domain/zigbee/mesh-map.ts`): groups raw link records by
  unordered endpoint pair and exposes weakest/strongest directional LQI for
  presentation, summary and diagnostics.
- **Map component transient state** (`ZigbeeMeshMap.vue`): selected node,
  traced connection, viewport and labels; cleared with the component/snapshot,
  never written to browser storage.
- **Existing consumers**: summary chips, weak-link list, node details/list,
  legend and mock/e2e fixtures continue to read the same validated state.

## Questions and assumptions

- Q1 — Should focus mode be opt-in or automatic on selection? **Resolved for
  this increment:** automatic when a node/traced connection is selected, with an
  explicit clear action; no additional filter toolbar.
- Q2 — Should reciprocal links be merged in the backend contract? **Resolved:**
  no; keep the wire contract additive/unchanged and group only at presentation.
- Q3 — Should layout positions persist or be draggable? **Resolved:** no;
  deterministic computed layout only, consistent with spec 142 exclusions.
- Q4 — What if a dense map still hides some non-focused labels? **Resolved:**
  hiding non-essential labels is acceptable when collision-free placement is
  impossible; selected/focused labels, details and accessibility names always
  expose the full name.
