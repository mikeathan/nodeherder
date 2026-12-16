# Tasks: Integrations pages redesign and help improvement

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete (local checks passed; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and includes paths,
dependencies and completion evidence.

## Preparation

- [x] T001 — Resolve/record spec assumptions and checks in `spec.md`/`plan.md`; IDs: all; done: Q1–Q4 resolved, mock linked.
- [x] T002 — Add tokenized weather colours and fix invalid status token fallbacks in
  `frontend/src/assets/styles/tokens.css`, `IntegrationStatus.vue`,
  `WasteScheduleResults.vue`; IDs: AC-05, AC-15, AC-21; done: tokens/build/lint pass.

## Shared coverage and implementation

- [x] T003 — Add shared `IntegrationSummary.vue`, `IntegrationPanel.vue`,
  `IntegrationStatGrid.vue`, icon registry additions and unit-tested weather navigation
  helper in `frontend/src/components/integrations/shared/`,
  `frontend/src/components/ui/icons.ts`, `frontend/src/integrations/weather/day-detail.ts`
  and existing companion tests; IDs: AC-01, AC-05–09, AC-11–17, AC-21; depends: T002;
  done: day-detail tests 4 cases pass incl. navigation helper.
- [x] T004 — Refine base board and detail shell in `ConnectionsPage.vue`,
  `ConnectionBoard.vue`, `IntegrationEntry.vue`, `IntegrationPageHeader.vue`,
  `IntegrationSections.vue`, `ConnectionDetail.vue`, `ConnectionSettings.vue`,
  `IntegrationCatalog.vue`, `IntegrationTypeCard.vue`; IDs: AC-01–04, AC-20–22;
  depends: T003; done: ConnectionsPage desktop/mobile E2E passed, header/tab/settings/catalog screenshots inspected.
- [x] T005 — Implement weather SVG icons and split dashboard/day-hour navigation in
  `WeatherIcon.vue`, `WeatherResults.vue`, `WeatherDayCard.vue`, weather `SourceIcon.vue`,
  `components/ui/icons.ts`; IDs: AC-05–10; depends: T003; done: weather E2E day/hour/nav interactions passed + widths 320/375/768/1440.
- [x] T006 — Restyle alerts/air/fuel/waste result components using shared panels/stats/
  chips and tokens; IDs: AC-11–15, AC-20–21; depends: T003; done: ConnectionsPage waste flows + temporary visual check for alerts/air/fuel; no overflow/stale regressions.
- [x] T007 — Improve provider Help pages in `IntegrationsHelp.vue` (provider context,
  grouped provider/shared sections, search count/clear/empty, sticky contents/mobile);
  IDs: AC-16–19; depends: T001, T004; done: E2E search/grouping/navigation passed; catalog context load added.
- [x] T008 — Update/add E2E coverage in `frontend/e2e/ConnectionsPage.spec.ts` (weather
  day/hour/nav, help grouping/search, header subtitle/navigation); IDs: AC-02, AC-07–09,
  AC-16–19; depends: T004–T007; done: assertions added and passing desktop/mobile.
- [x] T009 — Run required checks and record actual results in plan/tasks; IDs: FR-05,
  NFR-01–02, SC-01; depends: T004–T008; done: build/lint/type-check/targeted Jest/E2E recorded in plan; full Jest baseline Node-18 failures noted.
- [x] T010 — Final diff/constitution review and update spec/plan status/evidence; IDs: all;
  depends: T009; done: self-review completed; version bumped MINOR 3.11.0; docs/spec/plan updated.


## Post-review fixes

- [x] T011 — Address independent reviewer findings: wrap IntegrationSummary head/aside
  and chip at narrow widths; set Help TOC links to `--nh-touch-h` and remove stale CSS;
  remove semantic day-card label override; restore air-quality timezone in meta; route
  missing placeholders through `formatQuantity`; remove duplicate Help clear search
  action; move Help catalog read to `loadCatalog` store action; remove unused icon entries
  and complete JSDoc; add persistent result-page and weather-navigation E2E coverage and
  store action unit test. IDs: AC-03–04, AC-07–10, AC-11–21; done: targeted Jest 2
  suites/14 tests passed (store integration suite + day-detail); ConnectionsPage desktop
  32/32 + mobile 11/11 passed; lint/type-check/build passed.
