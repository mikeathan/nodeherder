# Tasks: Home mobile two-column card grid

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Implementation

- [x] T001 Update `QuietSectionCards.vue` mobile rules: two-column Home grid with every section
      card normalised to compact 1×1 (featured/tall/wide included; featured chart hidden on Home
      phones), standalone full width, Focus/desktop unchanged.
- [x] T002 Add Playwright phone-width regression coverage in `home.spec.ts` for compact,
      integration, tall, wide, featured, standalone, Focus, desktop and edit spans.

## Verification evidence

- **Frontend unit:** affected Jest (`domain/home/quiet.test.ts`, `domain/home/cards.test.ts`)
  2 suites / 10 tests passed.
- **Static:** `npm run lint` 0 errors (113 pre-existing warnings); `npm run type-check:e2e` passed;
  `npm run build` and `npm run build:e2e` passed.
- **Browser:** `npx playwright test e2e/home.spec.ts` 32/32 passed (desktop + mobile), including
  the strengthened phone span test (compact/integration/tall/wide/featured/standalone/Focus/
  desktop/edit); mobile layout verified with view and edit screenshots. No full-width oversized
  Power/featured card remains in the phone Home grid.
- **Not run:** full Jest/Go suites are unchanged by this CSS/test-only fix; physical phone soak.
