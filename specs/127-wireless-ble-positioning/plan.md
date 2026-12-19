# Plan: Working one-proxy BLE detection, identity and range

Spec: [spec.md](spec.md) | Status: Draft (one-proxy detection/range/UI + T011 cleanup/calibration/coalescing implemented locally; map deferred) | Author: agent draft | Updated: 2026-12-19
Constitutions: parent 1.0.0 (Proposed); backend 1.0.0, frontend 1.0.0 (Proposed)
Research: [research.md](research.md) | UI: [ui-design.md](ui-design.md) | Calculations: [calculation-validation.md](calculation-validation.md) | ADRs: [001](adr-001-stable-identities.md), [002 deferred](adr-002-multi-anchor-map.md), [003](adr-003-contract-and-storage.md), [004](adr-004-range-and-solver-math.md)

## Selected scope and future path

**Current increment:** one ESPHome Bluetooth proxy (one observing source). Make detection
truthful and reliable, make identities/triage trustworthy, and replace the fake polar radar with
an honest list/detail plus single-proxy range bands/rings and signal history.

**Future option (not in this increment):** the operator has three additional ESP32-S3 boards
available. Once needed, three of them plus the existing proxy can form a calibrated multi-anchor
floorplan map (>=3 non-collinear positioned sources per floor). Details are recorded below so
the current contract/state design leaves a clean seam without requiring a rewrite or shipping
unused map complexity now.

## Context and design

### Observed facts and failure modes

- **Detection gate/conflict**: observation requires an enrolled ESPHome device plus a separate
  local "Enrolled sensors" integration. `internal/observations/service.go` discards batches and
  source activity when `Active()` is false while the source remains registered, so the UI can
  falsely tell the operator to check `bluetooth_proxy`. ESPHome `bluetooth_proxy` also has one
  raw-advertisement subscriber: a later subscriber replaces the earlier one without notifying
  the replaced client. A shared proxy can go silent with no NodeHerder diagnostic.
- **Ingest semantics**: `ObserveAdvertisements` rejects the newest batch when the queue is full
  while comments/spec describe dropping oldest; every raw packet is queued instead of coalescing
  per `(source, identity)`.
- **Decoder/metadata**: merged (up to 62-byte) advertisement + scan response frames and split
  frames are decoded independently. `ResolveIdentity` only runs once per aggregate; metadata from
  later richer packets is dropped. `metadataSignature` ignores names and truncates manufacturer
  data.
- **Identity**: `Family` becomes the evidence/triage/classification key for rotating addresses.
  It over-groups unrelated devices (empty/flag-only packets, common Apple type prefixes) and
  cannot identify a specific phone/watch. Family decisions can hide or label unrelated devices.
- **Range/UI**: the old `ObservationRadar.vue` placed devices on hash-derived spokes and used
  hard-coded `txPowerAt1m=-59`/`pathLossExponent=2.5`; `activity.ts` reused that conversion and both
  were removed in this increment. One proxy RSSI
  is a noisy range proxy only — no bearing or 2D point. The heatmap is session-only. No explicit
  source health/setup/diagnostics surface exists.

Research (production ESPresense/Bermuda and published RSSI studies) confirms: RSSI is noisy and
depends on transmitter/receiver antenna, orientation, walls, metal, bodies and multipath; 2D
position needs >=3 calibrated non-collinear anchors and has metre-scale error indoors. A
single-proxy detection/range increment is reliable without more hardware.

### Target design (current increment)

**Backend flow**

```
ESPHome proxy (merged/split raw AD)
  -> bounded ingest buffer (coalesced per source+identity; counters)
  -> pure BLE resolver (stable key + metadata/tx power; no family identity)
  -> tracker state (per stable identity: presence, decisions, RSSI windows; rotating summaries)
  -> evidence recorder/classifier (stable identities only; existing summaries retained)
  -> source diagnostics + bounded snapshot (range/band inputs) over authenticated WS
  -> optional future seam: positioned sources -> multi-anchor solver -> map estimate
```

1. **Source lifecycle and diagnostics** (`backend/internal/observations/service.go`,
   `backend/internal/deviceproviders/esphome/{advertisement,session}.go`, integration gate)
   - Make observation active by default when an observing proxy is enrolled, or expose one
     explicit enable control on the wireless page; never silently discard while pretending the
     source is running.
   - Track/expose per source: connection state, subscription accepted/rejected, scanner mode if
     available, raw count, decoded/resolver count, accepted/coalesced/drop counters, last
     advertisement, and a closed diagnostic (`off`, `no_bluetooth_proxy`, `subscription_rejected`,
     `connected_silent`, `receiving`, `unsupported_firmware`). No credentials/raw payloads.
   - A replaced ESPHome client is not notified, so do not claim certain detection: when a
     previously receiving connected source stops, warn that a proxy only feeds one raw-
     advertisement subscriber (e.g. Home Assistant may have claimed it) and explain the
     dedicated-proxy/one-client fix. Never automatically hijack another client. Diagnose
     unsupported/legacy firmware; add a legacy-frame adapter only if needed after a real check.
   - Replace the per-packet queue with a bounded ingest buffer: merge batches into per-
     `(source, identity)` recent windows (counter + timestamped samples), flush to the worker on
     a cadence, coalesce newest under bursts, expose dropped/coalesced counts, bound map size and
     shutdown drain. This removes unbounded queues/latency while preserving recent samples.

2. **BLE decoder and identity** (`backend/internal/observations/ble*.go`, `models/observations`)
   - Walk all AD structures across merged 62-byte frames and split frames; keep name, company/
     vendor, service UUIDs, appearance, manufacturer prefix, beacon type and tx power (iBeacon
     measured power, Eddystone calibrated power). Enrich an existing stable identity when later
     packets include new metadata. Never persist/log raw AD bytes.
   - Resolve keys only from re-identifiable facts: public/static address, iBeacon
     `UUID+Major+Minor`, Eddystone `namespace+instance`. Mark RPA/unknown addresses
     `unidentified` with no permanent history/triage. Keep a resolver seam for future IRK work
     (security-reviewed separately; excluded now).
   - Remove `Family` from evidence, decisions, classification and summary keys. Keep bounded
     rotating-advertiser summaries (counts by coarse type/vendor hint) only as "nearby
     unidentified" information, not devices/range targets. Preserve stable decisions; legacy
     `fam:` rows are not applied and age out by retention or a documented cleanup.
   - Preserve stable-identity daily evidence/classification and restart merge; adjust
     transient/write-floor rules after removing family keys as needed and cover with tests.

3. **Single-proxy range model and config** (`backend/internal/observations`, models, settings)
   - Add versioned, validated range calibration config: global `txPowerAt1m` (default -59),
     `pathLossExponent` (default 2.5), optional per-source `rxOffsetDb` added to readings, and
     optional per-identity/declared tx power. Persist via existing settings pattern with backup/
     restore; invalid/out-of-range values rejected. Defaults are visible/editable, not hidden in
     frontend components.
   - Per `(source, identity)` maintain a bounded time/sample window using the shared constants (20 samples / 45 s):
     robust median/trimmed mean RSSI, dispersion, sample count and freshness. Discard/invalidate
     RSSI 0/invalid readings and stale windows; surface raw counts separately.
   - Derive a coarse **range band/ring** with uncertainty wording from the smoothed RSSI and
     calibrated/declared power; no bearing/2D point. Only show a numeric/metre value when the
     window is fresh and sufficiently sampled, otherwise `unknown`/stale. Range bands should
     avoid promising precision the model cannot support.
   - Leave seams: source/identity/window contract can later include optional anchor coordinates
     and range inputs; no map/anchors/solver implementation in this increment.

4. **Contracts and state** (`backend/models/observations`, `frontend/src/contracts`,
   `frontend/src/types`, `store/modules/observations`)
   - Version/additive WS snapshot and config actions (ADR-003): source diagnostics, stable
     identities + bounded unidentified summaries, per-source readings/smoothed/dispersion/sample/
     freshness, range mode/band/uncertainty, calibration values, classification where valid.
     Add config read/save/reset using authenticated settings patterns; full ingress validation;
     malformed input leaves last valid state.
   - Version strategy: additive optional fields may use MINOR; renaming/removing existing
     `observations` fields/events requires a coordinated MAJOR bump. Old/new payload fixtures
     must prove no fabricated bearing/position is rendered.
   - Bound all collections: sources, identities, samples per window, rotating summaries,
     signal history (<=120 samples), string lengths, snapshot cadence.

5. **Frontend list, detail and diagnostics** (`frontend/src/components/wireless`,
   `composables/useObservationViewer.ts`, `domain/observations`)
   - Remove `ObservationRadar.vue` and hard-coded distance helpers from `presentation.ts`/
     `activity.ts`; replace with pure domain helpers for bands, uncertainty, freshness and
     calibration display.
   - **List** remains default: stable identity rows with metadata/title, state/range band,
     triage, freshness; optional bounded "nearby unidentified" summary. Filters/grouping/class
     presets retained where valid; no family-scoped decisions.
   - **Detail/Focus**: metadata, triage, per-source raw/smoothed RSSI, sample count/freshness,
     range band/uncertainty wording, source/calibration values and bounded signal history.
     Explicitly states single-proxy range, no bearing/2D position.
   - **Diagnostics/source panel**: one clear status/enable action, source state/counters,
     subscription/firmware/conflict warning, instructions; explain all empty states (off,
     no proxy, rejected, possible conflict, listening/no devices, filters empty, paused).
   - **Settings/calibration**: small form for tx power/path loss/source offset with validation and
     reset; no map/floorplan/anchor wizard in this increment.
   - Remove misleading heatmap/radar from the main page; if keeping signal history, show it in
     device detail bounded to session memory and label it as signal strength, not position.
   - Layout and state catalogue: [ui-design.md](ui-design.md) — list + selected-device detail,
     source strip, linear range-band indicator/uncertainty wording, no radar/map view; future
     Map tab documentation sits there separately.
   - Keyboard/accessible names/focus, non-colour status and 390/768/1280px responsive tests.

### Calculation and extraction correctness (next workstream)

Before UI range or future positioning relies on decoded values, pin the data path with
[calculation-validation.md](calculation-validation.md) and
[ADR-004](adr-004-range-and-solver-math.md):

- **Golden AD fixtures/fuzzing**: corrected 128-bit UUID byte order, little-endian 16/32-bit
  UUID lists and appearance, signed Tx Power (`0x0A`), iBeacon measured power, Eddystone tx power
  (documented 0 m→1 m convention), multiple manufacturer/service-data blocks, merged/split
  scan-response metadata merge, malformed/truncated/padded input. Identity keys only from stable
  identifiers; metadata merge is deterministic/order-independent; no raw bytes retained/logged.
- **Time and validity**: ESPHome supplies no on-air timestamp, only hub receipt/batch time; use
  monotonic time for windows, document latency/jitter, reject `0`/`-127`/out-of-bounds RSSI as
  missing, require freshness + minimum 3 samples before a band.
- **Range estimator and shared vectors**: median/trimmed center, MAD dispersion with jitter floor
  and `1/sqrt(n)` sample error, calibrated log-distance formula with receiver-offset sign,
  propagated uncertainty interval/band and hysteresis. One reference table is asserted in both
  Go and TypeScript so UI and backend cannot disagree; config ranges validated; stale/invalid →
  `unknown`/stale. Calibration converts 1 m + second known distance into `n` and per-receiver
  offset with preview/rejection.
- **Future multi-anchor solver contract**: same normalized windows; bounded posterior/grid with
  robust residual loss, motion prior/max-speed damping, >=3 usable non-collinear anchors,
  uncertainty region and room hysteresis; synthetic harness (noise sweeps, geometry degeneracy,
  outlier/staleness, uncertainty coverage) plus separately authorized marked-point manual checks.
  No position implementation or claim in this one-proxy increment; FR-11/AC-30/31 pin the math
  and validation before map work.

### Alternatives considered

- Keep/improve the polar radar (rejected: hash bearing is false geometry; one proxy has no angle).
- Multi-anchor map/floorplan now (deferred until the three ESP32-S3 anchors are configured; see
  future section/ADR-002).
- Family-based identity/classification (rejected: cannot identify a device and causes false
  merge/triage; ADR-001).
- Embed ESPresense Companion/Home Assistant as required dependency (rejected: runtime
  service/MQTT coupling; design/calibration findings inform this plan).
- UWB/AoA/IRK/ML re-identification (out of scope; IRK deferred for security review).

## Future option: multi-proxy 2D map positioning (deferred, not current scope)

When the operator wants a floorplan position instead of range/list with the three additional
ESP32-S3 boards, use this documented extension path rather than changing the current identity or
source model:

- **Hardware/role**: ESP32-S3 is supported by ESPHome `esp32_ble_tracker` + `bluetooth_proxy`
  (ESP-IDF framework recommended; external antenna/Ethernet variants preferred where available).
  Each becomes an enrolled observing source; use passive scan for continuous presence unless a
  device needs active scan. Total available: existing proxy + 3 S3s = 4 sources.
- **Conflict rule**: each proxy still supports one raw-advertisement subscriber; use dedicated
  NodeHerder proxies or ensure Home Assistant does not co-subscribe/subscribe-over them.
- **Geometry**: for a 2D map, place >=3 non-collinear anchors around the floor perimeter with
  known coordinates, avoiding metal/racks/routers; 4 anchors can work if coverage overlaps.
  One anchor per room can be used for reliable room-level presence; a point needs >=3 usable
  anchors hearing the device. Expect metre-scale indoor error, not cm precision.
- **Future config/UI**: versioned floorplan/rooms/walls, anchor coordinates in millimetres
  (matching existing spatial coordinates), per-anchor offset/include flag, 1 m + second-distance
  calibration wizard, residual validation, optional per-device/declared tx power. New
  `WirelessMap` (not the current polar radar) shows anchor markers, device markers with
  uncertainty region/trails and an accessible data table; room assignment uses hysteresis;
  0–2 anchors fall back to range/room near-anchor states (no invented point). Live
  positions/trails remain memory-only; config is persisted/backed up.
- **Future solver**: pure deterministic backend posterior/weighted solver over a bounded floor
  grid with motion prior, max-speed damping, stale-anchor exclusion and uncertainty output
  (`position`, `near-anchor`, `room`, `range-only`, `unknown/stale`). Contract adds optional
  position/map fields; current one-proxy payloads remain valid. No implementation or anchor
  requirement is added to the current increment.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 127 states outcomes/acceptance; plan precedes code; open questions Q1–Q5 recorded; Q1 resolved one proxy | PASS design (draft) | pending review |
| NH-02 | Observation remains advisory; no commands/automation changes; repeated ads still update windows | PASS design | pending |
| NH-03 | Existing authenticated WS/settings only; validated inputs; no raw payload/credential logs or persistence; rotating summaries/no IRK | PASS design | pending review |
| NH-04 | Service/store boundaries retained; pure decoder/range helpers; ADRs 001/003 now, ADR-002 deferred future | PASS design | pending final review |
| NH-05 | Acceptance mapped to pure/unit/contract/browser checks; Phase 0 targeted backend/race/vet and frontend Jest/build/lint/browser checks recorded below; later phases and manual proxy test pending | PASS Phase 0 locally | pending later phases/manual |
| NH-06 | Bounded ingest/windows/snapshots/signal history; config validation/backup/restore; live state memory-only; stale/unknown explicit | PASS design | pending store/race tests |
| BE-01 | Pure BLE resolver/range helpers/config validation; service owns state; settings/store boundary | PASS design | pending |
| BE-02 | No device update/automation behavior changed; source activity counters separate; repeated packets still update windows | PASS design | pending |
| BE-03 | Ingest worker/config ownership, bounded drain/shutdown, mutex/channel ordering; race tests planned | PASS design | pending race run |
| BE-04 | Versioned calibration/range config, legacy summary/decision compatibility, validation and backup/restore | PASS design | pending migration/store tests |
| BE-05 | No new public route/MCP/MQTT; changed WS/settings contract validated/authenticated; bounded failures | PASS design | pending review |
| FE-01 | Viewer/component presentation; Vuex/composable/domain split retained; no competing transport truth | PASS design | pending |
| FE-02 | Contracts validate old/new payloads; fixtures/mocks updated; compatibility documented | PASS design | pending contract tests |
| FE-03 | Off/offline/empty/stale/unknown/error states explicit; no fabricated position/bearing | PASS design | pending |
| FE-04 | Keyboard, accessible names/focus, non-colour cues; 390/768/1280 responsive checks | PASS design | pending browser checks |
| FE-05 | No secrets/raw observations/browser persistence; authenticated helpers only | PASS design | pending review |

## Contracts, data, rollout

- **Contract**: revisioned/additive wireless snapshot + config actions. Producers: backend
  observation service/settings; consumer: browser observations store/viewer and integration
  census adapter. Add source diagnostics, stable identities + bounded unidentified summary,
  per-source window stats, range band/mode/uncertainty and calibration config. Existing
  `observations` event/history endpoint consumers must keep working or a coordinated MAJOR bump
  is documented (ADR-003). No new public surface.
- **Persistence**: validated calibration/range settings (tx power/path loss/source offset) via
  existing settings backup/restore; existing stable triage decisions/summaries preserved; legacy
  `fam:` summaries/decisions ignored and pruned or cleaned by documented migration; no raw
  advertisement or live range history persisted.
- **Rollout**: additive fields/config first; backend defaults missing config and tolerant old
  payloads; frontend handles old/new payloads; operator can verify with one proxy without
  map/anchors. Future map fields/actions remain absent until a later spec; old clients must
  ignore them or reject explicitly. No firmware changes or device commands.
- **Privacy/security**: no raw payloads or PII in logs; rotating traffic not linked across
  sessions; no IRK storage; authenticated WS/HTTP only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/09, AC-06/11/25/26 | `internal/observations/ble*.go`, service, esphome advertisement | golden decoder fixtures/fuzz, UUID/tx-power/beacon tests, split-frame metadata enrichment, friendly vendor labels, no persistence | PASS locally — decoder/fuzz + enrichment + vendor tests; raw payload not persisted |
| FR-02, AC-01..05/18/20 | `internal/observations/service.go`, esphome session/advertisement, integration gate, WirelessViewer | source state/counters/rejection/conflict-suspect tests, source strip notices; manual authorized proxy check | PASS locally (except manual proxy) — subscription diagnostic, source strip details, off/silent/quiet-conflict notices, accepted/coalesced/dropped counters, bounded coalescing ingest, shutdown drain and conflict warnings tested; manual proxy check unrun |
| FR-03, AC-07..11 | `ble.go`, models, settings decisions/summaries, UI viewer | stable key tests, rotating summary limits, legacy family decision isolation, recorder/store prune tests | PASS locally — stable-only snapshot/evidence/classification/decisions; bounded anonymous unidentified summary; legacy `fam:` decisions ignored and rows pruned; contract tests updated |
| FR-05/10, AC-12..16/27..29 | range helpers/service, models, settings, frontend domain/detail, calibration editor | shared Go/TS range vectors/limits/boundaries, range-view staleness/uncertainty tests, detail gauge, calibration persistence/reset and hysteresis tests | PASS locally — persisted tx power/exponent/per-source offsets, WS save/reset validation, calibration editor with preview/apply, per-source calibrated list/detail/filter/sort and band hysteresis; manual hardware calibration unrun |
| FR-11, AC-30/31 | `calculation-validation.md`, ADR-004/ADR-002 | arrival-time/freshness contract tests; solver design review/harness plan (no solver in current increment) | PARTIAL — design/validation plan recorded; future solver not implemented |
| FR-06, AC-17..20 | components/wireless, useObservationViewer, domain/observations, e2e/wireless.spec.ts | Jest domain/composable logic; Playwright state/list/detail/diagnostics at 390/1280; keyboard/a11y | PASS locally — targeted observation/ws Jest 8 suites / 249 tests; wireless Playwright desktop 17/17 + mobile 2/2; filters/clear-all/sort/label/isolation/source details/rejected diagnostics/label-Escape/calibration save+reset+derivation verified |
| FR-04/07/08, AC-21..24 | contracts/store/settings, bounded ingest paths | malformed payload tests, bounds/race checks, restart merge, compatibility fixtures | PASS locally — malformed contracts, calibration settings persistence/backup config, label preservation, coalesced bounds and targeted race/vet pass |
| NFR-01..04, SC-01..03 | all affected | backend package sweep, targeted `-race`, `go vet`; frontend Jest/lint/build/type-check:e2e; browser desktop/mobile; separately authorized real proxy | PARTIAL PASS — backend explicit package sweep PASS, targeted race/vet PASS; frontend targeted observation/ws Jest 8 suites / 249 tests, lint/build/type-check, wireless desktop 17/17 + mobile 2/2; full Jest has 5 pre-existing failures + 1 env suite load failure; manual proxy/deferred map unrun |

Current implementation checks (2026-12-19):
- Backend: `go test ./internal/... ./models/... ./repository/... ./utils/... ./mocks/... ./testing/... .` — PASS; `go test -race ./internal/observations/... ./models/settings/... ./internal/ws/...` — PASS; `go vet ./internal/observations/... ./models/settings/... ./internal/ws/... ./internal ./models/observations/...` — PASS; `gofmt` clean. `go test ./...` remains blocked locally by pre-existing unreadable `backend/data/device-providers`; explicit package sweep covers the tree. New tests cover calibration save/reset/invalid fallback and event dispatch, stable-only classification/evidence, anonymous rotating summary JSON empty-array compatibility, legacy decision isolation/pruning, coalesced metadata merge/counters/invalid RSSI presence, UTC-midnight split, drain on shutdown and calibration snapshot publication.
- Frontend: targeted observation/ws Jest (domain observations, contracts observations, useObservationViewer, ws store) — 8 suites / 249 tests PASS; full Jest — 183 suites / 1343 tests pass, 5 pre-existing locale/date failures plus 1 pre-existing environment-sensitive suite load failure unrelated to wireless; `npm run lint` — 0 errors, 113 pre-existing warnings; `npm run build` — PASS; `npm run type-check:e2e` — PASS.
- Browser: `npm run build:e2e` + `npx playwright test e2e/wireless.spec.ts --project=desktop` — 17/17 PASS; `--project=mobile` — 2/2 PASS (responsive/filter tests).
- Unrun: manual authorized ESPHome proxy check, full CI (run after push), future multi-proxy map. Routine tests do not touch household devices.

## Implementation phases and status

`tasks.md` exists and tracks these phases.

0. **Pin correctness first — DONE locally (Phase 0)**: golden decoder fixtures/fuzz, shared
   Go/TS range vectors/limits/boundaries, bounded RSSI window and freshness contract.
1. **Detection and source diagnostics — IMPLEMENTED locally**: explicit source state/counters,
   subscription failure diagnostic, silent/quiet-conflict warnings, metadata enrichment across
   split frames and bounded coalescing ingest with accepted/coalesced/dropped counters.
2. **Stable identity presentation — IMPLEMENTED locally**: stable-only aggregates/evidence/
   classification/decisions with a bounded anonymous rotating-advertiser summary; legacy `fam:`
   decisions ignored and legacy summary/transition rows pruned.
3. **Honest range/calibration — IMPLEMENTED locally**: range-band pills/gauge with uncertainty,
   stale/unknown states, shared calibration math, persisted calibration save/reset with editor
   derivation preview/apply, per-source offsets applied across list/detail/filter/sort and
   immediate calibration changes with session band hysteresis.

### T011 implementation design (2026-12-19)

- **Calibration persistence**: `HubConfig.Observation` stores validated tx power at 1 m, path-loss
  exponent and bounded per-source receiver offsets; missing/invalid legacy values backfill to the
  shared defaults with a warning. Authenticated WS `saveObservationCalibration`/
  `resetObservationCalibration` validate at the hub boundary and commit through the settings cache;
  snapshots carry calibration and each identity's primary source so list/detail/filter/sort use the
  same effective offset. The calibration editor previews path-loss and receiver-offset derivations
  and applies them only on explicit action; defaults remain visible.
- **Stable-only backend**: `Family`, family decisions and `fam:` summary keys stop participating in
  decisions/evidence/classification. Live aggregates, evidence recorder and classifier accept only
  stable identities; rotating advertisers live in a bounded anonymous summary (distinct-key count +
  coarse vendor/type groups) and expire on the existing stale horizon. Legacy `fam:` decisions are
  ignored; legacy `fam:` summary/transition rows are pruned at recorder startup without touching
  stable rows.
- **Bounded coalescing ingest**: `ObserveAdvertisements` folds observations into a mutex-guarded,
  capacity-bounded pending map keyed by `(source, identity)` (newest metadata/signal window, exact
  packet count); the worker drains it on the publish cadence and shutdown. A full map drops new keys
  and counts per-source `dropped`; admitted observations increment `accepted`, and merges increment
  `coalesced`. Invalid RSSI still counts as presence but never replaces signal readings. Pending
  state is cleared when the observation gate closes.
- **Band hysteresis**: range-band labels keep the incumbent band until the smoothed estimate crosses
  the shared threshold by a documented margin, eliminating single-snapshot flips while leaving
  unknown/stale transitions immediate. Computation remains pure/shared; previous band is session
  memory keyed by identity.
4. **UI replacement — DONE locally**: old radar/heatmap components removed; list + detail,
   source strip/diagnostics, search/class/range/status/vendor filters, clear-all, sorting,
   isolation, operator label editing, accessible responsive layout.
5. **Hardening/verification — PARTIAL**: unit/contract/race/vet/browser checks for T011 pass;
   manual authorized proxy check and future multi-proxy map remain.

## Debt, risks, exceptions

- RSSI is noisy and calibration-dependent; range is coarse and must stay labelled as range with
  uncertainty, never bearing/position in this increment.
- ESPHome single-subscriber conflict remains a deployment constraint; diagnostics can warn but
  cannot guarantee who owns the subscription. Validate exact firmware behaviour (Q2).
- Rotating phones/watches remain unidentified without IRK enrollment/companion beacons (Q3
  deferred); do not claim otherwise. Legacy `fam:` decisions are ignored and summary/transition
  rows are pruned at recorder startup; legacy optional `family` fields remain parseable but empty.
- Future map positioning needs >=3 calibrated, positioned, non-collinear proxies and significant
  additional UI/solver work; not required now. The three ESP32-S3 boards are candidate future
  anchors, not a current dependency.
- No exceptions requested; no approval/ratification claimed. Resolve remaining questions Q2–Q5
  where they affect implementation.

## Completion

Planning artifacts, Phase 0 (BLE extraction fixes + shared pure range math/window), and the
one-proxy implementation increment (source diagnostics, metadata enrichment, complete-over-short
name upgrade, stable-only UI list with anonymous rotating summary, friendly vendor labels,
range-band gauge/list/detail, filters, sort-by-title/recent/nearest, isolation/label editing,
source details with confirmed calibration and last advertisement, responsive UI, removal of the
fake radar/heatmap components and dead domain helpers) plus T011 (persisted calibration with
editor derivation preview/apply, stable-only backend cleanup and legacy pruning, bounded coalescing
ingest with accepted/coalesced/dropped counters, band hysteresis) are implemented locally on the
wireless branches. Remaining deferred work: manual authorized proxy verification and future
multi-anchor map positioning (requires >=3 positioned calibrated proxies). Checks and unrun checks
are recorded above; no maintainer approval or ratification is claimed.
