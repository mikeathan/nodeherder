# Tasks: Home section header spacing and sensor icons

Spec: 169 | Plan: `plan.md`

- [x] T-01 Confirm the coarse-pointer header gap comes from `min-height: var(--nh-touch-h)` plus
  the fixed bottom margin.
- [x] T-02 Compensate the coarse-pointer bottom margin in `QuietSections.vue`.
- [x] T-03 Update smoke and alarm expose/device/fallback icon mappings in `icons.ts`.
- [x] T-04 Add icon mapping unit tests and phone header-gap browser assertion.
- [x] T-05 Run frontend checks:
  - `npm run lint` — 0 errors (113 existing warnings).
  - `npx jest --runInBand src/__tests__/components/ui/icons.test.ts` — 3 passed.
  - Full `npm test -- --runInBand` — 220 passed suites / 6 unrelated pre-existing environment
    failures (date locale formatting and missing Node `File`/crypto globals).
  - `npm run type-check:e2e` — passed.
  - `npm run build -- --mode production` — passed.
  - Affected Playwright Home tests desktop + mobile — passed (5 cases, then 2 phone-grid reruns after adding the trigger-height assertion).
