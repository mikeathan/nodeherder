# Plan: Declutter the All devices toolbar and place configuration controls

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-21
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed at commit `adb40097` (planning only; no implementation changes inspected
beyond current files):

- `frontend/src/components/home/DevicesLens.vue` renders `.nh-lens-toolbar` with
  `DeviceFilterBar` (search + four `UiSelect`s + `.nh-filter-count`), then
  `.nh-lens-tools` with Groups, `ESPHomeDeviceActions` and two duplicated layout
  toggles (`.nh-compact-view` and `.nh-view-toggle`, each Cards/Table/Mesh map).
  `layout` is `'cards' | 'table' | 'map'`; the map view hides filters/ESPHome via
  `layout !== 'map'` and renders `ZigbeeMeshMap`.
- `frontend/src/components/home/GroupDashboard.vue` owns `groupsOpen` and mounts
  `DeviceGroupsDialog`, triggered by `DevicesLens`'s `manage-groups` event.
- `frontend/src/components/groups/DeviceGroupsDialog.vue` is a reusable modal
  manager; it loads `useDeviceGroups` on open and `save()` refreshes Home via
  `home/read`, so using it from Settings keeps Home bindings unified.
- `frontend/src/components/zigbee/ZigbeeMeshMap.vue` owns `.nh-zigbee-map` and
  renders its own `<h2>Mesh map</h2>` plus description, Refresh/Load action,
  diagnostics, canvas and node list. Its transport is unchanged (GET on mount,
  explicit refresh).
- `frontend/src/components/device-list/esphome/ESPHomeDeviceActions.vue` renders
  **Add ESPHome device** and **Manage ESPHome** plus existing dialogs.
- `frontend/src/components/hub/settings/sections.ts` owns literal settings ids,
  rail order, icons and lazy content; `Settings.vue` renders a 56rem body and
  reads `?section=`. `icons.ts` holds settings-specific glyphs.
- Existing browser specs directly use `.nh-lens-tools` Groups, `.nh-filter-toggle`,
  comboboxes without opening filters, `/groupdashboard?lens=devices&layout=map`,
  and ESPHome buttons on `/devicedashboard` / devices pages; these entry-point
  assertions need updating, not the underlying behavior.

### Smallest suitable design

**1. Devices lens toolbar and unified filter disclosure (`DevicesLens.vue`/`DeviceFilterBar.vue`)**

- Toolbar row (one implementation for desktop and phone): visible search input,
  a `Filters` disclosure button (`aria-controls="nh-device-filters"`,
  `aria-expanded`, `tune` icon, active filter count badge when >0), result count
  summary (keep a visible `.nh-filter-count`/`.nh-filter-summary` equivalent), and
  a single `UiSegmented` **Cards | Table** view control on the right.
- Move the four `DeviceFilterBar` selects into the collapsible panel. Keep
  `filtersOpen` initialized from `activeFilterCount > 0` so deep links open the
  panel on desktop and mobile. Use the same breakpoint styling rather than two
  duplicate toggle/toolbar blocks; mobile gets clean wrapping and touch targets.
- Add a **Manage groups** action in the expanded filter panel (a labelled button,
  not a special option inside the native Group select, so selecting a filter
  value remains purely a filter change). It emits `manage-groups` as today.
- Replace both layout toggles with `UiSegmented` options `cards` and `table`
  (`aria-label="Device layout"`). Keep URL behavior: cards omits `layout`, table
  writes `layout=table`, reload preserves. Remove `map` from `DeviceLayout`,
  `layoutFromQuery`, `queryFor`, imports and the map branch; update the file
  comment that cards/table are layouts only and card creation lives in Home Rooms
  editing.
- Do not add filter chips or change filter labels/URL keys in this change.
- Keep `DeviceFilterBar` focused on rendering filter controls and emitting model
  updates; keep search/result/disclosure orchestration in `DevicesLens` or a
  small extracted child if that keeps the template/readable functions simpler.
  Follow `clean-code`/Vue rules (no duplicated controls, scoped styles, tokens).

**2. Settings Hub sections (`sections.ts`, `Settings.vue`, new section components)**

Add three lazy Hub sections in this rail order after `device-defaults` and before
`system`: `groups` (**Groups**), `esphome` (**ESPHome devices**),
`zigbee-network` (**Zigbee network**). Add distinct settings glyph entries to
`icons.ts` (for example `settingsGroups: mdiAccountGroupOutline`,
`settingsEsphome: mdiChip`, `settingsZigbeeNetwork: mdiLanConnect`; all three
exports are present in the installed `@mdi/js`, and they must stay distinct from
existing settings glyphs). Keep literal ids and update `sections.test.ts`.

- `GroupsSection.vue`: `<section class="nh-section">` with one `<h2>Groups</h2>`,
  concise copy (one group per device; groups filter All devices and bind Home
  areas) and a **Manage groups** `UiButton` opening the existing
  `DeviceGroupsDialog`. No dialog/API/domain changes.
- `ESPHomeDevicesSection.vue`: section with `<h2>ESPHome devices</h2>`, concise
  copy, and the existing `ESPHomeDeviceActions` component. Update that
  component's header comment from “Devices header” to Settings/host-agnostic.
  Remove its import/render from `DevicesLens`. `DevicePage.vue`'s **Manage
  ESPHome connection** stays as-is.
- `ZigbeeNetworkSection.vue`: section with `<h2>Zigbee network</h2>` and the
  existing map description/Refresh area rendered through `ZigbeeMeshMap`. Have
  `ZigbeeMeshMap` stop rendering its own page-level `<h2>Mesh map</h2>` (the
  section owns the single heading); keep its card heading **Topology**, alert
  states, diagnostics and `aria-label="Zigbee mesh map"`. Keep section/heading
  text or update browser expectations consistently (see verification).
- `Settings.vue`: add an `is-wide` class to `.nh-settings-body` when
  `current.id === 'zigbee-network'` so the map can use more than 56rem on desktop
  (grid `minmax(0, 1fr)` already constrains it); leave normal sections/form width
  unchanged and verify 390 px.

**3. Mesh-map URL compatibility (`frontend/src/router/index.ts`)**

- Add a compatibility redirect for the old layout: when the target is
  `RouteName.GroupDashboard` with `query.layout === 'map'`, redirect to
  `{ name: RouteName.Settings, query: { section: 'zigbee-network' } }` before the
  component renders. Update spec 137/144 references and browser tests to use the
  new path; keep `/devicelist` → table redirect and all other query behavior
  unchanged.

**4. ESPHome and separate card creation**

- Move the `ESPHomeDeviceActions` rendering to the new Settings section as above;
  no composable/dialog/polling changes.
- Make no UI change to Home card creation (`Rooms` → `Edit layout`, `Add cards to
  Home`, area add). Keep that surface out of All devices.

**5. Shared controls and test-fixture support required by the move**

- `UiDialog.vue`: settings section components are lazy (`defineAsyncComponent`), so
  dialogs they host mount at body positions that can precede the shell's
  `UiConfirmHost`. Track open dialog layers in a module stack: later-opened
  dialogs get a higher layer z-index and own Escape/focus trapping; removing a
  layer hands control back to the previous dialog. This makes confirmations over
  Settings-hosted managers visually and keyboard-topmost.
- `UiSegmented.vue`: keep the focus ring visible inside its `overflow: hidden`
  container (inset outline) and enforce touch-sized segments on coarse pointers.
- `UiEmpty.vue`: accept an optional `headingLevel` (default 2) so the Zigbee idle
  empty state is an h3 under the section's single h2; other callers are unchanged.
- Mock fixture (`tools/server/routes.mjs` + `routes.test.mjs`): move notification
  fixture state beside the reset route, restore it on `/api/__test/reset` and
  broadcast the reset `appConfig`; `Settings.spec.ts` resets mock state before each
  test so its notification tests are order-independent. This is test-only support
  for deterministic Settings verification, with dedicated route-test coverage.

### Affected paths

- `frontend/src/components/home/DevicesLens.vue`
- `frontend/src/components/entity/DeviceFilterBar.vue`
- `frontend/src/components/home/GroupDashboard.vue` (unchanged; keeps dialog ownership)
- `frontend/src/components/hub/settings/sections.ts`,
  `frontend/src/components/hub/settings/Settings.vue`,
  new `frontend/src/components/hub/settings/GroupsSection.vue`,
  `ESPHomeDevicesSection.vue`, `ZigbeeNetworkSection.vue`
- `frontend/src/components/zigbee/ZigbeeMeshMap.vue`
- `frontend/src/components/device-list/esphome/ESPHomeDeviceActions.vue`
- `frontend/src/components/ui/icons.ts`
- `frontend/src/components/ui/UiDialog.vue`, `UiSegmented.vue`, `UiEmpty.vue`
- `frontend/src/router/index.ts`
- `frontend/tools/server/routes.mjs`, `frontend/tools/server/routes.test.mjs`
- affected tests: `frontend/src/__tests__/components/hub/settings/sections.test.ts`,
  `frontend/e2e/Settings.spec.ts`, `DeviceGroupsDialog.spec.ts`,
  `DevicesLens.spec.ts`, `ZigbeeMeshMap.spec.ts`, `devices.spec.ts`,
  `home.spec.ts`, `overview.spec.ts`, `layout.spec.ts`
- `frontend/package.json`, `frontend/package-lock.json` (MINOR version)
- `specs/144-devices-toolbar-placement/*`, `specs/README.md`

### Alternatives considered

- Keep the Groups button in the All devices toolbar (spec 141 placement): rejected
  by the new user direction; configuration stays out of browsing and is
  discoverable from Settings plus the filter panel shortcut.
- Put the mesh map in a new top-level nav item or a Zigbee2MQTT integration page:
  rejected because Zigbee2MQTT is built-in hub MQTT rather than an Integrations
  catalog entry, and a nav item expands the primary destination set that spec 072
  consolidated.
- Keep desktop filters inline and only collapse on mobile: rejected because the
  desktop toolbar remains dense and the two breakpoints diverge; recorded as a
  review question if one extra click is considered too costly.
- Keep `Cards`/`Table` as separate `UiButton`s or reuse a bespoke switch: rejected
  in favor of the shared `UiSegmented` control for one consistent, accessible
  segmented presentation.
- Add a generic `+ Add device` menu including Zigbee Permit join: deferred;
  Permit join is a global sidebar control and spec 038 keeps ESPHome onboarding
  explicit. Moving ESPHome add/manage to Settings is the smaller change and
  removes the toolbar controls without changing onboarding semantics.
- Put `Manage groups…` as a sentinel `<option>` in the native Group select:
  rejected because selecting a filter value must remain a value change; use a
  labelled action button in the expanded filter panel.
- Avoid the shared `UiDialog` layer change by importing the new Settings sections
  synchronously: rejected because the settings registry contract is lazy sections
  and confirm-over-manager stacking must be correct for any dialog, not just this
  mount order.
- Tighten the `layout=map` redirect to `lens=devices`: retained; other lenses never
  rendered the map, so they must not be redirected.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec records observed problem, outcomes, exclusions and resolved placement questions; implementation starts only after review | PASS (artifacts) | PENDING (review) |
| NH-02 | Presentation/entry placement only; no device state, command, automation, target or feedback-loop change | N/A (no device semantics) | N/A |
| NH-03 | No network entry points, payloads, secrets or household data changes | N/A | N/A |
| NH-04 | No API/persistence contract change; reuse existing dialog/composables/settings registry; URL compatibility redirect documented | PASS (design) | PENDING (diff check) |
| NH-05 | Traceability table maps every FR/US to planned unit/browser/manual checks; actual commands/results to be recorded after implementation | PASS (plan) | PENDING (execution) |
| NH-06 | Groups save/error/recovery, map request/stale/error, ESPHome polling/draft behavior and Home refresh are untouched; Settings reuse keeps session fencing | PASS (design) | PENDING (verification) |
| FE-01 | `DevicesLens` keeps filter/layout state and `manage-groups`; `GroupDashboard`/Settings own dialog instances; new sections are presentation wrappers around existing composables/components | PASS (design) | PENDING (review) |
| FE-02 | No API/WS handlers or data shapes change; existing contracts reused | N/A | N/A |
| FE-03 | No loading/error/retrying/command behavior changes; map load/refresh and ESPHome polling remain identical | PASS (design) | PENDING (browser checks) |
| FE-04 | Shared `UiSegmented`/`UiButton`/`UiSelect` controls with accessible names, `aria-expanded`, `aria-pressed`, visible focus; mobile/desktop overflow and keyboard checks planned | PASS (design) | PENDING (browser checks) |
| FE-05 | No secrets, `VITE_*`, auth helpers or browser persistence changes | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP schema or backend change. No localStorage/sessionStorage
change. Browser-facing contracts:

- All devices query keys remain `q`, `status`, `group`, `protocol`, `power` and
  `layout=cards|table` (cards omits `layout`).
- Mesh-map compatibility: `/groupdashboard?lens=devices&layout=map` redirects to
  `/settings?section=zigbee-network`; `/devicelist` continues redirecting to
  `lens=devices&layout=table`.
- Settings section ids are literal new ids `groups`, `esphome`, `zigbee-network`;
  unknown/retired ids fall back per existing `resolveSettingsSection` rules.
- Groups data and Home bindings are unchanged; moving the dialog entry does not
  alter group API/proposals or revision fencing. ESPHome API and map API behavior
  are unchanged.

Rollout/rollback: frontend-only change; reverting the UI restores the old toolbar
and `layout=map` handling without data migration. No coordinated backend deploy.
Version bump: **MINOR** — the new Settings sections add a user-visible surface
and `?section=groups|esphome|zigbee-network` URL contract; `frontend/package.json`
and `frontend/package-lock.json` are set to `3.24.0`. Record this decision in the
PR description. (The toolbar relocation itself is a refactor; the additive
Settings surface sets the higher bump.)

## Traceability and verification

Actual local checks (run 2026-12-21 from `frontend/` unless noted; repository
environment Node is v18.19.1 while `.nvmrc` is 24):

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, FR-02, FR-03, NFR-01, NFR-02, AC-01…AC-04 | `DevicesLens.vue`, `DeviceFilterBar.vue`, `UiSegmented.vue` | `DevicesLens.spec.ts` covers absent toolbar Groups/ESPHome/Mesh controls and card-creation controls, single Cards/Table segmented behavior/URL/reload, deep-link auto-open/badge/summary, search-to-URL/results, collapsed summary, long-query 360/390 overflow, keyboard operation; `UiSegmented.vue` has inset focus ring and coarse-pointer touch height; `home.spec.ts`/`overview.spec.ts` pass | PASS — affected suites 88/88 desktop+mobile; `DevicesLens` compact/search/long-query/keyboard cases pass; `home`/`overview` pass |
| FR-04, FR-05, FR-09, NFR-01, AC-05…AC-07, AC-14 | `sections.ts`, `Settings.vue`, `GroupsSection.vue`, `DeviceGroupsDialog.vue`, `DevicesLens.vue`, `GroupDashboard.vue`, `UiDialog.vue` | `sections.test.ts` ids/order/unique icons; `Settings.spec.ts` rail/section headings/nested cards; `layout.spec.ts` overflow/axe; `DeviceGroupsDialog.spec.ts` Settings entry, save→filter refresh, filter-panel shortcut, unified Home binding, mobile overflow, confirm-over-manager Escape/focus-trap; ESPHome confirm path verifies dialog stacking | PASS — `sections.test.ts` 6/6; Settings/Groups/ESPHome browser cases pass; `layout.spec.ts` 6/6 desktop+mobile including new sections |
| FR-04, FR-06, AC-08…AC-10 | `ZigbeeNetworkSection.vue`, `ZigbeeMeshMap.vue`, `Settings.vue`, `sections.ts`, `router/index.ts`, `UiEmpty.vue` | `ZigbeeMeshMap.spec.ts` `/settings?section=zigbee-network` path, heading/empty h3/accessibility/width/mobile overflow; `Settings.spec.ts` section; old `layout=map` redirect tested in `DevicesLens.spec.ts` and tightened to `lens=devices`; `layout.spec.ts` overflow/axe includes the section | PASS — `ZigbeeMeshMap.spec.ts` 14/14 desktop + 3/3 mobile; redirect/wide/heading cases pass; layout sweep passes |
| FR-04, FR-07, AC-11, AC-12 | `ESPHomeDevicesSection.vue`, `ESPHomeDeviceActions.vue`, `DevicesLens.vue` | `devices.spec.ts` entry from `/settings?section=esphome` with unchanged request/behavior assertions; no ESPHome buttons in All devices; device-page connection action unchanged | PASS — ESPHome enrollment/management/polling/diagnostics cases pass desktop+mobile; DevicesLens toolbar assertions pass |
| FR-08, AC-13 | `GroupDashboard.vue`, Home card components (unchanged) | Existing `home.spec.ts` Rooms edit-mode tests plus no-card-creation assertion in `DevicesLens.spec.ts` compact-toolbar test | PASS — `home.spec.ts` 16/16 desktop + smoke/mobile passes; All devices has no `New area`/`Edit layout`/`Add cards to Home` controls |
| FR-09, AC-14, test isolation | `UiDialog.vue`, `tools/server/routes.mjs`, `routes.test.mjs`, `Settings.spec.ts` | `DeviceGroupsDialog.spec.ts` confirm keyboard test; `routes.test.mjs` notification reset/broadcast test; Settings beforeEach reset | PASS — confirm-over-manager Escape/Tab test passes; `node -r /tmp/opencode/ws-preload.cjs --test tools/server/routes.test.mjs` 9/9 (Node 18 lacks global `WebSocket`; CI uses Node 24 per `.nvmrc`) |
| SC-01, NFR-03 | all affected frontend files/tests | Run `npm test -- --runInBand`; `npm run lint`; `npm run build`; `npm run type-check:e2e`; `npm run build:e2e`; server node tests; affected Playwright specs desktop+mobile; `layout.spec.ts`; full desktop and mobile projects | PASS/known local failures — details below |

Recorded command results:

- `npm test -- --runInBand` — 198 suites passed, 6 pre-existing environment/locale
  failures (`File is not defined` ×2, date punctuation ×3, Node 18 `crypto` ×1),
  same baseline recorded in spec 141; `sections.test.ts` 6/6 passes.
- `npm run lint` — 0 errors, 113 pre-existing warnings; `npm run lint -- --quiet`
  passes.
- `npm run build` — PASS (version 3.24.0); `npm run type-check:e2e` — PASS;
  `npm run build:e2e` — PASS.
- `npx playwright test e2e/DevicesLens.spec.ts e2e/DeviceGroupsDialog.spec.ts
  e2e/ZigbeeMeshMap.spec.ts e2e/Settings.spec.ts e2e/devices.spec.ts
  --project=desktop --project=mobile` — PASS 88/88.
- `npx playwright test e2e/home.spec.ts e2e/overview.spec.ts --project=desktop
  --project=mobile` — PASS 26/26.
- `npx playwright test e2e/layout.spec.ts --project=desktop --project=mobile` —
  PASS 6/6 (including new Settings sections in overflow and axe sweeps; timeout
  raised to 120s for those sweeps).
- `npx playwright test --project=desktop` — PASS 313 passed, 10 skipped.
- `npx playwright test --project=mobile` — 126 passed, 1 skipped, 1 timeout in
  unrelated `automations.spec.ts` "automation views keep search, counts and
  controls readable at every width"; rerunning that single test alone passes
  (16.1s), consistent with a near-budget local flake, not a diff failure.
- Server route tests: repository `CI` command requires Node 24's global
  `WebSocket`; local Node v18 cannot run it as-is. With a temporary local
  `ws` preload (`node -r /tmp/opencode/ws-preload.cjs --test
  tools/server/routes.test.mjs`) all 9 tests pass, including the new
  notification reset/broadcast test. Full server test command was not verified
  natively on Node 24 in this environment.

No household devices were commanded; browser tests used the isolated local mock
and Go fixture. Manual browser verification (keyboard, 360/390 px, Settings→Groups
→All devices round trip) is covered by the automated browser cases above.

## Debt, risks, exceptions

- **Habit/entry discovery risk**: users accustomed to the toolbar Groups/ESPHome/
  mesh-map controls lose those buttons. Mitigations: Settings rail labels with
  live summaries where available, filter-panel Manage groups shortcut, old map URL
  redirect; document in release notes/PR.
- **Settings rail growth**: three Hub rows make the rail longer; accepted
  assumption in spec Q5. If review objects, add a Devices settings subgroup as a
  follow-up rather than changing placement.
- **Spec 038 placement conflict**: `specs/038-iot-control-center/spec.md` says
  Add ESPHome device sits in the Devices flow. This spec supersedes only that
  entry placement; dialogs/enrollment behavior stay unchanged and the PR should
  call out the deliberate supersession for maintainer review.
- **Map heading/test coupling**: `ZigbeeMeshMap.spec.ts` expects a heading named
  “Mesh map”; moving heading ownership to the Settings section requires updating
  assertions while keeping the map's section `aria-label` and diagnostics
  semantics. Do not remove the map description/refresh affordances.
- **Wide map layout**: `.nh-settings-body` max-width 56rem can squeeze the canvas;
  the `is-wide` class must not break the Settings rail/mobile layout or introduce
  horizontal overflow; verify both desktop and 390 px.
- **Filter interaction churn**: collapsing desktop filters adds a click for
  filter changes and requires test updates; deep links with active filters keep
  the panel open and the Filters badge/summary preserves state when collapsed.
- No exceptions requested; both constitutions remain proposed. No maintainer
  approval is claimed.

## Completion

Implemented and verified locally on 2026-12-21; independent reviewer findings
were addressed (dialog keyboard stack, filter-summary overflow, segmented focus
ring/touch height, layout sweep section coverage, UiEmpty heading level, redirect
scope, missing regression tests, documentation/version). Maintainer review and
CI remain pending. Version bump is **MINOR** (`3.24.0`) for the new Settings
sections/URL contract. PR opened from branch `feat/devices-toolbar-placement`;
record the PR link in the handoff comment when available.
