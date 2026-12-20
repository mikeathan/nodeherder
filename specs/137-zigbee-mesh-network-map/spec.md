# Spec: Zigbee mesh network map and diagnostics

ID: 137 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: both (backend + frontend)

## Problem, scope, exclusions

### Problem

NodeHerder shows per-device Zigbee link quality (`linkquality`) and availability,
but has no aggregate view of the Zigbee mesh. An operator cannot tell which router
an end device is attached to, which links are weak, whether the coordinator is
reachable, or how the topology differs from the NodeHerder device inventory.
Zigbee2MQTT already exposes the mesh on demand through its bridge MQTT API
(`bridge/request/networkmap` / `bridge/response/networkmap`), but NodeHerder neither
requests nor validates or displays it.

### Outcome

An authenticated operator can open a **Mesh map** layout in the existing All
devices lens, explicitly request a fresh map from Zigbee2MQTT, and see:

- the coordinator, routers and end devices with names, models, network addresses
  and links showing LQI values;
- weak links (matching the existing LQI threshold) and nodes that are not present
  in the current NodeHerder device inventory;
- honest idle, requesting, ready, failed, stale/timeout and malformed-response
  states, with the last valid map retained when a later request fails;
- links from mapped nodes to their existing device pages, and a keyboard-operable
  node list and details panel alongside the map.

No periodic polling, topology persistence, route tracing or device commands are
added. Requesting a map is manual and produces a bounded, memory-only snapshot.

### Scope

In scope:

- One bounded, on-demand Zigbee2MQTT raw network map request through the existing
  MQTT client and configured base topic, with an in-flight limit and timeout.
- Validation/allowlisting of the raw response, bounded size/node/link counts, and
  sanitized public node/link data.
- Protected HTTP GET (current state) and POST (request refresh) routes, CSRF/Origin
  protection for the browser mutation, rate limiting, and a `zigbeeNetworkMap`
  WebSocket broadcast for state changes.
- In-memory latest valid snapshot plus request/error state (cleared on restart/logout).
- A **Map** layout in the All devices lens on Home, a responsive topology view,
  node details/list, diagnostics and device-page navigation.
- Mock-server fixtures, OpenAPI/WS documentation updates, version bump and tests.

Exclusions:

- Persisting maps to storage/backups or sharing them through MCP/public context.
- Automatic/periodic map refresh, background polling or topology history.
- Route-table/next-hop diagnostics (`routes: true`), path finding, or radio-
  network changes; only the raw nodes and links are consumed.
- Zigbee2MQTT network-map generation for non-Zigbee2MQTT devices, other bridges
  or non-Zigbee protocols.
- Device control, automation triggers/conditions, notifications from mesh changes,
  or publishing to MQTT.
- Changing existing device update, availability, automation or feedback-loop
  semantics.

### Current-code evidence (observed facts)

- `backend/internal/mqtt/mqtt.go` has a fixed bridge topic allow-list and a
  wildcard `#` subscription; `bridge/response/networkmap` is not listed or handled.
- `backend/internal/controllers/hub-controller.go` routes `bridge/response/*` to
  specific handlers; `responseHandler` only knows rename/remove/interview/
  permit-join/device-list/logging.
- `backend/internal/hub.go` composes MQTT, WS, controllers and optional feature
  services; `backend/internal/api/routes.go` holds all protected API registrations.
- `frontend/src/components/home/DevicesLens.vue` supports URL-backed `cards` and
  `table` layouts in the All devices lens; there is no map layout.
- `frontend/src/store/modules/ws/index.ts` validates/commits WS payloads into
  Vuex modules; `frontend/src/store/index.ts` clears per-session modules on logout.
- No mesh-map package, API, WS event, route or UI exists today.

### Assumptions

- A1: The configured Zigbee2MQTT base topic routes `bridge/request/networkmap` and
  `bridge/response/networkmap`; the response is forwarded to the authenticated hub
  with no credentials in payloads.
- A2: The raw response envelope contains `status`, optional `error`/`transaction`,
  and `data.value` with `nodes` and `links`; unknown/extra Z2M fields remain
  forward-compatible.
- A3: Manual requests are acceptable; users do not expect the map to watch the
  network continuously or survive a hub restart.
- A4: The existing 50-LQI weak-link threshold (`LOW_LINK_QUALITY` in
  `frontend/src/domain/devices/index.ts`) is an applicable display threshold for
  mesh links; it is a presentation hint, not a health guarantee.

## Scenarios and acceptance

### US-01 — Request and read a mesh map (priority P1)

Independent verification: Go service/handler/controller tests with fake MQTT and
clock, frontend Jest contract/domain/store tests, and browser map-layout tests.

- AC-01: Given an authenticated session, when the operator opens the Mesh map
  layout with no previous map, then the UI shows an honest empty/idle state with a
  Load map action; opening the layout or reconnecting does not automatically
  request a map.
- AC-02: Given the operator activates Load map/Refresh map, when the hub is
  connected to MQTT, then the hub publishes one bounded raw-map request
  (`{"type":"raw","routes":false,...}`) to the configured base-topic bridge
  request topic, returns the requesting state, broadcasts `zigbeeNetworkMap`, and
  disables duplicate requests while one is in flight.
- AC-03: Given a valid raw Zigbee2MQTT response arrives, then the hub stores and
  returns validated nodes/links (coordinator/router/end-device/unknown, bounded
  metadata, network addresses and LQI), sets updated time, broadcasts the state
  to open sessions, and the map/list/details render it.
- AC-04: Given the current state has a valid map and a later request is in flight
  or fails, then the previous map remains readable with its original updated time
  and the new requesting/error state is shown separately.

### US-02 — Failures, validation and concurrency are bounded (priority P1)

Independent verification: Go parser/service/handler/race tests and controller
response tests.

- AC-05: Given a request is already in flight, when another refresh is requested
  from any session, then no second MQTT request is published and the API returns a
  bounded conflict (`request_in_progress`) without changing the pending state.
- AC-06: Given MQTT is disconnected, then refresh returns bounded
  `mqtt_unavailable` without publishing a request or corrupting the current state.
- AC-07: Given Zigbee2MQTT returns an error envelope, or no response arrives within
  the configured timeout, then the map request finishes as a bounded failed state
  (`zigbee2mqtt_rejected` or `timeout`), previous valid map data is retained, and
  a later refresh is allowed.
- AC-08: Given a response is oversized, malformed JSON, has an unsupported shape,
  missing/duplicate/invalid node identifiers, out-of-range node addresses, or
  exceeds node/link bounds, then it is rejected before replacing the current map,
  the failure category is bounded, and no raw payload is exposed or logged. Given
  individual link entries reference unknown/self endpoints or carry missing/out-of-range
  LQI, then those unusable links are omitted from the accepted map instead of
  discarding valid nodes (real Zigbee scans may reference disabled/omitted devices).
- AC-09: Given a late response with a non-matching transaction, when a request is
  in flight, then it does not complete the current request; responses with no
  matching pending request are ignored.
- AC-10: Given the hub context ends or the request timer is stopped, then no timer
  or goroutine remains owned by the map service (verified by race/cleanup tests).

### US-03 — Useful, accessible map and diagnostics (priority P1)

Independent verification: Jest domain tests and Playwright desktop/mobile tests.

- AC-11: Given a valid map, then the topology displays coordinator, routers, end
  devices and links with distinct labels/markers not relying on colour alone,
  a legend, node count/link count, and the last-updated age in the hub timezone.
- AC-12: Given a map containing links below the existing weak-link threshold or
  nodes absent from the current device inventory, then the diagnostics identify
  them with node/link names, LQI values and explanatory wording without inventing
  missing data or claiming radio certainty.
- AC-13: Given a mapped node matches a current device by IEEE address, then the
  operator can open that device page from the map details or node list; unknown
  nodes are labelled as not in the device list and offer no broken link.
- AC-14: Given keyboard-only use, screen-reader semantics, or a 390px/1280px
  viewport, then the map, node list, details, refresh action, empty/error states
  and diagnostics are operable with accessible names/focus and no horizontal
  overflow; colour is never the only indicator.
- AC-15: Given no map, requesting, failed with/without a previous map, ready,
  missing coordinator, empty links or many nodes, then each state is visually and
  textually distinguishable and gives a truthful next action where applicable.

### US-04 — Privacy, compatibility and rollback (priority P2)

Independent verification: Go auth/CSRF/API tests, frontend contract tests, and review.

- AC-16: Given an unauthenticated request to either map route, then the hub
  rejects it with 401; a browser cookie mutation without the configured Origin
  and `X-NodeHerder-Request: 1` is rejected with 403; no public/MCP route exposes
  the map.
- AC-17: Given the map is held in service memory only, then restarting the hub or
  signing out clears it, no database/backup/settings record is created, and the
  browser keeps it only in Vuex (never localStorage/sessionStorage).
- AC-18: Given an older frontend or hub without the feature, then unrelated
  device, automation, MQTT, health, backup and storage behaviour is unchanged;
  unknown WS events/payloads are ignored and the new API addition is additive.

## Requirements and success

- FR-01: The backend MUST request `type:"raw"` network maps from Zigbee2MQTT on
  explicit operator action through the configured MQTT base topic, with at most
  one in-flight request, a generation/transaction check and a bounded timeout.
- FR-02: The backend MUST validate the response against explicit node/link/size
  limits, normalize/sanitize public fields, reject invalid data without replacing
  the last valid map, and expose only bounded error categories.
- FR-03: The backend MUST expose protected `GET /api/zigbee/network-map` and
  `POST /api/zigbee/network-map/refresh`, guard mutations with Origin +
  `X-NodeHerder-Request` when cookie-authenticated, rate-limit refreshes, and
  broadcast accepted state changes as `zigbeeNetworkMap`.
- FR-04: The frontend MUST integrate the map as a URL-backed `map` layout in the
  All devices lens, validate all ingress payloads, request on user action only,
  render topology/diagnostics/details/list, link known nodes to device pages and
  expose honest idle/requesting/ready/failed/stale states.
- FR-05: The feature MUST remain optional/additive: no schema or storage migration,
  no public route expansion, no device command path, no automation feedback-loop
  impact, and no persistence of household topology beyond in-memory runtime state.
- NFR-01: Map responses are bounded to 2 MiB, 500 nodes and 5,000 links; public
  text fields are bounded and control-character sanitized; refresh requests are
  rate-limited (at most one per 5 s) and time out after 60 s.
- SC-01: Backend and frontend checks pass, desktop and mobile browser coverage
  verifies idle/requesting/ready/failed/diagnostics/keyboard/viewport behaviour,
  and no regression appears in existing device/automation/storage tests.

## Entities and external interfaces

- **Zigbee2MQTT MQTT bridge:** request/response topics under the configured base
  topic; raw response envelope with nodes/links is an external untrusted input.
- **`meshmap` backend package:** owns the parsed immutable snapshot, request
  lifecycle, timeout timer, error categories and state serialization; injected
  send/broadcast/clock dependencies keep it transport-independent and testable.
- **HTTP routes:** protected GET state and POST refresh; response shape and error
  categories are finalized in [contracts/zigbee-network-map.md](contracts/zigbee-network-map.md).
- **WebSocket:** additive `zigbeeNetworkMap` event carrying the same validated
  state shape to existing authenticated sessions.
- **Existing devices:** matching uses the IEEE address as the existing device ID;
  the feature never mutates device state or exposes credentials.
- **Frontend:** `zigbeeMap` Vuex module, service, contract parser and domain
  helpers; rendered inside `DevicesLens` and cleared on logout. No local/session
  storage and no new dependency.

## Questions and assumptions

- Q1 — Should maps persist across restarts? **Resolved for this increment:** no;
  memory-only avoids storing household topology and matches on-demand operation.
- Q2 — Should refresh be automatic or periodic? **Resolved:** manual only;
  network maps traverse the Zigbee network and are an explicit operator action.
- Q3 — Where should the map live? **Resolved:** as a `layout=map` view in the
  existing All devices lens, preserving URL/deep-link behavior without a new nav item.
- Q4 — Are route tables required? **Resolved for this increment:** no; request
  `routes:false` and consume nodes/links only. Route/diagnostic depth is future work.
- Q5 — Is the existing LQI 50 threshold suitable? **Assumption A4** for a
  presentation-only weak-link hint; confirmed as a non-safety label and documented
  in the UI legend.
