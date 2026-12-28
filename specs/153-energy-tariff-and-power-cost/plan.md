# Implementation Plan: Energy tariff settings and Power-lens cost estimates

Spec: [spec.md](spec.md) | ADR: [ADR-001](adr-001-tariff-in-hub-settings.md)
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Design

### Backend

- `backend/models/settings/energy_tariff.go`: tariff types, validation/normalization and
  overlap checks (`ValidateEnergyTariff`) plus bounded errors. Exact minutes use `HH:MM`;
  bands validate per ISO weekday and reject overlaps including wrap-around into the next day.
- `backend/models/settings/config.go` and `cache.go`: `HubConfig.EnergyTariff
  *EnergyTariffConfig json:"energyTariff,omitempty"`; clone in `cloneHubConfig`; startup
  backfill validates or clears; `SaveEnergyTariff(*EnergyTariffConfig) error` (nil clears,
  rejects invalid, restores previous on save failure) and `LoadEnergyTariff()`.
- `backend/internal/api/system_energy_tariff.go`: protected handlers:
  - `POST /api/system/energy-tariff`, limited 10/min, body cap 16 KiB, `DisallowUnknownFields`,
    decode/validate/persist/echo normalized tariff; 400 `invalid_energy_tariff`, 503
    `energy_tariff_unavailable`, 500 `energy_tariff_save_failed`, 429 `too_many_requests`.
  - `DELETE /api/system/energy-tariff` clears and broadcasts; 204 on success.
  - `EnergyTariffMaintenance` mirrors `NotifyMaintenance` (Config interface +
    `BroadcastConvergence`), wired in `backend/internal/hub.go` (register both routes always
    protected; production option set in `Register` broadcasting `ws.AppConfig`).
- `docs/api/openapi.yaml`: paths and `EnergyTariff`, `EnergyTariffBand`, `EnergyTariffSource`.
- No new WS event, MQTT/MCP change, external fetch or storage file.

### Frontend

- `types/settings.type.ts`: `EnergyTariffType`, `EnergyTariffBandType`,
  `EnergyTariffSourceType`; `HubConfigType.energyTariff?`; `contracts/settings.ts`
  `createAppconfig()` sets `energyTariff: null`.
- `domain/power/tariff.ts`: validation (mirrors backend semantics for inline feedback),
  flat/TOU rate resolution over hub-local days with existing `domain/datetime/zone-calendar`
  helpers, `counterCost` / `summarizeTariffCost`, tariff formatting and description helpers.
  `domain/power/uk-price-cap.ts`: dated UK Ofgem cap presets (Oct–Dec 2026, Jan–Mar 2027;
  14 regions + GB average; DD/standard credit/prepayment) and builder/source labels.
- `utils/currency.ts`: single `Intl.NumberFormat` money formatter with missing placeholder.
- `contracts/energy-tariff.ts`: parse/validate at browser ingress; `contracts/hub.ts` checks
  optional `hub.energyTariff`; `services/energy-tariff.service.ts`: save/remove requests,
  bounded error mapping, response parsing.
- `store/modules/hub-state`: `setEnergyTariff` mutation and `energyTariff` getter (parsed).
- `components/hub/settings/EnergyTariffSection.vue`: manual/preset source controls, currency,
  rate/standing charge, band editor, validation, offline/ready gating, save/remove confirmation.
  Register in `sections.ts` (Hub category, icon `settingsEnergy`) and global settings search.
- `components/home/PowerLens.vue` + `domain/power/overview.ts` export helper: cost block in the
  Energy consumption card, per-row cost via `summarizeTariffCost` over `energyInputs`, partial
  and mixed-price notes, Settings link. Formatting through `utils/currency` and domain helpers.
- Mock server (`tools/server/routes.mjs`, `state.mjs`) supports POST/DELETE energy tariff
  and broadcasts `appConfig`; unit/browser tests updated/added. Docs: README feature bullet.

## Contracts and traceability

| Requirement | Owner paths | Verification |
| --- | --- | --- |
| FR-01 / AC-13, AC-14 | `models/settings/energy_tariff.go`, `cache.go`, `internal/api/system_energy_tariff.go`, `internal/hub.go`, `docs/api/openapi.yaml` | Go unit tests (`system_energy_tariff_test.go`, `energy_tariff_test.go`, cache tests); OpenAPI lint |
| FR-02 / AC-01–AC-06 | `EnergyTariffSection.vue`, `sections.ts`, `energy-tariff.service.ts`, `uk-price-cap.ts`, global search | sections/policy tests, service tests, `e2e/Settings.spec.ts` desktop/mobile, mock route tests |
| FR-03 / AC-07–AC-12 | `domain/power/tariff.ts`, `utils/currency.ts`, `PowerLens.vue`, `contracts/energy-tariff.ts`, hub-state getter | tariff domain tests, contracts tests, `e2e/PowerLens.spec.ts` desktop/mobile, build/lint |
| FR-04 | mock server, docs, tests | `routes.test.mjs`, relevant Jest/Playwright suites |

## Constitution check

| Rule | Design evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Outcomes/acceptance in spec; this plan; ADR-001 | PASS | pending checks |
| NH-02 | Read-only cost display; no device commands, automations or offline queueing; missing data never zero | PASS | pending |
| NH-03 | Save/delete routes protected + rate-limited + bounded body; no secrets; no external calls/household persistence | PASS | pending |
| NH-04 | Settings config + HTTP contract + appConfig broadcast documented; ownership boundary follows settings/notify pattern; ADR-001 | PASS | pending |
| NH-05 | Unit/handler/domain/service/e2e coverage mapped above; exact commands recorded in tasks | PASS | pending |
| NH-06 | Dated editable presets with source labels; partial/missing data preserved; tariff in backups; destructive delete confirmed; restart clears invalid config with warning | PASS | pending |
| BE-01 | Handler validates/adapts and delegates to settings cache; no goroutines/timers | PASS | pending |
| BE-03 | No new concurrency; cache lock pattern preserved | PASS | pending |
| BE-04 | No metrics schema changes; JSON field additive/optional; startup backfill/clear documented | PASS | pending |
| BE-05 | Auth/errors/success documented in OpenAPI; bounded error categories | PASS | pending |
| FE-01 | Shared state via Vuex hub module; presentation/domain services separated | PASS | pending |
| FE-02 | `contracts/energy-tariff.ts` validates ingress/save response; mock server updated | PASS | pending |
| FE-03 | Explicit loading/failed/offline/partial/mixed states; no optimistic cost | PASS | pending |
| FE-04 | Labelled controls, keyboard paths, aria-live/status, desktop+mobile e2e; confirmation before remove | PASS | pending |
| FE-05 | No secrets/browser persistence; authenticated API helper; only tariff settings stored in hub | PASS | pending |

## Versioning

New user-visible capability → MINOR bump: `frontend/package.json` (single version source)
and lockfile root are `3.31.0`; the PR description records the bump and reason.

## Verification commands

- Backend: `go test ./models/settings/... ./internal/api/... ./internal/...`, `go build ./...`,
  `go test -race ./models/settings/... ./internal/api/...`.
- Frontend: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, targeted Playwright specs (`PowerLens`, `Settings`,
  `GlobalSearchDialog` desktop/mobile where tagged), mock `node --test tools/server/routes.test.mjs`.
- OpenAPI: `npx --yes @redocly/cli@2.92.0 lint docs/api/openapi.yaml` (if network/tool available).

## Risks and out-of-scope debt

- Preset figures become stale after their effective period; they are dated, editable and
  require future data updates; no scraping or automatic refresh.
- TOU intervals spanning multiple rates use a duration-weighted assumption and are disclosed;
  no interval-level meter data is invented.
- Historical tariff versions, export/SEG, gas, cost backend aggregation and fetched providers
  remain future work.
