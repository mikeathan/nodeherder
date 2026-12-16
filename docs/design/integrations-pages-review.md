# Integrations pages redesign review

**Status:** design exploration + implementation record (production implementation covered by [spec 125](../../specs/125-integrations-pages-redesign/spec.md)). Mocks are static HTML.
**Companion mock:** [`docs/design/mocks/integrations-pages.html`](mocks/integrations-pages.html)
**Screenshots:** [`docs/design/mocks/shots-integrations-pages/`](mocks/shots-integrations-pages/)
**Scope reviewed:** Integrations board and shared detail shell; Weather, Weather alerts, Air quality,
Fuel prices and Bin collections result pages; per-provider Integration help pages; Add integration
dialog and integration settings shell. Wireless observation/radar is on hold for now and excluded
from the active mock screens.

---

## What I inspected

- `ConnectionsPage.vue`, `ConnectionBoard.vue`, `IntegrationEntry.vue`, `IntegrationCatalog.vue`
- `ConnectionDetail.vue`, `ConnectionSettings.vue`, shared header/status/sections and `connections.css`
- All registered integration presenters and result components: weather, air quality, weather alerts,
  fuel prices and waste collection schedule
- Help topic sources: `domain/integrations/help.ts` and each capability's `help.ts`
- Existing design exploration in `docs/design/mocks/integrations-redesign.html` (adopted inventory
  layout, Option C)

## Findings

1. **The shared detail shell is the biggest inconsistency.** Detail pages use the generic page header,
   text-only section tabs, and one-off panel styles per integration. There is no shared visual
   hierarchy for “status/hero panel → supporting panels”, so every capability solves it differently.
2. **Weather is the weakest page.** Weather conditions are OS emoji (`weatherIcon()`), which do not
   match the SVG icon system and vary by platform. The page also repeats summary/current/day details in
   three similarly weighted panels, producing a long scroll with a weak first impression.
3. **Alerts, air quality, fuel and bins each work, but look like separate apps.** Their
   muted meta text, stat tiles, badges and spacing vary. Status information (fresh/stale/captured/checked)
   is often mixed with secondary metadata instead of leading the page.
4. **Help pages are functional but flat.** The shared/provider topics are rendered as equal `UiCard`s in
   one column with a plain anchor list. There is no provider identity or context summary, no grouping
   between provider-specific and shared guidance, and search gives no result count or empty state frame.
5. **Add integration and settings are close, but still use the older card styling.** They should follow
   the same icon-tile, panel and tag language as the refreshed pages.

## Options to choose from

### Base layout

| ID | Option | Summary |
| --- | --- | --- |
| **B1** | Refined inventory + shared detail shell | Recommended. Keeps the adopted inventory board. Adds type-tinted icon tile, provider/location subtitle, pill tabs with icons, and one shared panel/status language used by every integration page. |
| **B2** | Health tiles + inventory | Adds four clickable health tiles (`All`, `Needs attention`, `Ready`, `Disabled`) above the inventory in place of the text-only summary. Still uses the shared detail shell below. |

The shared detail shell appears on every integration mock in the gallery: type icon tile, refined
subtitle, icon pill tabs, and consistent `panel`/`hero-panel`/`metric-tile` styling.

### Weather

| ID | Layout | Summary |
| --- | --- | --- |
| **W1** | Focus hero | Full-width current-conditions hero with six stats, then hourly and daily panels. Closest to today with better hierarchy. |
| **W2** | Split dashboard | **Recommended.** Sticky current-conditions card on the left; hourly forecast and 7-day forecast on the right. Shorter scroll, faster scanning, better use of desktop width. Clicking a day shows that day's details and its own hourly strip; clicking an hour expands inline detail. Day navigation offers Today, previous/next day and a Next 24 hours reset. |
| **W3** | Sky hero | Atmospheric gradient hero with current conditions and inline stats, followed by hourly and daily panels. Most expressive; needs contrast checks in every theme. |

| ID | Icon style | Summary |
| --- | --- | --- |
| **A** | Duotone colour | **Recommended.** Warm sun, pale cloud, blue water. Expressive but crisp at 18–86 px and consistent across platforms. |
| **B** | Filled illustration | Fuller shapes with a soft shadow. Best for a large hero; noisier in dense lists. |
| **C** | Monochrome line | Uses `currentColor` to match the existing line icon registry. Calm and theme-safe, less expressive. |

All three icon styles include the supported normalised conditions: `clear`, `partly_cloudy`, `cloudy`,
`fog`, `drizzle`, `rain`, `showers`, `snow`, `thunderstorm`.

### Individual integration pages

Each capability has a stacked and a split layout (controlled from the variant bar):

| Screen | Stacked | Split | Notes |
| --- | --- | --- | --- |
| **Alerts** | A1 stacked hero | A2 split status | Toggle **1 active warning / All clear** in the mock. Hero answers “is anything in force?” before details. |
| **Air quality** | Q1 stacked hero | Q2 split overview | Index/category hero, scale bar, pollutant tiles, pollen panel, hourly strip. |
| **Fuel prices** | F1 stacked | F2 split summary | Area/radius summary, station cards with nearest tag and lowest-grade accent. |
| **Bin collections** | B1 stacked | B2 split status | Colour-led collection cards; status/details disclosure stays available but secondary. |
| **Settings shell** | Shared shell preview | — | Grouped panels for provider, integration, address/refresh, credentials and danger zone. |

### Help pages

| ID | Option | Summary |
| --- | --- | --- |
| **H1** | Simple article | Provider context card followed by provider notes and shared guidance in one readable column. |
| **H2** | Guided docs | **Recommended.** Sticky provider card and “On this page” contents rail beside grouped provider/shared topic cards. Search filters both groups and reports a matching count. |

The Help screen in the mock has a provider selector covering each individual help route: Open-Meteo
weather, Met Office weather, Met Office alerts, NWS alerts, Open-Meteo air quality, UK Fuel Finder
and WhenIsBins bin collections.

### Add integration

One polished dialog mock with step 1 (type cards) and step 2 (provider rows) to verify that the
restyled catalog matches the new shell. No flow or availability changes proposed.

## Recommended combination

- **Base:** B1 · Refined inventory + shared detail shell
- **Weather:** W2 · Split dashboard + Icon style A (duotone colour)
- **Alerts:** A1 or A2 (both worth keeping; A2 helps as warning lists grow)
- **Air quality:** Q1 or Q2 depending on whether split pages become the default
- **Fuel / Bins:** choose stacked or split per page; split works well on desktop,
  stacked is calmer on mobile
- **Help:** H2 · Guided docs
- **Add integration:** restyle only; keep two-step flow and provider actions unchanged

## How to inspect

Open `docs/design/mocks/integrations-pages.html` in a browser (no server needed):

1. Use the top **screen nav** (`Base layout`, each integration, `Settings shell`, `Help pages`,
   `Add integration`).
2. Use the **variant controls** above the preview to switch layouts, weather icon style, alert state,
   provider help page or add-dialog step.
3. Toggle **Mobile 390** and **Light mode**.
4. On Weather, click a day card to see that day's details, use Today / previous / next / Next 24 hours,
   then click an hour card to expand its detail.
5. On Help, choose a provider and use the search field.

Screenshots for quick review are in
`docs/design/mocks/shots-integrations-pages/` (`board-a.png`, `weather-w2.png`, `weather-w3.png`,
`weather-icon-lab.png`, `alerts-clear.png`, `help-h2.png`, `mobile-weather.png`, etc.).

## If you approve a combination

Implementation would follow the repository SDD workflow (spec → plan → tasks → code), touching only
the frontend. Expected shape:

- Add a reusable integration detail shell/panel/icon-tile presentation layer and a custom
  `WeatherIcon` SVG component; keep provider/result contracts unchanged.
- Restyle `ConnectionsPage`/`ConnectionBoard` (chosen B variant), each capability `Results.vue`
  (chosen stack/split treatment), `ConnectionSettings.vue`, `IntegrationCatalog.vue` and
  `IntegrationsHelp.vue`.
- Reuse existing domain rules, status semantics, help topic contracts and formatting helpers; no
  backend, storage or provider schema changes.
- Verify with unit tests, lint, build and browser checks at 320/390/768/1280 widths plus keyboard
  and light/dark mode.

**Open choices needed before implementation:** base variant (B1/B2), weather layout (W1/W2/W3) and
icon style (A/B/C), stacked vs split preference per integration page, and help layout (H1/H2).
