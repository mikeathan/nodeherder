# Plan: Device groups for filtering and reusable room/group views

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Affected paths observed:

- Settings/cache: `backend/models/settings/config.go`, `home.go`, `home_cache.go`,
  `cache.go`; private revisioned `HomeLayout` lives in `AppConfig.HomeLayout`
  and strips from public snapshots. `AppConfigCache` already serialises
  revision-fenced saves through the settings repository transaction.
- APIs: `backend/internal/api/home.go` (`GET/PUT /api/home/layout` with auth,
  CSRF marker, `If-Match` ETag, value validation), router registration in
  `backend/internal/hub.go`.
- Frontend: `frontend/src/types/home`, `contracts/home`, `services/home`,
  `store/modules/home`, `composables/home/useHomeLayout.ts`/`useHomeEditor.ts`,
  `components/home/GroupDashboard.vue`, `AreaCard.vue`, `DevicesLens.vue`,
  `DeviceFilterBar.vue`, `domain/network.ts`.
- Mock server: `frontend/tools/server/home.mjs` and `routes.mjs` mirror the
  device-only Home fixture used by browser tests.

Design:

1. **Canonical group aggregate** (`backend/models/settings/device_groups.go`):
   - `DeviceGroupsLayout{Version 1, Revision, ETag, Groups []DeviceGroupEntry,
     Assignments map[deviceID]groupID}`. One assignment max per device;
     ungrouped devices are omitted.
   - Validation: bounded groups (50), assignments (2,000), trimmed unique
     case-insensitive group names (60 runes, no control chars), bounded IDs,
     assignments reference an existing group. Clone/lock-free ETag like Home.
   - `DeviceGroupsFromHome(layout)` migration: each Home group block becomes a
     group (ID = explicit `block.group_id`, else `block.id`; name = block name);
     devices present in exactly one Home area receive that group; devices in
     multiple areas or no area stay ungrouped. Home cards are untouched.
2. **Home binding** (`home.go`, `home_cache.go`, `api/home.go`):
   - `HomeBlock.GroupID` optional; only group blocks may set it, unique and
     bounded; card blocks reject it.
   - `AppConfigCache.LoadDeviceGroups` derives/validates/ETags from
     `AppConfig.DeviceGroups` or the Home migration fallback.
   - `SaveDeviceGroups` locks the cache, checks ETag, validates the proposal and
     atomically updates bound Home block names/group IDs (or clears a deleted
     binding while keeping cards/name), persisting both in one AppConfig
     candidate. Home save normalises explicit bound names from current groups.
   - `GET/PUT /api/groups` mirrors Home: auth, CSRF marker on PUT, `If-Match`,
     bounded body, `{data, error}` envelope with ETag header, status mapping.
     Newly added device IDs are validated against the device store; existing
     stale assignments may be retained and removed.
3. **Frontend state/services**:
   - `types/groups.ts`, `contracts/groups/index.ts` (strict parser mirrored to
     backend limits), `services/groups/index.ts` (authenticated fetch, error
     mapping, ETag PUT), Vuex `groups` module with generation/read fences like
     Home; registered in store and cleared on logout.
   - `composables/useDeviceGroups.ts` owns load/save busy/error session state
     and accepts group saves; successful saves refresh Home so renamed/deleted
     bindings converge.
   - `domain/groups.ts`: pure proposal helpers (create/rename/delete/reorder,
     assign/move, validation, group lookup for Home blocks, URL filter value).
4. **Devices lens filter** (`domain/network.ts`, `DevicesLens.vue`,
   `DeviceFilterBar.vue`):
   - Add `group: 'all' | 'ungrouped' | groupID` to `DeviceFilters`/URL query
     (`group=`), include in active count/summary/clear, pass assignment lookup
     into `filterDevices`. Group select shows All groups, Ungrouped and named
     groups; status/protocol/power/search compose. Manage-groups button emits
     open event.
5. **Groups management dialog** (`components/groups/DeviceGroupsDialog.vue`):
   - Shared master-detail `UiDialog` (`wide`, `fullscreenMobile`) opened from
     Home header and Devices lens; left rail All devices/groups/Ungrouped with
     counts and up/down controls; inline new/rename fields; detail device search
     with per-device group select; delete confirmation using shared confirm with
     ungrouped count; stale/error reload; aria-live busy/status. Mobile stacks
     rail and list; no drag-only controls.
6. **Home editor integration**:
   - Home "New area" creates a canonical group (with the same stable ID) then
     saves the bound block; rename of a bound area renames the group; delete
     area keeps the group. Validation checks both Home area names and canonical
     group names. Home renders only explicit cards as before; group membership
     never adds/removes Home cards.
   - Existing Home areas bind through `group_id`, falling back to a canonical
     group with the same ID (migration), so existing layouts keep working.
7. **Tests and fixtures**:
   - Backend settings tests for layout validation, migration, ETag conflict,
     save/rename/delete sync with Home, public snapshot stripping.
   - API tests for `/api/groups` auth/CSRF/preconditions/validation/round trip.
   - Frontend unit tests: contract parser, group proposals/validation, group
     filter, Home binding helpers/store; mock server `/api/groups` fixture so
     existing browser specs and new group/Devices/Home browser tests run.

Alternatives rejected:

- Store membership in per-device config only: splits group identity/list from
  membership, makes rename/reorder/delete non-atomic and multiplies saves.
- Derive groups only from Home cards: cannot represent groups without Home
  sections or devices with no Home cards; deleting a Home card would silently
  alter allocation.
- Split Home/Panel and Devices into separate room concepts: duplicates names
  and ensures drift; user selected unified groups.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 140 decisions recorded before edits | PASS | PASS |
| NH-02 | Groups affect presentation/filtering only; no availability, command, automation or state-report semantics change | PASS (plan) | PASS |
| NH-03 | `/api/groups` authenticated, CSRF-marker checked, bounded parse, device IDs validated; private settings stripped from public snapshots; no household data in fixtures/logs | PASS (plan) | PASS |
| NH-04 | Existing settings/cache/repository, API and Vuex boundaries; private aggregate follows HomeLayout pattern; migration/compatibility documented | PASS | PASS |
| NH-05 | Backend unit/API/race tests; frontend Jest + lint + build + affected browser specs | PASS (plan) | PASS |
| NH-06 | Revision-fenced atomic saves; no destructive device/Home deletion; delete preserves Home cards and returns devices to Ungrouped; migration is read-only until save | PASS | PASS |
| BE-01 | Domain validation in settings, transport in API handlers, handler tests use temp repo/fakes | PASS | PASS |
| BE-02 | No device lifetime/event changes | N/A | N/A |
| BE-03 | Cache lock + repository transaction; no new goroutines; race checks on settings/store/api | PASS (plan) | PASS |
| BE-04 | New private settings field with compatibility fallback; settings schema migration/rollback noted | PASS | PASS |
| BE-05 | New protected route documented/validated; no assistant/MCP changes | PASS | PASS |
| FE-01 | Shared Vuex `groups` module + composable; presentation components own interactions | PASS | PASS |
| FE-02 | Strict contracts/types at ingress; mock server parity for browser fixtures | PASS | PASS |
| FE-03 | Mutation failures keep accepted state, show errors/reload; no device commands | PASS | PASS |
| FE-04 | Dialog focus/Escape/backdrop from UiDialog; keyboard controls; responsive desktop/mobile checks; text+icon status retained | PASS (plan) | PASS |
| FE-05 | Auth helpers retained; no secrets/household data in browser storage | PASS | PASS |

## Contracts, data, rollout

- New HTTP contract: `GET /api/groups` returns `{data: DeviceGroupsLayout, error: null}` and
  ETag; `PUT /api/groups` takes same body with `If-Match`, `X-NodeHerder-Request: 1`
  and session, returns accepted layout or `{data: null, error: {code,message}}`.
- Persistence: private `AppConfig.DeviceGroups` JSON field beside `HomeLayout`,
  omitted from public app-config snapshots. Existing records with no field
  derive groups deterministically from the current Home layout; no migration
  write until first group/Home save. Rollback leaves an unknown field ignored
  by older builds and does not alter devices.
- Home wire contract: optional `group_id` on group blocks in `/api/home/layout`
  and exports; omitted for card blocks and legacy records. Existing Home clients
  without the field remain compatible; new Home saves preserve/sync bound names.
- Devices filter: `?group=all|ungrouped|<id>` additive query; absent means all.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-04..06 | `models/settings/device_groups.go`, `home.go`, `home_cache.go`, tests | Validation/migration/ETag/sync/delete tests | PASS — `device_groups_test.go`, `home_cache_test.go`; cache sync/delete/public boundary covered |
| FR-02, AC-01..03, AC-07 | `internal/api/groups.go`, `api/home.go`, `middleware.go`, `hub.go`, API tests | Auth/CSRF/ETag/validation/round-trip tests | PASS — `groups_test.go`, Home bound-group test, CORS `If-Match`/marker admission |
| FR-03, AC-01..03 | `frontend/src/domain/network.ts`, `DevicesLens.vue`, `DeviceFilterBar.vue`, unit/UI tests | Group filter URL composition, clear, empty/error states, browser specs | PASS — network unit filter test + DeviceGroupsDialog browser filter/reload test |
| FR-04, AC-04..08 | `frontend/src/components/groups/DeviceGroupsDialog.vue`, `services/groups`, `store/modules/groups`, `domain/groups`, browser specs | Manage create/rename/reorder/assign/move/delete/reload at desktop+mobile | PASS — DeviceGroupsDialog browser suite desktop 4/4 + mobile 1/1; groups store/domain tests |
| FR-04, AC-08..09 | Home `useHomeEditor`, `GroupDashboard`, contracts/types, mock server | Existing Home specs plus new group binding/new area/rename/delete checks | PASS — Home create/rename/delete unified group test; existing Home/DevicesLens/overview desktop+mobile 47/47 |
| NFR-01/02, SC-01 | affected paths | Backend explicit package tests/vet/build/race; frontend unit/lint/build/e2e | PASS with noted pre-existing frontend locale/`File`/`crypto` unit failures and data-dir `./...` limitation |

## Debt, risks, exceptions

- Risk: a device assignment can outlive a removed device; displayed only when
  the device exists, removed by the next manager edit. Existing assignments are
  accepted on save to avoid blocking unrelated group edits; newly added IDs are
  validated.
- Risk: legacy Home area migration for a device in multiple areas leaves it
  ungrouped; the manager counts/Ungrouped view surfaces it for manual choice.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-20; maintainer review remains pending.

Checks run from `backend/`:

- `go test . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS.
- `go vet` / `go build` with the same explicit package patterns — PASS (no output).
- `go test -race ./models/settings ./internal/api ./internal/mqtt ./internal/services ./store ./repository` — PASS.
- `go test ./...` / `go vet ./...` / `go build ./...` — BLOCKED by unreadable ignored runtime directory `data/device-providers` (existing workspace limitation).

Checks run from `frontend/`:

- New/affected unit suites (`contracts/groups`, `domain/groups`, `store/modules/groups`, `domain/network`, `contracts/home`, `composables/home/*`) — PASS.
- `npm run lint` — PASS (0 errors; pre-existing warnings only after cleanup of new-file warnings).
- `npm run build` — PASS.
- `npm run type-check:e2e` — PASS.
- `npm run test:e2e -- e2e/DeviceGroupsDialog.spec.ts --project=desktop --project=mobile` — PASS 5/5.
- `npx playwright test e2e/DevicesLens.spec.ts e2e/home.spec.ts e2e/overview.spec.ts --project=desktop --project=mobile` — PASS 47/47.
- `npm test -- --runInBand` — 198 suites passed, 6 pre-existing environment-sensitive failures unchanged (locale day punctuation, missing `File`, `crypto.randomUUID`).

No runtime/household data or device configuration were modified. The API contract is documented in `docs/api/openapi.yaml`; panel reuse of groups remains a later slice. Version bumped MINOR `3.20.0` → `3.21.0` in `frontend/package.json`/lockfile for the new additive groups capability.

Independent reviewer process (local automated reviewer, no maintainer approval claimed):
three review rounds inspected the full staged diff, surrounding code and specs/139–140.
Round 1 findings (migration freeze on first Home save, bridge-removed topic authority,
legacy bound rename, derived group-ID collisions, Home editor error surfacing, stale
group URL normalization, test path ownership, mock parity, spec metadata) and round 2
findings (write-over-read store fencing, Clone nil preservation, partial-create retry
name reconciliation, mock card `group_id` rejection) were fixed with regression tests.
Round 3 final assessment: **APPROVED — no confirmed findings**.

Final checks after review fixes: backend explicit package suite, vet, build and affected
race packages passed; frontend lint (0 errors), build, e2e type-check passed; targeted
frontend unit suites passed (full Jest retains only the pre-existing environment-sensitive
failures); DevicesLens/Home/DeviceGroupsDialog browser specs passed 48/48 across desktop
and mobile.
