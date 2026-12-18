# Tasks: Working one-proxy BLE detection, identity and range

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Phase 0 + one-proxy detection/range UI implemented locally; map deferred

Each task maps to requirement/acceptance IDs or a constitutional gate. Phase 0 and the
one-proxy detection/range/UI increment are implemented locally; deferred backend cleanup and the
future multi-anchor map are listed under Deferred phases.

## Preparation

- [x] T001 — Pin the correctness contract in `spec.md` US-06, `calculation-validation.md`,
  `adr-004-range-and-solver-math.md`, and this task list; IDs: NH-01/04; done: planning artifacts
  written for review.

## Phase 0: extraction and range correctness (no UI in this phase)

- [x] T002 — Add golden BLE extraction fixtures/fuzz coverage and fix decoder extraction in
  `backend/internal/observations/ble.go`, `ble_test.go`; IDs: FR-09, AC-25/26 (decoder half);
  done: 128-bit UUID byte-order, 32/128-bit service-data UUIDs, signed Tx Power AD, appearance LE,
  iBeacon measured power (valid/truncated), Eddystone tx power (valid/truncated/non-UID), multiple
  manufacturer entries, name sanitisation, zero padding, merged/split frames, all truncation points
  and fuzz tests pass. Split-frame service metadata enrichment and complete-over-short name upgrade
  are covered in service tests.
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


## One-proxy UI and supporting fixes (implemented locally)

- [x] T007 — Source diagnostics/gate visibility: optional source diagnostic code (`subscription_rejected`),
  source strip with counters/calibration/last-advertisement detail, off/silent/rejected/quiet-conflict
  notices, split-frame metadata enrichment incl. complete-over-short name upgrade, service
  enrichment for split/missing frames; IDs: FR-01/02/09, AC-01..06, AC-11, AC-18, AC-20, AC-25/26.
  Note: FR-03 backend identity cleanup remains deferred under T011.
- [x] T008 — Replace fake radar/heatmap UI (components and domain helpers/tests removed) with the
  one-proxy stable-only list + detail experience: range-band pills/Gauge with uncertainty and
  stale/unknown states, search/class/range/status/friendly vendor filters, clear-all, sort by
  recent/title/nearest, single-device detail isolation, operator label save, accessibility and
  responsive layouts; IDs: FR-05/06, AC-12..20, AC-25/26.
- [x] T009 — Expand verified Bluetooth SIG company names (Apple, Microsoft, Samsung, Google,
  Sony, Sonos, Garmin, Nordic, Xiaomi, Espressif) and show friendly names in filters/details;
  preserve label when triage payload omits it (handler tests); delete old radar/heatmap components
  and dead domain activity/radar projection code.
- [x] T010 — Checks: backend package sweep with explicit package list, observations/esphome
  targeted race/vet/gofmt; frontend targeted Jest, lint (0 errors), build, type-check:e2e,
  wireless Playwright desktop/mobile; no routine real-device tests run. Exact numbers recorded in
  `plan.md` after the final run.
- [ ] T011 — Deferred: bounded coalescing ingest replacement, persisted calibration settings
  action/UI, backend stable-only summary/classification cleanup, future multi-anchor map.

## Deferred phases (not authorized by Phase 0)

- Bounded coalescing ingest refactor and backend stable-only summary/classification/evidence cleanup
  (including legacy `fam:` migration/pruning); UI currently filters stable identities and counts
  rotating advertisers, but the backend still emits all identities/family evidence.
- Persisted/editable calibration settings action/UI and band hysteresis; current UI displays shared
  defaults and shared range math.
- Manual authorized ESPHome proxy verification (no routine tests against household devices).
- Future multi-anchor map positioning (requires >=3 positioned/calibrated proxies; ADR-002/004).
