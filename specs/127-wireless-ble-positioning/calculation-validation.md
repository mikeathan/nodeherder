# Data extraction and calculation correctness

Date: 2026-12-18 | Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | UI: [ui-design.md](ui-design.md) |
ADR: [adr-004](adr-004-range-and-solver-math.md)

This is the verification contract for the data path and math. The goal is meaningful, honest
outputs: exact decoding of what ESPHome sent, deterministic range bands with uncertainty, and a
validated solver design that can later produce multi-anchor positions without inventing data
from too few anchors. No real household device is required for normal automated tests; all
normal checks use synthetic raw frames and pure math fixtures.

## 1. BLE extraction contract

### Inputs and trust boundary

- Transport adapter receives ESPHome `BluetoothLERawAdvertisement` entries: `address` (uint64),
  `rssi` (signed integer), `address_type` (uint32), `data` (bytes up to 62).
- ESPHome packs `address` so the first displayed octet is the most significant byte
  (`0xAABBCCDDEEFF` → `AA:BB:CC:DD:EE:FF`). This must be fixture-tested against the firmware
  contract, not assumed from a string formatter.
- `data` may be: advertising ADs only; scan response ADs only; both concatenated (ESP32 merged
  frame); or split across separate messages for the same address. Padding/truncated final AD
  lengths must stop safely; no panic, no read past end.
- Arrival time is the only timestamp ESPHome provides. It is receipt-at-hub time (batch-level),
  not an on-air hardware timestamp. Keep monotonic time for windows; keep wall UTC for display.
  Do not promise sub-batch timing precision; track batch/arrival jitter as freshness.

### AD structure decoding requirements

Walk every well-formed AD element `(length, type, payload)` across the whole byte slice:
`length` is 1..255 including type; length 0 is end/padding; stop on truncation. Decode at
least:

| AD type | Contents | Required handling |
| --- | --- | --- |
| `0x01` Flags | 1 byte bitfield | Store all bits; never use as identity |
| `0x02/0x03` 16-bit UUID list | LE uint16 each | Format canonical uppercase 4 hex; support incomplete/complete; sort/dedupe for metadata |
| `0x04/0x05` 32-bit UUID list | LE uint32 each | Format canonical 8 hex; support both |
| `0x06/0x07` 128-bit UUID list | 16-byte LE UUID | Reverse to BLE canonical UUID order (bytes are transmitted little-endian); verify with golden vector |
| `0x08/0x09` Short/Complete Local Name | UTF-8 bytes | Prefer complete over short; safely bound/sanitize display; do not key identity on name |
| `0x0A` Tx Power Level | signed int8 dBm | Extract signed value. Treat as transmit-power metadata/hint, **not automatically RSSI@1m**; only use for range if an explicit documented model/calibration says so |
| `0x16/0x20/0x21` Service Data | 16/32/128-bit UUID + payload | Extract UUID and relevant beacon frame; Eddystone uses `0x16` with UUID `0xFEAA`; do not store raw payload bytes |
| `0x19` Appearance | LE uint16 | Decode LE correctly; support `0x0000`/unknown |
| `0xFF` Manufacturer Specific Data | Company ID LE uint16 + body | Parse every occurrence, first 2 bytes = company ID, body after; do not drop later occurrences; no raw body persistence |

Beacon-specific parsing (when present):
- **iBeacon** (`0xFF`, company `0x004C`, body `02 15`): UUID 16 bytes, Major/Minor big-endian,
  measured power signed int8 at body[22] (requires body length >=23). Stable identity key is
  `ibeacon:<uuid>:<major>:<minor>`; measured power is the beacon's advertised RSSI@1m candidate.
- **Eddystone** (`0x16`, UUID `0xFEAA`, UID frame `0x00`): frame type, calibrated TX power signed
  int8 at 0 m, 10-byte namespace, 6-byte instance. Stable key is
  `eddystone:<namespace>:<instance>`; document the 0 m→1 m conversion (`P1m = P0 - 41 dB`, as
  used by the ESPresense reference) only as a documented calibration convention, not a physical
  universal constant. TLM/EID/URL do not create stable device keys.

Metadata normalization:
- Identity keys depend only on stable identifiers: public/static address, iBeacon UUID+Major+Minor,
  Eddystone namespace+instance. Name, vendor, services, appearance, tx power, flags and
  advertisement ordering never enter the stable key.
- Merging frames for the same stable identity is deterministic and order-independent: combine
  metadata sets, prefer complete name over short name, latest/declared tx power with source
  provenance, and update an existing identity when a later packet is richer.
- A packet with unknown metadata yields an identity with unknown/absent fields, never guessed
  values. No raw AD bytes are logged/persisted or sent to the browser.

### Golden fixture matrix

Each row is a pure decoder test fixture (synthetic bytes or sanitized captures), asserting every
output field and that no panic/state mutation occurs:

1. Public address, empty ADs; random static top bits `11`; RPA top bits `01`; NRPA `00`;
   reserved `10`; zero address; address type public/random/public-id/random-id.
2. Flags-only advertisement; name in scan response only; complete + short names together;
   control characters/overlong UTF-8 name; duplicate ADs.
3. 16-bit, 32-bit and 128-bit service UUID lists with known byte-reversal vectors; appearance LE
   vectors (`0x0040` phone, `0x00C0` watch, unknown).
4. Signed Tx Power AD (`0x0A`): `0x00`, `0x04`, `0xF4` (-12), `0x80` (-128), verifying signed
   decoding.
5. iBeacon with measured power values positive/negative, truncated body, wrong company/subtype.
6. Eddystone UID with tx power at 0 m, URL/TLM/EID frames ignored for stable identity, truncated
   namespace/instance.
7. Multiple manufacturer data blocks and service data blocks in one frame; unknown company.
8. Merged advertisement + scan response bytes, split advertisements/scan response, reversed
   packet arrival order, duplicate packet; assert same identity and deterministic merged metadata.
9. Malformed length (`length > remaining`, zero length mid-frame, 255, trailing padding) across
   multiple truncation offsets; fuzz inputs never panic and never emit raw bytes.

## 2. RSSI window and single-proxy range model

### Validity and window

- RSSI is a signed integer in dBm. Treat `0` as unmeasured (existing hub convention) and `-127`
  or outer protocol sentinels as unmeasured, not as an extremely weak measurement. Define
  explicit accepted bounds (proposed `-120 <= rssi <= -1`, configurable while validating);
  reject non-finite values at ingress.
- Store per `(source, stable identity)` a bounded newest-first window using the existing shared
  limits (20 samples / 45 s; `rssiWindowSize`/`rssiTrendHorizon`, reused by `RSSIWindow`). Use
  monotonic receipt time; skip future timestamps at summary time and flag readings older than the
  horizon; process out-of-order timestamps deterministically.
- `Observe` reports whether a reading is retained in the bounded window and `Summary` reports
  the retained fresh sample count; the Phase 1 ingestion/service layer keeps per-source counters
  for accepted/invalid/future/out-of-window samples. A valid reading requires freshness (<=45 s)
  and at least 3 samples in the window before presenting a band; otherwise mode `unknown`/`stale`.

### Estimator

- Robust center: median by default (for even counts the two middle values are averaged; one shared
  helper is used by both the range window and the legacy trend snapshot); optionally trimmed
  mean (20%), with result and estimator recorded. Do not mix raw packets from different sources
  into one scalar; compute per source and show per-source values.
- Dispersion: MAD (`1.4826 * median(|x - median|)`) or IQR-based sigma, clamped to a minimum
  jitter floor (3 dB) and maximum (20 dB) captured in `range-vectors.json`; sample error shrinks
  with `sqrt(n)` but never leaves those bounds.
- Trend: existing half-window comparison with deadband (proposed >=3 dB) and minimum 3 readings;
  stale horizon yields `unknown`. Positive dB = signal strengthened = approaching; word and
  delta must accompany any arrow.
- Range formula for a source/identity:
  `P_norm = rssi_smoothed + rxOffsetDb`
  `d_m = 10 ^ ((txPowerAt1m - P_norm) / (10 * pathLossExponent))`
  where `txPowerAt1m` is global or per-device/declared usable ref, `n > 0`, and receiver offset
  is added (positive = this receiver reads weak). Validate ranges (e.g. ref -90..-30 dBm,
  n 1.5..5.0, offset -30..30 dB) and reject out-of-range config instead of silently clamping.
- Uncertainty: propagate RSSI dispersion + sample error through the log-distance model:
  `sigma_d ≈ d_m * ln(10) / (10*n) * sigma_rssi`. Show a coarse **interval/band** (e.g. using a
  bounded credible factor such as ±1.5 sigma, clipped to the configured display span) and
  confidence/freshness. Never show a false precise point/centimetre number or a bearing.
- Bands: expose configurable thresholds (defaults Near <2 m, Mid 2–6 m, Far >=6 m) with
  hysteresis/dwell so single jitter readings do not flip labels; always label the estimate as
  signal-based and include the source/calibration version used.
- Calibration derivation (if the operator chooses calibration): from medians at 1 m (`P1`) and a
  second known distance `d2` (`P2`), derive
  `n = (P1 - P2) / (10 * log10(d2))`; per-receiver offset is the difference against a reference
  receiver at the same distance. Reject degenerate/out-of-range fits and show residual/preview
  before explicit apply.

### Reference test vectors (must be shared by Go and TS)

| Input | Expected |
| --- | --- |
| ref -59, n 2.5, rssi -59, offset 0 | d = 1.0 m |
| ref -59, n 2.5, rssi -69, offset 0 | d = 10^((10)/(25)) ≈ 2.512 m |
| ref -59, n 2.5, rssi -59, offset +5 | normalized -54 → d < 1 m (sign check) |
| ref -59, n 2.5, rssi -69, offset -5 | normalized -74 → d ≈ 3.981 m |
| ref -59, n 3.0, rssi -79, offset 0 | d = 10^((20)/(30)) ≈ 4.642 m |
| missing/0/-127, n<3, stale >45 s | no distance; `unknown`/`stale` |
| identical noisy readings ±1 dB vs ±8 dB | interval/uncertainty wider for ±8 dB; band stable |

The same golden table must be asserted in backend and frontend tests so display and backend
cannot disagree because of separate hard-coded constants.

## 3. Future multi-anchor positioning correctness

Not implemented in this one-proxy increment; define now so the identity/window/settings/contract
seams stay valid.

### Evidence requirements

- Anchors need known 2D coordinates (millimetres in config, metres in solver), fresh calibrated
  per-anchor readings, and timestamped proximity to the same observation window. Use receipt
  windows; account for batch latency as uncertainty. A device hearing only 0–2 usable,
  non-degenerate anchors returns no 2D point (`near-anchor`/`range-only`/`room` instead).
- Anchors must be non-collinear and geometrically spread; line/corner-cluster layouts yield
  unusable geometry (large GDOP) and must be rejected/widened rather than rendered as a point.
- Obstruction/multipath creates a bias toward weaker RSSI (longer apparent range). Robust loss
  and calibration validation are required; never average raw readings across anchors unchanged.

### Solver formulation (deterministic, pure)

For candidate point `p` and anchor `i` with normalized smoothed RSSI `r_i`, model predicted
RSSI `m_i(p) = txRef_i - 10 n_i log10(max(d_i(p), d_min))`, residual `e_i = r_i - m_i(p)`, and
scale `σ_i` combining RSSI dispersion, calibration uncertainty and geometry:
- evaluate over a bounded floor grid (e.g. 0.25–0.5 m cells, or adaptive around prior) or a
  bounded deterministic local search; reject outside map/room bounds.
- score `log L(p) = Σ robust(e_i / σ_i) + log prior(p)` with a robust loss (e.g. Huber/Tukey)
  and previous-posterior/motion prior; apply max-speed damping so one outlier cannot teleport.
- derive posterior spread/credible region/covariance as the uncertainty output; room posterior
  is summed cell mass inside room polygons, with hysteresis for room changes.
- output only if geometry/support threshold passes (>=3 usable anchors, finite posterior,
  uncertainty below configured maximum, fresh); otherwise widen or fall back. Output:
  `mode`, optional x/y, uncertainty region/radius, anchors used, residuals/quality, room
  probabilities, timestamp. Never output a bearing/angle from RSSI.

### Solver validation harness (required with any future solver)

- Deterministic synthetic cases with exact analytic expected results: 3 anchors symmetrical
  around a point; 4 anchors square; device at grid points; 0/1/2 anchors; collinear anchors;
  duplicate anchor coordinates; device outside bounds; missing/stale anchor.
- Noise sweep: σ (4, 6, 8 dB), 1000+ seeded trials per layout/trajectory; report median/p90
  error, rejected-fix rate, uncertainty coverage (e.g. 90% credible region contains truth in
  synthetic trials), and outlier/max-velocity behavior. Targets are relative/empirical, not a
  promise of centimetre accuracy: room-level presence is the reliable outcome; point estimates
  are approximate.
- Calibration perturbation: wrong tx power by ±3 dB, wrong path loss ±0.3, per-anchor offset
  error; solver must either widen/flag confidence or degrade gracefully.
- Manual real-device procedure (separately authorized, not routine tests): place a known
  beacon/static device at marked floor positions, record median error per point and room
  confusion; compare with solver residuals and calibration; repeat across rooms/obstacles.

## 4. Implementation order for correctness

1. Golden decoder fixtures/fuzz tests first (pure `ble` package); fix 128-bit UUID byte order,
   signed tx power, iBeacon measured power, Eddystone tx power, metadata merge order and
   malformed handling.
2. Signal window + range math fixtures (Go + TS shared vectors); prove stale/invalid/offset/
   path-loss/uncertainty behavior before any UI range display.
3. Settings validation/calibration derivation + persistence/backup tests.
4. Source/diagnostic integration tests and bounded coalescing/race tests.
5. Only then the single-proxy list/detail/diagnostics UI and remove the fake radar/hard-coded
   distance logic.
6. Multi-anchor map/solver is a separate later increment with its validation harness and manual
   marked-point verification.
