# Plan: Home surface consolidation

Spec: [spec.md](spec.md) | Status: Implemented (reviewed) | Author: engineering | Updated: 2026-12-02
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A

## Context and design

### Current behavior (observed 2026-12-02)

| Surface | Route | Ownership | Evidence |
| --- | --- | --- | --- |
| Overview | `/overview` | `overviewIssues` ranking, verdict, health, activity | `components/overview/OverviewPage.vue`, `domain/overview.ts` |
| Home | `/groupdashboard` | `useHomeLayout` blocks, areas, tiles, edit mode; computes the same issues for a status strip | `GroupDashboard.vue:97–114`, `useHomeLayout` |
| Devices | `/devicedashboard` | `DeviceCard` cards, filters | `DeviceDashboard.vue` |
| Device list | `/devicelist` | table, sort, URL filters (`status`, `q`) | `DeviceList.vue` |
| Panel | `/panel` | renders `home.layout` as rooms, dial, essentials, night, status | `PanelMode.vue`, `domain/home/panel.ts` |
| Nav | — | Overview, Home, Devices + footer Panel | `shell/navigation.ts:22–24`, `NavSidebar.vue` |
| Start view | storage | nine route names incl. both device layouts | `domain/default-view.ts:4–7` |

The duplication is structural, not cosmetic: Home already derives the issue list, both device
pages consume `filterDevices`, and Panel already consumes the Home layout.

### Selected direction: A, delivered in phases

The selection mocks were reviewed and removed after the decision. The product owner selected
**A · One Home, three lenses** on 2026-12-02; the decision and consequences are recorded in
[ADR-006](adr-006-home-surface-consolidation.md). It is delivered in three phases so the two worst
duplicates disappear first: attention + merged device views, then the lens bar, then Panel mode
entry/exit and defaults. C remains a recorded alternative, not the default, because it adds a
navigation layer and room routes.

Implemented 2026-12-02. Three small deviations from the first draft, recorded here:
`/groupdashboard` remains the canonical Home path with `/home` as an alias (existing bookmarks,
tests and route identity keep working); start views include `attention` and `devices-table` as
well as home, devices and panel; Panel mode exit returns to the exact Home lens that opened it
through a validated `returnTo` query.

### A — target design

**One landing**
- Canonical route: `/groupdashboard` (kept so existing bookmarks and the deferred-shell route
  identity stay stable) with `/home` as an alias; `/` still resolves through the start-view
  preference.
- `?lens=rooms|devices|attention` selects the view; `rooms` is the default and is omitted from the
  URL. Invalid values fall back to `rooms`.
- `?layout=cards|table` applies only to `devices`; `status`, `q`, `protocol`, `power` are preserved.
- One `<h1>`; no duplicate status banner above the lenses.

**Attention entry**
- The Needs a look tab carries the issue count; opening it shows the verdict and breakdown once.
- No pulse/banner is shown on Rooms or Devices; it duplicated the tab and cost vertical space.
- Clear state: the attention lens itself shows one all-clear sentence with snapshot time.

**Rooms lens**
- Current Home content (`GroupDashboard`, `useHomeLayout`, tiles, edit mode) unchanged in
  behaviour, including drag/drop, import/export, add/move dialogs.
- Edit mode is only available in this lens. Devices/attention hide “Edit layout”.

**Devices lens**
- One view around `filterDevices`/`sortDevices`; cards and table are layouts, not routes.
- Reuse `DeviceCard`, `DeviceFilters`, `DeviceFilters` URL sync, `DeviceActions` and ESPHome
  actions. The existing table's sortable headers are kept for the table layout.
- Old routes redirect here with filters mapped.

**Attention lens**
- Reuse the existing Overview content: verdict, ≤3 ranked actions, show-more, health line,
  activity. No new ranking logic.
- Notifications and old `/overview` deep links land here.

**Panel mode**
- Keep `/panel` (`meta.layout: 'panel'`) as the canonical wall route; no second alias is added.
- Entry points: the Home header (available in every lens) carries a validated `returnTo`; Panel is
  removed from the sidebar footer and the default-view naming. The existing device search stays in
  the devices lens; no new global command palette is introduced by this change.
- Exit returns to the originating URL when it is an internal Home/device URL, else Home.
- Night schedule, essentials, ambient light, room paging and status page are untouched.

**Navigation**
- Primary items: Home, Automations, Integrations, Assistant, Settings.
- `Home` includes `DevicePage` so the nav stays highlighted on device detail.
- Devices is reachable from the Home lens; global search (if kept) opens the devices lens with the
  query, so there is still one-click device lookup. A new command palette is optional and not
  required by this spec.

**Start view**
- Allowed values: `home` (Rooms), `devices` (cards), `devices-table` (table), `attention`,
  `panel` (Panel mode).
- Migration: `GroupDashboard→home`, `Devices→devices`, `DeviceList→devices-table`,
  `Overview→attention`, `Panel→present`; other legacy values (`viewer`, `assistant`,
  `consoleviewer`, `settings`) resolve to `home` because the start-view set is now limited to the
  consolidated surfaces. Invalid/blocked storage still falls back to `home`.

### Routing map

| Old | New | Query / behaviour |
| --- | --- | --- |
| `/overview` | `/groupdashboard?lens=attention` | Replace; no second render of the verdict. |
| `/devicedashboard` | `/groupdashboard?lens=devices` | Cards layout. |
| `/devicelist?status=offline` | `/groupdashboard?lens=devices&layout=table&status=offline` | Preserve `q`, `protocol`, `power`. |
| `/panel` | `/panel` | Same component; label “Panel mode”; exit returns to the originating Home lens when supplied. |
| `/groupdashboard` | unchanged (alias `/home`) | Canonical Home path; lenses in the query. |
| `/devicepage/:id` | unchanged | Back returns to the originating lens via router history. |

### Alternatives considered

- **B · Pulse rail:** lowest risk; keeps Home and Devices as separate pages, removes Overview,
  merges cards/table. Rejected as the end state because the rail permanently costs room width and
  duplicates the Home status line; kept as phase 1.
- **C · Room-first:** strongest spatial model for many rooms, but adds `/rooms/:id`, a room model
  and an extra click to every tile; also the largest test and deep-link surface. Rejected for this
  branch.
- **Keep the 070 boundary (Home controls / Overview judges):** coherent but still requires the
  user to learn two status surfaces and two device layouts; this is the problem the branch is
  testing.

### Ownership and data flow

- `HomePage` owns the lens query and composes lenses; it does not own device data.
- `HomePulse` derives from `overviewIssues`/`summarizeNetwork` (pure, existing).
- `DevicesLens` reuses `filterDevices`/`sortDevices`; no new store state.
- `PanelMode` keeps its own composables; only entry/exit and route naming change.
- Lens and layout are presentation state in the URL, not Vuex, so reload/deep link works and no
  competing truth is created (FE-01).

### Accessibility and mobile

- Lens tabs: `role="tablist"`, `aria-selected`, `aria-controls`; Tab reaches each, arrows are
  progressive enhancement; focus stays on the selected tab after activation.
- Pulse: `role="status"` for count changes; the action is a button that moves focus to the
  attention heading.
- Mobile: lens bar scrolls horizontally with `overflow-x:auto`; no page-level horizontal scroll at
  320/360/390; Panel mode keeps ≥44 px controls and its existing wall targets.
- Reduced motion: no animated lens/panel transition; the panel's existing rules stay.

## Constitution Check

Planning only. No execution evidence claimed; browser performance checks are pending.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 072 with ACs, scope/exclusions, Q-01 blocking | PASS (questions recorded) | PASS after direction chosen |
| NH-02 | No change to `deviceStatus`, `canControl`, command sending, pending/confirmed semantics; only presentation and routes | PASS | PASS (entity/command suites) |
| NH-03 | No new endpoints, secrets or cross-origin calls; URL/query and existing storage only; no household data added | PASS | PASS |
| NH-04 | Established router/store/component boundaries; no new dependency; query contract documented with redirects | PASS | PASS (route tests) |
| NH-05 | Unit + Playwright suites extended for lenses/redirects; exact commands recorded | PASS (plan) | Pending actual runs |
| NH-06 | Redirects and storage migration are reversible; `/panel` and device URLs retained; no destructive data path | PASS | PASS (migration tests) |
| FE-01 | Lens state in the URL, device truth stays in Vuex; attention reuses domain functions | PASS | PASS |
| FE-02 | No API/WS handler changes; query values validated against an allow-list before use | PASS | PASS |
| FE-03 | Loading/empty/offline states inherited from existing pages; no new requests on lens switch | PASS | PASS |
| FE-04 | Tab semantics, focus, 44 px targets, 320/360/390/768/1280 checks, reduced motion | PASS (design) | Pending keyboard/viewport runs |
| FE-05 | Presentation-only storage; existing keys unchanged; no secrets | PASS | PASS |
| BE-01/05 | Backend untouched | N/A | N/A |

## Contracts, data, rollout

- **Routes/query:** additive `lens`/`layout`; old paths redirect. No backend or WS/MQTT/MCP change.
- **Storage:** `nodeherder_default_view` gains a migration map; `nodeherder_panel_room`,
  `nodeherder_panel_night` and essentials keys are unchanged. No household data added.
- **Rollout:** phase 1: remove Overview + merge device views; phase 2: lens tabs and Home ownership;
  phase 3: Panel mode entry/exit + defaults + docs. Each phase can ship alone.
- **Rollback:** revert the route/component commit; old routes return. Stored start values remain
  readable because unknown values fall back to Home.
- **Compatibility:** `/panel` bookmarks and `/devicelist` filters remain valid through redirects;
  external links to `/overview` resolve to the attention lens.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01–04 | `GroupDashboard.vue`, `HomeAttention.vue`, router | `home.spec.ts` “Home lenses keep one page…”; `overview.spec.ts` redirect case; desktop + mobile | PASS |
| FR-02/AC-05–08 | `DevicesLens.vue`, `domain/network`, router redirects | `home.spec.ts` cards/table + reload; `devices.spec.ts` list/ESPHome; `DeviceDashboard.spec.ts` geometry/commands | PASS |
| FR-03/AC-09–12 | `HomeAttention.vue`, `domain/overview` | `overview.spec.ts` (activity, focus, health link, redirect); tab badge | PASS |
| FR-04/AC-13–16 | `PanelMode.vue`, `GroupDashboard.vue`, nav | `panel.spec.ts` (rooms, status, night, defaults) + new return-to-lens case; desktop + mobile | PASS |
| FR-05/AC-17–20 | shell/lens CSS, tabs, `DevicesLens` | `layout.spec.ts` overflow; `DevicesLens.spec.ts` mobile collapse/expand and filtered deep link | PASS |
| FR-06/AC-21–22 | `domain/default-view`, `useDefaultView` | `default-view.test.ts` (13), `useDefaultView.test.ts` (4), panel default-view cases | PASS |
| NFR-01/02 | lenses/composables | `npm run build`; manual Playwright request check: 0 `/api` requests across Rooms→Devices→Table→Attention→Rooms | PASS |
| SC-01 | affected suites | Jest 170/1128 (after spec 074); Playwright affected desktop + mobile suites green; lint/build/type-check | PASS |

Mock evidence was reviewed before implementation and removed afterwards. The shipped result was
exercised in the browser suites recorded below. Jest totals were 172/1133 for this change; the
later spec 074 removed two connection suites (current totals are 170/1128).

Commands actually run (2026-12-02, `frontend/`):

- `npm test -- --runInBand` → 172 suites / 1133 tests passed.
- `npm run build` → passed (Vue TS build + Vite).
- `npm run type-check:e2e` → passed.
- `npm run lint` → 0 errors, 110 warnings (all pre-existing).
- Playwright desktop: `overview`, `layout`, `panel`, `home`, `devices`, `DeviceDashboard` → 52 passed.
- Playwright mobile: `overview`, `layout`, `panel`, `home` → 37 passed.
- Lens-switch network check: 0 `/api` requests across Rooms → Devices → Table → Attention → Rooms.

Unrun: no real-device checks (not applicable); no Lighthouse budget run (presentation-only change,
no new dependency or image weight; build output recorded above). The fixture's 503 integration
projection warning appears on Home during manual screenshots and predates this change.

## Debt, risks, exceptions

- **Home is now the largest route module** (`GroupDashboard` plus two lenses). Lenses are
  conditional subtrees, so only one lens mounts at a time; the chunk grew but no extra network
  work occurs on switch. A future split could lazy-load Attention/Devices.
- **Legacy start views for non-Home pages** (`viewer`, `assistant`, `consoleviewer`, `settings`)
  now resolve to Home Rooms. This is the intended reduction to consolidated surfaces, but it is a
  behaviour change for anyone who pinned those pages.
- **Legacy route names** (`Overview`, `Devices`, `DeviceList`) remain in the enum for the storage
  migration and redirects; they no longer name routes. `RouteName.Devices` collides with the
  current start-view value `devices`; both resolve to the devices lens, so storage remains
  unambiguous in practice.
- **Existing integration fixture** logs a 503 projection warning on Home in manual runs; the
  browser suites pass, and the warning is pre-existing.
- **Tests changed:** `layout.spec`, `overview.spec`, `home.spec`, `panel.spec`, `ui.ts`,
  navigation/default-view unit tests. They assert the consolidated URLs/labels now.
- **Deep links** are covered for `/overview`, `/devicedashboard` and `/devicelist`; any external
  links to removed pages resolve through the redirects.
- **Exceptions:** none requested. FE rules are not waived.

## Review record (2026-12-02)

Reviewed the full diff against the frontend rules and the spec:

- **Device semantics untouched.** No command, `deviceStatus`, `canControl`, freshness or automation
  path changed; the device card and actions components are reused.
- **Issues found and fixed during review:** duplicated `Exit panel` accessible names (logo vs
  dock); duplicated device counts after adding a lens toolbar; device filter query leaking into
  the Rooms/Attention URLs; Panel mode was hidden in the devices lens and is now available from
  every lens; sidebar order putting Integrations before Automations; toolbar crowding at 390 px.
  The initial “Present” label was reverted to **Panel mode** after owner review. The Home pulse banner
  was removed after review; the Needs a look tab badge carries the count.
- **Accessibility:** lens tabs expose `aria-selected`/`aria-controls`, the attention heading receives
  focus after Review, device controls keep their existing names, and no new icon-only buttons were
  introduced without labels.
- **Residual risks:** Home's route chunk grew to ~250 kB (gzip ~85 kB) because both lenses are
  statically imported; a future split can lazy-load Attention/Devices. Legacy pins for Viewer,
  Assistant, Logs and Settings now open Home by design. `RouteName.Devices` remains in the enum for
  storage migration only.
- **No unresolved blockers.** The fixture's 503 projection warning is pre-existing and unrelated to
  this change. Final targeted rerun after the shared-issue refactor: 6/6 passed.

## Completion

Implemented 2026-12-02 on the current branch. Acceptance evidence is recorded above; the affected
Jest, build, lint, e2e type-check and Playwright suites pass. The mocks and `before/` screenshots
remain selection evidence and were removed after the decision. Version bumped MINOR to
`0.25.0` (new user-visible navigation/IA capability). Remaining before merge: reviewer sign-off on
the legacy start-view reduction (non-Home pins now open Home) and a final full-matrix CI run.
