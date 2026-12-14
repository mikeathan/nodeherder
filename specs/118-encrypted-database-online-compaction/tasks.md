# Tasks: Online compaction for encrypted integration and provider databases

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Implementation

- [x] T001 — Add lifecycle gate, snapshot drain, idempotent Close and `Compact()` to
  `repository.IntegrationRepository`; companion tests; IDs: FR-01/AC-01,02.
  Evidence: `TestIntegrationRepositoryCompactPreservesDataAndDrainsSnapshots`, `TestIntegrationRepositoryRecoversAfterFailedReopen`.
- [x] T002 — Add `Compact()`/availability delegation on runtime Service, EnrollmentRepository and
  Manager; tests; IDs: FR-02/AC-01,03.
  Evidence: runtime/enrollment/manager tests listed in plan traceability (including race sync and busy-close retry).
- [x] T003 — Wire integration/provider targets in hub coordinator and add storage usage entries;
  update tests; IDs: FR-02/AC-03,04.
  Evidence: `encryptedStorageCompactionTargets` + `TestEncryptedStorageCompactionTargetsSkipDegradedAndCompactOpenStores`; storage usage entries/tests.
- [x] T004 — Update stale documentation/OpenAPI/performance plan/spec index; IDs: FR-03.
  Evidence: `docs/api/openapi.yaml`, `docs/operations.md`, `docs/setup.md`,
  `docs/improvement-plans/03-performance.md`, `specs/README.md`.

## Verification

- [x] T005 — Run Go tests/race/vet/build, OpenAPI lint/docs checks; record actuals/unrun;
  gates: NH-05.
  Evidence: plan.md commands; OpenAPI lint/full matrix belong to spec 120.
