# Spec: Correlated WebSocket request replies

ID: 076 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: backend (WebSocket transport), frontend (WS store, dev/e2e mock)

## Problem, scope, exclusions

The hub answers every browser request by broadcasting to every connected session.
`handleHubEvents` calls `Broadcast` for results and `operationFailed` text
([internal/ws/eventhub.go:387-565](../../backend/internal/ws/eventhub.go)), so:

- One tab's metrics query (`loadMetrics`, frame limit 8 MiB) is written to every tab. Each tab
  decodes and discards data it never asked for, and a slow tab can be dropped because another
  tab ran a query.
- One operator's failure (`operationFailed`) raises an error toast and notification entry in
  every tab, including tabs that issued no request
  ([frontend/src/store/modules/ws/index.ts:140](../../frontend/src/store/modules/ws/index.ts)).
- Settings saves are the only correlated path (`deviceConfigSaveResult` carries `requestId`).

Plan source: [PERF-01](../../docs/improvement-plans/03-performance.md). Target from that plan: a
metrics query from one tab adds zero bytes to other tabs.

Scope: request/reply correlation on the existing browser WebSocket; the browser pending-request
registry; mock-server parity; the changed contract documentation.

Exclusions: moving real state changes off broadcast (they stay broadcast), the HTTP API, MQTT,
metrics storage, roles/scopes, `operationSuccess`/`operationFailed` payload redesign, and a full
WS event catalogue (DOC-06).

## Scenarios and acceptance

### US-01 — A tab receives only the results of its own requests (P1)

Independent verification: Go WS integration tests with two connected clients.

- AC-01: Given two connected tabs A and B, when A sends `loadMetrics` with an envelope `id`,
  then A receives `metrics` with `replyTo` equal to that id, and B receives no frame.
- AC-02: Given two connected tabs, when A sends a request that fails (for example
  `deviceRemove` for an unknown device), then A receives `operationFailed` with `replyTo` and
  B receives no frame.
- AC-03: Given a request without an envelope `id` (older tab or older client), when it
  succeeds or fails, then the response is broadcast as today (compatibility window).
- AC-04: Given any correlation, when the server publishes a state change (`deviceUpdated`,
  `bridgeConfig`, `observations`, and the mutation results `automations`,
  `automationUpdated`, `dashboardGroups`, `mcpStatus`), then every authorised session still
  receives it.
- AC-05: Given an oversized or control-character envelope `id`, when the request is handled,
  then it is treated as uncorrelated; the id is never echoed into any frame.
- AC-06: Given the requesting session closes before its reply is written, then the reply is
  dropped for that session only and other sessions and the server remain usable.

### US-02 — The browser tells the operator when its own request goes unanswered (P2)

Independent verification: Jest tests in `src/__tests__/store/modules/ws/index.test.ts`.

- AC-07: Given an open socket, when `ws/emit` sends a request that expects a reply, then the
  frame carries a top-level unique `id`.
- AC-08: Given a reply carrying `replyTo`, when it arrives, then the pending entry is released
  and the payload is routed exactly as today.
- AC-09: Given a tracked request with no reply for 30 s while the socket still reports
  `connected`, then exactly one error alert is raised; after recovery or disconnect no timer
  remains.
- AC-10: Given a legacy server that answers without `replyTo`, when a frame of the request's
  expected response type arrives, then the pending entry is released (no false timeout).
- AC-11: Given disconnect, sign-out or socket replacement while requests are pending, then the
  entries and their timers are released without an error alert.

### US-03 — Development and browser-test mocks answer the same protocol (P3)

- AC-12: Given the Node mock (`frontend/tools/server/ws.mjs`), when it answers a request that
  carried an envelope `id`, then its reply carries `replyTo`; unsolicited frames
  (`deviceUpdated`, `observations`) carry none.
- AC-13: Given the existing Playwright suite, when it runs against the mock, then
  `DeviceMetrics.spec.ts` and `NotificationBell.spec.ts` still pass (metrics routing and
  failure notification).

## Requirements and success

- FR-01: Requests MUST carry optional `id`; replies MUST carry optional `replyTo`; both are
  top-level WebSocket envelope fields and are absent when unused.
- FR-02: Correlated delivery MUST apply to per-request results (`loadMetrics`, read loads,
  success/failure acknowledgements, `deviceConfigSaveResult`).
- FR-03: State snapshots that other sessions consume MUST remain broadcast.
- FR-04: Device command semantics MUST NOT change: no retry, no optimistic confirmation, no
  new queueing (NH-02).
- FR-05: The server MUST validate `id` length/characters before echoing it and MUST honour
  `maxBroadcastBytes` for replies.
- NFR-01: A metrics query from tab A MUST add zero bytes to tab B (AC-01).
- NFR-02: The browser pending registry MUST be bounded (128 entries, oldest evicted) and MUST
  release every timer on settle, timeout, disconnect, sign-out and socket replacement.
- SC-01: All new Go and Jest tests pass; existing suites unchanged; full desktop Playwright
  suite passes.

## Entities and external interfaces

- **WebSocket request envelope** (browser → hub): `{ type, payload, id? }`.
- **WebSocket reply envelope** (hub → requesting session): `{ type, payload, replyTo? }`.
  `replyTo` echoes the request `id`. Existing `type` values and `payload` shapes are unchanged;
  no `ok`/`error` field is added because `operationSuccess`/`operationFailed` and result event
  types already encode the outcome (avoids two sources of truth).
- **Mock server**: same envelope, so browser development and Playwright stay faithful.
- Consumers: browser WS store (single owner of transport), Vuex modules that already handle the
  event types, Playwright fixtures and the dev mock. No HTTP/MQTT/MCP surface changes.
- Compatibility: additive fields → MINOR. Old tabs send no `id` and keep receiving broadcasts;
  a new tab against an old hub degrades to broadcast plus a type-based pending fallback
  (AC-10).

## Questions and assumptions

- Q-01 Why not add `ok`/`error` to the envelope as the programme plan sketched? Consequence:
  duplication with existing event types; resolved: use existing types plus `replyTo`.
- Q-02 Why is `loadMCPStatus` not tracked in the pending registry? It is emitted automatically
  on every connect; a timeout would duplicate the reconnect banner and break existing
  timer-count lifecycle tests. It still carries `id`, so its reply is targeted.
- Q-03 Timeout value 30 s: long enough for a Raspberry-Pi metrics range, short enough to
  surface a dropped reply. Assumption to validate in review.
