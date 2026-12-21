# Spec: Declutter the All devices toolbar and place configuration controls

ID: 144 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-21
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

### Problem

The All devices lens (`frontend/src/components/home/DevicesLens.vue`) presents too
many peer controls with mixed purposes. At commit `adb40097` its two-row toolbar
renders:

- search and four filter selects (`status`, `group`, `protocol`, `power`) plus the
  result count;
- a standalone **Groups** configuration button;
- **Add ESPHome device** and **Manage ESPHome** configuration buttons;
- a **Cards / Table / Mesh map** layout switch (duplicated in `.nh-compact-view`
  for phones and `.nh-view-toggle` for wider screens), with the selected layout
  styled as a primary call-to-action.

Filtering, viewing and configuration therefore compete for the same space:

- **Groups** management is an entity-configuration dialog sitting beside the
  Group *filter* it configures; the two labels (`Groups` and `All groups`) also
  collide.
- **Mesh map** is not a device-inventory layout. Selecting it hides the filters
  and ESPHome actions, it ignores the active filter/sort, it is Zigbee2MQTT-only,
  and it is an on-demand topology diagnostic with its own header, refresh action
  and canvas.
- **Add ESPHome device** and **Manage ESPHome** are creation/configuration
  actions on a browsing surface, while Zigbee onboarding lives separately in the
  sidebar as **Permit join**.
- The selected **Cards** layout is styled like an action, and the duplicated
  mobile/desktop layout controls add DOM and layout inconsistency.

Card/tile *creation* is already a Home-editing concern: it lives under Rooms →
**Edit layout** (`New area`, `Add cards to Home`, per-area add). The screenshot's
**Cards** control is the device-list layout switch, not a creation action.

Spec 141 placed the single Groups entry in the All devices toolbar. This spec
supersedes only that entry-placement decision; the dialog and group behavior
remain authoritative under specs 140/141. Spec 137 placed the mesh map behind
`layout=map` in this lens; this spec supersedes that entry placement.

### Goal and outcome

An operator browsing All devices sees only discovery and view controls: search,
one **Filters** disclosure, a result count and a single **Cards | Table**
segmented view switch. Configuration and creation actions have clear homes in
Settings, while the Groups manager keeps a contextual shortcut from the device
filter panel. The mesh map remains available unchanged as a Settings diagnostic,
and old mesh-map links still work. Device creation/management behaviors and the
Home card editor are unchanged.

### Scope

In scope (frontend presentation, routing and entry placement only):

- Reduce the All devices toolbar to search, a Filters disclosure (with active
  filter count/summary and result count), and one Cards | Table segmented control.
- Keep filter state, URL keys (`q`, `status`, `group`, `protocol`, `power`,
  `layout`) and filter semantics unchanged; collapse filter fields behind the
  Filters disclosure on all widths and open them automatically when filters are
  active.
- Remove the standalone Groups, Add ESPHome device, Manage ESPHome and Mesh map
  controls from the All devices toolbar.
- Add Settings › Hub sections: **Groups**, **ESPHome devices** and **Zigbee
  network**, reusing the existing dialogs/map.
- Keep a **Manage groups** action inside the All devices filter panel that opens
  the existing Groups dialog.
- Remove the `map` value from the device-list layout type/query handling and
  redirect old `?lens=devices&layout=map` URLs to Settings › Zigbee network.
- Preserve the existing Home Rooms edit-mode card creation flows unchanged.
- Fix shared-control issues exposed by the move: dialog stacking and keyboard ownership for
  confirms over Settings-hosted managers, segmented-control focus/touch presentation, and
  the empty-state heading level inside the Zigbee network section.
- Reset notification fixture state in the mock test server so Settings browser tests can
  reset state between cases deterministically.
- Update unit/browser regression coverage and documentation for the moved entries.

### Exclusions

- Backend, HTTP, WebSocket, MQTT or MCP changes; API payloads, auth, persistence
  or storage keys; versioned contracts.
- Changing filter semantics, sorting, device truth, Home layout/group binding
  behavior or the Groups dialog's create/assign/rename/reorder/delete behavior.
- Changing ESPHome enrollment, polling, editing, removal, encryption-key or
  diagnostics behavior; only the entry buttons move.
- Changing mesh-map data flow, request/refresh/error behavior, zoom/pan/centre,
  focus/trace, layout or accessibility semantics from specs 137/142/143.
- A new top-level navigation item, route or `/panel` behavior.
- A generic Add device menu, moving Zigbee **Permit join** out of the sidebar, or
  changing the sidebar.
- Changing device card/table presentation, Home card creation UI or renaming
  `Edit layout`.
- Adding new filter capabilities (for example removable filter chips) beyond the
  disclosure, count badge and result summary.

## Scenarios and acceptance

### US-01 — One focused device toolbar (priority P1)

Independent verification: `frontend/e2e/DevicesLens.spec.ts`,
`frontend/e2e/home.spec.ts`, `frontend/e2e/overview.spec.ts`, plus unit coverage
where a pure helper changes.

- AC-01: Given All devices at a desktop or phone viewport, when the lens renders,
  then the toolbar contains search, a labelled Filters disclosure, the result
  count and one Cards | Table view control; no Groups, Add ESPHome device, Manage
  ESPHome or Mesh map button is present.
- AC-02: Given no active filters, when All devices opens, then the filter fields
  are collapsed; when a deep link has an active filter (`status`, `group`,
  `protocol`, `power` or `q`), then the disclosure opens with those values
  selected. Activating a filter updates the URL and results; the Filters control
  shows the active count and summary while collapsed.
- AC-03: Given either layout, when the operator chooses Cards or Table, then the
  URL records `layout=table` or omits it for cards, reload preserves the layout,
  the segmented control exposes the selected state (`aria-pressed`), and the same
  filtered/sorted devices render. The single responsive control has no duplicate
  phone/desktop implementation.
- AC-04: Given a 390 px (and 360 px card) viewport, keyboard-only use, or desktop,
  when the toolbar renders and is operated, then labels are accessible, focus is
  visible, there is no horizontal page overflow, and no controls overlap.

### US-02 — Groups management lives in Settings with a filter-panel shortcut (priority P1)

Independent verification: `frontend/e2e/DeviceGroupsDialog.spec.ts`,
`frontend/e2e/Settings.spec.ts`,
`frontend/src/__tests__/components/hub/settings/sections.test.ts`.

- AC-05: Given Settings (`/settings?section=groups`), when the user opens **Groups**
  under Hub, then the section has one level-two heading, a Manage groups action
  and explanatory copy; activating it opens the existing Groups dialog with
  create/assign/rename/reorder/delete behavior unchanged.
- AC-06: Given All devices with the filter disclosure open, when the user
  activates **Manage groups**, then the same dialog opens and saves; closing it
  refreshes the Group filter options and device assignments, and Home area
  bindings remain unified with canonical groups (rename/delete behavior
  unchanged).
- AC-07: Given a 390 px viewport, when Groups is opened from Settings or the
  filter panel, then the dialog fits without horizontal overflow.

### US-03 — Zigbee mesh map lives in Settings as a diagnostic (priority P1)

Independent verification: `frontend/e2e/ZigbeeMeshMap.spec.ts`,
`frontend/e2e/Settings.spec.ts`, `frontend/e2e/DevicesLens.spec.ts`.

- AC-08: Given Settings (`/settings?section=zigbee-network`), when the user opens
  **Zigbee network** under Hub, then the section renders the existing mesh map
  with one level-two section heading, its description and Refresh/Load action,
  empty/loading/error/stale states, topology, diagnostics, zoom/pan/centre and
  focus behavior unchanged. On desktop the map has usable width beyond the
  standard form width; at 390 px there is no horizontal overflow or serious axe
  violation.
- AC-09: Given the old URL
  `/groupdashboard?lens=devices&layout=map`, when it is opened or reloaded, then
  it redirects to `/settings?section=zigbee-network` and renders the map.
  All devices no longer offers Mesh map nor renders the map component.
- AC-10: Given the map is opened in Settings, then loading its state is still a
  read of the hub's in-memory state; a fresh Zigbee2MQTT map request remains an
  explicit action. No map request behavior changes.

### US-04 — ESPHome add/manage entry moves to Settings (priority P2)

Independent verification: `frontend/e2e/devices.spec.ts`,
`frontend/e2e/Settings.spec.ts`.

- AC-11: Given Settings (`/settings?section=esphome`), when the user opens
  **ESPHome devices** under Hub, then Add ESPHome device and Manage ESPHome are
  available and open the existing dialogs. All devices no longer renders either
  button; the device page's **Manage ESPHome connection** action still opens the
  manage dialog.
- AC-12: Given enrollment, management, error, polling, draft and removal
  scenarios in the existing ESPHome tests, when the entry is opened from Settings,
  then the same API requests, feedback and behavior occur with no dialog/composable
  changes.

### US-05 — Card creation stays in the Home editor (priority P2)

Independent verification: `frontend/e2e/home.spec.ts`,
`frontend/e2e/DevicesLens.spec.ts`.

- AC-13: Given Rooms edit mode, then New area, Edit layout, Add cards to Home and
  per-area add remain unchanged. Given All devices, then there is no card-creation
  action; the Cards control only switches between card and table layouts.

### US-06 — Stacked dialogs keep keyboard ownership (priority P1)

Independent verification: `frontend/e2e/DeviceGroupsDialog.spec.ts` and
`frontend/e2e/devices.spec.ts`.

- AC-14: Given a confirmation dialog opens over a Settings-hosted manager dialog, when
  the operator presses Escape or Tab, then the confirmation receives those keys (Tab
  stays inside the confirmation, Escape closes only the confirmation) and the manager
  remains open underneath.

## Requirements and success

- FR-01: The All devices toolbar MUST contain only search, one Filters
  disclosure, result count and one Cards | Table layout switch; it MUST NOT
  contain Groups, ESPHome or Mesh map controls; acceptance: AC-01, AC-03,
  AC-11, AC-13.
- FR-02: The filter fields MUST be behind the disclosure on all widths, open when
  active filters exist on load, preserve URL-backed filter values and update
  results/counts as before; acceptance: AC-02, AC-04.
- FR-03: The layout switch MUST be one shared segmented control backed by
  `layout=cards|table` only; the `map` layout MUST be removed from the device lens
  and old `layout=map` links MUST redirect to the Zigbee network Settings
  section; acceptance: AC-03, AC-09.
- FR-04: Settings MUST offer Hub sections with stable ids `groups`, `esphome` and
  `zigbee-network`, titled **Groups**, **ESPHome devices** and **Zigbee network**,
  each with a distinct settings glyph and one level-two section heading;
  acceptance: AC-05, AC-08, AC-11.
- FR-05: The Groups manager MUST remain the existing shared dialog, reachable from
  Settings › Groups and from a **Manage groups** action in the All devices filter
  panel; group saves MUST continue to refresh Home bindings; acceptance: AC-05,
  AC-06.
- FR-06: The mesh map MUST render inside Settings › Zigbee network without
  behavior or accessibility regressions, with usable desktop width and no phone
  overflow; acceptance: AC-08, AC-10.
- FR-07: ESPHome add/manage entry points MUST move to Settings › ESPHome devices
  using the existing buttons/dialogs with unchanged behavior; acceptance: AC-11,
  AC-12.
- FR-08: The Home card editor's creation flows MUST remain unchanged and outside
  the device inventory; acceptance: AC-13.
- FR-09: Later-opened dialogs MUST stack above earlier dialogs and own Escape/focus
  trapping while open; acceptance: AC-14. In the new zigbee-network section, the
  idle empty-state heading MUST be subordinate (level three) to the single
  level-two section heading; acceptance: AC-08.
- NFR-01: Changed controls MUST expose accessible names/roles/states
  (`aria-expanded`, `aria-pressed`), keyboard operation and visible focus; status
  and active filters MUST not rely on color alone; acceptance: AC-04, AC-07,
  AC-08.
- NFR-02: No changed screen may horizontally overflow at 360/390 px or desktop,
  including with a long search query; the mobile and desktop toolbar share one
  implementation; acceptance: AC-04, AC-07, AC-08.
- NFR-03: No new dependency and no API/WS/persistence contract change; acceptance:
  AC-10, AC-12; verified by diff/build.
- SC-01: Affected browser suites pass on desktop and mobile, the settings
  section registry unit test passes, and lint/build/type-check pass with results
  recorded in the plan.

## Entities and external interfaces

No backend entities, API/WS/MQTT/MCP schemas or persistence change. Current
consumers of the moved UI:

- `frontend/src/components/home/DevicesLens.vue` owns the All devices toolbar,
  URL query sync, filter state and layout selection. It stops rendering
  `ESPHomeDeviceActions` and `ZigbeeMeshMap`; it keeps emitting `manage-groups`
  to `GroupDashboard.vue`, which still owns the shared `DeviceGroupsDialog`.
- `frontend/src/components/home/GroupDashboard.vue` keeps the Groups dialog for
  the filter-panel shortcut; Home card creation stays in the Rooms lens editor.
- `frontend/src/components/device-list/esphome/ESPHomeDeviceActions.vue` moves
  from the device toolbar into the new Settings section; its dialogs/composables
  remain unchanged.
- `frontend/src/components/zigbee/ZigbeeMeshMap.vue` is hosted by the new
  Settings section. Its data/transport and interactions are unchanged; only the
  page-level heading ownership moves to the Settings section.
- Shared presentation/test support changed only where required by this move:
  `UiDialog.vue` tracks open layers so the latest dialog owns stacking, Escape and
  focus trapping; `UiSegmented.vue` keeps its focus ring visible inside the
  clipped container and uses touch height on coarse pointers; `UiEmpty.vue`
  accepts a subordinate heading level; the mock server reset clears notification
  fixture state and broadcasts it for deterministic Settings tests.
- `frontend/src/components/hub/settings/sections.ts` and `Settings.vue` own the
  rail entries, lazy section components and wide layout for `zigbee-network`.
- Browser URL contracts: existing filter keys and `layout=cards|table` are
  preserved; `layout=map` becomes a compatibility redirect to
  `/settings?section=zigbee-network`; new Settings query values are `groups`,
  `esphome`, `zigbee-network`. No alias is added for retired settings ids.

## Questions and assumptions

- Q1 — What did the screenshot's **Cards** control mean? Resolved: the device
  layout switch, not creation. Card/tile creation remains in Home Rooms edit mode
  and is out of scope.
- Q2 — Where should the mesh map live? Resolved: Settings › Hub › Zigbee network.
  Zigbee2MQTT is a built-in hub topic rather than an Integrations catalog entry,
  so Settings is the coherent home; old `layout=map` links redirect there.
- Q3 — Where should Groups management live? Resolved: Settings › Hub › Groups as
  the canonical manager, plus a **Manage groups** shortcut in the All devices
  filter panel. This supersedes only spec 141's entry placement.
- Q4 — Where should ESPHome add/manage live? Resolved: Settings › Hub › ESPHome
  devices, reusing the existing `ESPHomeDeviceActions` component. Assumption to
  validate in review: no generic **Add device** menu is required in this change;
  Zigbee **Permit join** stays in the sidebar. If review wants a generic add
  menu, that is a separate scope change.
- Q5 — Should desktop filters also collapse? Resolved: yes, use one Filters
  disclosure for desktop and mobile so control count and behavior stay
  consistent; active filters auto-open it and the count badge/summary keeps state
  visible when collapsed. Assumption to validate in review: users accept one
  extra click to change filters on desktop.
- Assumption: adding three Hub rows to the Settings rail is acceptable without a
  new settings group/category; if the rail becomes too long during review, group
  them under a future Devices category rather than reopening this spec's
  placement.
