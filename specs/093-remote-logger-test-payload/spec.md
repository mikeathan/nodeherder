# Spec: Remote-logger test payload repair

ID: 093 | Status: Complete | Owner: implementation | Updated: 2026-12-07
Constitution: [project](../../.specify/memory/constitution.md) | Components: backend

## Problem, scope, exclusions

The post-merge CD run
[47809103274](https://github.com/mikeathan/nodeherder/actions/runs/47809103274) failed in
**Backend Race Detection**. `TestRoutineDispatchDoesNotSpamDebugLogs`
(`backend/internal/services/device_lifetime_test.go`) panicked with:

```
panic: interface conversion: interface {} is logging.LogMessage, not map[string]interface {}
```

Spec 092 (PERF-07) changed `utils.RemoteHook.Fire` to broadcast the `logging.LogMessage`
struct directly instead of an encoded-then-decoded map. This test still asserted the old map
shape, and it appended to a bare slice from the availability goroutine. Any run in which a log
line fired during the test window panicked, so the PR run passed while the post-merge run
failed.

Scope: align the test with the current broadcast contract and make its capture goroutine-safe.
Exclusions: no change to the remote log payload, stream levels, hub wiring, or any production
behaviour.

## Scenarios and acceptance

### US-01 — CI stays trustworthy after the payload change (priority P1)

Independent verification: `go test -race ./internal/services/ -run TestRoutineDispatchDoesNotSpamDebugLogs`.

- AC-01: Given the hook broadcasts `logging.LogMessage`, when the test logs, then the callback
  reads `entry.Message` and the test passes under `-race`.
- AC-02: Given a future payload-shape change, when the callback runs, then the test fails with a
  payload-type message instead of panicking.
- AC-03: Given the full suite, when run the way CI runs it
  (`go test -race -count=1 -timeout=5m ./...`), then it passes.

## Requirements and success

- FR-01: The test MUST assert `logging.LogMessage`; acceptance: AC-01, AC-02.
- FR-02: Captured messages MUST be synchronized because the callback runs on the availability
  goroutine; acceptance: AC-01, AC-03.
- NFR-01: The regression MUST reproduce deterministically. A probe debug line guarantees the
  callback runs even when no routine log fires; acceptance: AC-01.
- SC-01: The CI race command passes without flakes in repeated runs.

## Entities and external interfaces

`logging.LogMessage` is the remote-logger payload consumed by the WebSocket hub and the browser
console. Its shape and encoding do not change here.

## Questions and assumptions

- None. Spec 092 fixed the payload as `logging.LogMessage`; this test was the only stale
  consumer of the old map shape.
