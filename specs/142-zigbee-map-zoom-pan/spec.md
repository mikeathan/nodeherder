# Spec: Zigbee mesh map zoom, pan and centre controls

ID: 142 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-21
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The Zigbee mesh topology view renders the full fixed layout at a single scale.
Dense or clustered maps cannot be inspected closely, there is no way to move
around a zoomed view, and there is no explicit way to return to the centred
overview. Operators need bounded zoom, drag/keyboard panning and a centre/reset
control without changing map data or requesting a new map.

Observed in `frontend/src/components/zigbee/ZigbeeMeshMap.vue`: the SVG uses a
fixed viewBox with no transform state or view controls. The existing
`frontend/src/domain/zigbee/mesh-map.ts` owns pure presentation helpers.

In scope: client-side map viewport zoom (buttons, wheel, keyboard), drag and
keyboard panning, centre/reset, accessible labels and responsive layout. Out of
scope: map data/API/WS changes, new network requests, persistence of view state,
pinch gestures, node-drag repositioning, changing topology layout or adding a
new dependency.

## Scenarios and acceptance

### US-01 — Inspect dense maps with bounded zoom, pan and centre (priority P1)

Independent verification: `frontend/src/__tests__/domain/zigbee/mesh-map.test.ts`
and `frontend/e2e/ZigbeeMeshMap.spec.ts`.

- AC-01: Given a ready mesh map at default view, when the operator activates
  Zoom in or Zoom out, then the topology scales around the canvas centre within
  the 50%–400% bounds, the zoom indicator updates, and the buttons disable at
  the limits.
- AC-02: Given the operator scrolls the wheel over the topology, when the view
  is within bounds, then the map zooms around the pointer position and the page
  does not scroll.
- AC-03: Given the map is zoomed in, when the operator drags the topology or
  pans with arrow keys on a focused map, then the view moves without selecting a
  node accidentally and without revealing outside padding beyond the layout
  edge.
- AC-04: Given the view is zoomed or panned, when the operator activates Centre
  map or presses `0`, then zoom returns to 100% and the topology is centred in
  the viewport.
- AC-05: Given a new map snapshot arrives, then the view resets to the centred
  default so new topology is not hidden offscreen.
- AC-06: Given a 390 px viewport or keyboard-only use, then zoom/centre controls
  are reachable and labelled, the map remains focusable with instructions, node
  selection still works, and there is no horizontal overflow.

## Requirements and success

- FR-01: Provide a bounded pure viewport model (zoom 50%–400%, translation
  clamped so the layout stays covered/centred) used by the map component;
  acceptance: AC-01, AC-03, AC-04.
- FR-02: Provide visible Zoom in, Zoom out and Centre map controls plus wheel
  zoom, pointer drag panning and keyboard map controls (`+`/`-`/`0` and arrow
  keys); acceptance: AC-01…AC-04.
- FR-03: Keep node selection/click behavior intact after panning and reset the
  view when a new map snapshot arrives; acceptance: AC-03, AC-05.
- NFR-01: Controls have accessible names and visible focus, keyboard operation,
  and no horizontal overflow at 390 px; acceptance: AC-06.
- SC-01: Domain viewport math tests and browser interaction tests pass; existing
  map diagnostics/request/accessibility suites continue to pass.

## Entities and external interfaces

No API, WebSocket, persistence or map contract changes. Adds pure viewport
helpers to `frontend/src/domain/zigbee/mesh-map.ts` and icon registry entries for
zoom/centre controls; the component owns transient view state only.

## Questions and assumptions

- Q1 — Should zoomed/panned state persist between visits or refresh maps?
  Resolved: no; view state is transient and resets to centred default on a new
  map snapshot.
- Assumption: wheel zoom over the map is acceptable without a modifier because
  it is a bounded interactive canvas; keyboard/buttons remain the accessible
  path.
