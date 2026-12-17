# Plan: Usable BLE device classification, tracking and visualisation

Spec: [spec.md](spec.md) | Status: Draft | Author: agent draft | Updated: 2026-12-17
Constitutions: parent 1.0.0 (Proposed); backend 1.0.0, frontend 1.0.0 (Proposed)

## Context and design

Affected paths: `backend/internal/observations/{ble,classify,service,summarise,evidence}.go`,
`backend/internal/observations/summaries/store.go`, observation models, `backend/internal/hub.go`,
frontend observation contracts/types/domain/components/composable, mocks and tests.

Observed facts:
- `ResolveIdentity` reads only local names/beacons; manufacturer/service/appearance metadata is
  unused and `Vendor` is set only for iBeacon.
- Rotating addresses get a fresh `fp:` key every rotation; `Family` is stored but never read.
- `refreshClassifications` calls `classify` without previous class or reference RSSI;
  `SaveTransition` is never called in production; transient threshold is below the write floor.
- Same-day restart writes overwrite the summary key.
- `ObservationRadar` uses `bearingForIdentity` (hash) for blip angle; there is no time/range
  activity view.

Design:
1. **BLE metadata (`ble.go`)**: parse AD structures into a compact `adMetadata` value:
   company ID/vendor name, service UUID list, appearance, beacon type, known Apple Continuity
   type and Fast Pair hint. Derive coarse `deviceType`, `vendorName`, and opaque `family` from
   a normalised signature (company + device type + sorted service UUIDs + appearance + stable
   manufacturer prefix; excluding address and dynamic-counter bytes). Beacons use payload family.
   Keep raw AD parsing transport-free and add table-driven tests.
2. **Family summaries (`summarise.go`, `summaries/store.go`)**: define `summaryKeyFor(identity)`
   returning `fam:<family>` for unstable identities with a family and identity key otherwise.
   Recorder accumulates per summary key. `SaveSummary` merges an existing same-day row using
   Welford mean/M2 merge, hour-mask OR, packet/crossing sum, strongest/weakest merge. Recorder
   also persists in-progress days periodically. Family evidence therefore reaches classification
   and survives rotation.
3. **Service classification (`service.go`, `classify.go`)**: add transition writer dependency
   wired to the summary store; classify by summary key with `classifyWithPreviousAndReference`
   using cached previous class and live strongest RSSI reference; persist transitions on class
   changes; set `summaryKey`, `family`, `vendorName`, `deviceType` on views. Decisions for
   unstable identities resolve by family key (`familyDecisionKey`) with fallback to identity
   key; raise transient threshold to the write floor so it is reachable.
4. **Frontend metadata/titles/trend**: extend observation types/contract parser with optional
   `vendorName`, `deviceType`, `family`, `summaryKey`; update `identityTitle` to use metadata
   before raw keys, keep label precedence, show operator/raw key in Focus. Keep trend based on
   the existing bounded RSSI window and label as signal proximity; expose delta wording in Focus.
5. **Range activity heatmap**: pure domain helper in `frontend/src/domain/observations/activity.ts`
   buckets bounded session snapshots (time bucket × distance band) per visible identity; new
   `ObservationActivityHeatmap.vue` renders accessible grid with legend/time labels. Composable
   records at most 180 snapshots in memory (no persistence) and cleans up. Radar keeps range-only
   rings with explicit "layout spokes, not bearing" wording; no fake directional claim. True
   multi-anchor position requires source coordinates and is recorded as future work.
6. **Tests/compat**: update summary/classifier/service tests for family keys, transitions,
   hysteresis/reference/transient and restart merge; frontend contract/domain tests and fixture
   updates; verify browser layouts at 1280/390.

Alternatives considered: keeping per-identity history only (rejected: rotating addresses never
classify); raw payload persistence (rejected: privacy); keeping hash bearings (rejected: false
geometry); multi-anchor multilateration now (deferred: requires source position contract).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec/plan/tasks precede code; outcomes mapped | PASS design | PASS pending final review |
| NH-02 | No device commands/state change; triage/classification remain advisory; repeated events unaffected | PASS design | PASS pending |
| NH-03 | No new routes; optional additive fields; hashed family only, no raw payload persistence | PASS design | PASS pending |
| NH-04 | Domain parsing/classification pure; service/repository boundaries retained; additive contract with optional fields | PASS design | PASS pending |
| NH-05 | Unit/contract/browser tests mapped in traceability | PASS design | pending execution |
| NH-06 | Bounded session history and summary rows; merge protects evidence across restart; cleanup on unmount | PASS design | pending execution |
| BE-01 | Parsing/classifier pure; store/repository unchanged boundary | PASS design | pending |
| BE-03 | Recorder/service lifetimes unchanged; added writer uses serialized recorder | PASS design | pending race check |
| BE-04 | Summary merge preserves existing rows; schema additive; retention unchanged | PASS design | pending store tests |
| FE-01 | Domain helpers + composable own state; components presentational | PASS design | pending |
| FE-02 | Contracts validate optional fields; mocks updated | PASS design | pending tests |
| FE-03 | Missing/stale values remain absent/unknown; heatmap frozen when paused | PASS design | pending |
| FE-04 | Heatmap has accessible labels; 1280/390 checks planned | PASS design | pending browser check |
| FE-05 | No sensitive browser persistence/logs; no secrets | PASS design | pending |

## Contracts, data, rollout

`observations` WS payload gains optional `vendorName`, `deviceType`, `family`, `summaryKey`
on identities; old browsers ignore unknown fields, new browser accepts absent fields. Summary
storage key changes for unstable identities to `fam:<family>`; old per-identity rows remain
readable and are pruned by existing retention. Decisions for unstable identities are stored
under family key; old identity-key decisions remain valid for stable identities. Family key
is a short hash/token, not payload. Rollback reverts code; stored rows remain harmless and are
pruned under retention.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01/02 | `backend/internal/observations/ble.go`, frontend presentation | `ble_test.go` metadata/family; presentation tests | PASS — metadata/family tests + presentation tests |
| FR-02/05, AC-03/04 | `summarise.go`, `service.go`, summaries store | recorder/service/store tests | PASS — family key/triage/recorder tests |
| FR-03, AC-05..08 | `classify.go`, `service.go`, `classify_test.go` | classification/service tests | PASS — reference RSSI/transition/hysteresis/transient tests |
| FR-04, AC-09 | `summaries/store.go`, `summarise.go` | store checkpoint + recorder restart-merge tests | PASS — overwrite checkpoint + restart baseline merge tests |
| FR-06/07, AC-10..17 | `frontend/src/domain/observations/*`, components | unit + wireless browser checks | PASS — 199 targeted Jest tests incl. token guard; Playwright wireless desktop 41/41, mobile 4/4 |
| NFR-01..04 | storage/tests | storage/contract/race checks | PASS — observations race clean; summary contracts bounded; session frames 120 max |

Commands/results:
- Backend: `go test ./internal/observations/...` PASS; `go test -race ./internal/observations/...` PASS; `go vet ./internal/observations/...` PASS; `go test ./internal/... ./models/... ./utils/... ./store/...` PASS.
- Backend full `go test ./...` / `go build ./...`: environment BLOCKED before compilation by unreadable `backend/data/device-providers` (`permission denied`), pre-existing and unrelated.
- Frontend: targeted Jest 7 suites / 199 tests PASS (incl. wireless theme token guard); `npm run lint` 0 errors (116 pre-existing warnings); `npm run build` PASS; `npm run type-check:e2e` PASS.
- Frontend full `npm test -- --runInBand`: 182 suites / 1323 tests pass; 6 pre-existing environment-related suites fail (`File is not defined`, `globalThis.crypto` descriptor, locale weekday comma).
- Browser: `npx playwright test e2e/wireless.spec.ts --project=desktop` 41 passed; `--project=mobile` 4 passed (after `npm run build:e2e`; the first run without the e2e bundle failed at auth bootstrap, not app behavior).

## Debt, risks, exceptions

- Multi-anchor BLE positioning/heatmap is not implemented; needs source-coordinate contract and
  >=2 positioned proxies. Current heatmap is range-band time activity only. Single-anchor bearing
  remains impossible and is explicitly labelled as layout-only.
- Manufacturer/type tables are best-effort and may lag new protocols.
- Apple Continuity type extraction is hint-only; no privacy-sensitive identifiers/tokens stored.
- Full backend sweep could not run in this environment because `backend/data/device-providers` is
  unreadable; all internal/model/utils/store packages excluding that data path tested clean.
- Full frontend Jest suite has six pre-existing environment-sensitive failures unrelated to these
  files; targeted observation suites and browser specs pass.
- No exceptions requested.

## Completion

Implementation and checks recorded in [tasks.md](tasks.md). Version bumped MINOR to `3.12.0`
(new user-visible metadata titles, family triage/classification and activity heatmap). Final diff
review completed; no maintainer approval or ratification claimed.
