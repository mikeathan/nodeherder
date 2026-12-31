# Tasks: Decouple Home sections from Device groups

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Implementation

- [x] T001 Backend HomeBlock decoupling (GroupID compatibility read/validate/strip; allow section
      icons; update validation/docs; legacy JSON fixture) and Device groups save independence.
- [x] T002 Backend DeviceGroupsFromHome bootstrap (device-bearing sections only, 12-token icon
      whitelist) + update settings/API tests for Home/Device-group independence and migration.
- [x] T003 Frontend types/contracts/domain helpers: remove group binding, allow section icons,
      add 4 section icon tokens + paths + new markers, legacy `group_id` wire compatibility.
- [x] T004 Frontend Home editor + section dialog + icon picker + section copy/Focus/Add tiles.
- [x] T005 Frontend Device groups settings/dialog/filter copy + remove group save Home refresh.
- [x] T006 Update Jest + mock server (bootstrap freeze/icon whitelist) + Playwright specs for
      decoupled UI and regressions.
- [x] T007 Verification: Go tests/build, Jest, lint, build, type-check:e2e, browser specs.
- [x] T008 Add-tile picker follow-up: rename Integrations source, checkbox multi-select integration
      cards, searchable styled source combobox with icons/keyboard/Escape behavior + tests.

## Review follow-up

- Backend reviewer findings fixed: Device-group bootstrap excludes Home-only icon tokens; Home
  saves read Device groups only for first-time bootstrap (corrupt stored groups no longer block
  Home); card-block `group_id` presence (including null/empty) rejected; legacy group_id docs
  and fixtures clarified; stale Device-group GoDoc/errors updated; regression tests added.
- Frontend reviewer findings fixed: mock server now freezes Device-group bootstrap on first Home
  save and uses the 12-token icon whitelist; four new section icons get accessible “new”
  markers; legacy `group_id` shapes aligned across contracts/backend/mock; remaining Home-facing
  “area” and Device-group helper copy updated; picker default/prefill/keyboard tests added.
- Kept pre-existing `specs/README.md` and untracked `specs/155-scenes-and-action-groups/`
  untouched per branch hygiene.

## PR #207 picker review follow-up

- Fixed dialog focus trap so `tabindex=-1` listbox options are never Tab stops, and placed the
  popup-open marker on the combobox root so Escape closes the source list before the dialog.
- Added real `--nh-focus` outline plus forced-colors active/selected option indicators.
- Made the chevron/control padding open or close the picker, removed the mobile-suppressing
  readonly state, added Home/End/open scrolling, pointer-outside guard for panel clicks, and
  preserved active option identity when live options update.
- Disabled options are skipped by keyboard navigation; stale model values clear safely; empty
  options copy, live-region status and long-label titles are handled.
- Reconciled checkbox selection from current eligible choices so live reports never re-check a
  cleared single source or count stale keys; checkbox grid uses `minmax(min(12rem, 100%), 1fr)`.
- Expanded tests: selection reconciliation unit cases, keyboard Arrow/Home/End, outside click,
  Tab focus-trap, Escape-before-dialog, chevron open, mobile multi-select and search.

## Integration reading tiles follow-up (Option 3 mocks)

- [x] T009 Update spec 162 / plan for US-05 (compact device-style integration readings, no
      descriptions, click for full result); record selected Option 3 mock direction.
- [x] T010 Add capability-owned compact tile view models to weather, air-quality, waste, alerts and
      fuel presenters plus new additive weather/air-quality source kinds in frontend references and
      backend `Sources()`; make individual bins selectable and summary non-selectable for new picks.
- [x] T011 Build `QuietIntegrationCard.vue` and wire Home read-only sections, Focus and Edit layout
      to place integration cards as 6×1 grid tiles (12×1 standalone; 1×1 Focus) while keeping Panel
      mode's detailed `IntegrationTile` unchanged.
- [x] T012 Add/update backend, Jest and Playwright coverage for split readings, missing states,
      picker multi-select, compact geometry, legacy references, edit/move/remove and Panel regression.
- [x] T013 Run Go tests/build/vet, targeted Jest, lint, build, type-check:e2e, build:e2e, and
      affected Playwright specs; record actual results and unrun checks.

### US-05 review follow-up (completed)

- Fixed compact-card focus/remove clipping by removing card overflow clipping and using an inset
  focus ring; added coarse-pointer hit area and focus-visible style for the remove button.
- Link/accessibility: the single card link now carries the full reading aria-label; warning cue,
  labels, tags and footers expose titles; long header tags ellipsize in narrow Focus tiles.
- Weather High / Low now names the available bound when only one side exists; presenters no longer
  compose legacy source values from tile value+unit strings.
- Restored Panel detailed-summary regression via a legacy `waste_summary` placement with three
  injected service rows; added browser coverage for legacy/status tiles (weather, air quality,
  warnings/footer, fuel), edit-mode non-navigation/remove, and all six new backend admission kinds.
- Moved `isHomeIntegrationCard` below imports in `domain/home/cards.ts`; updated QuietSectionCards
  header comment; fixed picker/legacy expectations.

## Verification evidence

- **Backend:** `go test ./models/... ./repository/... ./internal/...` passed (all packages).
  `go build ./models/settings/... ./internal/api/...` and `go vet ./models/settings/...
  ./internal/api/...` passed. `gofmt` clean on touched files. `go test ./...` is blocked in this
  environment by pre-existing permission denial reading `backend/data/device-providers`.
- **Frontend unit:** targeted Jest 14 suites / 86 tests passed after review fixes; picker tests
  16/16 pass after add-tile picker review follow-up. Full
  `npx jest --runInBand` earlier passed 218 suites / 1614 tests with 6 unrelated pre-existing
  failures under Node 18/date-sensitive modules (including known `File is not defined` in
  `useHomeLayoutFiles`).
- **Frontend static:** `npm run lint` 0 errors (113 pre-existing warnings), `npm run build` pass,
  `npm run type-check:e2e` pass, `npm run build:e2e` pass.
- **Browser (desktop + mobile, picker follow-up):** `home.spec.ts` 26/26 pass including
  keyboard/outside-click/Tab/Escape, live-update search and mobile multi-checkbox integration tests.
- **Browser (desktop):** `DeviceGroupsDialog.spec.ts` 13/13 pass (including mock bootstrap freeze,
  legacy `group_id` shapes, section picker default/prefill/keyboard); `Settings.spec.ts` +
  `GlobalSearchDialog.spec.ts` + `DevicesLens.spec.ts` 44 passed / 1 skipped; `home.spec.ts`
  17/17 pass; `layout.spec.ts` 4/4 pass; `panel.spec.ts` 19/19 pass.
- **Browser (mobile):** `DeviceGroupsDialog.spec.ts` 3/3 pass; prior combined mobile run of
  `DeviceGroupsDialog` + `home` + `Settings` + `DevicesLens` + `GlobalSearchDialog` 31 passed /
  1 skipped.
- **Mock server:** `node -r /tmp/opencode/ws-preload.cjs --test tools/server/routes.test.mjs`
  passed 10/10 (Node 18 lacks global WebSocket without the preload).
- **Not run:** physical tablet soak; full Go `./...` due local data-directory permissions.

## US-05 integration reading tiles verification evidence

- **Backend:** `go test ./internal/integrations/... ./internal/api/... ./models/...` passed;
  `go vet` on the changed capabilities/API and `go build ./internal/integrations/...
  ./internal/api/... ./models/...` passed; `gofmt` clean on touched Go files.
- **Frontend unit (targeted):** 9 Jest suites / 69 tests passed (home cards, quiet, picker,
  weather/air-quality/alerts/fuel presenters, registry, home contracts). Full
  `npm test -- --runInBand`: 218 suites passed, 6 pre-existing environment failures (Node 18 date
  formatting, `File is not defined`, `crypto.randomUUID`), 1622 tests passed.
- **Frontend static:** `npm run lint` 0 errors (113 pre-existing warnings); `npm run build` pass;
  `npm run type-check:e2e` pass; `npm run build:e2e` pass.
- **Browser (desktop + mobile):** `npx playwright test e2e/home.spec.ts` 30/30 passed, including
  compact tile geometry/link click/Focus 1×1, edit non-navigation/remove, picker multi-select,
  legacy summary/alert-footer tiles, mobile @responsive cases, and restored Panel summary rows.
  `npx playwright test e2e/panel.spec.ts --project=desktop` 19/19 passed.
- **Version:** MINOR bump `frontend/package.json` 3.38.0 → 3.39.0 (new user-visible split
  integration reading tiles).
- **Not run:** physical tablet soak; full Go `go test ./...` blocked in this environment by
  pre-existing permission denial reading `backend/data/device-providers`.
