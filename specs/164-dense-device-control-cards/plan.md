# Plan: Dense device control cards

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md)

## Design

- `frontend/src/components/entity/DeviceCard.vue`: tighten `.nh-dcard-head` padding/gap/icon and
  title/subtitle sizes; pass `inline` to `DeviceChips` in the footer; tighten footer padding and
  timestamp size. Keep header link, status chip, overlays, etc. unchanged.
- `frontend/src/components/entity/DeviceChips.vue`: add optional `inline` prop rendering one
  `.nh-chipline` with protocol/link/power items and separators; keep default chip variant for the
  table and other callers. Preserve tone classes and protocol icon colouring; add sr-only comma
  separators (plus one before DeviceCard freshness) so the accessible reading is not concatenated.
- `frontend/src/components/entity/ExposeRow.vue`: add `is-card-control` class for non-read-only
  controls; shrink read-only `.nh-row.is-card` rows (min-height 2.4rem, padding .35/.75rem, 1rem
  icons, .8rem text) while keeping `.is-card-control` rows at 3rem min-height and sliders untouched
  (44px range height).
- `frontend/e2e/DeviceDashboard.spec.ts`: tighten footer-height assertion and add dense-card
  regressions covering all 6 air-sensor read-only rows, compact row/footer heights and sr-only
  metadata separators at 390/1280, 3 full-height light controls, synthetic number/text/choice/button
  controls at 320/390/1280 + compact/spacious density, and table-view pill chips staying default.

## Constitutional checks

- FE-01: presentation-only changes in existing entity components; no state/transport change.
- FE-04: all readings/controls stay visible; actionable rows and sliders keep touch height;
  existing accessible names/command pending/confirmation tests continue to cover behaviour.
- NH-01/NH-05: spec + regression coverage for the selected mock direction.
- NH-04/NH-06: no contract, persistence or migration changes; PATCH polish (version unchanged at
  3.39.0; post-merge workflow increments patch).

## Verification

- Frontend: affected Playwright `DeviceDashboard.spec.ts` and `DevicesLens.spec.ts` (desktop +
  mobile responsive cases), `npm run lint`, `npm run build`, `npm run type-check:e2e`,
  `npm run build:e2e`.
