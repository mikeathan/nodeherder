# Tasks: WebSocket startup readiness

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks)

- [x] T001 — Replace the fixed scheduler-yield spin with a 5 s wall-clock wait; IDs: FR-01, AC-02.
- [x] T002 — Add the constructor-open invariant test; IDs: FR-02, AC-01.
- [x] T003 — Report the HTTP response status on a failed test dial; IDs: FR-03, AC-03.
- [x] T004 — Run focused race iterations and the full backend suite; IDs: AC-04, SC-01; done: focused 100 iterations, package race 100 iterations (500s), full `go test ./...`, vet/build pass.
- [x] T005 — Record the next main race job result; IDs: SC-01; done: main run 48254321462 `Backend Race Detection` pass.
