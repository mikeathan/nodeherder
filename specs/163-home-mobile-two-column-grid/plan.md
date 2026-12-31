# Plan: Home mobile two-column card grid

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md)

## Design

- `frontend/src/components/home/QuietSectionCards.vue`: add an `is-standalone` class when
  `block.kind !== 'group'`. At `max-width: 560px` for the non-focus grid, switch
  `grid-template-columns` from 12 to 2; reset all direct card and integration tiles to `span 1`
  column and one row; normalise featured/tall/wide internals to the compact column/row/value
  layout and hide featured charts on Home phones; force standalone grid cards/integration tiles
  to `grid-column: 1 / -1`. Preserve existing Focus mobile rules and the coarse-pointer row height.
- `frontend/e2e/home.spec.ts`: add a phone-width regression test asserting two grid columns,
  compact widths/heights for compact/integration/tall/wide/featured cards, shared row tops,
  standalone full width, Focus two-column role form, desktop 12-column grid and full-width edit
  rows.

## Constitutional checks

- FE-01: presentational CSS only in the existing Home component; no state/transport change.
- FE-04: compact card text/controls remain within the 390px viewport; Focus/edit/desktop behavior
  preserved; no new controls.
- NH-01/NH-05: short spec + regression test for the reported mobile breakage.
- NH-04/NH-06: no contract, persistence, or migration changes; version stays at 3.39.0 (PATCH fix).

## Verification

- Frontend: affected Jest home domain tests, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, `npm run build:e2e`.
- Playwright: `npx playwright test e2e/home.spec.ts` (desktop + mobile).
