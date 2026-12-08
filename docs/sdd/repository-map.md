# Repository map

Descriptive snapshot: 2026-10-01. Verify code; this map does not set policy.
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
| Dev/deployment | Compose/Dockerfiles, `scripts/`, `frontend/tools/server/`, `docs/setup.md`, `docs/upgrade.md`, native units in `docs/service/`, nginx example in `docs/nginx/`, `.github/workflows/ci.yml`, `.github/workflows/e2e-nightly.yml` | Setup/upgrade/CI |

Braces group directories, not literal paths. Backend layers: models, repositories/
store, services/controllers, transports. MCP separates transport/server/resources/
intent/resolver/metrics. Frontend: Vue 3, Vuex, Vue Router, PrimeVue, Vite, TypeScript,
ApexCharts.

## Important current behavior

- `DeviceLifetimeService.Update`: events bypass equality deduplication; accepted state
  updates precede debounce. Automation gets changed delta; metrics/WS get filtered
  updates. Seed/availability have separate paths. Messages are processed per device
  in arrival order on lanes (spec 005); see the
  [flow guide](../../backend/docs/architecture.md); verify code/tests.
- `backend/internal/hub.go`: device context/MCP routes are public; many API/WS routes
  use protected middleware. NH-03 is an obligation, not proof of existing auth coverage.
  Changes must document actual exposure; hardening requires implementation work.
- Assistant: backend API/store; browser `frontend/src/services/assistant.service.ts`.
  MCP resolves/validates targets/metrics deterministically. Query support does not
  authorize future device actions; specify their authorization/execution.
- CI: `go test ./...`, `npm test`. Select/record extra build/lint/race/integration/
  constitutional checks. Frontend mocks do not prove backend parity.
