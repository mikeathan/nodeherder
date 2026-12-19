# Spec: Working one-proxy BLE detection, identity and range

ID: 127 | Status: Draft — Phase 0 + one-proxy detection/range/UI + T011 calibration/stable-only/coalescing implemented locally; map deferred | Owner: agent draft for maintainer review | Updated: 2026-12-19
Constitution: 1.0.0 (Proposed) | Components: both (backend + frontend)
Follows: [064](../064-wireless-observations/spec.md),
[065](../065-observation-classification/spec.md),
[066](../066-wireless-viewer-legibility/spec.md),
[126](../126-wireless-observations-usability/spec.md).
Selected scope: one-proxy detection and range; multi-proxy 2D map positioning is deferred.

This spec states outcomes. It does not claim ratification, reviewer approval or implementation
authorization.

## Problem, scope, exclusions

### Problem

The current wireless observation feature does not work reliably with a single ESPHome Bluetooth
proxy:

1. **Detection can be silently off or misdiagnosed.** Observation is gated by a separate
   "Enrolled sensors" integration in addition to the ESPHome proxy enrollment. While that gate is
   closed, `ObserveAdvertisements` and `RecordSourceActivity` discard data without telling the
   UI, so a connected source can be reported as "Check that this device runs `bluetooth_proxy`".
   ESPHome's `bluetooth_proxy` also accepts only one raw-advertisement subscriber per device; a
   later subscriber (for example Home Assistant) replaces the earlier one and the replaced client
   is not notified. A shared proxy can therefore stop delivering to NodeHerder and look like a
   broken radio.
2. **Advertisements are not decoded/merged robustly.** ESPHome can deliver advertisement + scan
   response concatenated (up to 62 bytes) or as separate frames. Current code decodes each frame
   independently, only applies metadata when an aggregate is first created, and ignores later
   richer packets (name/vendor/services). A split scan response can create a different family or
   lose metadata.
3. **Identity/classification is built on an unreliable grouping key.** `Family` hashes an
   advertisement shape and is used as the evidence, triage and classification key for rotating
   addresses. It omits names, truncates manufacturer payloads and can merge unrelated devices
   (all empty/flag-only packets or common Apple continuity types) while splitting one device
   across scan-response variants. A family decision can hide or label unrelated traffic.
4. **The radar is not a range view.** `ObservationRadar.vue` places devices on a hash-derived
   spoke and uses hard-coded `txPowerAt1m=-59`/`pathLossExponent=2.5`, with no uncertainty,
   calibration, anchor data or explanation of data limits. With one proxy, RSSI gives only a
   noisy range band/ring, never a bearing or 2D point.
5. **There is no path from an empty/incorrect view to a working one.** Source diagnostics are not
   actionable, there is no clear enable control, no honest single-proxy range presentation, and
   the session activity heatmap resets on reload and uses the same hard-coded conversion.

Research findings and references are in [research.md](research.md). Key facts: one proxy measures
RSSI only; RSSI is a noisy range proxy affected by antenna orientation, metal, walls, body
blockage and transmitter power; a 2D position needs >=3 calibrated, non-collinear anchors and is
metre-scale indoors. A single-proxy detection/range feature is therefore the reliable increment.

### Outcome

With one ESPHome Bluetooth proxy, the operator can:

- see whether observation is enabled, subscribed and receiving; distinguish "off", "no
  `bluetooth_proxy`", "unsupported/rejected subscription", "was receiving and stopped (possible
  subscriber conflict)" and "listening, no devices";
- see stable devices with reliable identity, metadata enrichment over time and persisted triage
  decisions; rotating/unidentified advertisers are bounded nearby-signal counts, not fake devices
  or family-merged history;
- see honest range information for each stable device: smoothed RSSI, range band/ring with
  uncertainty wording, freshness and recent signal history; never a hash-derived bearing or a
  2D position point;
- use the list and detail views without requiring a map, anchors, calibration or more than one
  proxy;
- inspect source diagnostics and know what to fix when nothing arrives.

### Scope

In scope: BLE ingestion from ESPHome Bluetooth proxies; merged/split AD decoding and metadata
enrichment; source gate + subscription/receipt diagnostics; bounded coalescing ingest; stable
identity resolution (public/static address, iBeacon, Eddystone) with rotating traffic kept as
bounded anonymous summaries; stable-device triage/classification preservation and legacy family
cleanup rules; single-proxy range model (per-device/source RSSI window, calibration values,
uncertainty/range bands); removal of the fake radar; list/detail/diagnostics UI; versioned
contracts; tests.

Exclusions (deferred or out of scope):

- **Multi-proxy 2D map/positioning / floorplan / anchor solver / anchor calibration**:
  deferred to a later spec when three or more positioned/calibrated proxies are available.
  The contract/design leaves a seam; no anchors or positions are required now.
- IRK retrieval/storage/pairing workflows (security review required).
- BLE direction finding (AoA/AoD), UWB hardware, ML re-identification/fingerprinting.
- Active scanning changes, firmware changes, raw payload persistence, MQTT/Home Assistant
  integration of positions, automation actions from positions.
- Any automatic hijacking of another ESPHome API subscriber (e.g. Home Assistant).

### Current-code evidence (observed facts)

- `backend/internal/observations/service.go` — `Active` gate drops batches/source activity;
  queue rejects newest on full; snapshot exposes only one primary smoothed RSSI/trend and latest
  per-source raw RSSI; no explicit source health state beyond counters.
- `backend/internal/observations/ble.go` — `metadataSignature`/`familyToken`/`summaryKeyFor`/
  `decisionFor` apply family keys to unstable identities; metadata is only applied on first
  aggregate creation; `parseMetadata` ignores names and truncates manufacturer prefixes.
- `backend/internal/deviceproviders/esphome/advertisement.go`, `session.go` — raw subscription is
  per session with no source state/diagnostic; merged/split frames are decoded independently;
  legacy/unsupported firmware paths are silent.
- `frontend/src/components/wireless/ObservationRadar.vue` — `bearingForIdentity` hash spokes;
  hard-coded path-loss inputs; no uncertainty or "no bearing" single-proxy presentation; large
  duplicated style blocks.
- `frontend/src/domain/observations/{presentation,activity}.ts` — hard-coded distance conversion
  in the browser; session heatmap resets on reload; not a range/detail view.
- `frontend/src/components/wireless/WirelessViewer.vue`, `useObservationViewer.ts` — no
  enable/setup/diagnostics surface; no honest off/silent/no-devices distinction beyond current
  notices.

## Scenarios and acceptance

### US-01 — Know whether one-proxy detection is working (P1)

- AC-01: Given an enrolled ESPHome device with `bluetooth_proxy` and observation enabled, when it
  connects and receives advertisements, then the viewer reports connected, subscription state,
  raw advertisements received, decoded identities, accepted/coalesced counts, drops and last
  advertisement time.
- AC-02: Given observation is turned off/not enabled, when the viewer opens, then one clear status
  says observation is off and offers one action to turn it on; sources are not falsely reported
  as "check `bluetooth_proxy`" because of the disabled gate.
- AC-03: Given ESPHome rejects the subscription, the device has no `bluetooth_proxy`, or firmware
  is unsupported, then the source shows a distinct actionable diagnostic without credentials/raw
  payload data.
- AC-04: Given a connected source previously delivered advertisements and then stops while still
  connected, then the viewer says no advertisements are arriving and warns that another ESPHome
  API client (e.g. Home Assistant) may have claimed the proxy's single raw-advertisement
  subscription, with the one-client/dedicated-proxy explanation; it does not falsely blame
  `bluetooth_proxy` or claim certainty it cannot observe.
- AC-05: Given ads/scans arrive faster than the worker drains, then the newest reading per
  `(source, identity)` is retained for a bounded window, accepted/coalesced/drop counts are
  visible, memory stays bounded and the live view is not delayed by stale backlog.
- AC-06: Given advertisement and scan response arrive merged or split, when decoded, then one
  identity is produced for that address and name/vendor/service/tx-power metadata is combined and
  enriched on later packets.

### US-02 — Identities and triage are trustworthy (P1)

- AC-07: Given a public/static address, iBeacon `UUID+Major+Minor`, or Eddystone
  `namespace+instance`, when observed repeatedly, then it is one stable identity across restarts
  and unrelated address rotations.
- AC-08: Given a rotating/unresolvable address with no configured resolver, then it is marked
  unidentified and appears only as a bounded nearby-signal count or transient session hint; it is
  not merged with other advertisers by advertisement shape and gets no permanent triage/history.
- AC-09: Given an operator marks a stable identity known/ignored, when new ads arrive, then the
  decision applies only to that identity; it never applies to a rotating family or unrelated
  devices sharing vendor/type hints.
- AC-10: Given legacy family decisions/summaries exist from spec 126, then stable identity
  decisions remain valid, family-scoped decisions are not applied to unrelated devices, and
  legacy rows are harmless/pruned or explicitly cleaned per documented migration.
- AC-11: Given metadata (vendor/company, type/service/appearance, beacon tx power) appears in any
  packet, then the identity exposes it as advisory metadata and can use declared power for range;
  unknown remains unknown. No raw payload bytes are persisted or logged.

### US-03 — Honest single-proxy range, not fake position (P1)

- AC-12: Given one proxy and a stable identity, when range is shown, then it is derived from the
  source's bounded smoothed RSSI window with configured/declared `txPowerAt1m` and
  `pathLossExponent`, displayed as a coarse range band/ring plus uncertainty wording and signal
  freshness; it is never presented as a bearing or 2D coordinate.
- AC-13: Given fewer than three readings, near-threshold/invalid RSSI, or a stale last reading,
  then range is `unknown`/stale (or explicitly qualified), never a precise metre value or zero.
- AC-14: Given multiple sources/proxies exist (optional future use), then the UI may show
  per-source range bands/readings, but this increment does not merge them into a 2D point or
  invented anchor map.
- AC-15: Given calibration values (`txPowerAt1m`, path-loss exponent, optional per-source
  receiver offset) are changed in settings, then future range/band/uncertainty displays use them
  consistently and the settings are validated/persisted; defaults are visible and not hard-coded
  in components.
- AC-16: Given a device is selected in the list, then its detail shows identity metadata,
  triage, per-source raw/smoothed RSSI, sample count/freshness, range band/uncertainty wording,
  recent signal history and classification evidence where valid; no radar dot/bearing.

### US-04 — Usable UI and accessibility (P1)

- AC-17: Given no map/anchors/more than one proxy, when the viewer opens, then the List and
  diagnostics are full first-class surfaces and no empty/broken radar is shown; no setup step
  implies more proxies are required for detection/range.
- AC-18: Given observation/source/list/detail states, then the page clearly shows off,
  connected-but-no-ads, subscription rejected, listening-no-devices, stale/frozen and filter-empty
  states with a next action where one exists.
- AC-19: Given 390px and 1280px viewports, then the viewer, list, detail, source diagnostics and
  controls do not overflow horizontally, are keyboard operable with visible focus and accessible
  names, and status is not conveyed by colour alone.
- AC-20: Given an operator opens the diagnostics/source explanation, then it states the
  single-subscriber proxy limitation and actionable enable/connect/check steps in plain language.

### US-05 — Compatibility, privacy and recovery (P2)

- AC-21: Given malformed/oversized WS or settings payloads, when received, then they are rejected
  before changing state and the last valid snapshot/config remains.
- AC-22: Given no observations or no configuration, then no raw payloads are persisted, no
  unbounded worker/queue/timer runs, and the viewer/list still loads.
- AC-23: Given a restart mid-day, then stable-identity daily evidence merges with the existing
  same-day row as before; live readings/trails are memory-only, not restored as current
  measurements.
- AC-24: Given the wireless contract changes, then it is versioned/additive with documented
  producer/consumer compatibility; a removed/renamed field follows the repository MAJOR bump rule.

### US-06 — Extraction and calculations are correct and meaningful (P1)

- AC-25: Given golden BLE AD fixtures (public/static/random addresses, 16/32/128-bit UUIDs with
  byte-order vectors, names, appearance, signed Tx Power, manufacturer data, iBeacon measured
  power, Eddystone tx power, merged/split scan responses, malformed/truncated/padded frames),
  when decoded, then every supported field matches the fixture contract, malformed input never
  panics, and no raw payload bytes are retained or logged.
- AC-26: Given the same stable identity advertised in merged, split or reordered frames, when
  metadata is merged, then identity keys depend only on stable identifiers, complete name
  outranks short name, later richer fields enrich the identity deterministically, and unknown
  fields stay unknown rather than being guessed.
- AC-27: Given RSSI samples in a bounded window, then `0`/`-127`/out-of-bounds/invalid readings
  are treated as missing, monotonic freshness and sample count are tracked, and the smoothed
  estimate, dispersion and trend are deterministic pure outputs over the fixture table.
- AC-28: Given the reference calibration table (tx power, path-loss exponent, receiver offset
  sign, distance and uncertainty), then backend and frontend calculations return identical
  values within numeric tolerance; incoherent config is rejected; fewer than 3 samples or stale
  data yields `unknown`/stale rather than a fabricated metre value.
- AC-29: Given calibration measurements at 1 m and a second known distance, then the derived
  path-loss exponent and per-receiver offset are validated, previewed and explicitly applied
  (or rejected) rather than silently used; changes persist and affect subsequent range bands.
- AC-30: Given arrival timestamps, then the system records them as hub receipt/batch time
  (not fabricated hardware timestamps), exposes freshness/jitter honestly, and future solver
  design documents how windows/latency/velocity checks use them; no current UI claims a 2D
  position from one proxy.
- AC-31: Given the future multi-anchor solver specification, then its deterministic validation
  plan covers 0–2 anchors, collinear/duplicate anchors, outside-bounds devices, noise sweeps,
  outliers/staleness, uncertainty coverage and manual marked-point validation; no solver/map
  output is required until that later increment and at least three positioned/calibrated anchors.

## Requirements and success

- FR-01: MUST ingest/decode ESPHome merged and split BLE advertisements robustly and enrich
  metadata per identity; acceptance: AC-01, AC-06, AC-11.
- FR-02: MUST expose actionable source gate/subscription/receipt diagnostics without secrets;
  acceptance: AC-01..AC-05, AC-18, AC-20.
- FR-03: MUST restrict persistent triage/evidence/classification to re-identifiable stable
  identities; rotating traffic MUST be bounded anonymous summaries; acceptance: AC-07..AC-11.
- FR-04: MUST provide bounded coalescing ingest/windows and bounded snapshots; acceptance:
  AC-05, AC-13, AC-22.
- FR-05: MUST present single-proxy range as coarse calibrated bands/rings with uncertainty and
  freshness, never bearing/2D position; acceptance: AC-12..AC-16.
- FR-06: MUST provide list/detail/diagnostics UI that works with one proxy and no map; acceptance:
  AC-17..AC-20.
- FR-07: MUST validate ingress/settings payloads and persist only validated calibration/triage/
  summaries with documented compatibility/migration; acceptance: AC-09, AC-10, AC-15,
  AC-21..AC-24.
- FR-08: MUST keep observation advisory-only (no commands/automation effects, no raw payload
  persistence, no new public network surface); acceptance: AC-21..AC-23.
- FR-09: MUST pin BLE extraction (UUID endianness, signed fields, beacon power, merged/split
  metadata merging, malformed frames) with golden fixtures and fuzz tests; acceptance: AC-25,
  AC-26.
- FR-10: MUST use a validated, bounded, pure signal window + range math shared by backend and
  frontend with explicit uncertainty, freshness and calibration validation; acceptance:
  AC-12, AC-13, AC-15, AC-27..AC-29.
- FR-11: MUST document and validate the future multi-anchor solver model/math before claiming
  2D positioning; acceptance: AC-30, AC-31.
- NFR-01: Burst ingest stays bounded; live snapshots at <=4 Hz; memory/CPU bounded with 256 visible
  identities and high packet rates; verified by unit/benchmark tests.
- NFR-02: No new runtime dependency; range/band/identity logic is pure and testable.
- NFR-03: Raw payloads never persisted/logged; rotating traffic not linked across sessions; no
  IRK storage; existing authenticated transport only.
- NFR-04: Accessibility/responsive: keyboard, accessible names, non-colour status, 390/768/1280px
  checks.
- SC-01: Deterministic fixtures show one-proxy source states (on/off/rejected/conflict-suspect/
  receiving), merged/split metadata enrichment, family-decision isolation, bounded burst
  coalescing and honest range bands; no test requires >1 proxy.
- SC-02: Manual real-proxy check (separately authorized, not routine household tests): a single
  ESPHome proxy shows a diagnosable state, discovers a known beacon/static device and shows
  plausible range band with calibration changes reflected.
- SC-03: Decoder fixtures and shared Go/TS reference vectors pass deterministically; invalid/
  stale/ambiguous inputs never yield fabricated measurements; future solver harness meets its
  documented rejection/uncertainty checks before map positioning is exposed.

## Entities and external interfaces

- **Source descriptor**: id, name, media, facets, status/diagnostic code, subscription/scanner
  state where available, counters (raw, decoded, accepted, coalesced, dropped, last ad at).
- **Identity**: stable key (public/static/iBeacon/Eddystone), kind, metadata
  (vendor/type/services/tx power), stable flag, decision/label. Rotating traffic: bounded anonymous
  summary counts/hints only (no persisted decision/history).
- **Reading/window**: per `(source, identity)` bounded RSSI samples, robust smoothed value,
  dispersion, sample count, freshness; never persisted.
- **Range view**: source/identity range band/ring estimate, calibration used, uncertainty and
  freshness; explicitly no bearing/position.
- **Config**: validated `txPowerAt1m`, `pathLossExponent`, optional per-source receiver offset
  (and future reserved map/anchor seam), persisted with backup/restore-compatible versioning.
- **Contracts**: versioned/additive authenticated WS snapshot/actions; existing `observations`
  event and history endpoint consumers identified; no MQTT/MCP/public exposure.

## Questions and assumptions

| ID | Question | Consequence | Owner | Resolution |
| --- | --- | --- | --- | --- |
| Q1 | Is one ESPHome proxy the deployment target for now? | Scope is single-proxy detection/range; multi-proxy map deferred | Maintainer | **Resolved 2026-12-18: yes, optimize for one-proxy detection + range.** |
| Q2 | Is Home Assistant subscribed to the same ESPHome proxy? | Explains missing ads; guides dedicated-proxy/setup warning | Maintainer | **Unresolved — warn about single-subscriber conflict after stream loss; no hijack/certainty claim.** |
| Q3 | Should IRK enrollment be added for rotating phones/watches? | Needed to re-identify phones; security review/pairing UI | Maintainer | **Deferred; out of scope. Stable beacons/static devices work now.** |
| Q4 | Keep stable-device classification evidence or remove it? | Affects summary storage and UI complexity | Maintainer | **Proposed: retain stable-device evidence/classification; drop family/rotating history; validate in review.** |
| Q5 | Persist signal/range history or keep session-only? | Affects storage/privacy | Maintainer | **Proposed: session-memory bounded history only; no position/range history persistence now.** |
| A1 | One proxy cannot measure bearing; range is approximate and calibration-dependent. | UI wording and no fake radar | Accepted | — |
| A2 | ESPHome raw-advertisement subscription is single-subscriber; conflict detection cannot be certain. | Diagnostic wording/onboarding | To validate manually | — |
