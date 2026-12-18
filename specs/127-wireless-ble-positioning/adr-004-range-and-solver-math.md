# ADR-004: Validated signal math and a deterministic, uncertainty-first solver

Status: proposed | Date: 2026-12-18
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: none recorded |
Rules: NH-04, NH-05, NH-06, BE-01, FE-01, FE-02

## Context and options

The current code extracts a subset of BLE metadata, applies metadata only on first aggregate
creation, and computes range from hard-coded `-59 dBm`/`2.5` in browser code. It does not expose
an estimator, uncertainty, freshness, receiver offsets, beacon power or validation. Research
and production systems show RSSI is noisy, biased by obstruction/antenna orientation and only
yields a coarse range with one anchor; 2D positioning requires >=3 calibrated non-collinear
anchors and still has metre-scale error indoors.

Options:

1. **Copy a formula into the UI and keep values approximate.** Fast, but backend and frontend
   disagree, hidden constants survive, and no meaningful uncertainty or calibration is possible.
2. **Single-reference distance formula plus coarse bands with uncertainty (chosen for this
   increment).** Pure, shared, fixture-tested extraction and range math; no position claim;
   calibration values visible and validated. Future multi-anchor solver uses the same
   normalized readings and uncertainty model.
3. **Integrate an external positioning engine now.** More complete but adds a runtime service,
   contract and lifecycle dependency; rejected while current increment is one proxy.

## Decision and consequences

Choose **option 2** with a deterministic future solver contract.

- **Extraction**: canonical AD parsing across merged/split frames; correct little-endian UUIDs
  and signed fields; extract iBeacon measured power and Eddystone tx power (documented 0 m→1 m
  convention); every stable key depends only on stable identifiers. Golden fixtures and fuzz
  tests cover every field and malformed input.
- **Window/estimator**: bounded per-`(source, identity)` RSSI window, median/trimmed mean,
  MAD-based dispersion, freshness/staleness and sample-count requirements; per-source, never
  mixed. Invalid RSSI (`0`, `-127`, out of bounds) is missing, not zero.
- **Range model**: `d = 10^((txPowerAt1m - (rssi + rxOffsetDb)) / (10 * n))`; validated config
  ranges; propagate dispersion to an uncertainty interval/band; show coarse bands with
  hysteresis + uncertainty wording. Shared Go/TS reference vectors prevent drift. No bearing or
  point with one proxy.
- **Future solver**: deterministic posterior over bounded floor grid (or bounded search) with
  robust residual loss, prior/motion damping, stale/geometry checks, >=3 usable non-collinear
  anchors, and uncertainty region output; synthetic validation harness and separately
  authorized marked-point manual checks. No solver output without passing support/geometry
  checks.
- **Consequences**: slightly more pure code and tests before UI can show range; honest coarse
  output with uncertainty instead of false precision; calibration/config must be versioned and
  validated; future solver can reuse the same normalized inputs/windows without changing the
  one-proxy contract.

## Verification

Golden decoder vectors/fuzz tests; shared range reference table in Go and TS; staleness/invalid/
hysteresis/calibration tests; store validation/backup tests; future synthetic solver harness
(layout/noise coverage) before any map UI. See [calculation-validation.md](calculation-validation.md).
