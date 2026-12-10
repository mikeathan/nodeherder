# Repository map

Descriptive snapshot: 2026-12-09. Verify code; this map does not set policy.
Toolchain files supersede older setup versions: [go.mod](../../backend/go.mod),
[`.nvmrc`](../../.nvmrc).

| Area | Paths | Evidence |
| --- | --- | --- |
| Startup/wiring | `backend/main.go`, `backend/internal/hub.go`, `backend/store/` | Store/controller tests |
| Devices/MQTT | `backend/internal/{mqtt,services,controllers,lanes}/`, `backend/models/devices/` | Processor/registrar/lifetime tests; ordering replay, dial golden and lane tests (`controllers`, `lanes`) |
| Automations | `backend/internal/automations/`, `backend/models/automations/` | Engine/trigger/scheduler/operation tests; per-automation scenarios in `internal/automations/scenarios/` over the shared `backend/testing/hubharness` |
| Metrics/storage | `backend/internal/metrics/`, `backend/repository/`, `backend/utils/storage/` | Query/aggregation/filter/storage tests |
| HTTP/auth/events | `backend/internal/{api,auth,ws}/` | Route/middleware/token/event-hub tests |
| MCP/assistant | `backend/internal/mcp/`, `backend/models/assistant/`, `backend/store/assistant.go` | Resolver/intent/transport/assistant tests |
| Browser state/network | `frontend/src/{store,contracts,services}/` | `frontend/src/__tests__/` |
| UI | `frontend/src/{components,composables,router}/`; pure UI logic `frontend/src/domain/`, appearance `frontend/src/theme/`, tokens `frontend/src/assets/styles/` | Jest `frontend/src/__tests__/domain/`, Playwright `frontend/e2e/` |
| Dev/deployment | Compose/Dockerfiles, `scripts/`, `frontend/tools/server/`, `docs/setup.md`, `docs/upgrade.md`, `docs/operations.md`, native units in `docs/service/`, nginx example in `docs/nginx/`, `.github/workflows/ci.yml`, `.github/workflows/e2e-nightly.yml` | Setup/upgrade/operations/CI |
| API/contract docs | `docs/api/openapi.yaml`, `docs/api/websocket-events.md`, `docs/integrations.md` | Route/event tests; verify handlers |
| Programme docs | `docs/improvement-plans/`, `specs/README.md`, `SECURITY.md`, `CONTRIBUTING.md`, `CHANGELOG.md` | Review and link checks |

Test fixtures must be synthetic. `docs/device_bridge.json` and `docs/hub_state.json`
feed backend/frontend tests and the mock hub; `frontend/tools/{server,metrics}` and
`backend/testing/hubharness/testdata/automations/` hold the remaining shared fixture
data. Never commit a household dump or a real recipe; replace identifiers, device
labels, timestamps and captured history before adding a fixture (spec 109). Generic
fixture/mock/test labels are synthetic; generic UI copy examples may remain.

Braces group directories, not literal paths. Backend layers: models, repositories/
store, services/controllers, transports. MCP separates transport/server/resources/
intent/resolver/metrics. Frontend: Vue 3, Vuex, Vue Router, PrimeVue, PrimeFlex, Vite, TypeScript,
Chart.js.

## Important current behavior

- `DeviceLifetimeService.Update`: events bypass equality deduplication; accepted state
  updates precede debounce. Automation gets changed delta; metrics/WS get filtered
  updates. Seed/availability have separate paths. Messages are processed per device
  in arrival order on lanes (spec 005); see the
  [flow guide](../../backend/docs/architecture.md); verify code/tests.
- `backend/internal/hub.go`: device context/MCP routes are registered as public and gated
  by `MCP_ACCESS` (default `local`: loopback, private (RFC1918/ULA) and IPv6 link-local
  without a token; bearer token elsewhere); the remaining API/WS routes use protected
  middleware. NH-03 is an obligation,
  not proof of existing auth coverage. Changes must document actual exposure; hardening
  requires implementation work. See [SECURITY.md](../../SECURITY.md) and the
  [API reference](../api/README.md).
- Assistant: backend API/store; browser `frontend/src/services/assistant.service.ts`.
  MCP resolves/validates targets/metrics deterministically. Query support does not
  authorize future device actions; specify their authorization/execution.
- CI: `go test ./...`, `npm test`. Select/record extra build/lint/race/integration/
  constitutional checks. Frontend mocks do not prove backend parity.
