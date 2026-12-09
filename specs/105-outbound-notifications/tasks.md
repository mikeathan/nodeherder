# Tasks: Outbound notifications (ntfy) from automations and system health

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

Evidence: backend enumerated `go test` full pass + race on notify/automations/api; frontend Jest 178/1238; desktop e2e automations (sun+notify) and Settings (notifications) passed, mobile subset passed.

## Preparation

- [x] T001 — Decisions recorded (ntfy-only v1, pluggable channel, deferred
  token/battery/Web Push); IDs: Q1–Q5; done: spec Questions, ADR-001.
- [x] T002 — Rule checks in `plan.md`; IDs: NH-01…06, BE-01…05, FE-01…05;
  done: table complete before implementation.

## Coverage and implementation

- [x] T003 — Settings `NotifyConfig` (validate/save/load) + tests in
  `cache_test.go` companion; IDs: FR-01, AC-03.
- [x] T004 — `internal/notify` dispatcher + ntfy channel + tests
  (httptest, dedupe, sentinels, status); IDs: FR-02/03, AC-01/02/05.
- [x] T005 — Health watcher + tests (transitions, recovery, repeat window,
  disabled); IDs: FR-05, AC-07…09.
- [x] T006 — `notify` automation action + engine binding + tests
  (validation, unbound failure, sibling isolation); IDs: FR-04, AC-04/06.
- [x] T007 — HTTP handlers (status/config/test) + health snapshot section +
  tests; wiring in `hub.go`/`hub-controller.go`; IDs: FR-06/07, AC-10.
- [x] T008 — Frontend service + Notifications settings section + editor
  notify action (types/contracts/domain/component) + Jest companions;
  IDs: FR-08, AC-11.
- [x] T009 — E2E: extend `frontend/e2e/automations.spec.ts` (notify action
  create/save/run) and `frontend/e2e/Settings.spec.ts` (notifications
  section save/status/test-failure) desktop + mobile.

## Handoff

- [x] T010 — Backend checks: `go test ./...`, `go build ./...`, `go vet
  ./...`, race on notify/automations/api; gate: NH-05; done: recorded.
- [x] T011 — Frontend checks: `npm test -- --runInBand`, lint, build,
  `type-check:e2e` + relevant e2e; IDs: SC-02.
- [x] T012 — Docs: OpenAPI notify routes, plan 09 status,
  `specs/README.md` 105 row, `TODO.md`, operations note on topic secrecy;
  gates: NH-01/04; done: links verified.

## Review fixes (2026-12-09)

Four independent review rounds are recorded in the PR; every Critical/High/Medium finding was fixed with a regression test (sun conditions vs automation-written state, negative offsets, notification readiness/convergence, migration marker and rollback, health watcher flap window and one-alert-per-incident, dedupe reservation, shutdown ordering). Residual trade-offs are documented in the specs/ADRs; no unapproved exceptions.
