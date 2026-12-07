# Tasks: Remote-logger test payload repair

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Read the failed CD log and confirm the panic source; IDs: FR-01; evidence:
  run [47809103274](https://github.com/mikeathan/nodeherder/actions/runs/47809103274),
  `interface conversion: interface {} is logging.LogMessage, not map[string]interface {}` at
  `internal/services/device_lifetime_test.go`.
- [x] T002 — Reproduce deterministically before fixing: emit a probe debug line into the old
  assertion and run the focused test under `-race`; it panicked as in CI; IDs: NFR-01.

## Coverage and implementation

- [x] T003 — Assert `logging.LogMessage`, record unexpected payload types as a test failure, and
  mutex-guard the captured messages/snapshots; keep the probe so the contract is always
  exercised; IDs: FR-01, FR-02, AC-01…AC-03; path:
  `internal/services/device_lifetime_test.go`.
- [x] T004 — Record the decision and evidence in this spec/plan/tasks set; IDs: NH-01.

## Handoff

- [x] T005 — `gofmt -w`, `go vet ./...`, `go test ./... -count=1` and the CI race command
  `go test -race -count=1 -timeout=5m ./...` pass (57 packages ok, no race reports);
  IDs: AC-03, SC-01.
- [x] T006 — `golangci-lint run --new-from-patch` with `backend/.golangci.yml`: 0 issues.
- [x] T007 — Focused test `-race -count=5` passes; the probe guarantees the callback executes
  in every iteration; IDs: AC-01, AC-02.
