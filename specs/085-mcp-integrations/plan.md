# Plan: Read-only integrations over MCP

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed facts:

- `internal/mcp/server` registers only `query_device` and `nodeherder://system-prompt`.
  `resources.PromptResource` injects the device list into a cached prompt.
- `internal/integrations/runtime.Service` already exposes sanitized `Instances()`,
  `Instance(id)` and `Catalog()` reads. `InstanceDTO` contains private inputs such as
  `Postcode`, credential slot names, runs and schedules, so it must not be passed through
  verbatim.
- `models/integrations.Resource` carries the versioned public capability payload and is
  already bounded at 2 MiB.
- MCP construction happens in `internal/hub.go`; `configuration.connections` is available
  at that point. The runtime is optional/degraded-capable.

Design:

### 1. New MCP adapter package (`internal/mcp/integrations`)

- `Source` is a narrow read boundary:
  `Instances() ([]Instance, error)` and `Providers() ([]Provider, error)`.
  `Instance` is a MCP-owned read model containing only ID/name/provider key/status/
  enabled/continuous/updated time/safe sources/resources/sanitized error.
- No import of `internal/integrations/runtime` from the MCP package, avoiding a test/import
  cycle through shared mocks.
- `Service.List(typeFilter)` maps instances to summaries, resolves provider display names
  from the catalog best-effort, filters by type/provider prefix, sorts deterministically.
- `Service.Query(target)`:
  1. exact ID or case-insensitive exact name;
  2. token scoring via the existing `mcp/resolver` scorer;
  3. bounded ambiguity candidates, then not-found;
  4. project saved resources into capability-specific views.
- `Result` envelope mirrors MCP tool style: success/ambiguous/error; errors are
  `{code,message}` only.
- `Detail` exposes projected `data`/sources plus safe summary; known contracts render
  waste services and next dates, alerts, fuel stations/prices, weather and air-quality
  views; unknown contracts keep their original payload. No postcode/credentials/runs/
  schedule/operation/ETag.

### 2. Composition adapter (`internal/integrations/mcp.go`)

Map `runtime.InstanceDTO` to `mcpintegrations.Instance`, copying only safe fields. Map
`CatalogDTO.Providers` to `{key,name,type}`. This is the only bridge to the runtime.

### 3. MCP server

- Add functional `WithIntegrations(Source)` option; existing `New` calls remain valid.
- Register `list_integrations`, `query_integration` only when a source exists.
- Register `nodeherder://integrations` returning the same summary envelope.
- Add prompt guidance naming the tools/resource, read-only semantics and stale-data
  warning. No dynamic integration list in the cached prompt (avoids stale cache/extra
  invalidation); discovery uses the resource/tool.
- Keep device tools, auth, HTTP/SSE transport and notification behavior unchanged.

### 4. Wiring

Hub: if `configuration.connections != nil`, pass
`mcpserver.WithIntegrations(integrations.NewMCPSource(configuration.connections))`.
Nil/degraded runtime leaves the integration surface out; device MCP remains.

### 5. Tests and docs

- Adapter tests: list/filter/provider mapping, exact/fuzzy/ambiguous/not-found, source
  failure, privacy scan for postcode/credentials/runs.
- Server tests: initialize then tools/list and tools/call for both tools; resource read;
  no source means no integration tools.
- Update `internal/mcp/README.md`, `docs/integrations.md`, `backend/docs/architecture.md`.
- Release: MINOR (`2.1.0`); additive MCP tools/resource.

### Alternatives considered

- Return `InstanceDTO` unchanged: rejected; leaks postcode, credential slot names, runs,
  schedules and operation IDs.
- Add an integration resolver per capability: rejected; a shared name/token resolver is
  sufficient and avoids provider-specific coupling.
- Add refresh as part of the tool: rejected; provider I/O needs separate authorization,
  confirmation, rate limits and stale/caching semantics.
- Inject integration names into the cached system prompt: rejected initially; the prompt
  cache only listens to device dirty callbacks, so it would become stale. A resource/tool
  is authoritative.
- Use the runtime service directly in the MCP package: rejected; creates an import/test
  cycle and couples transport to persistence/runtime internals.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; tools and privacy have acceptance | PASS (artifacts) | PASS (local) |
| NH-02 | Read-only saved data; no commands, refresh or automation input | PASS (design) | PASS (local) |
| NH-03 | No credentials/postcode/runs/schedules; narrow source; existing MCP access unchanged | PASS (design) | PASS (local) |
| NH-04 | New MCP tool/resource contract with producers/consumers documented; no persistence change | PASS (design) | PASS (local) |
| NH-05 | Adapter/server/privacy tests; device tools unchanged | PASS (plan) | PASS (local) |
| NH-06 | No provider I/O/background work; bounded candidates/errors; degraded runtime isolated | PASS (design) | PASS (local) |
| BE-01 | MCP adapter owns mapping; runtime source injected at composition root; fakes in tests | PASS (design) | PASS (local) |
| BE-02 | No device update semantics change | N/A | N/A |
| BE-03 | No goroutines/timers; read methods only | PASS (design) | PASS (local) |
| BE-04 | No storage/query change | PASS (design) | PASS (local) |
| BE-05 | Tool/resource auth unchanged; errors sanitized | PASS (design) | PASS (local) |
| FE-01…FE-05 | No frontend/UI change | N/A | N/A |

## Contracts, data, rollout

MCP tools and resource as in the spec; additive only. Consumers: MCP clients/assistant.
Producers: integration runtime through the composition adapter. No HTTP/WS/MQTT/storage
change. Missing runtime omits the surface. Rollback removes the option/handlers; no data
migration. Release MINOR.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01–AC-07 | `backend/internal/mcp/integrations` | list/query/ambiguity/filter/error tests | PASS (local) |
| FR-02, AC-08/09 | `backend/internal/mcp/server`, `resources/prompt.go` | tools list/call and resource-read tests | PASS (local) |
| FR-03, AC-12 | `backend/internal/integrations/mcp.go`, `hub.go` | composition/wiring review; nil source test | PASS (local) |
| FR-04, AC-10/11 | docs, adapter | privacy scan and read-only interface review | PASS (local) |
| NFR-01–04 | adapter/server | fake source records only reads; no provider methods exist | PASS (local) |

Checks: `go test ./internal/mcp/... ./internal/integrations/...`, full `go test ./...`,
`go build ./...`, `go vet ./...`, race on MCP/integrations; frontend/build unaffected.
No household device/provider request.

## Debt, risks, exceptions

- Integration resource payloads can include place labels; the existing public resource
  contract is retained, while setup inputs/postcode are dropped. Review before exposing
  new capabilities.
- No change notification for `nodeherder://integrations`; reads are fresh. If clients need
  push updates, add a subscription source + integration runtime callback in a follow-up.
- Query response size is bounded by existing resource validation and instance count, not a
  new hard cap; document if payload growth becomes a problem.
- No exceptions requested; constitutions proposed.

## Completion

Implemented on `feat/mcp-integrations`. Checks:

- `go test ./internal/mcp/... ./internal/integrations/... -count=1` — pass, including
  adapter list/filter/query/ambiguity/privacy tests, MCP tool/resource registration,
  capability projections for waste days/alerts/fuel stations and the no-source
  device-only test.
- Full `go test ./...`, `go build ./...`, `go vet ./...` — pass.
- `go test -race ./internal/mcp/... ./internal/integrations/...` — pass.
- Frontend unaffected: 172 suites / 1169 tests, lint 0 errors, build and type-check:e2e
  pass.

Unrun: a real external MCP client/provider response and UI/E2E changes (none in scope).
The source deliberately exposes saved resources only; provider refresh remains a separate
spec. Release bumped to 2.1.0.
