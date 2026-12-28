# Tasks: Energy tariff settings and Power-lens cost estimates

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Implementation

- [x] T001 Backend settings model: `energy_tariff.go` types, validation/normalization, overlap
      checks; cache field, clone, startup backfill/clear, `SaveEnergyTariff`/`LoadEnergyTariff`.
- [x] T002 Backend HTTP handlers + wiring: `system_energy_tariff.go`, hub option/routes,
      appConfig broadcast, bounded errors; OpenAPI paths/schemas.
- [x] T003 Frontend types/contracts/utils: tariff types, `contracts/energy-tariff.ts`,
      `utils/currency.ts`, `hub.energyTariff` parsing/getter/mutation, appConfig default.
- [x] T004 Frontend domain: `domain/power/tariff.ts` validation/time segments/cost/formatting;
      `domain/power/uk-price-cap.ts` bundled dated presets; service `energy-tariff.service.ts`.
- [x] T005 Settings UI: `EnergyTariffSection.vue`, sections registry/icon/search, form
      validation/offline/ready/save/remove confirmation.
- [x] T006 Power lens: cost summary/per-sensor costs/partial+estimated notes/setup link.
- [x] T007 Mock server + docs: POST/DELETE mock routes, state default, README bullet.

## Verification and evidence

- [x] T008 Go tests: model validation/overlap, cache persistence/clear/invalid backfill, API
      handler auth-body/validation/errors/broadcast covering AC-13/14; run gofmt/go test/build/
      race on affected packages.
- [x] T009 Frontend unit tests: tariffs validation/cost flat/TOU/partial; presets; contracts;
      service; store getter; sections/search; mock route tests.
- [x] T010 Browser tests: extend Settings.spec (section, UK preset save/load, manual/TOU,
      validation, removal, mobile) and PowerLens.spec (no tariff CTA, flat cost, TOU cost,
      partial/offline); run desktop relevant specs and mobile where tagged.
- [x] T011 Docs/OpenAPI lint and final diff/constitution review; record passed/failed/unrun
      checks and any follow-up debt.


## Verification evidence (2026-12-28)

- `go test` package list (excluding inaccessible `backend/data`): all pass. `go test -race
  ./models/settings/... ./internal/api/...`: pass. `go vet` + `go build` over non-test package
  list: pass. Plain `go test ./...` / `go build ./...` fail before compiling with
  `open data/device-providers: permission denied` (environment-owned fixture directory).
- `npm test -- --runInBand` affected suites (power domain, currency utility, energy-tariff
  contract/service, hub contract, hub-state store, settings sections, global search):
  12 suites / 94 tests pass.
  Full Jest run: 207 suites pass, 6 unrelated pre-existing failures under Node 18/ICU
  (`File is not defined`, date-format comma differences, `crypto.randomUUID` descriptor).
- `npm run lint` (0 errors, existing warnings), `npm run build`, `npm run type-check:e2e`: pass.
- Playwright desktop: full `PowerLens.spec.ts` (9 passed), full `Settings.spec.ts` (13 passed),
  `layout.spec.ts` overflow + axe (2 passed), `GlobalSearchDialog.spec.ts` (14 passed, 1
  skipped narrow-only test on desktop). Playwright mobile (`@responsive` energy tariff and
  Power-lens cost cases): 6 passed.
- `node --test tools/server/routes.test.mjs`: 10 passed using the installed `ws` package as a
  `WebSocket` global preload because the environment runs Node 18 (repo `.nvmrc` is 24).
- OpenAPI lint (`@redocly/cli@2.92.0`): valid, existing warning baseline (133 warnings).
- Version bumped `3.30.0` → `3.31.0` (MINOR: new user-visible capability) in
  `frontend/package.json` and lockfile root.
- Live hardware/manual tablet checks: not run (per repository rule, no household devices).
