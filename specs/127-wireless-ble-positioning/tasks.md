# Tasks: Working one-proxy BLE detection, identity and range

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Phase 0 complete locally; later phases not authorized

Each task maps to requirement/acceptance IDs or a constitutional gate. UI replacement and
service/source/identity phases are not started.

## Preparation

- [x] T001 — Pin the correctness contract in `spec.md` US-06, `calculation-validation.md`,
  `adr-004-range-and-solver-math.md`, and this task list; IDs: NH-01/04; done: planning artifacts
  written for review.

## Phase 0: extraction and range correctness (no UI/radar yet)

- [x] T002 — Add golden BLE extraction fixtures/fuzz coverage and fix decoder extraction in
  `backend/internal/observations/ble.go`, `ble_test.go`; IDs: FR-09, AC-25/26 (decoder half);
  done: 128-bit UUID byte-order, 32/128-bit service-data UUIDs, signed Tx Power AD, appearance LE,
  iBeacon measured power (valid/truncated), Eddystone tx power (valid/truncated/non-UID), multiple
  manufacturer entries, name sanitisation, zero padding, merged/split frames, all truncation points
  and fuzz tests pass. Split-frame service metadata enrichment remains Phase 1.
- [x] T003 — Add shared range reference vectors in
  `specs/127-wireless-ble-positioning/contracts/range-vectors.json`; IDs: FR-10, AC-27..29;
  done: vector file committed with defaults, range limits asserted in Go/TS and window limits
  asserted in Go, distance, boundary, invalid, uncertainty, sigma (incl. maximum), and calibration cases.
- [x] T004 — Implement pure Go range math and bounded RSSI window in
  `backend/internal/observations/range.go`, `rssi_window.go` with companion tests reading the
  shared vectors; IDs: FR-10, AC-27..29; done: `go test ./internal/observations/...` passes.
- [x] T005 — Implement matching pure TypeScript range math in
  `frontend/src/domain/observations/range.ts`, wire `presentation.ts` to delegate without
  changing existing API, and add tests reading the same vectors; IDs: FR-10, AC-28/29; done:
  targeted Jest tests pass; no UI/radar/component changes.
- [x] T006 — Record actual checks and update traceability/status in `plan.md`, `spec.md`,
  `specs/README.md`; gates: NH-05; done: backend targeted tests/race/vet and frontend targeted
  Jest/build/lint/type-check/browser checks recorded with environment limits and unrun full
  backend sweep. No UI replacement in this phase.

## Deferred phases (not authorized by Phase 0)

- Detection/source diagnostics, bounded ingest, split-frame metadata enrichment in service.
- Stable identity/evidence/legacy family cleanup.
- Range/settings contract integration and one-proxy list/detail/diagnostics UI (replacing radar).
- Future multi-anchor map positioning (requires >=3 positioned/calibrated proxies; ADR-002/004).
