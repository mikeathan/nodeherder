# Plan: Zigbee mesh map readability and focus

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md) | Status: Implemented (local checks; maintainer review pending) | Author: agent draft for maintainer review | Updated: 2026-12-21
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Current behavior: `frontend/src/components/zigbee/ZigbeeMeshMap.vue` renders
every validated raw link and draws every label for maps up to 60 nodes.
`frontend/src/domain/zigbee/mesh-map.ts` owns summary/weak-link/layout/viewport
logic, with BFS-depth rings and no link aggregation, parent-aware placement or
label collision handling. Specs 137 and 142 are already implemented on this
detached `v3.22.0` base; this is new work and therefore uses a new spec
directory rather than reopening those completed specs.

### Observed facts

- `backend/internal/meshmap/parser.go` keeps raw links as directed
  `source`/`target`/`lqi` entries; the frontend `ZigbeeMapLink` type matches that
  shape.
- `layoutMeshMap` groups nodes by BFS depth only and orders rings by label/id;
  lines are rendered for every `map.links` entry and labels use a fixed
  `y="-18"` offset with `shortNodeLabel`.
- `ZigbeeMeshMap.vue` already has accessible node buttons, keyboard canvas
  controls, node details/list, weak-link diagnostics and zoom/pan/centre; these
  interactions and request states must remain intact.

### Design

#### 1. Pure display-connection model (`frontend/src/domain/zigbee/mesh-map.ts`)

- Add a helper that groups raw links by unordered endpoint pair
  (`[sourceId, targetId].sort().join('')`, using a safe key separator) and
  returns deterministic connections containing both endpoint nodes, the lower
  (weakest) and higher LQI, and the raw directional LQI records.
- A connection is weak when its weakest direction is below `WEAK_LINK_LQI`
  (50). Keep the raw direction list so details and weak diagnostics can show
  both values instead of hiding a strong/weak mismatch.
- Use this connection model for rendered edges, `summarizeMeshMap` link/weak
  counts and `weakMeshLinks` ordering/grouping. For non-reciprocal maps results
  stay unchanged; for reciprocal maps one physical connection is counted once.
- `MeshLayoutLink` carries both endpoints plus `lqi` (weakest), `maxLqi` and
  `weak`; if duplicate records exist for one direction, preserve the minimum as
  the weak signal and expose the full directional values in the connection
  record. Keep deterministic ordering by endpoint ids so input order never
  changes SVG output.

#### 2. Deterministic parent-aware layout (`mesh-map.ts`)

- Keep the fixed 1000×700 viewBox and coordinator-centred model. Use the
  coordinator as root when exactly one exists; retain the existing
  highest-degree/BFS/multi-coordinator fallback when that assumption does not
  hold.
- Build undirected adjacency weighted by the connection's strongest LQI.
- Place coordinator-reachable routers on inner rings by BFS/depth,
  ordering each ring deterministically by link connectivity rather than only
  alphabetical label: start at the strongest/coordinator-linked router and
  greedily place the next router adjacent to its strongest already-placed
  neighbour, with label/id ties. This keeps related routers closer around the
  ring without introducing random force simulation. Routers outside the
  coordinator component and leaves without a coordinator-backbone parent are
  grouped in a separate isolated outer ring.
- For each reachable end-device/unknown leaf, find its strongest adjacent router
  or coordinator parent (highest LQI, then stable label/id). Group leaves by
  parent and place them on an outer arc around the parent's angle, fanning
  within a bounded sector; add an outer sub-ring when a parent has many children
  so nodes do not collide.
- Keep all result coordinates finite and inside the viewBox with label padding.
  Preserve deterministic output for reversed input and existing no-coordinator
  behaviour.

#### 3. Collision-aware labels (`mesh-map.ts` + component)

- Add a pure `placeMeshLabels(layout, options)` helper returning label placement
  (`x`, `y`, `anchor`, `text`, `visible`) for each node without DOM measurement.
  Estimate text width from bounded character count and font size.
- Priority order: selected/traced endpoints, coordinator/routers, end devices,
  unknown nodes, then stable label/id. Try a small candidate set around each
  node (above, below, right, left) against node circles, previously placed label
  boxes and viewBox padding. When no candidate fits, hide the label in the
  overview; focused/selected labels are placed first and always remain visible.
- Keep `shortNodeLabel` bounded but allow slightly more useful names before
  ellipsis where collision placement permits; full names stay in details,
  `aria-label` and focused labels. Use labels in a separate top SVG layer so
  lines/markers never paint over text.

#### 4. Focus/trace state and interactions (`ZigbeeMeshMap.vue`)

- Derive a focus model from `selectedId` plus a transient `tracedConnectionKey`
  (unordered endpoint pair). Neighbour ids come from the display connections.
- When focused: selected node and neighbours stay full opacity; incident
  connections get a focused style; a traced connection gets a stronger traced
  style; all unrelated connections/nodes are dimmed (opacity classes, not
  colour-only), and non-focused labels are hidden/de-emphasised. Keep weak-link
  dash styling on weak focused/traced connections.
- Render layers in order: base links → focused/traced links → node markers →
  labels. This keeps selected connections and text readable over the dense
  graph.
- Add a clear-focus control in the view toolbar when a selection exists.
  Clicking empty canvas or pressing Escape clears focus without conflicting with
  existing pan drag suppression; selecting another node switches focus;
  selecting a weak-link row focuses its source and traces that pair. Preserve
  the existing selected/node details/list behaviour and viewport zoom/pan state.
- Do not reset zoom/pan on selection; keep the spec 142 snapshot reset. Keep
  selection only if the node still exists after a new snapshot.

#### 5. Visual hierarchy and details

- Subdue base links (thinner/lower-opacity existing token) and make weak links
  dashed and distinct without the current thick orange dominance. Ensure
  focused/traced overrides keep dash for weak links.
- Grouped diagnostics should show the weakest LQI and identify direction(s),
  e.g. a row for a reciprocal pair with both directional values; existing
  single-direction rows retain their readable `N LQI` presentation. Keep raw
  counts/data discoverable and do not change the API payload.
- Legend updates to explain the grouped connection line and focused/traced
  states without adding colour-only meaning. Preserve node type colours and
  radii/shape cues and all existing labels.

### Affected paths and ownership

- `frontend/src/domain/zigbee/mesh-map.ts`: connection grouping, parent-aware
  layout, label placement, focus/display helper types.
- `frontend/src/__tests__/domain/zigbee/mesh-map.test.ts`: companion domain
  tests for grouping, layout, labels and ordering.
- `frontend/src/components/zigbee/ZigbeeMeshMap.vue`: focus/trace state, SVG
  layers, label rendering, clear interactions, grouped diagnostics/detail
  presentation and styles.
- `frontend/e2e/ZigbeeMeshMap.spec.ts`: dense reciprocal fixture, overview,
  focus/trace/clear, drag/zoom/label accessibility and existing regressions.
- `frontend/tools/server/routes.mjs` / `routes.test.mjs` only if an expanded
  fixture is useful; otherwise route fixtures in the browser spec are enough.
- Planning artifacts and `specs/README.md`; no backend files.

### Alternatives considered

| Alternative | Why not chosen |
| --- | --- |
| Add a force-directed graph library | Adds a dependency and nondeterministic/relayout risk; deterministic radial/parent-aware layout covers the mesh use case. |
| Hide all healthy links by default or add a filter builder | Hides topology operators need; focus mode plus a calmer default hierarchy gives context without removing data. |
| Merge links in the backend/API | Would change an existing validated contract and lose raw directional detail; presentation grouping is sufficient. |
| Keep rendering every raw link and only improve zoom | Zoom helps inspect a node but not read the overview; clutter remains. |
| Node dragging/saved positions | Scope creep and persistence; deterministic layout is simpler and matches spec 142. |

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 143 records problem, scope/exclusions, AC/FR and resolved Q1–Q4 before code; tasks trace outcomes | PASS (planning) | PASS (local review) |
| NH-02 | View-only presentation; no device commands, event semantics or automation changes | N/A | N/A (diff reviewed) |
| NH-03 | Uses existing validated map only; no new network input, secrets, logs or storage | PASS (design) | PASS (local review) |
| NH-04 | Pure domain helpers + existing component; no contract/dependency/boundary change | PASS (design) | PASS (local review) |
| NH-05 | Domain + Playwright coverage executed; exact checks and baseline failures recorded in traceability | PASS (planned mapping) | PASS (local checks) |
| NH-06 | No persistence/timers; deterministic bounded layout and label calculations; no data loss | PASS (design) | PASS (local review) |
| FE-01 | Presentation/interaction stays in component; grouping/layout/labels in domain helpers | PASS (design) | PASS (local review) |
| FE-02 | No API/WS contract change; consumes existing `ZigbeeMap`; dense browser fixture added | PASS (design) | PASS (local review) |
| FE-03 | Requesting/idle/failed/stale states and refresh behaviour unchanged | PASS (design) | PASS (regression suites) |
| FE-04 | Accessible names, keyboard clear/focus, focus rings, non-colour weak cues, 390px/axe coverage | PASS (design) | PASS (browser/a11y tests) |
| FE-05 | No browser storage, secrets or raw HTML; focus state component-local | PASS (design) | PASS (local review) |

## Contracts, data, rollout

- No HTTP/WS/MQTT/MCP or persistence changes. The validated `ZigbeeMap` and
  contract from spec 137 stay unchanged; display grouping lives in frontend
  domain code.
- Versioning: **MINOR** for the new user-visible map readability/focus
  capability; `frontend/package.json` and `frontend/package-lock.json` root were
  updated from `3.22.0` to `3.23.0`. No backend build/deployment or migration
  impact.
- Rollback is frontend-only; old API clients are unaffected. A dense
  reciprocal-link browser fixture with weak links and long names verifies the
  readable outcome.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01, AC-06 | `mesh-map.ts`, `mesh-map.test.ts`, `ZigbeeMeshMap.spec.ts` | Reciprocal/duplicate grouping, weak-min classification, directional LQI diagnostics, deterministic ordering | PASS (local): domain grouping/determinism tests; dense browser fixture shows 4 grouped links, `↔` row with both `38 LQI`/`150 LQI`, traced connection focus and trace removal after selecting another node. |
| FR-02, AC-02 | `mesh-map.ts`, `mesh-map.test.ts` | Coordinator-centred parent-aware placement, isolated grouping, reversed-input stability, no/multiple-coordinator fallback | PASS (local): strongest-parent/isolated layout tests, isolated-router grouping test, dense 80-leaf unique-position test and existing BFS fallback/multi-coordinator tests pass. |
| FR-03, AC-03, AC-04 | `mesh-map.ts`, `mesh-map.test.ts`, `ZigbeeMeshMap.spec.ts` | Label priority/collision/bounds, focused-label visibility, full-name details/aria | PASS (local): label collision/priority/long-focused-name test; focused browser view shows selected/neighbour labels only and full focused names. |
| FR-04, FR-05, AC-04–AC-07 | `ZigbeeMeshMap.vue`, `ZigbeeMeshMap.spec.ts` | Focus dimming/highlight, weak-link trace, clear button/background/Escape, drag/zoom safety, non-colour cues, keyboard/390px/axe | PASS (local): dense focus/trace/Escape-from-list/background/clear/keyboard-node test, focus survives zoom+drag test, phone overflow + axe test; focused dimmed node keeps focus-visible ring; focused/traced legend swatches use width/shape cues. |
| FR-06, NFR-01, NFR-02, AC-07, AC-08, SC-01 | Component/domain/tests | Existing request/state/zoom/pan/details regressions; deterministic bounded helper tests; `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, affected Playwright desktop/mobile suites | PASS with documented baseline failures: targeted companion Jest 15/15; full Jest 198 suites passed / 6 pre-existing baseline failures (5 tests) unchanged; lint 0 errors (113 pre-existing warnings); build and e2e type-check pass; Playwright 38/38 passed. |

Actual checks (2026-12-21, local, from `frontend/`, after review fixes):
- `npx jest src/__tests__/domain/zigbee/mesh-map.test.ts --runInBand` — PASS 15/15 (reciprocal grouping, deterministic parent-aware/isolation layout, isolated routers, dense 80-leaf unique positions, label collision/priority/long focused names).
- `npm test -- --runInBand` — 198 suites passed, 6 failed; 1452 tests passed, 5 failed. Failures match the pre-existing spec-127/142 environment baseline: local date punctuation locale expectations (`connection-board`, weather `day-card`, `waste-calendar`) and missing jsdom `File`/`crypto.randomUUID` (`services/home/export`, `useHomeLayoutFiles`, `utils/unique`); no map tests failed.
- `npm run lint` — PASS (0 errors; 113 pre-existing warnings).
- `npm run build` — PASS.
- `npm run type-check:e2e` — PASS.
- `npm run build:e2e` + `npx playwright test e2e/ZigbeeMeshMap.spec.ts e2e/DevicesLens.spec.ts --project=desktop --project=mobile` — PASS 38/38, including dense reciprocal weak-link focus/trace/clear, Escape from outside the SVG, keyboard node activation, snapshot focus retention/removal, focus survives zoom/drag, existing map states/zoom/pan/device navigation, 390 px overflow and serious/critical axe checks.
- No backend tests were needed (no backend files changed); no live Zigbee2MQTT/broker or household device was contacted.

Version bump: **MINOR** `3.22.0` → `3.23.0` in `frontend/package.json` and `frontend/package-lock.json` for the new user-visible map readability/focus capability.

## Debt, risks, exceptions

- Reciprocal grouping assumes raw links are directional observations; if a
  map contains multiple records per direction, preserve all raw directional
  values in the connection/detail model and document the weakest-LQI display
  rule.
- Collision-aware label placement may hide some non-focused labels in very
  dense maps; selected/focused labels, details, list and `aria-label` remain
  truthful fallbacks.
- Parent-aware layout is a presentation heuristic, not a claim about actual
  Zigbee parent/routing state; preserve existing BFS fallback and add tests for
  sparse, disconnected and malformed-edge fixtures.
- No exceptions requested; constitutions remain proposals and maintainer
  approval is not claimed.
- Final diff reviewed against NH-01–06 and FE-01–05 by an independent reviewer;
  blocking/medium findings (Escape scope, dimmed focus ring, isolated router
  grouping, dense fallback uniqueness, focused-name length, traced/non-colour
  legend, collision/UI coverage, stale comments/count, duplicate LQI) were fixed
  with regressions and re-reviewed as resolved. No unresolved blocking or
  medium findings; `git diff --check` clean and no unrelated files changed.

## Completion

Implemented locally on 2026-12-21 as a frontend-only MINOR capability
(`3.23.0`): grouped reciprocal display connections with directional LQI
details/diagnostics, deterministic parent-aware layout, collision-aware labels,
selection/traced weak-link focus with dimming and clear interactions, and
focused/traced SVG layers/styles. Verification evidence and the known
environment/locale Jest baseline failures are recorded in Traceability and
verification above; maintainer review/ratification is not claimed.
