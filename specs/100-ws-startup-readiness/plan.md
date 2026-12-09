# Plan: WebSocket startup readiness

Spec: [spec.md](spec.md) | Status: Implemented (local checks) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed failure: main race run 48251550517, `TestFirstRequestResponseIsNotDroppedByRegistration`
at `websocket_test.go:353` (`websocket: bad handshake`). The race package was otherwise green.

`NewWebSocket` calls `melody.New()`, which starts the hub goroutine; the goroutine marks the
instance open as its first statement. The old wait was:

```go
for attempt := 0; attempt < 1000; attempt++ {
    if _, err := server.Sessions(); err == nil { break }
    runtime.Gosched()
}
```

Under `-race` with a loaded package suite, 1000 cooperative yields can finish before the hub
goroutine runs, leaving a closed instance. `HandleRequestWithKeys` then rejects the upgrade
and the client sees a non-101 response.

Design:

- Wait on a 5 s wall-clock deadline using `time.Sleep(time.Millisecond)` between
  `Sessions()` probes. The first probe normally succeeds immediately.
- Panic with `ws: melody hub did not become ready within 5s` if the deadline expires; a
  constructor used across the application should fail loudly rather than return a broken hub.
- Add `TestNewWebSocketStartsOpen` for the invariant.
- In the existing first-request test, include the HTTP response status when `Dial` fails.

Alternatives:

1. Retry the client dial. Rejected: it hides a broken constructor and adds test-only timing.
2. Add a `NewWebSocket` error return. Rejected for this small fix: broad call-site churn and
   no recoverable runtime condition.
3. Keep the spin but increase the attempt count. Rejected: still scheduler-dependent and
   unbounded in wall-clock terms.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Short spec with reproduction, scope and acceptance | PASS | PASS (local) |
| NH-02 | No device/event semantics change | N/A | N/A |
| NH-03 | No new network entry point or data exposure | N/A | N/A |
| NH-04 | No contract/interface change; same constructor signature | PASS | PASS |
| NH-05 | Race reproduction count, full backend suite, focused tests | PASS | PASS (local + PR + main CI) |
| NH-06 | Bounded startup wait; no persistence change | PASS | PASS |
| BE-03 | Constructor wait is bounded; no goroutine ownership change | PASS | PASS |
| BE-01 | WS implementation boundary unchanged | PASS | PASS |

## Contracts, data, rollout

- No HTTP/WS/MQTT/MCP schema or persistence change.
- Rollback: revert the wait and tests; the old flake returns.
- Versioning: PATCH (internal reliability fix).

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, FR-01, FR-02 | `backend/internal/ws/websocket.go`, `websocket_test.go` | `go test -race ./internal/ws -run '^(TestNewWebSocketStartsOpen\|TestFirstRequestResponseIsNotDroppedByRegistration)$' -count=100` | PASS (local): 100 iterations |
| AC-03, FR-03 | `backend/internal/ws/websocket_test.go` | Failure branch attaches the HTTP status; no test server currently returns a non-101 response | PASS (code review); AC-03 UNRUN |
| AC-02 | `backend/internal/ws/websocket.go` | 5 s deadline path needs a melody seam to force; bounded wait verified by inspection | UNRUN |
| AC-04, SC-01 | backend | `go test -race ./internal/ws -count=100`; `go test ./...`; `go vet ./...`; `go build ./...` | PASS (local): race 100 iterations (500s), full suite, vet/build |
| SC-01 | CI | PR CI and post-merge main run | PASS: PR 48253833521; main 48254321462 |

Commands: `cd backend && go test -race ./internal/ws -count=100`, `go test ./...`.

## Debt, risks, exceptions

- The test still cannot force the old scheduler miss deterministically; the invariant test
  and 100 race iterations are the practical regression guard.
- A future melody version could change `Sessions()` semantics; the constructor deadline makes
  that failure explicit.
- No exceptions requested.
