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

## Verification evidence

- **Backend:** `go test ./models/... ./repository/... ./internal/...` passed (all packages).
  `go build ./models/settings/... ./internal/api/...` and `go vet ./models/settings/...
  ./internal/api/...` passed. `gofmt` clean on touched files. `go test ./...` is blocked in this
  environment by pre-existing permission denial reading `backend/data/device-providers`.
- **Frontend unit:** targeted Jest 14 suites / 86 tests passed after review fixes; picker tests
  15/15 pass after add-tile picker follow-up. Full
  `npx jest --runInBand` earlier passed 218 suites / 1614 tests with 6 unrelated pre-existing
  failures under Node 18/date-sensitive modules (including known `File is not defined` in
  `useHomeLayoutFiles`).
- **Frontend static:** `npm run lint` 0 errors (113 pre-existing warnings), `npm run build` pass,
  `npm run type-check:e2e` pass, `npm run build:e2e` pass.
- **Browser (desktop + mobile, picker follow-up):** `home.spec.ts` 25/25 pass including the new
  searchable source dropdown/live-report/escape and multi-checkbox integration-card tests.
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
