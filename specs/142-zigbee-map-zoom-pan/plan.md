# Plan: Zigbee mesh map zoom, pan and centre controls

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-21
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Current behavior: `ZigbeeMeshMap.vue` renders links/nodes directly in the SVG
viewBox with `preserveAspectRatio="xMidYMid meet"` and no transform state.
`mesh-map.ts` keeps pure layout/domain helpers.

Design:

1. Add pure viewport helpers in `frontend/src/domain/zigbee/mesh-map.ts`:
   `MeshViewport`, default view, zoom bounds (0.5–4), zoom-about-focus and pan
   clamping. Transform semantics: viewBox point = `(x + zoom * layoutX, y +
   zoom * layoutY)`. Clamp translation so the layout cannot be dragged past its
   edges; when zoomed out it stays centred.
2. In `ZigbeeMeshMap.vue`, own a transient `view` ref, apply a single `<g>`
   `transform` around the links/nodes, and add a small accessible view toolbar
   (Zoom out, percent, Zoom in, Centre map). Support wheel zoom around pointer,
   pointer drag panning with a small movement threshold so clicks still select
   nodes, and keyboard controls on a focusable SVG (`+`/`-`/`0`, arrow keys)
   with a visible hint. Reset view when the map snapshot changes. Add
   `zoomIn`/`zoomOut`/`centre` icons to `icons.ts` using existing Material paths.
3. Tests: pure viewport math regressions in the existing companion
   `mesh-map.test.ts`; browser interaction/accessibility checks in
   `frontend/e2e/ZigbeeMeshMap.spec.ts`.

Affected paths: `frontend/src/domain/zigbee/mesh-map.ts`,
`frontend/src/__tests__/domain/zigbee/mesh-map.test.ts`,
`frontend/src/components/zigbee/ZigbeeMeshMap.vue`,
`frontend/src/components/ui/icons.ts`, `frontend/e2e/ZigbeeMeshMap.spec.ts`,
`specs/142-zigbee-map-zoom-pan/*`, `specs/README.md`.

Alternatives considered:

- CSS `transform: scale()` on a wrapper with native scrolling: rejected because
  centring, pointer anchoring and keyboard panning are harder to keep bounded
  and testable than an explicit SVG viewport transform.
- External pan/zoom library: rejected; the map is a simple static SVG and a new
  dependency/cost is unnecessary (NH-04).
- Persist view state: rejected; map state itself is memory-only and a new map
  should start centred.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Reproduction and expected viewport behavior recorded in spec before code | PASS (artifacts) | PASS (local) |
| NH-02 | View-only interaction; no device, command or automation semantics change | N/A (presentation only) | N/A |
| NH-03 | No network, payload, secret or persistence changes | N/A | N/A |
| NH-04 | Pure domain helpers + existing component/icons; no new dependency or contract | PASS (design) | PASS (local) |
| NH-05 | Unit viewport tests + browser controls/keyboard/overflow/accessibility checks; lint/build recorded | PASS (plan) | PASS (local) |
| NH-06 | No persistence; map snapshot reset and bounded view avoid loss of topology visibility | PASS (design) | PASS (local) |
| FE-01 | View state stays component-local; math stays in domain helpers | PASS (design) | PASS (local) |
| FE-02 | No API/WS contracts changed | N/A | N/A |
| FE-03 | Zoom/pan does not change request/loading/error states or device truth | N/A | N/A |
| FE-04 | Named controls, focusable map instructions, keyboard pan/zoom/centre, responsive check | PASS (design) | PASS (local) |
| FE-05 | No browser storage, secrets or household data changes | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP or persistence changes. Version bump: **MINOR** — new
user-visible zoom, pan and centre capability; set `frontend/package.json` and
the lockfile root to `3.22.0` (a bundled fix takes the feature's MINOR bump).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01, AC-04 | `mesh-map.ts`, `mesh-map.test.ts` | Domain tests for zoom bounds, focus anchoring, pan clamp, centre/reset | PASS (local, 2026-12-21): `mesh-map.test.ts` 9 tests pass including bounded zoom, focus anchoring, clamped pan and centred zoom-out. |
| FR-02, FR-03, AC-02, AC-03, AC-05 | `ZigbeeMeshMap.vue`, `ZigbeeMeshMap.spec.ts` | Browser zoom buttons/wheel, pointer/keyboard pan, centre/reset, node click, snapshot reset, stale drag, zoom limits | PASS (local): zoom in/out and 50%/400% limit disable, pointer-anchored wheel zoom with prevented scroll, drag/keyboard pan, no accidental selection after drag, node click after drag, centre/keyboard reset, snapshot reset and stale release outside map all pass. |
| NFR-01, AC-06 | `ZigbeeMeshMap.spec.ts` | Existing mobile/axe test plus control labels/focus | PASS (local): mesh map Playwright suite 13/13 desktop+mobile including mobile overflow and serious/critical axe check; affected combined browser suites 68/68. |

## Debt, risks, exceptions

- Wheel zoom captures wheel events over the SVG; hint text and toolbar provide
  alternate controls, and the map remains bounded. No exceptions requested;
  constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-21; maintainer review remains pending.
Checks run from `frontend/`:

- `npx jest src/__tests__/domain/zigbee/mesh-map.test.ts --runInBand` — PASS 9/9.
- `npm run build:e2e` + `npx playwright test e2e/ZigbeeMeshMap.spec.ts --project=desktop --project=mobile` — PASS 13/13 after review regressions (pointer anchoring/no-scroll, zoom limit disable, accidental-selection guard, snapshot reset, stale pointer release outside map).
- `npx playwright test e2e/DeviceGroupsDialog.spec.ts e2e/DevicesLens.spec.ts e2e/ZigbeeMeshMap.spec.ts e2e/home.spec.ts e2e/overview.spec.ts --project=desktop --project=mobile` — PASS 68/68.
- `npm run lint` — PASS (0 errors; 113 pre-existing warnings unchanged).
- `npm run type-check:e2e` — PASS.
- `npm run build` — PASS.
- `npm test -- --runInBand` — 198 suites passed, 6 pre-existing environment/locale failures unchanged (date punctuation, missing `File`, `crypto`); map domain tests included.

Version bump: MINOR `3.21.0` → `3.22.0` in `frontend/package.json` and `frontend/package-lock.json` for the new map zoom/pan/centre capability.

Independent reviewer (local automated subagent, no maintainer approval claimed) first
requested MINOR version classification, stale pointer-drag release handling and
AC-01/AC-02/AC-03/AC-05 coverage; all three were corrected with regressions and
re-verified locally before handoff. The stale-drag regression was confirmed to fail
against the pre-fix pointer handler and pass after the window-listener fix.
