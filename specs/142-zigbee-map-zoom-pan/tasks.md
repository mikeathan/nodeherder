# Tasks: Zigbee mesh map zoom, pan and centre controls

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

Each task maps to requirement/acceptance IDs or a constitutional gate.

## Preparation

- [x] T001 — Record current fixed-view behavior and expected zoom/pan/centre outcomes in `spec.md`; IDs: AC-01…AC-06; done: spec drafted from observed map component.
- [x] T002 — Check applicable NH/FE rules in `plan.md`; IDs: NH-01…NH-06, FE-01…FE-05; done: constitution check recorded.

## Coverage and implementation

- [x] T003 — Add viewport domain helpers and unit regressions in `frontend/src/domain/zigbee/mesh-map.ts` and `frontend/src/__tests__/domain/zigbee/mesh-map.test.ts`; IDs: FR-01, AC-01, AC-03, AC-04; depends: T002; done: targeted Jest 9/9 passes.
- [x] T004 — Add zoom/pan/centre icons and map controls/transform/pointer/wheel/keyboard handling in `frontend/src/components/ui/icons.ts` and `frontend/src/components/zigbee/ZigbeeMeshMap.vue`; IDs: FR-01…FR-03, AC-01…AC-06; depends: T003; done: browser interaction, keyboard, wheel and pointer tests pass.
- [x] T005 — Add browser regressions in `frontend/e2e/ZigbeeMeshMap.spec.ts`; IDs: AC-01…AC-06; depends: T004; done: zoom/pan/centre/keyboard, wheel anchoring/no-scroll, 50%/400% limit disable, accidental-selection guard, snapshot reset and stale pointer-release tests pass with desktop+mobile overflow/axe suite (13/13).

## Handoff

- [x] T006 — Run targeted Jest, lint/build/type-check and affected Playwright specs; gate: NH-05; done: Zigbee suite 13/13 and combined affected browser specs 68/68 recorded in `plan.md`.
- [x] T007 — Review final diff against FE/NH rules and commit both branch changes; IDs: all; done: checks/findings recorded and combined commit created.
