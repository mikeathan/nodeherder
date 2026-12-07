# Plan: Remote-logger test payload repair

Spec: [spec.md](spec.md) | Status: Complete | Updated: 2026-12-07

## Context and design

Spec 092 (`PERF-07`) removed the marshal/unmarshal round-trip in `utils.RemoteHook.Fire`; the
emitter now receives `logging.LogMessage` directly. The hub encodes it once for the socket.

`TestRoutineDispatchDoesNotSpamDebugLogs` registered a mock emitter that asserted the old
`map[string]interface{}` shape. The callback also appended to a plain `[]string` while the
availability goroutine was logging. The test only ran the callback when a log line happened to
fire during its window, so the defect surfaced after merge rather than on the PR.

Design: the test asserts the struct, records under a mutex, and emits one probe debug line per
iteration so the payload contract is always exercised. A type mismatch is recorded and reported
as a test failure, never a panic.

## Constitution Check

- Backend rules: the test belongs to `device_lifetime.go`'s existing companion file; no new test
  file. Uses the race detector and deterministic assertions. No production files change.
- No new dependency, contract, configuration, storage or migration. No exception requested.

## Contracts, data, rollout

None. The remote-logger payload stays `logging.LogMessage`; this only repairs its consumer test.
A test-only change is a PATCH for release purposes; the post-merge workflow handles the version.

## Traceability and verification

- FR-01 / AC-01, AC-02: type assertion plus recorded payload-type failure in
  `internal/services/device_lifetime_test.go`.
- FR-02 / AC-03: mutex-guarded capture and snapshots.
- NFR-01: probe line and a deliberate reproduction with the old assertion (panic observed before
  the fix).
- SC-01: `go test -race -count=1 -timeout=5m ./...` and `go test ./... -count=1`.

## Debt, risks, exceptions

- The probe line adds one debug entry to the capture; it does not match either "routine log"
  needle, so the spam assertion is unchanged.
- No known risk. No exceptions requested; approval is not claimed.

## Completion

See [tasks.md](tasks.md) for commands and results. The merge to `main` restores the post-merge CD
run once CI passes on this branch.
