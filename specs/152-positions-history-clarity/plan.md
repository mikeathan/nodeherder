# Plan: Positions history clarity, mobile layout and heatmap truth

Spec: [spec.md](spec.md) | Status: Implemented locally; maintainer review pending | Author: agent draft for maintainer review | Updated: 2026-12-27
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Current behaviour is read from the working tree (2026-12-27): `SpatialPositions.vue` owns the
toolbar, two viewer branches and rail dialog; `SpatialViewer.vue` is shared with the live
Presence surfaces; `PositionsTransport.vue`, `PositionsCoverageBar.vue`,
`PositionsSessionRail.vue`, `SpatialCanvas.vue` present it; `usePositionsHistory.ts`,
`usePositionsPlayback.ts`, `useSpatialPlayback.ts` own data/playback state; domain rules live in
`domain/spatial/{playback,positions-playback,positions-labels,positions-strip}.ts`. Backend
read models are `backend/internal/spatialhistory/service.go` and
`backend/internal/api/spatial_history.go`.

Design decisions:

1. **Shared segmented control.** Reuse `UiSegmented` for view and range groups instead of
   bespoke button rows; style only layout. Keep every existing accessible name for controls
   because they are the operated contract and browser tests use them.
2. **Viewer panel opt-in.** Add `defaultOpen` (default true) to `SpatialViewer`; Positions passes
   false so Presence keeps its current default while Positions starts quietly collapsed.
3. **Presentation ordering, not DOM reordering.** On <900 px, CSS `order` places canvas,
   empty-state text, transport, then coverage timeline; shell/screen-reader order remains logical.
4. **Readout and preview are domain-derived.** Add label helpers in `positions-labels.ts` and a
   full-session trail helper in `positions-playback.ts` so components only place values.
5. **Heatmap freshness in the composable.** Replace eager/watch-driven heatmap loading with
   `ensureHeatmap()` keyed by the current `from:to` range. `loadHeatmap` records the key only on
   success; a range/device change clears cells and the key; Refresh advances `to` and reloads a
   previously loaded heatmap. The component watches `[from, to, view]` and calls `ensureHeatmap`
   only in Heatmap view. A failed load leaves no loaded key, so retry occurs on the next
   entry/refresh.
6. **Touch panning.** `SpatialViewer` ignores touch drags at 1× in read-only mode and uses
   `touch-action: pan-y`; zoomed or edit/pan-tool views use `touch-action: none`. Mouse drag is
   unchanged.
7. **Backend truncation.** `api/spatial_history.go` keeps the tail of the ascending sessions
   slice (newest 500) instead of the head.
8. **Counts.** `sanitiseSamples` validates, sorts and caps without deduplicating so multi-slot
   same-frame points are counted; `activityMarks` deduplicates timestamps only for drawn marks.
   `positions-strip` totals `segment.points` for the headline recorded-position count.

Alternatives considered: new `mode=...` endpoint (rejected: contract churn, exclusions); moving
player state into Vuex (rejected: no cross-view consumers, FE-01 composable ownership is enough);
resetting data on every switch (rejected: spec 057 AC-01/02 keeps confirmed content mounted).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 152 present with acceptance; plan/tasks maintained | PASS | PASS — artifacts updated |
| NH-02 | No device commands or state semantics touched; playback clock behaviour unchanged | PASS (N/A device effects) | PASS — diff touches read-side/UI only |
| NH-03 | No new network entry, persistence or logging; existing auth helper used | PASS | PASS — no new endpoints/storage |
| NH-04 | Existing controller/domain ownership preserved; one additive component prop; API response shape unchanged | PASS | PASS — contracts unchanged |
| NH-05 | Unit + backend + browser tests mapped below; checks recorded | PASS (planned) | PASS with recorded gaps (full Jest/`go ./...` environment limits below) |
| NH-06 | Range/device clears stale heat cells; failed loads keep explicit error/empty states; no data deletion | PASS | PASS |
| FE-01 | Components stay presentational; domain helpers own labels/geometry; composable owns history fetch | PASS | PASS |
| FE-02 | No payload shape change; existing `Spatial*` types used | PASS | PASS |
| FE-03 | Loading/busy states for sessions/points/heatmap; errors remain alerts; empty copy unchanged | PASS | PASS |
| FE-04 | Accessible names preserved, legend has text, readout is list text, focus/keyboard unchanged; mobile widths 375/390/768/1440 verified | PASS (planned) | PASS — browser walk at 390/768/1280/1440, no overflow; touch mechanism asserted |
| FE-05 | No secrets, storage or household persistence added | PASS | PASS |

## Contracts, data, rollout

No HTTP/WS schema change. Sessions response ordering (ascending) stays; only which 500 are kept
changes. No persistence or config change; no migration. Rollback is a normal code revert.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01/02/03/04 | `SpatialPositions.vue`, `SpatialViewer.vue`, `PositionsTransport.vue` | `e2e/devices.spec.ts` spatial walk | PASS — desktop + mobile projects; screenshots at 1440/390; 390/768/1280/1440 overflow checks |
| AC-05/06/07 | `positions-labels.ts`, `positions-playback.ts`, `SpatialPositions.vue`, `SpatialCanvas.vue` | `positions-labels.test.ts`, `positions-playback.test.ts`, browser walk | PASS — readout/preview text and browser assertions |
| AC-08 | `PositionsSessionRail.vue`, `positions-labels.ts` | `positions-labels.test.ts` + browser walk | PASS — metadata unit tests; in-rail scroll path never touches page containers |
| AC-09/10/11/12 | `usePositionsHistory.ts`, `SpatialPositions.vue`, `SpatialCanvas.vue`, `analytics.ts` | `usePositionsHistory.test.ts` + browser walk | PASS — lazy/reuse/failure/refresh tests; legend/loading/zoom changes |
| AC-13 | `SpatialViewer.vue` | computed `touch-action` assertion in browser walk; mouse pan assertion | PASS (mechanism); physical touch swipe not run |
| AC-14 | `api/spatial_history.go` | `go test ./internal/api` | PASS — `TestSpatialHistorySessionsCapKeepsNewestInOrder` |
| AC-15 | `playback.ts`, `positions-strip.ts`, `PositionsCoverageBar.vue` | `playback.test.ts`, `positions-strip.test.ts` | PASS — duplicates preserved, marks unique, totals use `points` |
| NFR-01/02, SC-01 | all touched paths | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, Go checks, affected browser spec | See Checks below |

## Checks (2026-12-27)

- `npx jest src/__tests__/domain/spatial src/__tests__/composables/positions --runInBand`:
  **22 suites / 149 tests pass** (includes the six targeted suites' 59 tests).
- `npm test -- --runInBand`: **204/210 suites, 1517/1522 tests pass**. Six unrelated suites fail in
  this Node 18.19.1 environment before reaching our code (`crypto.randomUUID` descriptor, `File`
  not defined in jsdom, and unrelated integration/weather fixtures): `connection-board`,
  `waste-calendar`, `day-card`, `unique`, `useHomeLayoutFiles`, `home/export`. Not caused by this
  diff; no spatial/positions suite failed.
- `npm run lint`: 0 errors, 113 pre-existing warnings.
- `npm run build` (vue-tsc build project + vite): pass.
- `npm run type-check:e2e`: pass.
- `go test ./internal/api ./internal/spatialhistory`: pass. `go build` and `go test` over
  `./internal/... ./models/... ./utils/... ./store/... ./repository/... ./configs/... ./testing/...
  ./mocks/...`: pass. Plain `go build ./...` / `go test ./...` is blocked in this checkout by
  root-owned `backend/data/device-providers` (`permission denied`), an environment limit.
- `npx playwright test e2e/devices.spec.ts --grep "spatial mappings save"`: desktop project
  (17.1 s) and mobile project (20.3 s) pass sequentially. One concurrent desktop+mobile run
  flaked on an existing page-scroll assertion; the rail scroll path was hardened not to touch page
  containers and both projects pass in isolation afterward.

## Debt, risks, exceptions

- Performance work (precomputed per-slot trail slicing, background-throttle-proof playback clock,
  skip-idle inside recordings) is intentionally deferred; no new performance target is claimed.
- Deferred product follow-ups: skip-idle playback, custom date range, URL deep links, live tail,
  dwell-weighted heatmap, zone occupancy playback, heat-cell size control, export.
- A physical touch-device swipe was not run; browser tests assert the computed `touch-action`
  mechanism and mouse panning remains covered.
- No exceptions requested.

## Completion

Implemented locally and verified as recorded above. Maintainer review and CI remain pending.
