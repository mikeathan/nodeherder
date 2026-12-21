# Plan: Single contextual entry point for device group management

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-21
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Current behavior: `GroupDashboard.vue` renders a Groups header button whenever
`!editing`, independent of lens, while `DevicesLens.vue` renders a second Groups
button in `.nh-lens-tools`. On All devices both are visible; on Rooms and Needs
a look the header button exposes configuration outside its context.

Smallest design: remove the header button from `GroupDashboard.vue`. Keep the
`DevicesLens` toolbar button and its `manage-groups` event, and keep
`DeviceGroupsDialog` mounted in `GroupDashboard` so Home remains refreshed after
group saves. Update the affected browser regression expectations.

Affected paths: `frontend/src/components/home/GroupDashboard.vue`,
`frontend/e2e/DeviceGroupsDialog.spec.ts`, `specs/141-groups-entry-placement/*`,
`specs/README.md`.

Alternatives considered:

- Keep the header button and remove the lens-toolbar button: rejected because
  the action would still appear on Rooms/Needs a look and would be separated
  from the device inventory/filter context it configures.
- Move management to a new Settings section: rejected as unnecessary scope; a
  dialog entry in All devices is already contextual and the dialog remains
  shared with Home area bindings.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks record reproduction and expected placement before edits | PASS (artifacts) | PASS (local) |
| NH-02 | Presentation placement only; no device/automation semantics change | N/A (no device semantics) | N/A |
| NH-03 | No entry points, payloads, secrets or household data changes | N/A | N/A |
| NH-04 | No API/persistence contract changes; shared dialog ownership unchanged | PASS (design) | PASS (local) |
| NH-05 | Browser regression plus frontend lint/build/type-check recorded | PASS (plan) | PASS (local) |
| NH-06 | Existing dialog save/error/recovery behavior untouched | PASS (design) | PASS (local) |
| FE-01 | `DevicesLens` emits, `GroupDashboard` owns dialog state | PASS (design) | PASS (local) |
| FE-02 | No API/contract changes | N/A | N/A |
| FE-03 | No loading/error/command behavior changes | N/A | N/A |
| FE-04 | Accessible button name and mobile layout preserved; browser checks | PASS (design) | PASS (local) |
| FE-05 | No secrets or browser persistence changes | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP or persistence changes. Version bump: **MINOR** — branch
also adds the user-visible Zigbee mesh map zoom/pan/centre controls (spec 142);
`frontend/package.json` and lockfile are set to `3.22.0` (a bundled fix takes
the feature's MINOR bump).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-02, FR-01 | `GroupDashboard.vue`, `DeviceGroupsDialog.spec.ts` | Browser placement regression on Rooms/All devices/Needs a look | PASS (local, 2026-12-21): reproduced failure before fix (1 button on Rooms), placement test passes after fix; Groups dialog suite 8 passed desktop+mobile. |
| AC-03, FR-02 | `DeviceGroupsDialog.spec.ts` | Existing Home/group dialog unified behavior test | PASS (local): Home area create/rename/delete unified-group test passes via All devices entry. |
| AC-04, NFR-01, SC-01 | `DeviceGroupsDialog.spec.ts` | Mobile groups dialog overflow test plus affected desktop specs | PASS (local): mobile groups dialog overflow test passes; DevicesLens/Home/overview browser specs 47 passed desktop+mobile. |

## Debt, risks, exceptions

- Risk: users accustomed to opening Groups from the Home header must switch to
  the All devices lens; the contextual toolbar position is the intended single
  entry. No exceptions requested; constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-21; maintainer review remains pending.
Checks run from `frontend/`:

- `npm run build:e2e` + `npx playwright test e2e/DeviceGroupsDialog.spec.ts --project=desktop --project=mobile` — PASS 8/8 after reproducing the pre-fix placement failure.
- `npx playwright test e2e/DevicesLens.spec.ts e2e/home.spec.ts e2e/overview.spec.ts --project=desktop --project=mobile` — PASS 47/47.
- `npm run lint` — PASS (0 errors; 113 pre-existing warnings unchanged).
- `npm run type-check:e2e` — PASS.
- `npm run build` — PASS.
- `npm test -- --runInBand` — 198 suites passed, 6 pre-existing environment/locale failures unchanged (date punctuation, missing `File`, `crypto`).

Version bump: **MINOR** — branch also adds the Zigbee mesh map zoom/pan/centre capability (spec 142); `frontend/package.json` and lockfile set to `3.22.0`.
