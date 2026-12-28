# ADR-001: Store the electricity tariff in hub settings

Status: Proposed for review | Date: 2026-12-28 | Spec: 153

## Context

The Power lens needs a household electricity tariff to estimate cost. It can be entered
manually, filled from a bundled dated UK price-cap preset, and should later be extendable to a
fetched provider (for example Octopus) without reshaping the settings or cost surfaces.

## Decision

Store one optional tariff object at `hub.energyTariff` inside the existing app-config settings
record, managed from **Settings → Hub → Energy tariff** and saved/cleared by protected
`POST`/`DELETE /api/system/energy-tariff` routes that broadcast the updated `appConfig`.

The tariff model keeps **rates** separate from **source provenance**: flat rates/standing
charge plus optional time-of-use bands, and a source object (`manual` or `uk-price-cap` with
label/region/payment/effective dates). A future provider is another source kind plus a cached
slot schedule, not a new navigation or Integrations-board entry.

## Alternatives considered

- **Integrations board item.** Integrations model external provider instances, setup flows,
  scheduling and observation snapshots. Manual and preset tariffs need none of that; a single
  hub-wide setting consumed directly by the Power lens is simpler and avoids setting-up an
  integration to see cost.
- **Browser-local preference (localStorage).** Cost would vary per browser/device and would
  not be backed up or shared with the kiosk/panel; tariff is household configuration like
  timezone, not presentation like the Power period preset.
- **Separate database/domain store.** Adds a storage lifecycle, backup source and migration for
  a small object that already fits app-config, which is backed up and validated on startup.
- **Live provider fetch in v1.** Most UK suppliers (e.g. British Gas) expose no public tariff
  API and scraping is brittle/unwanted; manual rates, dated presets and arbitrary TOU bands
  cover the common cases without network dependencies or secrets.

## Consequences

- Existing settings snapshots without the field load as unset; an invalid stored tariff is
  cleared with a warning on startup. No migration is required.
- Tariff changes converge through the existing `appConfig` broadcast; no new WS event type.
- Server-side cost aggregation and historical tariff versions are not available yet; the
  browser computes estimates from existing history responses, and the tariff's source label
  keeps provenance visible. A future fetched provider can add cached schedules beside the
  config without changing this ownership.
