# Spec: Integrations pages redesign and help improvement

ID: 125 | Status: Implemented (local checks passed; maintainer review pending) | Owner: NodeHerder contributors | Updated: 2026-12-16
Constitution: proposed 1.0.0 | Components: frontend

## Problem, scope, exclusions

The Integrations inventory board was recently introduced, but the individual integration
result pages, shared detail shell and provider Help pages still use inconsistent layouts,
plain panels and emoji weather glyphs. The approved design exploration in
[docs/design/mocks/integrations-pages.html](../../docs/design/mocks/integrations-pages.html)
selects B1 inventory polish, W2 weather split dashboard with duotone SVG icons, stacked
result pages for alerts/air quality/fuel/bins, the refined settings shell, H2 guided help
pages and a polish pass for add integration.

In scope: frontend presentation only — board polish, shared integration detail shell,
weather result page plus icons and day/hour navigation, alerts/air/fuel/bin result pages,
connection settings layout, provider Help pages and add-integration catalog styling.

Out of scope: backend/API/storage/provider contracts; automation/device semantics;
wireless observation/radar result redesign (explicitly deferred); new routes; new
dependencies; a new visual language or design tokens outside the existing `--nh-*` system.

## Scenarios and acceptance

### US-01 — Shared integration shell is consistent and discoverable (priority P1)

Independent verification: browser checks on board, detail, settings and provider pages.

- AC-01: Given the Integrations board, then inventory rows, type rail, attention strip and
  controls use existing `--nh-*` tokens, shared button/chip sizes, a type icon tile and a
  search placeholder that mentions result values.
- AC-02: Given an integration detail page, then the header shows a type icon tile, title
  and provider/postcode subtitle, the section tabs use the existing Results/Setup/
  Configure operations/Help labels and links with icons, and action placement stays stable
  while async reads are pending.
- AC-03: Given a setup/settings tab, then integration name, observing, address, automatic
  refresh, credentials and removal are grouped into scannable shared card sections with
  existing controls and behaviour preserved.
- AC-04: Given an add-integration dialog, then type cards and provider rows match the
  shared token/icon style while preserving the two-step type → provider flow.

### US-02 — Weather is clearer with proper day/hour details and SVG icons (priority P1)

Independent verification: unit tests for day navigation plus browser checks on Weather.

- AC-05: Given any normalized weather condition, then a shared `WeatherIcon` renders a
  token-coloured SVG glyph instead of a platform emoji in Weather results, day cards and
  integration source icons.
- AC-06: Given a Weather result on desktop or narrow layouts, then the current conditions
  appear in a side summary and hourly/daily panels in a split dashboard (single column on
  narrow containers) using shared card/stat primitives.
- AC-07: Given the user selects a day card, then that day's summary, stats and its own
  hourly strip are shown, the detail panel is scrolled into view, and the selected day is
  marked with text plus visual state.
- AC-08: Given a day is selected, then Today selects today's available day (disabled when
  already selected/unavailable), Previous/Next move among available days with disabled
  boundary states, and Next 24 hours restores the default forecast view.
- AC-09: Given the user selects an hour, then inline hour detail appears and can be hidden
  or switched to another hour; changing day clears hour selection, and missing/removed
  days/hours reset safely on refresh.
- AC-10: Given the existing daily pagination, then five-day pages and desktop scrolling
  continue to work at 320/375/768/1440 widths without horizontal overflow.

### US-03 — Result pages share one readable layout language (priority P1)

Independent verification: browser checks on alerts, air quality, fuel and bins results.

- AC-11: Given Weather alerts, then a status summary distinguishes active warnings from
  confirmed clear, warning cards show severity/level/type, window, areas, description and
  instruction, and stale/attribution/timestamps remain visible.
- AC-12: Given Air quality, then a category-toned summary shows index/category/family,
  pollutant/pollen tiles show all supplied values (no invented thresholds), hourly cards
  remain scrollable and empty/stale/attribution states remain visible.
- AC-13: Given Fuel prices, then the summary shows area/radius/station count, station
  cards show address/distance and supplied prices with the cheapest supplied grade per
  station accented, and both pagers remain functional.
- AC-14: Given Bin collections, then a status summary and colour-accented collection cards
  show next date, later dates, subscription note and provider details; stale/limited
  coverage/empty wording and the existing details toggle remain intact.
- AC-15: Given any result page, then optional values stay omitted rather than rendered as
  zero/dash pairs, content uses existing formatting helpers and tokens, and status never
  relies on colour alone.

### US-04 — Individual provider Help pages are easier to scan (priority P1)

Independent verification: browser checks on provider Help routes and search.

- AC-16: Given a provider Help route, then the header and provider context card identify
  the integration type and provider (using catalog metadata when loaded, with a safe
  fallback), plus available region/credential/refresh facts and shared icon styling.
- AC-17: Given Help content, then provider-specific notes are grouped above shared
  guidance, each section has a clear heading/count, and the layout provides a sticky
  contents rail on desktop and a usable stacked layout on narrow screens.
- AC-18: Given a search query, then both provider and common topics filter, a live result
  count and clear action are available, an empty state explains the mismatch, and hash
  links focus/scroll topics with visible focus styling.
- AC-19: Given existing Help routes and links, then Results/Setup/Configure operations/Help
  navigation, query context and existing topic IDs/titles are preserved.

### US-05 — Accessible, aligned, verifiable presentation (priority P1)

Independent verification: unit/lint/build/types + affected browser specs and manual width checks.

- AC-20: Given changed controls, then accessible names, keyboard focus, 44px narrow-layout
  targets, reduced motion for scrolling and icon+text status semantics are preserved.
- AC-21: Given implementation, then all styling uses existing `--nh-*` tokens/primitives
  (no raw palette hex in new component CSS except explicitly tokenized weather colour
  values), shared panel/stat/summary components are reused, and no backend/contract change
  occurs.
- AC-22: Given existing integrations browser flows, then board filters/layout editing,
  cache pending geometry, setup/settings/removal, providers, mobile/desktop layouts and
  observation/radar flows continue to pass.

## Requirements and success

- FR-01: MUST align base board/detail/settings/catalog styling to existing tokens and
  shared primitives; acceptance AC-01–04.
- FR-02: MUST implement weather SVG icons, split dashboard and day/hour navigation detail
  states; acceptance AC-05–10.
- FR-03: MUST restyle alerts/air/fuel/waste result pages using shared panels/stats/chips
  while preserving data semantics/states; acceptance AC-11–15.
- FR-04: MUST improve provider Help grouping, provider context, search feedback and
  desktop/mobile layout; acceptance AC-16–19.
- FR-05: MUST preserve accessibility, mobile widths and existing flows; acceptance
  AC-20–22.
- NFR-01: Layout MUST fit 320, 375, 768, 900, 1280 and 1440 px without horizontal page or
  row overflow.
- NFR-02: No backend route, persistence schema, provider contract or configuration change;
  no household data/secrets in browser storage/logs; no new dependencies.
- SC-01: Existing Jest/lint/build/E2E checks pass with new weather/help browser coverage;
  mock-style tokens are mapped to existing primitives and tokens.

## Entities and external interfaces

Existing `ConnectionInstance`, `ConnectionBoardEntry`, `ConnectionCatalog`, provider
definitions, `IntegrationResource` contracts, `HelpTopic`, section links and board
save/restore endpoints remain unchanged. Weather presentation adds a view-only
`WeatherIcon` component and a pure day-navigation presentation helper; no API/WS/MQTT/MCP
or persistence changes.

## Questions and assumptions

- Q1: Selected direction. Resolved: B1 inventory polish, W2 weather split dashboard with
  duotone SVG icons, stacked result pages, H2 guided Help, refined settings/catalog shell.
- Q2: Radar/observation scope. Resolved: defer result-page redesign; only shared shell
  changes may affect its page and existing radar flows must keep passing.
- Q3: Weather Today behaviour. Resolved: Today selects today's day detail when available;
  Next 24 hours resets to the default rolling forecast view.
- Q4: Availability of provider metadata on direct Help deep links. Resolved: read the
  existing integrations catalog from the store when loaded, otherwise fetch the catalog
  once through the shared API/state boundary with existing failure feedback; type/provider
  key fallback keeps Help content usable while metadata is unavailable.
