# Plan: Wireless device detail page and distinguishing identifiers

Spec: [spec.md](spec.md) | Status: Draft — implemented locally; checks recorded | Author: agent draft | Updated: 2026-12-18
Constitutions: parent 1.0.0; frontend 1.0.0; backend 1.0.0 (all Proposed)

## Context and design

Affected paths: `backend/internal/observations/{ble,service}.go`,
`backend/models/observations/{observation,snapshot}.go`,
`frontend/src/components/wireless/{WirelessViewer,ObservationFocus,ObservationRow,ObservationGroupList}.vue`,
`frontend/src/domain/observations/presentation.ts`,
`frontend/src/{contracts/observations,types/observations.type}.ts` and companion tests,
`frontend/e2e/wireless.spec.ts`, spec docs/index.

Design:

1. In `WirelessViewer`, split the observing body into a selected-detail branch and a
   list branch. When `selected` is present, render a single full-width detail region
   containing `ObservationFocus`; hide the toolbar, filters, demoted/summary footer, and
   list. Keep header and source/status notices mounted. Remove the split-column layout CSS.
   Preserve component-local filter/search/sort/pause state by not unmounting the composable
   state when switching views.
2. Keep in-page navigation: `ObservationFocus` becomes a full-width `<section>` and its
   ghost action becomes "Back to devices". Escape still emits clear unless the event
   originates in an editable control. Focus the view wrapper with `preventScroll` and use
   `scroll-margin-top` to bring the detail/list top below the sticky header into view; focus
   moves to detail on open and back to list on return.
3. Add pure presentation helpers in `presentation.ts`: `identityIdentifier` returning
   readable `{ label, value }` with compact shortening for long beacon IDs, plus
   `appearanceLabel`, `serviceUUIDLabel`, and `appleContinuityLabel` mapping bounded values
   to human text with raw fallbacks. Use them in `ObservationRow` (visible secondary
   identifier + compact metadata hints and accessible name) and `ObservationFocus` (header
   identifier, readable facts: services, appearance, Apple message, raw key, first seen).
4. Backend: copy already-parsed metadata from `adMetadata` into `model.Identity` as
   optional `serviceUUIDs`, `appearance`, `appleType`; merge/enrich missing values across
   packets; expose them in `IdentityView` and snapshot change signature. Additive/optional,
   bounded/deduped, no raw payload persisted. Update frontend parser to validate optional
   fields and reject malformed values.
5. Update component props: remove unused selected-row display props from `ObservationRow`
   and `ObservationGroupList` since the list is not rendered while detail is open; keep
   selection state in the composable for Escape, loss handling, and return.
6. Tests: add `identityIdentifier` and metadata-label unit coverage in
   `presentation.test.ts`, contract tests in `contracts/observations.test.ts`, Go decoder/
   enrichment/snapshot tests, and update `wireless.spec.ts` for main-page detail replacement,
   Back/Escape, preserved filters, focus targets, identifiers, metadata hints/facts,
   raw key/First seen facts, and detail responsive overflow.
7. Versioning: user-visible navigation/identifier capability → MINOR bump to 3.14.0 in
   `frontend/package.json` and lockfile root metadata. SDD artifacts/new spec 128 and
   `specs/README.md` index updated before production edits.
8. Visual polish follow-up: build the detail signal trace as a pure `signalTrace` presentation
   helper (padded auto-scale, centered flat readings, smoothed SVG path, area closure and
   percentage end point) so it can be unit-tested; render it in a taller gridded scope with a
   non-scaling stroke, glow/gradient fill and CSS end marker. Enlarge and restyle the range
   gauge with darker/gradient near/mid/far segments, stronger uncertainty band and pointer,
   grid-aligned zone labels and a clearer readout without changing range math or wording.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 128 (incl. AC-13/14/FR-04) outcomes/acceptance precede code | PASS planned | pending review |
| NH-02 | No device commands, observation semantics, triage persistence, or automation changed | PASS design | pending tests |
| NH-03 | No new routes/secrets/raw payload persistence; additive advisory metadata only (`serviceUUIDs` bounded, appearance, appleType); no browser persistence/logging | PASS design | pending review |
| NH-04 | Pure presentation/decoder helpers; additive optional snapshot fields documented; existing ownership retained | PASS design | pending review |
| NH-05 | AC-01..14 mapped to Go/Jest/Playwright/lint/build/type-check; actual results recorded | PASS planned | pending local checks |
| NH-06 | Selection loss returns list; metadata lists bounded/deduped; no persistence change; responsive layout verified | PASS design | pending browser checks |
| FE-01 | Viewer/components presentation only; existing composable/Vuex ownership; helpers pure | PASS design | pending |
| FE-02 | Additive optional fields validated in `contracts/observations.ts`; older snapshots parse; mock fixture updated | PASS design | pending tests |
| FE-03 | Selection-lost, stale/paused, empty states preserved; unknown metadata falls back to raw readable value | PASS design | pending |
| FE-04 | Back/Escape/row accessible names, focus/scroll to visible detail, 1280/390 no-overflow checks | PASS design | pending browser checks |
| FE-05 | No secrets/assistant input; identifiers and bounded metadata rendered only, no new storage | PASS design | pending review |
| BE-01 | Decoder remains pure in `ble.go`; service owns aggregate/enrichment/snapshot; no transport logic added | PASS design | pending Go tests |
| BE-02 | Device update/automation behavior untouched | N/A | N/A |
| BE-03 | No new goroutines/timers/shared state; merge returns new slice without mutating prior state | PASS design | race check pending |
| BE-04 | No new persistence; additive optional snapshot fields; older payloads/consumers remain valid | PASS design | pending tests |
| BE-05 | No new HTTP/MQTT/MCP surface; existing authenticated WS snapshot gains optional fields only | PASS design | pending review |

## Contracts, data, rollout

The existing authenticated `observations` WebSocket snapshot gains optional additive fields on
each identity: `serviceUUIDs` (bounded to 16 canonical strings), `appearance` (16-bit integer),
and `appleType` (8-bit integer). Producers: backend BLE decoder/aggregation service; consumer:
frontend snapshot parser/viewer. No HTTP/MQTT/MCP contract changes, no new surface, no raw
advertisement payload persistence, and no required configuration. Older backends that omit the
fields parse unchanged; malformed optional values are rejected. Missing metadata is enriched
from later packets (service UUID list unioned/sorted/deduped, appearance/appleType first
non-zero value wins). Snapshot render signature includes the new fields so enrichment
publishes. No persistence/migration/rollback required.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01..04, AC-10 | `WirelessViewer.vue`, `ObservationFocus.vue`, `ObservationGroupList.vue` | `wireless.spec.ts` detail navigation/Escape/label editing/responsive cases; focus/scroll assertions | PASS: desktop 15/15, mobile 2/2 Playwright tests; detail replaces list/filters, focus regions, Back/Escape and visible detail header verified |
| FR-02, AC-05..09 | `presentation.ts`, `ObservationRow.vue`, `ObservationFocus.vue`, `presentation.test.ts` | Jest presentation tests; Playwright identifier/raw-key/First-seen assertions | PASS: targeted Jest 7 suites / 197 tests including readable IDs, compact shortening and metadata labels; Playwright asserts address/iBeacon IDs, raw key/Technical ID, First seen and readable facts |
| FR-04, AC-13/14 | `backend/internal/observations/{ble,service}.go`, `backend/models/observations/{observation,snapshot}.go`, `frontend/src/contracts/observations.ts`, `types/observations.type.ts`, fixture | Go decoder/enrichment tests; Jest contract tests; Playwright metadata hints/facts | PASS: Go targeted tests/vet + `-race` observations pass; Jest contract tests reject malformed metadata and preserve older payloads; Playwright shows Sports watch/Heart rate/Battery hints/facts |
| FR-03, AC-10..12 | existing wireless components/tests, `wireless.spec.ts` | targeted Jest suite, ESLint, build, type-check:e2e, Playwright wireless desktop/mobile; responsive check | PASS: targeted observations Jest 7/7 suites; `npm run build` + `build:e2e` pass; `type-check:e2e` pass; `npm run lint` 0 errors (pre-existing warnings, none in changed files); Playwright responsive list/detail no overflow at 1280/390 |
| AC-15/16 (visual follow-up) | `domain/observations/presentation.ts`, `ObservationFocus.vue`, `presentation.test.ts`, `e2e/wireless.spec.ts` | Jest `signalTrace` cases incl. no-overshoot/non-finite box; lint/build; Playwright wireless desktop/mobile wiring assertions and visual capture | PASS: independent reviewer findings addressed (bounded smoothing, finite dimensions, Playwright trace/gauge wiring); Jest presentation incl. `signalTrace` cases; `npm run lint` 0 errors; `npm run build` + `type-check:e2e` pass; Playwright wireless desktop 15/15, mobile 2/2; dark desktop/mobile visual capture checked trace/gauge no overflow |
| NH-05 full frontend | `frontend/` | `npm test -- --runInBand` | PARTIAL: 183 suites / 1,332 tests passed after the visual follow-up; 6 unrelated pre-existing environment failures (5 failing tests + 1 suite setup) in `connection-board`, `waste-calendar`, `day-card` ICU date punctuation, `export`/`useHomeLayoutFiles` missing `File`, and `unique` crypto descriptor — not touched by this diff |

Actual check notes: no real-device tests run. Backend targeted package tests/vet/race and
`go build ./internal/... ./models/...` passed; full `go build ./...` is locally blocked by the
pre-existing unreadable `backend/data/device-providers` directory.

## Debt, risks, exceptions

No approved exceptions. BLE advertisements are broadcast plaintext; standard AD metadata is
exposed as advisory labels. IRK/RPA resolution requires paired-device keys and remains deferred
under security review; dynamic proprietary Apple payload contents are intentionally not
exposed because they are version-dependent/privacy-sensitive. No unrelated debt rewrites.

## Completion

Spec 128 acceptance mapped and local checks recorded above. Unresolved limitations: full
frontend Jest has six environment-related pre-existing failures documented in the
traceability table; full backend `go build ./...` is blocked by the pre-existing unreadable
`backend/data/device-providers` directory; no real-device tests run. Maintainer review/approval
not claimed.
