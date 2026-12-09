# Tasks: Sun-based automation triggers with a place-picked hub location

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

Evidence: backend enumerated `go test` full pass + race on automations; frontend Jest 178 suites/1238 tests (Node 24); lint 0 errors; build + type-check:e2e pass; desktop e2e automations/Settings/SystemHealth 15 passed, mobile subset passed. Full desktop suite recorded at handoff.

Each task maps to requirement/acceptance IDs or a constitutional gate and
includes paths, dependencies, and completion evidence.

## Preparation

- [x] T001 — Decisions recorded (picker-only location, civil dawn/dusk,
  host-device limit, no replay); IDs: Q1–Q5; done: spec Questions resolved,
  ADR-001 written.
- [x] T002 — Rule checks in `plan.md`; IDs: NH-01…06, BE-01…05, FE-01…05;
  done: table complete before implementation.

## Coverage and implementation

- [x] T003 — Calculator + SunTrigger tests first in
  `backend/internal/automations/sun_test.go`; IDs: FR-04/05, AC-05…07/10,
  SC-01; reproduce absence (compile-level), then implement `sun.go`.
- [x] T004 — Handler + scheduled-evaluation tests in
  `sun_handler_test.go` / `trigger_dependencies_test.go` (fake clock);
  IDs: FR-06/07, AC-08/09/11; implement `sun_handler.go`, device/index
  changes.
- [x] T005 — Settings location (config, cache save/clear/validate,
  accessor) + tests in `cache_test.go` companion; IDs: FR-01/02.
- [x] T006 — Location search service + handler + tests (httptest
  upstreams); IDs: FR-03, AC-02; routes wired in `hub.go`, engine reload on
  location change in `hub-controller.go`; IDs: FR-08, AC-04.
- [x] T007 — Frontend contract/domain/editor/settings (types, policy,
  service, picker, TriggerCard WHEN, summaries/validation) + Jest
  companions; IDs: FR-09, AC-01/12/13.
- [x] T008 — E2E: extend `frontend/e2e/automations.spec.ts` (sun trigger
  create/save/reopen, summary) and `frontend/e2e/Settings.spec.ts`
  (intercepted search → pick → save) desktop + mobile; IDs: AC-01/12.

## Handoff

- [x] T009 — Backend checks: `go test ./...`, `go build ./...`, `go vet
  ./...`, race on `internal/automations`; gate: NH-05; done: recorded.
- [x] T010 — Frontend checks: `npm test -- --runInBand`, lint, build,
  `type-check:e2e` + relevant e2e desktop/mobile; IDs: SC-02.
- [x] T011 — Docs: OpenAPI search route, spec-068 + architecture addenda,
  plan 09 status, `specs/README.md` 104 row, `TODO.md`; gates: NH-01/04;
  done: links verified.

## Review fixes (2026-12-09)

Four independent review rounds are recorded in the PR; every Critical/High/Medium finding was fixed with a regression test (sun conditions vs automation-written state, negative offsets (draft parse/sync unit tests + e2e), notification readiness/convergence, migration marker and rollback, health watcher flap window and one-alert-per-incident, dedupe reservation, shutdown ordering). Residual trade-offs are documented in the specs/ADRs; no unapproved exceptions.
