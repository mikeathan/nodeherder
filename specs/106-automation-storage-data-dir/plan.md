# Plan: Automation recipes move under DATA_DIR

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend N/A

## Context and design

`JsonDiskStorage` has exactly one consumer (the automation engine), so the
root move is contained: `NewEngine` resolves
`filepath.Join(utils.GetDataDir(), "automations")` instead of the
CWD-relative const. `MigrateLegacyAutomations` (new
`internal/automations/migration.go`) copies legacy `*.json` recipes once,
marker-gated; `hub.Register` calls it before `RegisterHubController` and
logs the outcome without ever blocking startup. Backup: `buildEntries`
gains directory-source expansion reusing `walkFiles` (prefix
`data/<name>`, skipping `.automation-*` temp files and restore transients,
keeping `.migrated`); `hub.Register` registers
`{Name:"automations", File:$DATA_DIR/automations, Optional:true}`.
`manage-stack.sh`/docs/compose revert their mid-investigation
`configs/automations` ownership additions (the path is now read-only
input for the backend); spec 087's addendum is corrected to point here.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md with reproduction (container probe) + AC-01…06 | PASS (design) | pending |
| NH-02 | Recipe semantics unchanged; failed saves still roll back publish (now only on real IO errors) | PASS (design) | pending |
| NH-03 | No new routes/exposure; recipes contain ids/text already served authenticated | PASS (design) | pending |
| NH-04 | ADR-001; single storage owner (`JsonDiskStorage` root param); backup format v1 unchanged | PASS (design) | pending |
| NH-05 | Migration unit tests (temp dirs), backup entry test, container probe, full suites + e2e | PASS (design) | pending |
| NH-06 | Copy-not-move + marker (no resurrection, no loss); partial migration retries next boot | PASS (design) | pending |
| BE-01 | Migration in automations domain; hub wiring only calls it | PASS (design) | pending |
| BE-04 | Existing-data migration with fixtures in tests; downgrade behaviour documented | PASS (design) | pending |
| BE-05 | No API change | PASS (design) | pending |

## Contracts, data, rollout

- On-disk only. Deploy order: backend image alone suffices (frontend
  unaffected); first boot migrates. Rollback: previous binary reads legacy
  copies (stale after new-location edits — documented).
- Backup/restore: v1 format unchanged; entries gain `data/automations/*`.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01/06 | `engine.go` | engine/store behaviour in temp DATA_DIR; full backend suite | PASS (local): migration tests incl. partial-failure rollback; backup directory-source test; UID-65532 probes (legacy DENIED, DATA_DIR OK); manage-stack tests 77/77 |
| FR-02, AC-02…05 | `migration.go`, `hub.go` | `migration_test.go`: copy/skip/marker/partial cases | PASS (local): migration tests incl. partial-failure rollback; backup directory-source test; UID-65532 probes (legacy DENIED, DATA_DIR OK); manage-stack tests 77/77 |
| FR-03, AC-05 | `internal/backup/archive.go`, `hub.go` | backup test: directory source entries listed; restore staging covered by existing restore tests | PASS (local): migration tests incl. partial-failure rollback; backup directory-source test; UID-65532 probes (legacy DENIED, DATA_DIR OK); manage-stack tests 77/77 |
| FR-04 | `scripts/manage-stack.sh`, docs, compose | `manage-stack.test.cjs` green; grep shows two-mount model restored | PASS (local): migration tests incl. partial-failure rollback; backup directory-source test; UID-65532 probes (legacy DENIED, DATA_DIR OK); manage-stack tests 77/77 |

## Debt, risks, exceptions

- Legacy copies remain stale-by-design after migration (downgrade keeps
  bug-compatible reads; upgrade never overwrites new-location edits).
- Read-only `configs` mount for the backend service is a possible later
  hardening (offline restore containers unaffected) — not this change.
- No exceptions requested.
