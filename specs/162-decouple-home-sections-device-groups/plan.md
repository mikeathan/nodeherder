# Plan: Decouple Home sections from Device groups

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md)

## 1. Backend model and persistence

- `models/settings/home.go`: document HomeBlock as an independent presentation section (own
  name/icon/cards). Validation drops the group-binding uniqueness and icon-requires-binding rules;
  section icons are accepted on any group block, still bounded by `validGroupIcon`; card blocks
  reject names/icons/group fields (including empty/null `group_id` presence). Legacy `GroupID`
  remains only as compatibility storage decoded for migration and cleared whenever Home loads or
  saves; it never binds a Device group.
- Legacy persisted JSON containing `group_id` keeps name/icon unchanged and is saved without the
  field; fixture/cache tests cover decode, card-block rejection and stripped persistence.
- `models/settings/device_groups.go`: remove `homeBlockGroupBinding`/`syncHomeGroups`;
  `DeviceGroupsFromHome` becomes a one-time bootstrap from Home sections that contain device
  references using the block ID, skipping empty/integration-only sections. Bootstrap copies only
  the original 12 Device-group icon tokens and omits Home-only section tokens.
- `models/settings/home_cache.go`: `commitHomeLocked` no longer looks up/normalizes Device groups
  and reads Device groups only when materializing the not-yet-saved bootstrap once before the first
  Home edit, so corrupt/unsupported saved groups cannot block Home saves. `commitDeviceGroupsLocked`
  writes only the groups aggregate and never loads or writes Home.
- `models/settings/cache.go`: legacy `RenameDashboardGroup` renames the matching Home section
  directly; no hidden canonical-group rename branch.

- Compatibility note: legacy `group_id` payloads remain accepted and are stripped. Older binaries
  would reject a new unbound section icon because their validator required a binding, so rollback
  requires restoring a backup/upgrading forward.

## 2. Frontend contracts and domain

- `types/home/index.ts`: remove `group_id`; document `icon` as the section's own icon token.
- `contracts/home/index.ts`: parse legacy group `group_id` as ignored compatibility input; allow
  icons on any group block; keep card/icon/name validation and duplicate section-name checks.
- `domain/groups.ts`: remove Home↔group binding helpers; add `SECTION_ICON_OPTIONS` (original 12
  plus `services`, `climate`, `weather`, `alerts`), `SectionIconName`, `DEFAULT_SECTION_ICON`,
  `sectionIconName`; keep group options/normalizer on the original 12.
- `components/ui/icons.ts`: add MDI paths for the 4 new section tokens and export
  `sectionIconPath`; keep `groupIconPath` on the 12 group tokens.
- `domain/home/layout.ts`: `addHomeGroupArea`/`nameHomeArea` stop writing `group_id`; section
  naming supports optional icon update; error copy says section.
- `domain/home/compatibility.ts`: legacy import preserves section icon and drops group binding.

## 3. Frontend Home UI

- `useHomeEditor`: drop the DeviceGroups dependency; create/edit/delete sections only through Home
  layout saves; save accepts name + icon.
- `AreaNameDialog.vue` (section dialog): title **New section / Edit section**, field **Section
  name**, section icon picker with accessible names/pressed state, help copy, buttons **Create
  section / Save changes**, emits name + icon.
- `GroupDashboard.vue`: subtitle sections/tiles; **New section**; hint/empty copy; Edit section
  event; delete copy; no `useDeviceGroups` dependency. `QuietEditSection.vue`: display section icon
  mark in edit header, Edit section label; keep card tools unchanged. `QuietSections.vue` /
  `QuietFocusPanel.vue`: Section focus / Edit section copy unchanged layout. `AddTilesDialog` prop
  copy section naming.
- `GroupDashboard` opens `DeviceGroupsDialog` only from Devices lens.

## 4. Frontend Device group UI

- `DeviceGroupsDialog.vue`: title/rail **Device groups**, help/footer/delete copy, placeholder
  wording; icon picker stays 12 group tokens and does not sync Home.
- `GroupsSection.vue` + `sections.ts`: Settings tab/section **Device groups**, copy plus Home pointer,
  button **Manage device groups**.
- `DeviceFilterBar.vue` / `DevicesLens` and add-tiles/move-card labels use **Device group** and
  **Manage device groups**.
- `useDeviceGroups.save`: remove Home refresh side effect; groups save updates only groups state.

## 5a. Home add-tile picker

- `domain/home/picker.ts`: rename the special integration source label to **Integrations** and
  update the integrations empty copy; keep choice identity/source keys unchanged.
- New `components/ui/UiSearchSelect.vue` (`types/select.type.ts` `SearchSelectOption`): searchable
  single-select combobox with inline listbox, source icons, filtering/no-match status, keyboard
  navigation, outside-click/focusout close, focus-visible styling and `data-popup-open` Escape
  handoff from `UiDialog` so Escape closes the list before the dialog.
- `components/home/AddTilesDialog.vue`: use the searchable source combobox; convert integration
  choice cards from radio to square checkboxes and allow multiple selections/cards in one add.

## 5. Mocks and tests

- Update `frontend/tools/server/home.mjs` fixture API: allow unbound section icons, ignore
  `group_id`, remove group→Home sync, keep groups independent and bootstrap only device-bearing
  sections.
- Update Go settings/API tests, Jest contracts/domain/composables tests, Playwright
  Home/DeviceGroupsDialog/Settings/DevicesLens/GlobalSearch specs with decoupling regressions
  (group rename/icon does not touch Home; Home edit does not create groups; section icon picker
  and create/edit flow; legacy group_id compatibility; delete copy).

## Constitutional checks

- BE-01: cache/domain rules stay in models/settings; API handlers validate/adapt only.
- BE-04: legacy stored Home JSON with `group_id` fixture verified; Device groups independence and
  bootstrap behavior tested.
- FE-01: editor saves through `useHomeLayout`; groups through existing `useDeviceGroups`; no new
  state module.
- FE-02: Home/group contracts updated on both backend and frontend plus mock server; legacy
  `group_id` and icon bounds verified.
- FE-03: existing revision/ETag failure behavior preserved; group save no longer triggers Home
  refetch.
- FE-04: dialog/picker keyboard/accessible names/pressed states; destructive confirms explain
  scope; desktop/mobile layout retained (no new layout dimensions).
- FE-05: only bounded presentation icon tokens stored; no secrets/persistence changes.

## Verification

- Backend: `gofmt`, `go test ./models/settings/... ./internal/api/...`, `go build ./...`.
- Frontend: affected Jest suites (`contracts/home`, `domain/home`, `domain/groups`,
  `composables/home`, `components/hub/settings`), `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, `npm run build:e2e`.
- Playwright: `home.spec.ts`, `DeviceGroupsDialog.spec.ts`, `Settings.spec.ts`,
  `DevicesLens.spec.ts`, `GlobalSearchDialog.spec.ts` (desktop; responsive mobile cases).
