# Plan: Grouped settings navigation with section tabs

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: agent draft for maintainer review | Updated: 2026-12-21
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Current behavior (verified in tree)

- `frontend/src/components/hub/settings/sections.ts` is the settings registry.
  It defines 13 sections and only two groups (`browser` → "This browser",
  `hub` → "Hub"). `groupSettingsSections()` filters by that group and
  `SETTINGS_SECTIONS[0]` (`appearance`) owns the clean `/settings` URL through
  `sectionQueryValue()`. Aliases `history → storage` and `mcp-server → mcp`
  are resolved by `resolveSettingsSection()`.
- `frontend/src/components/hub/settings/Settings.vue` renders every section as
  a rail link with icon, title and a one-line `summary()` caption, then mounts
  the async section component in the body. At ≤860 px the rail becomes one
  horizontal scroller. `summary()` reads store getters only.
- Section content components (`AppearanceSection.vue`, `GroupsSection.vue`,
  `ZigbeeNetworkSection.vue`, etc.) each own a single `h2` and their controls;
  `Settings.vue` only hosts them. `GroupsSection.vue` is a single **Manage
  groups** button opening `DeviceGroupsDialog`.
- `frontend/src/composables/useGlobalSearch.ts` builds setting candidates from
  the registry and uses `SETTINGS_GROUP_LABELS[section.group]` for the result
  description/keywords. `GlobalSearchDialog.spec.ts` and
  `useGlobalSearch.test.ts` rely on that.
- `frontend/e2e/Settings.spec.ts` asserts the current flat rail (exact Hub list
  order, horizontal rail height <140 at 390 px), per-section headings and
  `?section=` resolution. `DeviceGroupsDialog.spec.ts` opens
  `/settings?section=groups`; `layout.spec.ts` sweeps all section ids for
  overflow and axe; other settings specs deep-link by `?section=`.

### Smallest suitable design

Keep `sections.ts` as the single source of truth and add category data plus a
two-level host; no section component or service changes are needed.

1. **Registry (`sections.ts`)**
   - Extend `SETTINGS_GROUPS`/`SETTINGS_GROUP_LABELS` to four categories:
     `browser` → "This browser", `devices` → "Devices", `hub` → "Hub",
     `services` → "Services".
   - Reorder `SETTINGS_SECTIONS` into category order while keeping every stable
     id/title/icon/async component unchanged:
     `appearance`, `cleanup` (browser);
     `device-defaults`, `groups`, `esphome`, `zigbee-network` (devices);
     `general`, `system`, `storage`, `logger` (hub);
     `notifications`, `mcp`, `assistant` (services).
     `appearance` remains first so `/settings` and `sectionQueryValue()` keep
     their existing clean-URL behavior.
   - `groupSettingsSections()` returns the four groups in that order, each with
     its sections; all existing IDs/aliases/resolution helpers stay unchanged.
     Add a small pure helper if useful to locate the group for a section (or
     derive it in `Settings.vue` from `groups`). No changes to `SettingsSection`
     public fields beyond the category assignment.

2. **Settings host (`Settings.vue`)**
   - Render a primary `<nav aria-label="Settings categories">`: four category
     links. On desktop it sits in the existing left rail column (compact
     vertical list); at ≤860 px it becomes a compact horizontal scroller.
     Active category link gets `aria-current="true"`. Clicking a category selects
     its first section (no-op when already in that category) via the existing
     `router.replace` URL update.
   - Inside the body, above the active section, render a horizontal
     `<nav :aria-label="`${currentGroup.label} settings`">` of that category's
     section links styled as tabs, with icon + title and `aria-current="page"`
     on the selected section. Use real anchor `href` values for section queries
     plus the existing `@click.prevent`/`router.replace` handler, preserving
     route state and keyboard/current-page semantics; do not use `role="tab"`
     because these are URL route links, not an in-place tab widget.
   - Resolve `currentGroup` from the current section's category. The URL stays
     the only selection state; category and active tab are derived from it.
   - Remove the old flat section rail and its `summary()` function/store read
     churn. Each section body already renders the operational values (health,
     retention, MCP status, logger state, counts). No section content is
     changed.
   - Keep lazy async components, `is-wide` handling for `zigbee-network`, and
     the single `UiPageHeader` (`h1` Settings). Style category rail, active
     states, section tab scroller and focus rings with existing tokens; ensure
     no horizontal page overflow at 360/390 px and no nested cards.

3. **Search and tests**
   - No transport code changes in `useGlobalSearch.ts`; its descriptions and
     keywords pick up the four new category labels automatically. Update any
     assertions that expect old group text.
   - Update `sections.test.ts` for the four groups, grouped order and all-13
     coverage; keep icon uniqueness, alias and fallback assertions.
   - Update `e2e/Settings.spec.ts` to assert the four categories, the category →
     tab mapping (Groups under Devices), tab switching, URL/direct links,
     keyboard operation, mobile horizontal scrollers/no overflow, and to
     replace the old flat-rail-height assertion with checks for both compact
     rows. Update `DeviceGroupsDialog.spec.ts` only where it assumes a rail
     entry; keep dialog/Home-binding assertions unchanged. Update
     `GlobalSearchDialog.spec.ts`/`useGlobalSearch.test.ts` only for the new
     description labels. `layout.spec.ts` continues sweeping every section id.

### Alternatives considered

- **Keep one flat rail with better group captions**: rejected — still renders
  all 13 entries in the rail and on the phone scroller; does not address the
  request for categories with tabs.
- **Add a Settings index page plus full detail pages (design mock 4B)**:
  rejected for this change — larger new page/IA surface, more browser tests and
  a new additive navigation layer; the requested outcome is lower-noise
  navigation while keeping sections and `?section=` links.
- **Collapsible accordion in the rail**: rejected — exposes one long list by
  default, adds expansion state and is awkward in the mobile horizontal rail.
- **Move the Groups button into Device defaults body**: rejected for now —
  group management is not a device default and spec 144 deliberately made
  `/settings?section=groups` the canonical manager (also reached from All
  devices). Keeping it as a **Devices** tab removes the standalone top-level
  entry while preserving that contract. If review prefers folding it into
  Device defaults, that is a scoped change to this spec before implementation.
- **Top-level category `role="tablist"`**: rejected — categories select route
  URLs; links with `aria-current` are the accurate accessible pattern and match
  the existing settings rail, while satisfying keyboard operation.

No ADR is needed: this is presentation/navigation within the existing registry,
with no new boundary, trust, storage, protocol or dependency decision.

## Constitution Check

Planning status: the design below has been checked against the proposed parent
and frontend rules. Execution/browser checks remain pending until implementation
and must be recorded before merge.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 145 records outcomes, AC IDs, exclusions and assumptions; grouping choices resolved in review | PASS | PASS — spec/plan/tasks updated with implementation evidence |
| NH-02 | No device state, command, event ordering, automation or metrics behavior changes; only Settings navigation | N/A — no device semantics touched | N/A — diff touches Settings host/registry and tests only |
| NH-03 | No new network endpoint, auth path, payload, secret or household-data storage; category labels are static UI copy | N/A — trust boundary unchanged | N/A — diff review confirms no transport/storage/auth change |
| NH-04 | Registry stays frontend source of truth; `?section=` URL contract/aliases preserved; sections/dialogs reused; no dependency or API change | PASS (design) | PASS — registry/nav diff, build and existing URL/search tests |
| NH-05 | Acceptance mapped to `sections.test.ts`, `Settings.spec.ts`, `DeviceGroupsDialog.spec.ts`, `GlobalSearchDialog.spec.ts`, `useGlobalSearch.test.ts`, `layout.spec.ts` plus existing section suites; all automated, no household devices | PASS (planned coverage traceable) | PASS — affected unit/browser checks pass; full Jest has 6 unrelated existing failures recorded below |
| NH-06 | No persistence or destructive operation changes; navigation change is reversible by code revert; no background work added | N/A — no data/lifecycle change | N/A — no persistence/background work added |
| FE-01 | Category/grouping logic stays in `sections.ts`; selection remains URL-driven; Settings still hosts lazy section components; no Vuex/transport changes | PASS (design) | PASS — affected browser/unit suites and diff review |
| FE-02 | No API/WS handlers or payloads changed; static registry fields keep existing `SettingsSection` contract; tests update expected labels, not contracts | PASS (design) | PASS — build/type-check and URL/search suites |
| FE-03 | No network state, loading/error behavior, retry or chart changes; sections retain their own states | N/A — no transport/control flow changed | N/A — diff review |
| FE-04 | Category and section controls are links with accessible names, `aria-current`, visible focus and keyboard operation; tablet/phone layout keeps scrollable compact rows and no page overflow; existing destructive dialogs untouched | PASS (design) | PASS — Settings keyboard/mobile tests, layout overflow sweep and desktop axe scan pass |
| FE-05 | No secrets, bundle env changes, untrusted HTML or new browser persistence; static titles only | N/A — no sensitive data change | N/A — diff review |

## Contracts, data, rollout

- **No backend/API/WS/MQTT/MCP contract or persistence changes.**
- **URL contract preserved**: all 13 `?section=` ids remain valid; aliases
  `history → storage` and `mcp-server → mcp` stay; unknown/absent section still
  falls back to Appearance; `/settings` remains Appearance with no query.
- **Search behavior**: setting result descriptions/keywords change from the old
  two group labels to the four category labels; still derived from the registry
  and no result is added/dropped.
- **Compatibility/rollout**: no migration required because no data is stored.
  Old links and bookmarks keep selecting the same section and now show the
  matching category/tab. Rolling back is a code revert only. No feature flag.
- **Version bump: MINOR** — the grouped category/tab navigation changes the
  user-visible Settings surface; `frontend/package.json` and
  `frontend/package-lock.json` are set to `3.25.0`. Record this decision in the
  PR description.

## Traceability and verification

Commands run from `frontend/` on Node v18.19.1.

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01, AC-02 | `frontend/src/components/hub/settings/sections.ts`, `sections.test.ts` | Jest registry: four groups/order, every section assigned once, Groups belongs to Devices, ids/titles unchanged | PASS — targeted Jest 18/18 (both settings registry + global search suites) |
| FR-02, FR-03, AC-03, AC-05 | `sections.ts`, `Settings.vue`, `e2e/Settings.spec.ts` | Browser: category click opens first section, tab click changes `?section=`, reload/deep links restore category/tab, aliases/fallback/clean URL pass | PASS — `e2e/Settings.spec.ts` 10/10 desktop + 6/6 mobile; all 13 direct URLs and aliases verified |
| FR-04, AC-04, AC-09 | `Settings.vue`, `GroupsSection.vue`, `e2e/DeviceGroupsDialog.spec.ts`, `e2e/Settings.spec.ts` | Browser: `/settings?section=groups` activates Devices + Groups, opens dialog, Home/filter refresh unchanged; no nested cards | PASS — `DeviceGroupsDialog.spec.ts` 9/9 desktop + 1/1 mobile; Settings no-nested-card test passes |
| FR-05, AC-06 | `useGlobalSearch.ts`, `useGlobalSearch.test.ts`, `e2e/GlobalSearchDialog.spec.ts`, `sections.ts` | Jest/browser: all sections searchable, descriptions show new category labels, selection opens correct settings URL | PASS — `useGlobalSearch.test.ts` asserts every section's category description/keywords; `GlobalSearchDialog.spec.ts` searches a category label (`Devices`), sees `Devices settings`, and lands on Devices → Groups; targeted Jest 18/18 and affected browser specs pass |
| FR-06, NFR-02, AC-07, AC-09 | `Settings.vue`, `e2e/Settings.spec.ts`, `e2e/layout.spec.ts` | Browser keyboard/focus/`aria-current` checks; classes/links are real anchors; lazy imports still used, no new reads | PASS — `Settings.spec.ts` verifies Tab traversal through categories into tabs, inset focus rings (`outline-offset: -2px`), active font/border cues, and `aria-current`; links keep real `href`s + `router.replace`; lazy registry unchanged; no new reads |
| FR-07, NFR-01, AC-08, AC-09 | `Settings.vue`, styles, `e2e/Settings.spec.ts`, `e2e/layout.spec.ts` | Browser at desktop + 360/390 px: two horizontal scrollers fit, no page overflow, axe serious/critical clean across all 13 sections; build confirms no dependency change | PASS — `Settings.spec.ts` covers 360/390 px active category + tab visibility and no overflow (16/16 desktop+mobile); desktop axe/overflow sweep covers all 13 sections; `npm run build` passes |
| FR-08, AC-09, AC-10 | section components, `CleanupSection.vue`, `TriggerCard.vue`, settings suites | Existing section interaction links and controls pass; rail status captions removed without removing in-section status/copy | PASS — `automations.spec.ts` click-through asserts Cleanup → Storage/Logs and TriggerCard → Hub & MQTT with URL/heading/category/tab state; full desktop/mobile browser suites pass except the pre-existing timing flake noted below |
| SC-01 | all above | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, `npm run test:e2e:desktop`, `npm run test:e2e:mobile` from `frontend/` | PASS for affected checks — targeted Jest 18/18; `lint` 0 errors (113 pre-existing warnings); `build`, `type-check:e2e`, `build:e2e` pass; full desktop 314 passed/10 skipped; full mobile 126 passed/1 skipped with one pre-existing timeout flake in `automations.spec.ts:276` that passes isolated (11.6s). Full `npm test` had 6 unrelated failures (see below). Version set to `3.25.0`. |

## Debt, risks, exceptions

- **Full Jest suite has unrelated failures in this environment**:
  `npm test -- --runInBand` completed 198 suites passed, 6 failed
  (5 tests failed plus one suite load): date-format assertions expecting
  `Sun 25 Oct` vs Node's `Sun, 25 Oct` (`connection-board`, `weather/day-card`,
  `waste-calendar`), `File is not defined` in `export.test.ts` and
  `useHomeLayoutFiles.test.ts`, and `unique.test.ts` touching an unsupported
  Node 18 `globalThis.crypto` descriptor. None touch Settings or this diff;
  all settings/search tests pass. Re-run in CI's toolchain before merge.
- **Category labels are now user-visible search copy**: `useGlobalSearch.ts`
  derives result descriptions from the registry, so changing category labels
  later also updates those descriptions. Existing search tests pass with the
  new labels.
- **Existing automation responsive-view test is timing-sensitive under 2
  workers**: `frontend/e2e/automations.spec.ts:276` exceeded its 15s test timeout
  once in a full mobile run (16.6s) and passed isolated (11.6s); the test is
  unrelated to Settings and its assertions were not changed. A separate test
  budget cleanup may be warranted if it recurs in CI.
- **Groups remains a one-button section under Devices**: this satisfies the
  requested grouping while leaving dialog behavior untouched. Moving its
  launcher into Device defaults would be a separate scope change.
- No known NH/FE violations or exceptions in this design. No additional debt
  introduced; the pre-existing full-suite failures above are recorded for CI
  confirmation.

## Completion

- Q1/Q2 resolved by maintainer choice: use the four-category map
  (This browser / Devices / Hub / Services) and keep **Groups** as a tab under
  **Devices** rather than inside Device defaults or in the All devices toolbar
  only.
- Implemented in `Settings.vue`, `sections.ts`, registry/search/e2e coverage,
  version `3.25.0` and `specs/README.md`; independent reviewer findings were
  addressed and re-verified. Mobile scrollers keep active links visible and use
  an inset focus ring; 360/390 px checks pass; a manual 200% text-scale visual
  review was not run.
- Tasks are marked complete with evidence above. Unrun: manual 200% text-scale
  visual review and CI's full matrix (including full Jest and mobile Playwright
  in the project toolchain); maintainer review is pending.
