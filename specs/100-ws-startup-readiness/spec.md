# Spec: WebSocket startup readiness

ID: 100 | Status: Implemented (local checks; PR and main CI green) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

Post-merge run [48251550517](https://github.com/mikeathan/nodeherder/actions/runs/48251550517)
failed in **Backend Race Detection**:

```text
--- FAIL: TestFirstRequestResponseIsNotDroppedByRegistration (0.00s)
    websocket_test.go:353: websocket: bad handshake
```

`NewWebSocket` starts melody's hub goroutine, then waits for it to open by calling
`server.Sessions()` in a loop of at most 1000 `runtime.Gosched()` yields. Under the race
detector and a loaded package suite that spin can miss the goroutine's first step, so
`NewWebSocket` returns an instance whose hub is still closed. The next `HandleRequest` is
rejected before the HTTP upgrade, producing a non-101 response and `websocket: bad
handshake`.

Scope: make construction wait on a bounded wall-clock deadline until melody reports open;
add a regression test for the invariant; improve the dial failure message with the HTTP
status. No WebSocket protocol, frame, auth or lifecycle change.

Exclusions: retrying handshakes, changing melody, or suppressing the test.

## Scenarios and acceptance

### US-01 — A freshly constructed WebSocket can accept its first client (P1)

- AC-01: Given `NewWebSocket()`, when it returns, then `Sessions()` does not report a closed
  hub and a first dial upgrades successfully.
- AC-02: Given a pathological scheduler, when the hub does not open within 5 seconds, then
  construction fails loudly with a bounded error instead of returning a closed hub.
- AC-03: Given a failed test dial, then the failure includes the HTTP status/response when
  the server returned one.
- AC-04: Given `go test -race ./internal/ws -count=100`, the constructor and first-request
  tests pass.

## Requirements and success

- FR-01: Replace the fixed scheduler-yield spin with a wall-clock bounded wait using
  `time.Sleep` and a 5 s deadline.
- FR-02: Add `TestNewWebSocketStartsOpen` covering the constructor invariant.
- FR-03: Keep the existing first-request test and report the dial response status on error.
- NFR-01: Normal construction remains immediate; the sleep path runs only while the hub is
  not yet open.
- NFR-02: No production protocol/API change; the wait is bounded.
- SC-01: `go test -race ./internal/ws -count=100` and `go test ./...` pass; the next main
  race job is green.

## Entities and external interfaces

`backend/internal/ws/websocket.go` owns the melody construction/wait. The test lives in
`backend/internal/ws/websocket_test.go` (companion file). No HTTP/WS payload changes.

## Questions and assumptions

- Q1 — Is 5 s enough? Assumption: yes for a goroutine's first statement; the deadline only
  trips if melody never starts. It is not a retry window for clients.
- Q2 — Should `NewWebSocket` return an error? It is used as a constructor in many places and
  changing the signature is broader than the fix; a panic with a clear message preserves
  the existing contract for an impossible startup failure.
