# Tasks: ESPHome transport hardening and ignored-frame diagnostics

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Implementation

- [x] T001 — Add `Dialer`/`DialContextWithDialer` seam and fake-dialer setup/cleanup tests;
  IDs: FR-01/AC-01,02.
  Evidence: client tests listed in plan traceability.
- [x] T002 — Add independent Noise NNpsk0 responder fixture plus malformed encrypted-frame
  validation/tests and sentinel errors; IDs: FR-02/AC-03,04.
  Evidence: `conn_encryption_test.go` independent responder/malformed tests; `ErrInvalidEncryptedFrame`.
- [x] T003 — Propagate skipped-frame count through session/supervisor/health/enrollment/manager;
  backend tests; IDs: FR-03/AC-05.
  Evidence: session/supervisor/manager tests in plan traceability.
- [x] T004 — Add frontend `skippedMessages` contract/UI/tests and update spec 038 contract,
  OpenAPI, NODEHERDER/notes; IDs: FR-03/AC-06,07.
  Evidence: contract test, Playwright device diagnostics test, contract/OpenAPI/NODEHERDER updates.

## Verification

- [x] T005 — Run nested-module test/race/fuzz/vet, backend provider/controller/API tests and
  frontend Jest/type-check/build/lint; record actuals/unrun; gates: NH-05.
  Evidence: plan.md command results; full matrix/OpenAPI lint run in spec 120.
