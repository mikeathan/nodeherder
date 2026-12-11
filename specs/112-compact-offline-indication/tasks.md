# Tasks: Compact offline and restored indication

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks; automated review passed; maintainer review pending)

## Preparation

- [x] T001 — Record the selected flat direction and resolve the non-colour cue in
  `spec.md`; IDs: NH-01, FE-04; done: Q1–Q3 recorded 2026-12-11.
- [x] T002 — Check the plan against parent/frontend rules; IDs: NH-01…NH-06,
  FE-01…FE-05; done: `plan.md` Constitution Check.

## Coverage and implementation

- [x] T003 — Update the Home tile regression for not-reporting, starting, offline,
  unknown, online/no-last-seen, disabled, missing and long labels; paths:
  `frontend/e2e/EntityTile.spec.ts`; IDs: AC-01…AC-07, AC-10, AC-13; depends: T002;
  done: desktop 10 passed, mobile 2 passed.
- [x] T004 — Implement the flat compact tile treatment and overflow containment;
  paths: `frontend/src/components/entity/EntityTile.vue`,
  `frontend/src/domain/devices/presentation.ts`; IDs: FR-01, FR-03, FR-04; depends:
  T003; done: tile e2e.
- [x] T005 — Remove the card wash and tint the card header icon for non-online states;
  paths: `frontend/src/components/entity/DeviceCard.vue`; IDs: FR-02; depends: T004;
  done: not-reporting/starting/offline/unknown/disabled/dark card e2e + table row.
- [x] T006 — Add short visible details for starting/unknown and unit coverage; paths:
  `frontend/src/domain/devices/presentation.ts`,
  `frontend/src/__tests__/domain/devices/presentation.test.ts`; IDs: FR-01, AC-02/04;
  depends: T004; done: Jest.

## Review fixes

- [x] T010 — Fix duplicate accessible status text: aria-hide visible short details
  where `sr-only` already carries the status, use “Last seen” for offline, and add
  accessible-name assertions; paths: `EntityTile.vue`, `EntityTile.spec.ts`;
  IDs: AC-13/FE-04; done: accessible-name tests pass.
- [x] T011 — Add text-safe status colours and use them for compact text/icon glyphs;
  paths: `tokens.css`, `EntityTile.vue`, `DeviceCard.vue`, `contrast.ts`,
  `EntityTile.spec.ts`, `DevicesLens.spec.ts`; IDs: FR-05/AC-14/FE-04; done:
  light/dark contrast assertions pass.
- [x] T012 — Cover the previously unproven acceptance claims: value retention,
  single-line layout, no inset rail, offline not greyed, starting/unknown/offline/disabled
  gating, online/no-last-seen freshness, card tint/overlay/footer/table row, 360 px card,
  and test ownership; paths: `EntityTile.spec.ts`, `DevicesLens.spec.ts`,
  `tokens.spec.ts`; IDs: AC-01…AC-11, AC-14; done: desktop 10/11/1, mobile 2/7
  suites pass.
- [x] T013 — Fix docs/mock accuracy: disabled meta wording, README count, mock relative
  times/labels/naming, and stale comments; IDs: NH-01/NH-05; done: docs updated.

## Handoff

- [x] T007 — Run frontend unit, lint, build and e2e type checks; IDs: SC-01,
  NFR-01/02; done: exact results below.
- [x] T008 — Run desktop and mobile browser coverage for Home and Devices; IDs:
  AC-01…AC-11, AC-14; done: exact results below.
- [x] T009 — Final diff/constitution review; gates: NH-01/NH-05, FE-03/FE-04; done:
  review findings addressed and re-review recorded below.

## Results (2026-12-11)

- Toolchain: repository `.nvmrc` is Node 24; the host shell has Node 18. Jest, lint,
  build and type-check ran under Node 24 (`node:24` container); browser suites ran in
  the Playwright image (Node 22). The Node 18 Jest run has pre-existing locale/`File`
  failures, not from this change.
- `npm test -- --runInBand` (Node 24): 185 suites / 1279 tests passed.
- `npm run lint -- --quiet`: 0 errors.
- `npm run build`: `vue-tsc` + Vite production build passed.
- `npm run type-check:e2e`: passed.
- EntityTile browser tests: desktop 10 passed; mobile 2 passed (`@responsive`).
- DevicesLens/card browser tests: desktop 11 passed; mobile 7 passed (`@responsive`).
- Token hue/neutral browser test: desktop 1 passed.
- Home regression: desktop 15 passed; mobile 5 passed.
- Accessibility/contrast: exact accessible names pass (no duplicate status text);
  text contrast ≥4.5:1 and icon-glyph contrast ≥3:1 for not-reporting, starting,
  unknown and offline in light and dark themes; tinted card icons/chips checked in
  light and dark, with the disabled chip checked in light. Independent token-hue
  checks distinguish amber/blue/red/neutral; flat-surface checks cover solid
  background, all four borders and the inset rail.
- Layout: long labels ellipsize; value/status lines stay one line at 360, 390 and
  1280 px; page and card/header internal overflow checked; the card header stays stable
  at 360/390/1280.
- Review: iterative reviewer findings addressed (`.is-unknown` collision, exact names,
  dark coverage, disabled/missing, state-tone attributes, opacity-aware contrast, card
  internal overflow, loaded-filter wait, card values/footer, independent token hues,
  solid-surface/all-border checks, 360 coverage); automated review passed with no
  findings. Maintainer review pending.
- Not run: full desktop/mobile suites (focused files only); backend suite (no backend
  change). Maintainer review remains.
