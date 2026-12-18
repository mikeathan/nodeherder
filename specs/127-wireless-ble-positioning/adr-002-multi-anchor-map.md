# ADR-002: Calibrated multi-anchor map with explicit uncertainty and fallback modes

Status: deferred (future extension; not in spec 127's current one-proxy increment) | Date: 2026-12-17; scope updated 2026-12-18
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: none recorded |
Rules: NH-04, NH-05, FE-03, FE-04. Relates to
[064 ADR-003](../064-wireless-observations/adr-003-observation-viewer.md) and
[065 ADR-003](../065-observation-classification/adr-003-classification-viewer.md).

## Scope note (2026-12-18)

The operator currently has one observing BLE proxy (plus three ESP32-S3 boards available for
later use). The current increment is one-proxy detection/range/list only; this ADR records the
future multi-anchor map option so the identity/source/range/contract seams stay compatible. It
does not authorize or require map/anchor/solver work now. If implemented later, the minimum is
three positioned, calibrated, non-collinear ESP32-S3/ESP32 proxies per floor; room/range mode
remains the honest fallback when fewer are usable.

## Context and options

Research ([research.md](research.md)) shows BLE RSSI is a noisy, calibration-dependent range
measurement. One anchor yields a ring, two yield ambiguous intersections, and 3+ non-collinear
calibrated anchors can yield a point with metre-scale uncertainty indoors. The existing hash
spoke radar is not a position and its hard-coded path-loss constants are unrelated to the room.

Options:

1. **Improve the polar radar with calibrated rings.** Still draws devices on invented spokes; no
   position, no anchors/rooms, and misleading to an operator.
2. **Room-only presence.** One anchor per room + nearest-anchor hysteresis is reliable and simple,
   but cannot show "where on the floor" or a position map and wastes multi-proxy deployments.
3. **Mode-aware spatial UI: floorplan position with uncertainty when supportable; room/range
   fallback otherwise (chosen).** Backend owns calibration and estimation; UI selects the honest
   presentation based on the result mode.

## Decision and consequences

Choose **option 3**.

- **Calibration model**: global `txRefRssiAt1m` and `pathLossExponent`, optional per-identity
  `txRefRssiAt1m` (or beacon-declared measured power), per-anchor `rxOffsetDb` added to readings,
  plus anchor map coordinates in millimetres (matching NodeHerder's spatial coordinates) converted
  to metres in the solver. Defaults are visible and editable; no hidden browser constants.
- **Ingest/window**: per `(source, identity)` bounded time window; robust smoothed RSSI
  (median/trimmed estimator), sample count, dispersion and last-seen freshness. Outliers/weak
  readings and stale anchors are excluded, not silently clamped into the solver.
- **Solver**: deterministic weighted log-likelihood/posterior over a bounded floor grid using
  normalized RSSI readings, with a previous-position/motion prior and maximum-speed damping.
  Output includes estimate (only with >=3 usable anchors), uncertainty radius/region, anchors used,
  quality, room probabilities and timestamp. Room assignment uses hysteresis.
- **Fallback modes**: 1–2 usable anchors -> `near anchor`/`range only` (no 2D point/bearing);
  one anchor per room -> room presence; insufficient/uncalibrated map -> list + diagnostics with
  a setup path. Unknown/stale never renders as a fresh point.
- **UI**: replace `ObservationRadar.vue` and the frontend distance model with a floorplan
  `WirelessMap` (rooms/walls/anchors/devices/uncertainty/trails, pan/zoom/fit, accessible table)
  and device detail/calibration surfaces. Existing `SpatialCanvas.vue` is not reused directly
  because it is a single-device sensor-relative editor; only pure shared canvas/coordinate
  primitives may be reused after review.
- **Persistence**: map/rooms/anchors/calibration are a validated, versioned configuration record
  with backup/restore; positions/trails are live memory-only and cleared/stale on restart. No raw
  advertisement payloads are persisted.

Alternatives rejected: integrating ESPresense Companion as a mandatory service (extra runtime
dependency/lifecycle; design still informs this implementation); AoA/UWB hardware (out of scope);
faking geometry from RSSI shape/hash (rejected on physics and trust).

Verification: pure Go solver tests for 3+ anchors, 0–2 anchors, collinear/degenerate geometry,
outliers, stale anchors, calibration changes and room hysteresis; TypeScript domain/UI tests for
modes/uncertainty; browser layout/keyboard fixtures at 390/1280px; manual authorized proxy check.
The concrete extraction/window/solver formula and validation harness are in
[calculation-validation.md](calculation-validation.md) and [ADR-004](adr-004-range-and-solver-math.md);
the solver is not implemented until a later increment.
