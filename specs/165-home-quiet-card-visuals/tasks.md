# Tasks: Home Quiet card visuals and clickable section headers

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Resolve selected visual scope, hourly history cost and cache question in `spec.md`;
  IDs: all; done: user approval + backend/Home Assistant findings recorded.
- [x] T002 — Check applicable parent/frontend rules in `plan.md`; depends: T001; done:
  constitutional table populated with design evidence.

## Coverage and implementation

- [x] T003 — Add pure domain tests in `frontend/src/__tests__/domain/home/quietReading.test.ts`;
  IDs: AC-02–AC-05, AC-07; depends: T002; done: failing/passing assertions for sparkline
  eligibility, ring percent/clamping, value/unit split, age label, stale classification and binary
  state tone.
- [x] T004 — Implement helpers in `frontend/src/domain/home/quietReading.ts`; IDs: FR-02–FR-05;
  depends: T003; done: domain tests pass.
- [x] T005 — Add composable request test in
  `frontend/src/__tests__/composables/home/useQuietSparkline.test.ts` and set `resolution: '1h'`
  in `useQuietSparkline.ts`; IDs: AC-04–AC-06; depends: T002; done: test asserts hourly request,
  24 h window, release on scope dispose and value-only degradation.
- [x] T006 — Implement Option 1 visuals in `QuietReadingCard.vue`; IDs: FR-01–FR-05; depends:
  T004/T005; done: kind tint, ring, state dot, age chip, selective sparkline and unit split render.
- [x] T007 — Implement clickable section header + stale badge in `QuietSections.vue`; IDs:
  FR-05/FR-06; depends: T004; done: focus icon button removed, accessible overlay triggers focus,
  stale count badge renders.
- [x] T008 — Bump `frontend/package.json` MINOR to `3.40.0`; IDs: policy; done: version recorded.

## Handoff

- [x] T009 — Update/extend Playwright coverage in `frontend/e2e/home.spec.ts` and
  `frontend/e2e/EntityTile.spec.ts`; IDs: AC-01–AC-10; done: desktop+mobile browser assertions.
- [x] T010 — Run Jest/focused suites, lint, build, type-check:e2e, build:e2e and desktop/mobile
  Playwright checks; gate: NH-05; done: actual results recorded in Verification evidence.
- [x] T011 — Review final diff against acceptance/rules and record unrun checks/risks; gates:
  NH-01/NH-04/NH-05; done: review notes and evidence below.

## Verification evidence

- **Focused Jest:** `npm test -- --runInBand src/__tests__/domain/home/quietReading.test.ts src/__tests__/composables/home/useQuietSparkline.test.ts` — 2 suites / 9 tests passed. Broader `src/__tests__/domain/home src/__tests__/composables/home` — 12 suites / 63 tests passed; the existing `useHomeLayoutFiles.test.ts` suite fails under local Node 18 (`ReferenceError: File is not defined`), unrelated to this change.
- **Static checks:** `npm run lint` — 0 errors, 113 pre-existing warnings; `npm run build` and `npm run build:e2e` passed; `npm run type-check:e2e` passed.
- **Browser (built e2e bundle):** desktop `npx playwright test e2e/home.spec.ts e2e/EntityTile.spec.ts --project=desktop` — 33/33 passed; mobile `--project=mobile` — 13/13 passed; desktop `e2e/DeviceGroupsDialog.spec.ts` — 13/13 passed. New Option 1 test proves exactly two `power`/`temperature` hourly 24 h requests, Brightness 72% / Humidity 69% live rings, no chart/no ring on non-eligible or stale readings, neutral stale card + `2 d` chip + `1 stale` section badge, binary state dot, no `.q-focus-btn`, header click and keyboard Enter Focus navigation. EntityTile dark/stale/long-label and Home theme-tint assertions updated and passing.
- **Independent review fixes:** gated rings/sparklines on fresh `statusKind === 'none'` so online-stale readings stay neutral and request no history; unknown binary states use `binaryStateOf` and render muted with no state dot; fixed compact age carry at 60 min / 24 h boundaries; centered/upsized tall rings; kept phone binary typography; converted opaque `device_class: brightness` rings with the native range; aligned `QuietRoleFootprint.chart` with selective chart roles; shared sparkline viewBox constants; attached visibility listeners only while a chart target exists; tagged the Option 1 Playwright test `@responsive` and added stale-online, unknown-binary, tall-ring, multiple-stale and phone no-fetch checks. Spec/kiosk wording now says fresh non-wide cards and geometry/computed-style verification (not pixel snapshots).
- **Review re-run after fixes:** focused Jest 3 suites / 16 tests passed (quietReading, quiet, useQuietSparkline), including age boundaries, opaque brightness, footprint chart roles, hidden-tab no-fetch/refresh, no-target listener, undrawable/rejected series. Playwright desktop Home + EntityTile 33/33 passed; mobile Home + EntityTile 14/14 passed including the new Option 1 responsive checks. Lint 0 errors (113 pre-existing warnings), build, build:e2e and type-check:e2e passed.
- **CI follow-up:** darkened the stale age chip and section stale badge foreground with a 50/50 `--nh-warn`/`--nh-text` token mix so small text clears WCAG AA on warning-soft backgrounds in every theme; verified desktop `layout.spec.ts` and `GlobalSearchDialog.spec.ts` axe checks plus mobile `GlobalSearchDialog.spec.ts` axe check.
- **Review notes:** no backend/contract/persistence changes; version bumped MINOR `3.39.0` → `3.40.0`. The only new network behavior is the existing sparkline request using explicit `1h` resolution and selective eligibility. Unrelated local `specs/README.md` change and `specs/155-scenes-and-action-groups/` remain untouched and must not be staged with this branch.
- **Not run:** full Jest suite, Go suites (no backend changes), full Playwright suite, physical phone/tablet soak.
