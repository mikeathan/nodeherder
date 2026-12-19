# Plan: Spatial firmware drafts survive live device updates

Spec: [spec.md](spec.md) | Status: Draft — implemented locally; checks recorded | Author: agent draft | Updated: 2026-12-19
Constitutions: parent 1.0.0; frontend 1.0.0 (both Proposed)

## Context and design

`SpatialFirmwarePanel` derives `mapped` from `props.device.exposes` and `props.workspace`, then
watches a getter that maps it to a fresh nested array (`deep: true`). Replacing the device on any
live report invalidates `mapped`; the new array reference fires the watcher and overwrites all
mapped draft values. Replace the source with a computed JSON signature of the fixed
`FIRMWARE_SETTINGS` roles and each mapped entity's name/data; string equality avoids firing for
unrelated updates while still seeding on real mapping/reading changes. Keep the existing loop over
`mapped` as the callback body.

The same audit found `SpatialZoneDevice`'s `() => [zoneEntityId, delayEntity?.data]` and
`StateHistory`'s `() => [series.name, series.from, series.to]` getters returning fresh arrays; use
individual getter sources (`[() => ..., () => ...]`) so Vue compares scalar values. No shared helper
is added for three local component watches.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 130 records reproduction, scope, and AC-01..03 before code edits | PASS planned | PASS: artifacts precede code; review pending |
| NH-02 | No device command or confirmation semantics change; Apply still sends mapped values only | PASS design | PASS: diff is watcher sources + regression fixture |
| NH-03 | No new routes/secrets/persistence; live readings remain existing device state | PASS design | PASS: no transport/storage edits |
| NH-04 | Component-local watch changes; no contracts/dependencies added | PASS design | PASS: three component watchers + e2e test |
| NH-05 | AC-01..03 mapped to Playwright regression and existing device/web checks | PASS planned | PASS: regression failed before fix; Playwright/Jest/lint/build/type-check results below |
| NH-06 | No persistence change; unsaved draft survives live reports, Apply remains explicit | PASS design | PASS: Apply uses existing command planner unchanged |
| FE-01 | Presentation-only fix; Vuex and device-command ownership unchanged | PASS design | PASS: no store/contract edits |
| FE-02 | No API/WS payload or parser change | N/A | N/A |
| FE-03 | Existing pending/confirmation behavior preserved | PASS design | PASS: device command flow untouched |
| FE-04 | Existing accessible inputs/labels and keyboard behavior unchanged | PASS design | PASS: devices/DeviceMetrics/EntityViewDialog desktop+mobile Playwright pass |
| FE-05 | No secrets or household data persistence introduced | PASS design | PASS: no storage/log changes |

## Contracts, data, rollout

N/A: no HTTP/WS/MQTT/MCP schema, configuration, or storage change.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/02, AC-01..03, SC-01 | `frontend/src/components/device/spatial/SpatialFirmwarePanel.vue`, `SpatialZoneDevice.vue`, `frontend/src/components/chart/history/StateHistory.vue`, `frontend/e2e/devices.spec.ts` | Targeted Playwright devices spatial case plus frontend lint/build/type-check/Jest | PASS: spatial regression failed before fix (expected "45", received "0") and passes after; Playwright `devices.spec.ts`, `DeviceMetrics.spec.ts`, `EntityViewDialog.spec.ts` desktop+mobile 92 passed/9 skipped; `npm run build` and `type-check:e2e` pass; `npm run lint` 0 errors (113 pre-existing warnings, none in changed files); full Jest 183 suites/1,343 tests pass with the same 6 unrelated pre-existing environment failures as spec 128 |

## Debt, risks, exceptions

No approved exceptions. Other unrelated existing array-returning computed watches that only read
inputs (for example calibration editor source-id lists) do not reset drafts and are left unchanged.

## Completion

Pending implementation and check results. Versioning: PATCH fix; leave `frontend/package.json` for
the merge workflow.
