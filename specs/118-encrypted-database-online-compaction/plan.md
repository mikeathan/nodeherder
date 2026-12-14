# Plan: Online compaction for encrypted integration and provider databases

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed paths:

- `backend/repository/integrations.go` owns the strict encrypted `*bolt.DB` (`View`, `Update`,
  `Snapshot`, `Backup`, `Rotate`, `Close`). `backend/utils/storage/compact.go` owns the atomic
  `CompactFile` rewrite used by the key-value lifecycle gate.
- `backend/internal/integrations/runtime/service.go` owns a `*repository.IntegrationRepository`;
  `backend/internal/deviceproviders/{enrollments,manager}.go` wrap a separate encrypted store.
- `backend/internal/hub.go` builds the `compaction.OnlineCoordinator` targets;
  `backend/internal/systemhealth/storage.go` lists bounded storage entries.

Design:

1. Refactor `IntegrationRepository` to hold the DB handle behind a lifecycle gate mirroring
   `BoltKeyValueDatabase`: `mu sync.RWMutex` for ordinary transactions, `lifecycleMu` for
   Close/Compact, and snapshot admission/drain (`snapshotMu`, `snapshots`, `compacting`) with the
   same bounded `storage.ErrDatabaseBusy` behavior. `Snapshot` admits before beginning its read
   transaction and releases on snapshot Close. `Close` drains snapshots and is idempotent.
   `Compact` takes the gate, closes the handle, calls `storage.CompactFile(path)`, reopens with a
   bounded retry, verifies metadata, and returns the result; failures reopen/read best-effort
   and never lose the original file.
2. Add `Service.Compact()` + `StorageAvailable()` in `internal/integrations/runtime/service.go`
   (degraded/closed returns a bounded error), `EnrollmentRepository.Compact()`, `Manager.Compact()`
   and add `Compact` to the manager's enrollment store interface.
3. In `internal/hub.go`, register `integrations` ("Integrations") when the service is available
   for storage and `device-providers` ("Device providers") when the provider manager started.
   Extend `systemhealth.StorageUsageProvider` with the two bounded file entries (missing = 0).
4. Update `backend/internal/storage/compaction/compact.go` package comment, API/openapi text,
   setup/operations docs, performance plan note, and spec index.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 118 scenarios/Q-01..02 before edits | PASS | PASS |
| NH-02 | No device/automation/command semantics change; maintenance pauses transactions briefly | PASS | PASS (existing behavior tests unaffected) |
| NH-03 | Existing protected route/auth; no paths/secrets in responses; encrypted file remains private | PASS | PASS (result path not exposed; encrypted round-trip test) |
| NH-04 | Existing repository/service/hub/coordinator boundaries; additive targets/usage entries; no new dependency | PASS | PASS (docs/coordinator/labels updated) |
| NH-05 | Repository busy/snapshot/round-trip/race tests, runtime/provider tests, usage tests, existing API tests | PASS | PASS (commands below) |
| NH-06 | Atomic same-path rewrite via tested helper, data/decrypt verification, bounded busy/error, degraded stores skipped | PASS | PASS (snapshot drain + reopen tests) |
| BE-01 | Storage gate in repository; runtime/provider delegate; hub composition wires targets | PASS | PASS (`TestEncryptedStorageCompactionTargets...`) |
| BE-03 | Mutex/gate ownership, bounded snapshot drain, idempotent close, race tests on repository/runtime/providers/compaction | PASS | PASS (`-race` affected packages) |
| BE-04 | No schema change; encrypted records preserved; usage entries/cache invalidation tested | PASS | PASS |
| BE-05 | API docs updated to include encrypted targets; no new route contract; errors bounded | PASS | PASS (OpenAPI/operations/setup/performance plan) |

## Contracts, data, rollout

- No wire/storage schema change. `POST /api/system/storage/compact/all` result list gains
  additive `integrations`/`device-providers` entries when those stores are open.
- Storage usage entries are additive and remain bounded ids/labels; missing files report 0.
- Version: PR already carries its single MINOR bump (`3.8.0`, spec 114).
- Rollback: revert code; files are unchanged format and remain readable by prior releases.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01,02 | `repository/integrations.go`, `repository/integrations_test.go` | `TestIntegrationRepositoryCompactPreservesDataAndDrainsSnapshots` (busy snapshot, concurrent view, shrink/data/reopen), `TestIntegrationRepositoryRecoversAfterFailedReopen` (lazy recovery after injected reopen lock failure) | PASS |
| FR-02/AC-03,04 | runtime service, enrollments/manager, hub coordinator, systemhealth storage | `TestServiceCompactPreservesEncryptedStateAndReportsDegraded`, `TestServiceCompactSynchronizesWithClose` (race), `TestEnrollmentRepositoryCompactPreservesEnrollments`, `TestEnrollmentRepositoryCloseRetriesAfterBusy`, `TestManagerCompactDelegatesToEnrollmentStore`, `TestManagerCloseRetriesAfterBusyStore`, `TestEncryptedStorageCompactionTargetsSkipDegradedAndCompactOpenStores`, storage usage 10-entry test | PASS |
| FR-03 | compaction package docs, docs/api, operations/setup/performance plan | docs updated | PASS |
| NFR-01..02, SC-01 | all above | race/tests/vet/build recorded below | PASS |

Commands actually run:

- Backend (`backend/`): `go test ./internal ./repository/... ./internal/deviceproviders/... ./internal/integrations/... ./internal/systemhealth/... ./internal/storage/compaction/... -count=1` — PASS.
- `go test -race ./repository/... ./internal/deviceproviders/... ./internal/integrations/runtime/... ./internal/systemhealth/... ./internal/storage/compaction/... -count=1` — PASS.
- `go vet` on affected packages and `go build . ./internal/... ./store/... ./models/... ./repository/... ./utils/...` — PASS.
- Full `go test ./...` remains blocked locally by the pre-existing unreadable `backend/data/device-providers`; OpenAPI lint is recorded in spec 120; live Compose scrape remains UNRUN.

## Debt, risks, exceptions

- Compaction still requires free space for a second copy on the data filesystem; the bounded
  error remains generic to the API.
- Online compaction of an encrypted database can still fail if another process holds the bbolt
  lock; the hub reverts to a readable reopened/original state and reports `compaction_failed`.
