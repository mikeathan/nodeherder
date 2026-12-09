# Tasks: Automation recipes move under DATA_DIR

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks; maintainer review pending)

Evidence: migration + backup directory-source tests pass; race on automations/backup/controllers pass; UID-65532 probes: legacy configs/automations DENIED, DATA_DIR/automations OK; manage-stack tests 77/77.

## Preparation

- [x] T001 — Reproduce: UID-65532 container write to `configs/automations`
  denied; after chown succeeds (live host unblocked immediately as mitigation).
  IDs: AC-01; done: probe output recorded in spec 087 addendum history.
- [x] T002 — Reject chown-allowlist expansion; record ADR-001 (single
  writable root); done: spec + ADR written.

## Coverage and implementation

- [x] T003 — Migration + tests in `backend/internal/automations/migration.go`
  / `migration_test.go` (temp dirs: copy, marker gating, no resurrection,
  partial failure); IDs: FR-02, AC-02…04.
- [x] T004 — Engine storage root → `$DATA_DIR/automations`
  (`AutomationsDir()`), migration wired in `hub.Register`; IDs: FR-01/02.
- [x] T005 — Backup directory source (buildEntries expansion + hub source)
  + test; IDs: FR-03, AC-05.
- [x] T006 — Revert script/docs/compose configs-chown additions; spec 087
  correction addendum; IDs: FR-04.
- [x] T007 — Live verification: UID-65532 probe against `$DATA_DIR/automations`
  on this host succeeds; legacy location untouched.

## Handoff

- [x] T008 — Backend checks: `go test` enumerated packages + race on
  automations/backup; `manage-stack.test.cjs`; gate: NH-05.
- [x] T009 — E2E automations spec (persistence through real engine) desktop.

## Review fixes (2026-12-09)

Four independent review rounds are recorded in the PR; every Critical/High/Medium finding was fixed with a regression test (sun conditions vs automation-written state, negative offsets, notification readiness/convergence, migration marker and rollback, health watcher flap window and one-alert-per-incident, dedupe reservation, shutdown ordering). Residual trade-offs are documented in the specs/ADRs; no unapproved exceptions.
