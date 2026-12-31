# Tasks: Home card footer age, cleaner group headers and binary readouts

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Implementation

- [x] T001 — Tests for binary labels and footer/no-button/header cleanup in `exposes.test.ts`,
  `EntityTile.spec.ts`, `home.spec.ts`; IDs: AC-01–AC-05.
- [x] T002 — Move stale age to muted footer and remove Open action in `QuietReadingCard.vue`;
  IDs: AC-01/AC-02/AC-04.
- [x] T003 — Remove section stale badge and chevron from `QuietSections.vue`; IDs: AC-03.
- [x] T004 — Update binary labels in `exposes.ts`; IDs: AC-05.

## Verification

- [x] T005 — Run focused Jest, lint, build, type-check:e2e, build:e2e; desktop/mobile Home +
  EntityTile; desktop/mobile axe checks for layout/GlobalSearch/EntityTile; record results below.

## Verification evidence

- **Focused Jest:** `src/__tests__/domain/exposes.test.ts` + `src/__tests__/domain/home/quietReading.test.ts` — 2 suites / 39 tests passed (13 binary semantics active/clear labels incl Gas/Water leak alarm/Unknown).
- **Static:** `npm run lint -- --quiet` passed; `npm run build`, `npm run build:e2e`, `npm run type-check:e2e` passed.
- **Browser:** desktop `e2e/home.spec.ts` + `e2e/EntityTile.spec.ts` 33/33 passed; mobile 14/14 passed. Covers muted `.q-foot` age, no header age chip, fresh cards no footer, no section stale badge/chevron, active Water leak card showing full `Leak` with no `Open` button and not clipped, unknown binary no dot, header Focus click/keyboard.
- **Accessibility:** desktop `layout.spec.ts` main routes axe + `GlobalSearchDialog.spec.ts` axe passed; mobile `GlobalSearchDialog.spec.ts` axe passed.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical tablet/phone soak.
