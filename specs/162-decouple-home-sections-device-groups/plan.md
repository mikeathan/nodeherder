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

## 5b. Home integration reading tiles (Option 3 mock direction)

- `frontend/src/integrations/types.ts`: add an optional capability-owned
  `IntegrationTilePresentation` (`label`, `value`, optional `unit`/`note`/`tag`/`foot`/`accent`/`tone`)
  to `IntegrationSourcePresentation`. Keep existing fields/rows for Panel mode and legacy cards.
  Home tiles render only this compact view model — no descriptions, origin paragraphs or status
  prose; warning/error/status state is conveyed by the card tone, cue icon, aria label and title.
- `integrations/weather/reference.ts` + `presentation.ts` + backend weather `Sources()`: keep
  `weather` (current conditions) and add `weather_high_low`, `weather_rain`, `weather_uv` sources
  with capability-owned labels/icons/tiles and picker labels. `weather` retains rows for Panel.
- `integrations/air-quality/reference.ts` + `presentation.ts` + backend airquality `Sources()`:
  keep `air_quality` and add `air_quality_pm25`, `air_quality_pm10`, `air_quality_pollen`.
  `air_quality` retains rows for Panel.
- `integrations/waste/presentation.ts`: summary remains readable (tile = next collection) but
  `selectable: false`; each `waste_service` tile becomes individually selectable, labelled with
  the bin name + date (and `Next` tag when applicable). Backend waste `Sources()` already emits
  both summary and services; no new field is needed.
- `integrations/alerts/presentation.ts` and `fuel/presentation.ts`: add compact tiles for their
  existing single source kinds (`Alerts` status tile with severity chip + short title/until foot;
  `Fuel prices` headline price tile). Keep rows/status for Panel and detail views.
- `domain/home/cards.ts`: add `isHomeIntegrationCard`; fallback presentation supplies a compact
  unavailable tile. `domain/home/quiet.ts`: integration footprint becomes 6×1 (Focus card handler
  maps it to 1×1); `quietBlockClasses` shares the same integration classification.
- New `components/home/QuietIntegrationCard.vue`: Quiet Grid card frame (6×1), header label + tag +
  warning cue, icon circle + large value/unit/note, optional one-line foot, whole-card link via
  overlay in read-only mode and non-navigating edit mode with remove button. Mirrors
  QuietReadingCard's tokens/tone/accessibility and coarse-pointer sizing.
- `HomeCardItem.vue` renders QuietIntegrationCard for integration kinds (no longer full-width
  `.is-integration` grid span). `QuietSectionCards.vue` places integration cards as grid items
  (6 columns in sections, 12 for standalone blocks, 1×1 in Focus) using `quietRoleFootprint`;
  `QuietEditSection.vue.columnsFor` gives integrations the same 6-column section span (12 for
  standalone). Panel mode keeps `IntegrationTile.vue` unchanged.
- Add-tile picker needs no structural change: `integrationChoices` already offers every source
  without `selectable: false`, so individual bins/weather/air readings appear as checkboxes and
  multi-select creates independent placements.

## 5. Mocks and tests

- Update `frontend/tools/server/home.mjs` fixture API: allow unbound section icons, ignore
  `group_id`, remove group→Home sync, keep groups independent and bootstrap only device-bearing
  sections.
- Update Go settings/API tests, Jest contracts/domain/composables tests, Playwright
  Home/DeviceGroupsDialog/Settings/DevicesLens/GlobalSearch specs with decoupling regressions
  (group rename/icon does not touch Home; Home edit does not create groups; section icon picker
  and create/edit flow; legacy group_id compatibility; delete copy).
- Integration reading follow-up tests: backend capability source lists (weather 4 kinds, air
  quality 4 kinds, waste summary + services); Jest presenters for compact tile values/tags and
  missing-value states; registry parse for new kinds; picker offers individual bins/readings;
  quiet footprint 6×1; Playwright add/select multiple individual readings, compact Home tile
  geometry and link click, edit/move/remove, Focus 1×1, and Panel rich tile regression.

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
- FE-05: only bounded presentation icon tokens stored; no secrets/persistence changes. Integration
  tiles expose only capability-owned display fields; no provider payload or raw reference values
  are rendered.
- NH-04/NH-06 (integration tiles): new source kinds are additive capability declarations; legacy
  persisted references remain readable through `homeIntegrationCard` fallback/current presenters,
  no migration is required, and API admission accepts only kinds emitted by the owning capability.

## Verification

- Backend: `gofmt`, `go test ./models/settings/... ./internal/api/...`, `go build ./...`.
- Frontend: affected Jest suites (`contracts/home`, `domain/home`, `domain/groups`,
  `composables/home`, `components/hub/settings`), `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, `npm run build:e2e`.
- Playwright: `home.spec.ts`, `DeviceGroupsDialog.spec.ts`, `Settings.spec.ts`,
  `DevicesLens.spec.ts`, `GlobalSearchDialog.spec.ts` (desktop; responsive mobile cases).
