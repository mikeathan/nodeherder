# Plan: Correlated WebSocket request replies

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)
Programme source: [plan 03, PERF-01](../../docs/improvement-plans/03-performance.md)
Decision: [ADR-001](adr-001-correlated-replies.md)

## Context and design

Observed behaviour: every reply in `handleHubEvents` goes through
`eventHubImpl.Broadcast` → `webSocketImpl.Broadcast`, which marshals once and writes to every
authorised session. `Start` passes only the frame bytes, so the dispatcher cannot identify the
sender. The browser routes by event type only; only `deviceConfigSaveResult` carries a request
token.

### Backend (`backend/internal/ws`)

**Envelope.** `EventMessage` gains `ID` (`json:"id,omitempty"`) and `ReplyTo`
(`json:"replyTo,omitempty"`). `MarshalJSON` must stop dropping them (it currently rebuilds the
struct for `[]byte` payloads). The browser sends `id`; the hub sends `replyTo`.

**Session-aware dispatch.** `WebSocket.Start` changes to
`Start(messageHandler func(session *melody.Session, message []byte))`; melody already supplies
the session in `HandleMessage`, it was discarded. `eventHubImpl.Start` forwards it. A per-request
value (`wsRequest{session, requestID}`) is passed to `handleHubEvents`, `execute` and
`saveDeviceConfigOverride`. This is a value, not receiver state: handlers run concurrently on
each session's read pump (BE-03).

**Delivery rule** (`respond`/`respondFailure`):
- request `id` absent → `Broadcast` exactly as today;
- request `id` present and the result is per-request → `Reply(session, event, payload, id)`;
- request `id` present but the result is a state snapshot other sessions consume
  (`automations` from delete, `automationUpdated`, `dashboardGroups` from import, `mcpStatus`
  from start/stop/restart) → `Broadcast` as today;
- failures → `Reply` when correlated, `Broadcast` otherwise.

Per-request results: `loadMetrics`, `loadAutomations`, `loadAppConfig`, `loadDashboardGroups`,
`loadMCPStatus`, `operationSuccess` acknowledgements, and `deviceConfigSaveResult`.

**Validation.** `validRequestID` accepts 1–128 printable bytes (no control characters, no
NUL). Invalid ids are ignored (treated as uncorrelated), never echoed. The existing canonical
UUID rule for `deviceConfigSaveResult`'s payload `requestId` is unchanged; the envelope id is
separate and additive.

**Transport.** `WebSocket` gains
`Reply(session *melody.Session, eventName string, data interface{}, replyTo string) error`.
`Broadcast` and `Reply` share `encodeEvent` (marshal + `maxBroadcastBytes` counter) and write
under `fanoutMu`, preserving the per-session ordering invariant. `Reply` re-checks
`auth.SessionValid`, and on write failure counts `DroppedFrames` and closes only that session.
Nil sessions and closed servers return an error without writing.

### Frontend (`frontend/src/store/modules/ws/index.ts`)

`emit` attaches a top-level `id` (from `createUUID`, works without WebSocket crypto) to every
request frame. A module-scoped (WeakMap per state, like the existing reconnect resources)
pending map keys entries by id:

- tracked events declare their expected reply types (`responseTypes`): metrics queries, read
  loads used by user navigation, saves and deletes. Events with no server acknowledgement
  (`deviceSetValue`, `deviceRename`, `deviceRemove`, `deviceInterview`, `bridgePermitJoin`,
  `enableRemoteLogger`) are untracked; employee side effects arrive as state broadcasts.
  `loadMCPStatus` is untracked because `onopen` emits it automatically (Q-02).
- a frame with `replyTo` releases the matching entry; a frame **without** `replyTo` releases the
  oldest pending entry whose expected types include the frame type (legacy-hub fallback,
  AC-10);
- 30 s timeout raises one `alerts/showError` only while `connectionStatus === 'connected'`;
- disconnect, socket close, sign-out and replacement clear all entries and timers silently;
- the map is capped at 128 entries, evicting the oldest (timer cleared).

Routing stays by event type, so Vuex modules and their actions keep their signatures (FE-01).
`operationFailed` is unchanged in the store: the backend now delivers it only to the requester,
and an unsolicited failure (no `replyTo`) still toasts.

### Mock (`frontend/tools/server`)

`sendMessage` accepts an optional `replyTo`; a `sendReply(ws, request, event, payload)` helper
tags every request-driven reply. State frames (`deviceUpdated`, `observations`, `bridgeConfig`)
stay untagged. `utils.mjs`'s `sendOperationSuccess`/`sendOperationFailed` take the request.
Mock unit coverage is the existing Playwright paths.

### Alternatives considered

1. Broadcast reply plus an `ignore` flag — still pays the fan-out and leaks payloads. Rejected.
2. A single `reply` event wrapping `{request, result}` — changes every consumer mapping and the
   mock for no functional gain. Rejected.
3. Per-type request registries on the server (asking each handler to return a delivery mode) —
   more invasive; the delivery decision belongs to the dispatcher, where the sender is known.
   Rejected.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 076 with acceptance; this plan; tasks | PASS | pending |
| NH-02 | No command retry/queueing/optimistic changes; only who receives the reply | PASS | pending |
| NH-03 | Correlation narrows household payload/error exposure between sessions; ids bounded/validated; no secrets | PASS | pending |
| NH-04 | Additive WS envelope; ADR-001 records producers/consumers and compatibility; docs updated | PASS | pending |
| NH-05 | Two-client Go tests for routing, print/no-print; Jest for pending/timeout/legacy; full desktop e2e | PASS | pending |
| NH-06 | Bounded pending map, timers released on lifecycle events, no persistence change | PASS | pending |
| BE-01 | Delivery decision in the WS dispatcher; handlers/service callbacks unchanged | PASS | pending |
| BE-03 | Session and request id are per-request values, not shared state; race tests on `internal/ws` | PASS | pending |
| BE-05 | Changed WS contract documented; no HTTP route change | PASS | pending |
| FE-01 | Pending registry lives in the WS store module; action signatures preserved | PASS | pending |
| FE-02 | `src/contracts/ws.ts` types; ingress checks `replyTo` is a bounded string | PASS | pending |
| FE-03 | Timeout failure is observable and never retries the request | PASS | pending |
| FE-04 | No new controls; alerts reuse existing shared alert surface | N/A | N/A |
| FE-05 | No persistence of household data; browser storage unchanged | PASS | pending |

## Contracts, data, rollout

- WebSocket request: `{type, payload, id?}`; reply: `{type, payload, replyTo?}`. Additive →
  MINOR (`frontend/package.json` 1.1.0).
- Producers: browser WS store; mocks. Consumers: browser WS store and Vuex handlers; tests.
- Server-first or client-first deployment both work: no-id requests keep broadcast delivery; a
  new client against an old hub releases pending entries on the legacy response type.
- Rollback: revert the PR; no persisted data or schema, no migration.
- No new dependencies.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-03, NFR-01 | backend/internal/ws/eventhub_test.go | two clients: correlated metrics to A only; uncorrelated metrics to both | PASS (`go test ./internal/ws/`) |
| AC-02, AC-06 | backend/internal/ws/eventhub_test.go, websocket_test.go | correlated failure to requester (device remove and metrics handler error); nil reply target rejected | PASS (`go test ./internal/ws/`; `-race`, correlated tests ×5) |
| AC-04 | backend/internal/ws/eventhub_test.go | delete automation result reaches both clients | PASS |
| AC-05 | backend/internal/ws/eventhub_test.go, eventhub_internal_test.go | invalid id falls back to broadcast; `validRequestID` table | PASS |
| AC-07..AC-11, NFR-02 | frontend/src/__tests__/store/modules/ws/index.test.ts | id on frames; replyTo releases; legacy fallback; timeout alert; disconnect cleanup; cap | PASS (32 tests) |
| AC-12, AC-13 | frontend/tools/server/ws.mjs, utils.mjs, e2e | mock echoes replyTo; full desktop suite | AC-12 PASS by review; AC-13 PASS: 226 passed, 9 skipped (pre-existing) |
| FR-01..FR-05 | backend/internal/ws, frontend/src/contracts/ws.ts | unit/integration tests above | PASS |

Checks: `go build ./...`, `go test ./internal/ws/...`, `go test -race ./internal/ws/...`,
`go vet ./...`, `go test ./...`; frontend `npm test -- --runInBand`, `npm run lint`,
`npm run build`, `npm run type-check:e2e`, full `npm run test:e2e -- --project=desktop`
(cross-page store change) with the mock parity in place.

## Debt, risks, exceptions

- Compatibility window for no-id broadcast replies is intentionally permanent unless a later
  spec removes it; no date set here.
- The legacy type-based fallback can release the wrong pending entry when two tabs/requests of
  the same type overlap on one socket; only reachable against an old hub, and only affects the
  timeout hint, not routing.
- `Reply` reuses the 8 MiB cap; oversized results still fall back to `operationFailed` to the
  requester (existing behaviour, now targeted).
- No exceptions requested.

## Completion

Acceptance evidence in the traceability table; docs updated (`docs/integrations.md`,
improvement plan status); PR reports the MINOR bump and all run/unrun checks.
