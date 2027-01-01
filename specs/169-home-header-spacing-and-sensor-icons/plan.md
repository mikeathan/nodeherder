# Plan: Home section header spacing and sensor icons

Spec: 169 | Constitution: 1.0.0 (proposed) | Components: frontend

## Design

- `QuietSections.vue`: keep `min-height: var(--nh-touch-h)` under `@media (pointer: coarse)` and
  subtract half the extra vertical centring from the bottom margin. The header's content height is
  1.4rem, so the margin becomes `calc(0.6rem - (var(--nh-touch-h) - 1.4rem) / 2)`. Only the visual
  spacing changes; the absolute `.q-section-trigger` touch/focus area is unchanged.
- `icons.ts`: use `mdiSmokeDetector` for smoke and smoke-concentration exposes and the Smoke device
  family; use `mdiAlarmBell` for the alarm expose and the alarm expose-kind fallback. Remove the
  superseded `mdiSmokeDetectorVariant` and `mdiAlarmLight` imports.
- Tests: add `icons.test.ts` at the mirrored source path; extend the existing mobile Home grid test
  with a geometry assertion on the gap from the section mark to the grid.

## Traceability and constitutional checks

- NH-01: this spec/plan/tasks set records reproduction, scope and acceptance.
- NH-02/NH-03/NH-04/NH-06: N/A — presentation-only; no device commands, trust boundaries, contracts,
  persistence or storage changes.
- NH-05: unit and browser regression checks listed in `tasks.md`.
- FE-01/FE-02/FE-03: N/A — no state ownership, transport or network state changes.
- FE-04: touch target unchanged, header trigger stays keyboard accessible; mobile/desktop Home
  checks cover layout.
- FE-05: N/A — no secrets, auth or persistence.
- Version: PATCH fix; leave `frontend/package.json` unchanged for CI merge bump.
