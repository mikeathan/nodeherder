# Plan: Zigbee mesh network map and diagnostics

Spec: [spec.md](spec.md) | Contracts: [zigbee-network-map.md](contracts/zigbee-network-map.md)
Status: Implemented (local checks; maintainer review pending) | Author: agent | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Observed facts

- `backend/internal/mqtt/mqtt.go` subscribes to `<base>/#`, filters to a fixed
  `bridgeTopics` allow-list or known device topics, and publishes with the same
  configured base topic (`Publish` uses `fullTopic`, so bridge request topics are
  prefixed automatically). `bridge/response/networkmap` must be added to the
  allow-list.
- `backend/internal/controllers/hub-controller.go` dispatches `bridge/*` payloads
  via `responseHandler`; adding a `bridge/response/networkmap` handler there keeps
  MQTT transport concerns out of the feature service.
- `backend/internal/hub.go` composes the MQTT client, event hub, controller and
  API router. Optional feature services use constructor options (`WithNotify`,
  `WithConnections`, etc.) injected into `newRouter`.
- `backend/internal/api/routes.go` registers protected routes through the custom
  router; `middleware.go`/`CORS` must expose `X-NodeHerder-Request` for browser
  cross-origin preflight on the new mutation path.
- `frontend/src/components/home/DevicesLens.vue` owns URL-backed `cards`/`table`
  layouts; `frontend/src/store/modules/ws/index.ts` routes validated WS payloads
  and `frontend/src/store/index.ts` clears modules on logout.

### Design

#### Backend package `backend/internal/meshmap`

- `types.go`: exported immutable `Node`, `Link`, `Map` and `State` DTOs plus
  `Error*` categories. `Node.Type` is one of `coordinator`, `router`,
  `end_device`, `unknown`. JSON fields follow the contract.
- `parser.go`: `decodeEnvelope` and `parseRawMap` decode the
  Zigbee2MQTT envelope and raw value, enforce the 2 MiB / 500 node / 5,000 link limits,
  validate/normalize identifiers (`0x` + 1–16 hex, lowercase), network
  addresses and required raw map type, sanitize/bound text, omit unusable link
  records (unknown/self endpoints or invalid LQI), and map failures to sentinel
  errors classified by the service. Errors never contain raw payload text.
- `service.go`: `Service` owns a mutex-protected state: current immutable `*Map`,
  `updatedAt`, pending request transaction/deadline, `requestedAt`, `status` and
  bounded `error`. Dependencies injected through `Options`:
  `Clock utils.Clock`, `Timeout time.Duration`, `Send func(transaction string) error`,
  `Broadcast func(State)`. `Request()` refuses while pending or when `Send`
  fails (no state change on send failure), publishes exactly once, sets
  `requesting` and schedules one timer via `clock.AfterFunc`. Timer callbacks
  check the request generation under the mutex. `HandleResponse(payload []byte)`
  ignores responses with no pending request or a mismatched non-empty transaction,
  cancels the generation timer, parses, preserves the previous map on any failure,
  sets `ready`/`failed`, and broadcasts the copied state. `Close()` stops the
  timer and prevents later updates; callbacks must not call back into the service.
  All public methods are safe for concurrent use.
- `parser_test.go` / `service_test.go`: table-driven parser tests (valid
  coordinator/router/end device, unknown type compatibility, malformed/oversized/
  unparseable or malformed envelopes, missing raw type, oversized/over-limit responses,
  invalid nodes and unusable link omission) and service tests using
  a fake clock/timer, generation/mismatched transaction, zero-link serialization,
  timeout, concurrent `Request` (race), broadcast ordering and `Close` cleanup.

#### Hub wiring and MQTT response

- `backend/internal/mqtt/mqtt.go`: add `bridge/response/networkmap` to
  `bridgeTopics`; its payload is bounded at the bridge handler/service boundary.
- `backend/internal/controllers/hub-controller.go`: add `WithMeshMap(*meshmap.Service)`
  option and a `bridgeNetworkMapResponseHandler` that calls
  `service.HandleResponse(payload)`; return a sanitized error only for logging and
  never include payload contents. Register the handler case in `responseHandler`.
- `backend/internal/hub.go`: construct `meshmap.Service` with
  `utils.NewRealClock()`, 60s timeout, a `Send` closure that returns
  `meshmap.ErrMQTTUnavailable` when `mqtt.Status().Connected` is false and
  otherwise publishes the raw request JSON via `mqtt.Publish("bridge/request/networkmap", ...)`,
  and a `Broadcast` closure calling `eventHub.Broadcast(ws.ZigbeeNetworkMap, state)`
  with bounded warning logs. Pass the service to the controller and router via
  `WithMeshMap`; add a shutdown hook calling `service.Close()`.

#### HTTP/WS API

- New `backend/internal/api/zigbee_network_map.go`:
  - `NewZigbeeNetworkMapHandler(service)` returns GET state / POST refresh.
  - Routes: `GET /api/zigbee/network-map`, `POST /api/zigbee/network-map/refresh`
    registered in `newRouter` with a `ratelimiter.DeviceRateLimiter` enforcing a
    minimum 5-second interval (`AllowWrite`) rather than a resetting fixed window.
  - Handler checks authenticated context (`auth.GetUserFromContext`) like Home/
    Integrations even when invoked directly in tests; POST validates cookie CSRF
    Origin + `X-NodeHerder-Request: 1` using `allowedOriginsMap()`, rejects
    malformed/unknown bodies (empty body allowed because none is required), maps
    service sentinel errors to 409/503 with `{"error":"<category>"}`, sets
    `Cache-Control: private, no-store`.
- `backend/internal/api/middleware.go`: include the map refresh path in the CORS
  conditional headers so preflight from a configured cross-origin dev frontend
  permits `X-NodeHerder-Request`.
- `backend/internal/ws/eventhub.go`: add `ZigbeeNetworkMap = "zigbeeNetworkMap"`
  constant and no request handler (state is obtained via GET and pushed on change).
- Add tests in `api/zigbee_network_map_test.go`, mqtt/controller companion tests,
  and keep existing API/WS contract docs updated.

#### Frontend

- Types/contracts: `frontend/src/types/zigbee-network-map.ts` and
  `frontend/src/contracts/zigbee-network-map.ts` parse the state/map strictly
  (known statuses, bounded arrays/strings, numeric ranges, unique node IDs, links
  referencing nodes) and reject malformed payloads without partial state.
- Service: `frontend/src/services/zigbee-network-map.service.ts` uses
  `fetchWithAuth` (`api.ts`) for GET and POST refresh, sends
  `X-NodeHerder-Request: 1` on POST, maps error categories to actionable messages,
  and never writes browser storage.
- Vuex: `frontend/src/store/modules/zigbee-map/` owns `state`/`loadStatus`/`error`,
  getters and actions `load`/`refresh`; `ws` routes `zigbeeNetworkMap` payloads
  through the validated mutation; `store/index.ts` clears it in `cleanup()`.
  No automatic reload on layout open/reconnect beyond the explicit GET snapshot.
- Domain: `frontend/src/domain/zigbee/mesh-map.ts` provides pure helpers for
  summary counts, weak-link detection (LQI < existing `LOW_LINK_QUALITY`), node
  typing/labels and deterministic radial/ring layout (BFS from coordinator when
  present; stable ring fallback otherwise) so the SVG renderer stays presentational.
- Components: `frontend/src/components/zigbee/ZigbeeMeshMap.vue` (map canvas,
  legend, summary/diagnostics, details, keyboard-operable node list, loading/
  empty/failed states and retry) rendered by `DevicesLens.vue` when
  `layout === 'map'`. Extend `DevicesLens` layout parsing/query
  (`cards|table|map` with `map` written as `layout=map`), toolbar buttons
  (desktop + compact mobile), and preserve filters/relevance: map shows the full
  map, not filtered cards (with a note that filters apply to cards/table only? or
  keep filters visible but map unaffected; document clearly). Prefer the map
  layout ignore device filters but keep toolbar controls clear; map request action
  lives in the map panel so it works with no devices? `DevicesLens` currently
  returns early on `!devices.length`; map layout must render even with zero
  devices (map may still contain nodes or explain missing bridge). Adjust the
  empty device guard so `layout === 'map'` is rendered before the no-device empty
  state.
- Node list/details link known nodes to `RouteName.DevicePage` using node ID;
  unmatched nodes show a non-link label. Use existing `UiButton`, `UiCard`,
  `UiChip`, `UiEmpty`, `UiIcon` and CSS tokens; add a `network` icon alias if
  needed. Timestamps use `useHubTimezone`/`zonedFormatter` or `RelativeTime`.
- Mock server (`frontend/tools/server/routes.mjs` + state) serves synthetic
  GET/POST map state and broadcasts `zigbeeNetworkMap`; add routes tests.

#### Documents/deployment

- Update `docs/api/openapi.yaml`, `docs/api/websocket-events.md`, `docs/api/README.md`
  for the two routes and WS event, `specs/README.md` entry, and bump the frontend
  package patch/minor? This is a new user-visible capability -> **MINOR** bump
  (`frontend/package.json` to next minor per AGENTS.md; `package-lock.json`
  versions updated consistently). Record in final summary. No Compose/proxy/db
  changes.

### Alternatives considered

| Alternative | Why not chosen |
| --- | --- |
| Block POST until the MQTT response arrives | Network map generation can exceed the 15s server read timeout and couples HTTP lifecycle to radio work; async request + WS broadcast matches existing hub patterns. |
| Persist the map in bbolt/backups | Topology is household data and user explicitly wants on-demand viewing; persistence adds schema/migration/backup scope with little value. |
| Use Graphviz/PlantUML response and embed/parse images | Raw nodes/links give structured safe data without server-side graph renderers; SVG is rendered locally from validated data. |
| Add a new top-level navigation route | Keeping map as a Devices lens layout preserves existing inventory navigation and URL deep links with less nav churn. |
| Request `routes:true` | Increases response size and radio/CPU cost; route tables are unnecessary for the first view and are explicitly excluded. |
| Reuse system health/`hubstate` | The map is large, on-demand and additive; bundling it into every snapshot would burden unrelated clients and storage. |

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec outcomes/AC/FR and resolved Q1–Q4; contracts fixed | PASS (design) | Pending diff review |
| NH-02 | No device update/automation/command path; manual request only; no optimistic state; previous map preserved on failure | PASS (design) | Pending tests |
| NH-03 | Auth on GET/POST, cookie CSRF header/origin, rate limit, untrusted broker/browser payload validation, bounded errors, no logs/raw payloads/secrets, memory-only state | PASS (design) | Pending tests/review |
| NH-04 | New `meshmap` domain package; MQTT handler/controller/API boundaries; explicit HTTP/WS/MQTT contract; additive no migration | PASS (design) | Pending docs/contract tests |
| NH-05 | Acceptance maps to Go parser/service/API/controller tests + Jest + Playwright desktop/mobile; race/vet/build/lint checks | PASS (plan) | Pending actual results |
| NH-06 | Bounded payload/nodes/links, timer/generation cleanup, memory-only (no data loss), previous valid map retained, honest idle/timeout/errors | PASS (design) | Pending tests/evidence |
| BE-01 | Handler/service separation; parser/service pure domain; fake MQTT/clock in tests | PASS (design) | Pending |
| BE-02 | No `DeviceLifetimeService`, lane, automation or device semantics changes | PASS (design) | Pending regression |
| BE-03 | Mutex-owned service, generation timer ownership, `Close()` hook, race tests | PASS (design) | Pending `-race` |
| BE-04 | No persistence changes; no failing writes concealed | PASS (N/A storage) | Pending |
| BE-05 | Auth/error categories and success payload documented in OpenAPI/contracts; no public route expansion | PASS (design) | Pending |
| FE-01 | Existing Vuex/component/Composable patterns; new module follows existing store shape | PASS (design) | Pending |
| FE-02 | Contract parser validates every HTTP/WS payload; mock server and tests updated | PASS (design) | Pending |
| FE-03 | Requesting/ready/failed/timeout/stale states truthful; no fake confirmation; no auto replay | PASS (design) | Pending |
| FE-04 | Keyboard-operable node list/details, accessible names/focus, non-colour weak-link markers, desktop/mobile tests | PASS (design) | Pending browser/a11y |
| FE-05 | No secrets; household topology memory-only; no `v-html`; authenticated helper only | PASS (design) | Pending review |

## Contracts, data, rollout

- Wire contract documented in [contracts/zigbee-network-map.md](contracts/zigbee-network-map.md)
  and OpenAPI/WS docs; no breaking changes to existing routes/events.
- MQTT request uses configured base topic; response allow-list addition is
  additive and bounded. Feature disabled/unwired returns bounded 503; GET remains
  empty/idle rather than breaking startup.
- No persisted data or migration. Rollback removes the routes/feature wiring/UI;
  old clients ignore the additive WS event. Restart clears the map by design.
- Shutdown hook stops pending timeout timer; service callbacks don't block lanes.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/02, AC-03/07/08/09/10 | `backend/internal/meshmap/{parser.go,service.go,*_test.go}` | parser/service unit tests, fake clock timeout, race package tests | PASS: `go test ./internal/meshmap/...` and `go test -race ./internal/meshmap/...` |
| FR-01/03, AC-02/05/06/16 | `backend/internal/mqtt/mqtt.go`, `internal/controllers/*`, `internal/hub.go`, `internal/api/zigbee_network_map.go`, tests | MQTT allow-list/controller/API auth/CSRF/rate-limit tests | PASS: `go test ./internal/mqtt/... ./internal/controllers/... ./internal/api/...`; race on API/controllers/mqtt/ws packages passed |
| FR-04, AC-01/03/04/11–15 | `frontend/src/{contracts,domain,store,services,components}`, `DevicesLens.vue`, mock server, Jest | contract/domain/store tests; Playwright desktop/mobile map states | PASS: 6 targeted Jest suites (66 tests); Playwright `ZigbeeMeshMap.spec.ts` + `DevicesLens.spec.ts` 28 passed across desktop/mobile |
| FR-05, AC-17/18 | store cleanup, no persistence; docs/OpenAPI/WS; version bump | code review, `specs/README.md`, contract tests, existing regression suites | PASS: no storage writes; OpenAPI valid (129 existing warnings, 0 errors); routes fixture test passes (8 tests) |
| NFR-01/SC-01 | all affected packages | exact commands/results recorded below | See command log below |

Actual checks (2026-12-20, local):
- Backend: `go test ./internal/... ./models/... ./repository/... ./store/... ./utils/... ./testing/... .` PASS; `go test -race ./internal/meshmap/... ./internal/api/...` PASS; `go test -race ./internal/controllers/... ./internal/mqtt/... ./internal/ws/...` PASS; `go vet ./internal/meshmap/... ./internal/api/... ./internal/controllers/... ./internal/mqtt/... ./internal/ws/... ./internal/...` PASS; `go build ./internal/... ./models/... ./repository/... ./store/... ./utils/... ./testing/... .` PASS. `go build ./...` / `go test ./...` cannot scan `backend/data/device-providers` (mode 700 owned by another UID in this environment); package patterns above cover all source packages.
- Frontend: `npm test -- --runInBand` ran 201 suites: 195 passed including all new suites; 6 pre-existing unrelated failures (locale formatting expectations, jsdom `File`/`crypto` environment suites), matching the documented baseline in spec 127. Targeted new/affected Jest suites: 6 passed (66 tests). `npm run lint` 0 errors (existing warnings only); `npm run build` PASS; `npm run type-check:e2e` PASS; `npm run build:e2e` PASS.
- Browser: `npx playwright test e2e/ZigbeeMeshMap.spec.ts e2e/DevicesLens.spec.ts` 28 passed (desktop + mobile), including axe serious/critical check.
- Mock server tests: `tools/server/routes.test.mjs` 8 passed using a temporary `ws` WebSocket preload because environment Node is 18.19.1 while `.nvmrc` specifies 24; native Node 24 CI runs it without the preload.
- OpenAPI: `npx @redocly/cli@2.92.0 lint docs/api/openapi.yaml` valid (129 warnings, 0 errors).
- Runtime fix (2026-12-20): deployed Z2M `link source not in node list` rejection was fixed by omitting links referencing omitted nodes and other unusable link records; `go test ./internal/meshmap/... ./internal/api/... ./internal/controllers/...` and `go test -race ./internal/meshmap/... ./internal/api/...` pass.
- No live Zigbee2MQTT/broker or household device was contacted; MQTT behavior is verified through fakes/fixtures only.

## Debt, risks, exceptions

- `frontend/src/domain/devices/index.ts` has duplicated `LOW_LINK_QUALITY`
  across frontend/backend needs; this increment mirrors it in mesh domain and keeps
  the threshold documented rather than introducing shared codegen. Existing
  duplicate `nh-lens-toolbar` layout controls are extended in place; no broad
  refactor.
- Risk: Z2M raw response shape may vary across versions; tolerant unknown-field
  parsing plus strict required fields/limits mitigates; fixture contract tests
  capture expected shape. Real-camera/broker verification is manual and outside
  automated tests.
- No exceptions requested; no approval/ratification claimed.

## Completion

Implemented locally as a MINOR capability (frontend `3.20.0`): backend mesh-map
parser/service/API/MQTT wiring, protected routes and WS event, Devices lens map layout,
mock fixtures, docs and desktop/mobile coverage. No persistence or public route was added.
Verification evidence and the two environment-only unrun/failing baselines are recorded in
Traceability and verification above; maintainer review/ratification is not claimed.
