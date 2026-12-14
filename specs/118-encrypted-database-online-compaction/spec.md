# Spec: Online compaction for encrypted integration and provider databases

ID: 118 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

Spec 116 closed online compaction for every `utils/storage` key-value database but left the two
encrypted raw-bbolt databases (`DATA_DIR/integrations.db` and
`DATA_DIR/device-providers/integrations.db`) on the offline-only path because their shared
repository owned a bare `*bolt.DB` without a lifecycle gate. Operators cannot reclaim space from
those files from the running hub, and storage usage does not show them.

In scope:

- Add a lifecycle gate and online `Compact()` to `repository.IntegrationRepository`: ordinary
  reads/writes hold a shared lock during transactions, snapshots are drained with the existing
  bounded `ErrDatabaseBusy` contract, and compaction closes, rewrites via the shared atomic
  `storage.CompactFile` helper, verifies metadata and reopens the encrypted database in place.
- Expose delegation on the integration runtime `Service`, `deviceproviders.EnrollmentRepository`
  and `deviceproviders.Manager`, and register both targets with the all-database coordinator
  when storage is open.
- Add storage usage entries for both encrypted files and update operations/API/improvement-plan
  documentation and coordinator descriptions. The existing metrics-only route stays unchanged.

Out of scope:

- Changing encryption format, key rotation, backup/restore semantics or retention.
- Compacting while the integration service is degraded or the provider manager did not start;
  those optional stores remain absent/degraded and are not silently treated as empty.
- New public routes, authentication scopes or scheduler behavior.

## Scenarios and acceptance

### US-01 — Reclaim space from encrypted databases while the hub runs (P1)

Independent verification: Go repository/runtime/provider/coordinator tests and API/storage tests.

- AC-01: Given an open encrypted integration repository with data, when `Compact()` runs after
  churn/freed pages, then the file is rewritten through the atomic helper, metadata/schema and
  encrypted records still decrypt afterwards, the result reports before/after bytes, and a
  later reopen still works.
- AC-02: Given an open `storage.Snapshot` is held, `Compact()` waits a bounded interval and
  returns `storage.ErrDatabaseBusy` without touching the file; after the snapshot closes,
  compaction succeeds. Concurrent `View`/`Update` calls serialize safely with the swap under
  `-race`.
- AC-03: Given all-database compaction is invoked on a running hub where integration and
  provider storage are open, then `integrations` and `device-providers` targets are included
  with bounded labels and before/after/freed results; disabled/degraded optional stores are
  not invented as empty databases.
- AC-04: Given storage usage, then both encrypted database files appear as bounded entries
  (`integrations`, `device-providers`) and missing files report 0; compaction invalidates the
  cached usage report as before.

## Requirements and success

- FR-01: Add lifecycle-gated `Compact()` and safe snapshot draining to
  `repository.IntegrationRepository`; preserve all decrypt/upgrade fail-closed behavior.
- FR-02: Add `Compact()` delegation and availability checks on integration runtime Service,
  EnrollmentRepository and Manager; add both targets to `hub` compaction coordinator and usage
  entries. Acceptance: AC-01..04.
- FR-03: Update OpenAPI/API/operations/setup/performance docs and leave no stale claim that
  encrypted databases are offline-only.
- NFR-01: No format/schema change, no new dependency, no secret/path exposure in API/UI
  responses; encrypted file remains mode `0600` and is rewritten atomically on the same path.
- NFR-02: Lifecycle/race behavior uses bounded snapshot drain waits and idempotent close;
  degraded stores fail with bounded errors rather than panicking.
- SC-01: Repository compact/busy/round-trip and race tests, runtime/enrollment/manager tests,
  storage usage/coordinator tests pass; docs updated; unrun checks recorded.

## Questions and assumptions

- Q-01 (resolved): Compaction reuses the existing `storage.CompactFile` atomic rewrite and a
  repository-local gate mirroring the key-value lifecycle contract; no new encryption/copy
  format is introduced.
- Q-02 (resolved): Optional degraded integration/provider stores are skipped from coordinator
  registration at startup (matching other optional stores), and direct calls still return a
  bounded unavailable error.
