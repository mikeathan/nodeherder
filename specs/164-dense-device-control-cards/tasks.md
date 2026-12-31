# Tasks: Dense device control cards

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Implementation

- [x] T001 Tighten DeviceCard header/footer and add inline DeviceChips metadata line.
- [x] T002 Add dense read-only ExposeRow styling while preserving actionable-row touch heights.
- [x] T003 Add/update DeviceDashboard Playwright coverage and run verification.

## Verification evidence

- **Frontend static:** `npm run lint` 0 errors (113 pre-existing warnings); `npm run type-check:e2e`
  passed; `npm run build` and `npm run build:e2e` passed.
- **Browser:** `npx playwright test e2e/DeviceDashboard.spec.ts e2e/DevicesLens.spec.ts` passed
  desktop + mobile after the dense-card test fix (35 tests), including new dense-card assertions:
  all six air-sensor read-only rows <=40px, footer <38px with inline metadata (no footer chips),
  three light control rows >=44px and slider ranges >=44px at 390/1280 widths. Existing command,
  pending, keyboard, offline/disabled/unknown and header-navigation cases remain passing.
- **Review follow-up:** added screen-reader comma separators to inline metadata and before the
  footer freshness label; omitted the empty power icon for Mains; added browser coverage for all
  control types (number/text/choice/button), compact/spacious density, 320px overflow and table
  pill-chip retention.
- **Not run:** full Jest/Go suites (no domain/backend changes in this follow-up); physical phone soak.
