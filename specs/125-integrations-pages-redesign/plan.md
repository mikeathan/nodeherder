# Plan: Integrations pages redesign and help improvement

Spec: [spec.md](spec.md) | Status: Implemented (local checks passed; maintainer review pending) | Author: NodeHerder contributors | Updated: 2026-12-16
Constitutions: parent proposed 1.0.0; frontend proposed 1.0.0

## Context and design

Current ownership and gaps:
- `ConnectionsPage.vue`, `ConnectionBoard.vue`, `IntegrationEntry.vue` own the inventory
  board; the layout is adopted but uses some ad-hoc card/icon/status styles.
- `IntegrationPageHeader.vue` wraps `UiPageHeader` without a type icon or provider meta;
  `IntegrationSections.vue` renders text-only links; `ConnectionDetail.vue` renders
  resource components directly; `ConnectionSettings.vue` is one long card.
- Weather components use `weatherIcon()` emoji and a three-stack panel layout; day detail
  exists but navigation hides Today when selected and cannot select Today as a day.
- Result components each redeclare panel/stat/chip styles and CSS tokens; some use
  non-existent `--nh-success`/`--nh-warning` fallbacks.
- `IntegrationsHelp.vue` renders one flat list with duplicate-style sidebar links; no
  provider context or grouped sections.

Aligned design:
1. **Token/shared primitives first.**
   - Add tokenized weather illustration colours (`--nh-weather-*`) to `tokens.css` with
     light/dark values; fix `--nh-warning`/`--nh-success` usages to `--nh-warn`/`--nh-ok`.
   - Add small shared presentation components in `components/integrations/shared/`:
     `IntegrationSummary.vue` (nh-card summary with icon/eyebrow/title/subtitle/tone/
     meta/body slots), `IntegrationPanel.vue` (UiCard wrapper with icon/meta slot),
     `IntegrationStatGrid.vue` (labelled stat tiles using UiIcon/tokens). Reuse in result
     pages; keep capability-owned view models/formatting unchanged.
   - Add MDI icon registry entries needed by help/shell (`book`, `help`, `leaf`, `external`
     if used) and keep all UI/action/metric icons via `UiIcon`.
2. **Base shell and board.**
   - Extend `IntegrationPageHeader.vue` with optional `icon` prop rendered in
     `UiPageHeader #before` using the existing `.nh-dev-hero`-style token tile; update
     `IntegrationSections.vue` to render section icons with `aria-hidden` UiIcon while
     preserving existing labels/routes.
   - `ConnectionsPage.vue`/`ConnectionBoard.vue`/`IntegrationEntry.vue`: token/radius/spacing
     polish, rail icon tiles, icon-tile rows, search placeholder mentioning results; keep
     selectors (`data-board-*`, `.inv-*`, `.connection-tabs`) and all interactions.
   - `ConnectionDetail.vue`: type icon header, subtitle provider · postcode when available
     (preserve reserved empty line), status/freshness/actions; preserve cached header
     geometry; keep run details.
   - `ConnectionSettings.vue`: split into shared card sections (Integration, Automatic
     refresh when scheduled, Provider credentials when applicable, Remove danger card)
     using existing UiSettingRow/UiToggle/inputs/buttons and same emits/labels. Preserve
     continuous-provider omissions and tests.
   - `IntegrationCatalog.vue`/`IntegrationTypeCard.vue`: align type card/provider row
     tokens, icon tiles and chip style; preserve two-step flow/selectors.
3. **Weather.**
   - Add `components/integrations/weather/WeatherIcon.vue` with inline SVG groups for
     unknown, clear, partly_cloudy, cloudy, fog, drizzle, rain, snow, showers,
     thunderstorm; sizes xs..xl; decorative aria-hidden; colours via weather tokens.
     Replace emoji usages in `WeatherResults.vue`, `WeatherDayCard.vue` and
     `integrations/weather/SourceIcon.vue`; remove unused emoji helper/map from icons.ts.
   - Refactor `WeatherResults.vue` to W2 split dashboard: side current summary panel
     (current icon/temp/condition/location/high-low/stats with current weather stats) and
     main hourly/daily panels in two columns on wide containers, single column narrow.
     Keep current observation fallback/status/stale messages.
   - Add pure navigation presentation helper `weatherDayNavigation(daily, selectedDate,
     today)` in `integrations/weather/day-detail.ts` (selected index, showingToday,
     canPreviousDay, canNextDay, canSelectToday) and tests. Wire Today to select today's
     day when available; Next 24 hours resets selection; previous/next move and update
     pagination; selected day shows day summary/stats + its hours; hour detail remains
     inline; watchers reset stale selections. Keep 5-day pager and scroll behavior with
     reduced-motion handling.
   - Use `IntegrationStatGrid` for stats; day cards use WeatherIcon and selected "Viewing"
     text plus aria-pressed.
4. **Alerts / Air quality / Fuel / Bins.**
   - Alerts: summary hero with active/clear tone, active warning cards with severity left
     border, chips, time window, areas, description, instruction; empty calm state; keep
     stale/attribution/timestamps.
   - Air quality: summary hero with category tone/index/family, pollutant & pollen tiles
     via IntegrationStatGrid/panel, hourly strip; no invented scale labels; keep stale/
     attribution/empty/meta.
   - Fuel: summary hero area/radius/count; station cards with distance chip and price
     tiles; accent cheapest supplied grade using existing `cheapestFuelPrice`; preserve
     pagers and formatting.
   - Bins: status summary card; collection cards (UiCard) with bin colour accent using
     `wasteBinColours` mapped palette, next date, later dates, subscription note; keep
     `.waste-schedule-status` details disclosure with fixed tokens and selectors.
5. **Help pages.**
   - Rework `IntegrationsHelp.vue`: compute provider context from route type/provider and
     loaded `integrations` catalog (domain `integrationTypeTitle`, `providerRegionLabel`,
     `providerCredentialLabel`, `providerRefreshLabel`); load catalog once via the existing
     API/store boundary when a direct bookmark has no catalog, with ConnectionFeedback on
     failure and route key/type fallback.
   - Separate provider topics and common topics with search filtering; grouped sections
     (provider notes first, shared guidance second), result count/clear action, empty
     state, sticky provider card + contents rail on desktop, collapsed/stacked-friendly
     layout on mobile; preserve hash focus/scroll (respect reduced motion) and existing
     topic card ids/roles.
   - Restyle header with help icon and type/provider subtitle; use UiCard/shared tokens
     and accessible link names.
6. **Tests and verification.**
   - Extend weather day-detail unit tests for navigation helper; update connections E2E
     for header subtitle, weather day/hour/nav interactions and Help grouping/search;
     keep existing selectors/flows passing.

Alternatives considered: copying mock CSS into components (rejected: breaks token/shared
primitive uniformity and density/theme overrides); adding a chart/grid dependency
(rejected: unnecessary); adding a weather icon package (rejected: inline SVG is small and
token-controlled); restructuring board layout (rejected: B1 polish is selected).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec defines outcomes/ACs before code; mock linked | PASS | PASS after checks |
| NH-02 | Presentation only; no command/automation/timing semantics changed | PASS (design) | PASS after diff review |
| NH-03 | No new endpoints/credentials/storage; existing auth/state reused | PASS (design) | PASS after review |
| NH-04 | No contract/persistence change; existing presenter/help/domain boundaries reused | PASS (design) | PASS after build/tests |
| NH-05 | AC traceability via unit/E2E/manual checks below | PASS (planned) | PASS after recorded results |
| NH-06 | Missing values preserved, stale/error states retained, no destructive change | PASS (design) | PASS after tests |
| FE-01 | Presentation components/hooks own UI; data stays in existing domain/composables/store | PASS (design) | PASS after review |
| FE-02 | No API/contract changes; existing types/parsers preserved | PASS (design) | PASS after build/tests |
| FE-03 | Loading/empty/error/stale/offline behavior preserved; selected weather state clamps/resets | PASS (design) | PASS after E2E |
| FE-04 | Accessible names/focus/44px mobile targets/icon+text status/container layouts | PASS (design) | PASS after browser checks |
| FE-05 | No secrets/household data/raw HTML; weather SVG conditional markup only | PASS (design) | PASS after review |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP contract, configuration, persistence schema or migration changes.
Weather tokens are additive CSS custom properties; weather navigation helper is
presentation-only. Frontend-only rollback reverts components/styles/tests; saved data and
provider files remain valid.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01–04 | board/detail/settings/catalog components, shared primitives, tokens | ConnectionsPage desktop/mobile specs + screenshots at 320/390/1280 | Pass: 32 ConnectionsPage desktop specs + 11 mobile responsive specs after review fixes; visual screenshots checked (board, weather, waste, help, provider) |
| FR-02 / AC-05–10 | weather icon/results/day-card/day-detail + weather SourceIcon | day-detail/useForecastView unit tests; weather E2E day/hour/Today/prev/next/Next 24h + widths | Pass: day-detail tests incl. navigation helper; weather E2E covers hour hide, day-change clearing, Previous/day disabled boundaries, Today re-enable and Next 24h at 320/375/768/1440 |
| FR-03 / AC-11–15 | alerts/air/fuel/waste results + waste-bin palette | Browser result page checks + existing ConnectionsPage flows | Pass: persistent synthetic result-page E2E covers alerts/air/fuel at 320/1280 widths, summary overflow, air timezone, warning/fuel content; waste flows passed |
| FR-04 / AC-16–19 | IntegrationsHelp + help domain/catalog metadata | Help E2E search/provider grouping/navigation specs + store `loadCatalog` unit test | Pass: Help grouping/count/clear assertions + 44px TOC links; provider context loaded via store catalog action (late/aborted reply test passed) |
| FR-05 / NFR-01–02 / SC-01 | all changed files | `npm test -- --runInBand`, `npm run lint -- --quiet`, `npm run build`, `npm run type-check:e2e`, full desktop/mobile Playwright suites | Partial/pass: build, lint, type-check:e2e, targeted Jest (2 suites/14 tests after latest fixes) pass; full Jest has 5 unrelated baseline failures under Node 18.19.1 vs `.nvmrc` 24 (locale date labels, File/crypto shims); full desktop 287 passed/9 skipped/1 timeout (a11y route audit) and isolated rerun passed; full mobile 113 passed; after final review fixes ConnectionsPage desktop 32/32 + mobile 11/11 passed |

Environment note: local runner is Node v18.19.1 while `.nvmrc` declares 24. Two node_modules-only compatibility patches (unplugin `import.meta.dirname`, visualizer ESM `open`) were applied locally to run Vite under Node 18; no repository dependency files were changed beyond the MINOR version bump to 3.11.0. Full lint `--quiet` passes with no errors.

## Debt, risks, exceptions

- Weather/help visual changes are presentation-only; direct Help deep links may show type
  title and provider key fallback until catalog is loaded (no blocking fetch added).
- Observation/radar result redesign remains deferred; shared shell changes must keep its
  existing E2E flow passing.
- No exceptions or unapproved rule departures identified.

## Completion

Implementation and design artifacts are complete locally with the results above. An
independent review identified two blocking narrow-layout issues (air-quality summary chip
overflow and Help TOC 25px/36px target height) and several follow-ups; all were fixed,
including semantic day-card labeling, air-quality timezone context, placeholder ownership,
Help duplicate clear action, catalog loading through a store action, unused icons/JSDoc,
and added persistent alerts/air/fuel/weather E2E coverage. Version bumped MINOR from
3.10.0 to 3.11.0 in `frontend/package.json`/lockfile for the user-visible integration page
redesign and Help improvement. Maintainer review/approval and CI under Node 24 remain
required before merge.
