# Tasks: Hub settings and performance hygiene

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete locally

## Preparation

- [x] T001 — Read constitutions, engineering rules and SDD workflow; create branch
  `feat/092-hub-settings-and-perf` from `origin/main` (`96ee1137`); done.
- [x] T002 — Resolve assumptions (base topic restart, log level default, retained topic
  bookkeeping, font audit); recorded in `spec.md` and `plan.md`.
- [x] T003 — Complete the plan's rule check before code; recorded in `plan.md`.

## Coverage and implementation — bundle A

- [x] T010 — Settings model and cache: `hub.timezone`, `mqtt.baseTopic`, defaults, validation,
  `SaveHubSettings`; tests `models/settings/cache_test.go` (valid save, invalid values keep active,
  environment backfill, validator table).
- [x] T011 — WS `saveHubSettings` event and controller handler; tests `internal/ws/eventhub_test.go`
  (broadcast app config) and `internal/controllers/hub-controller_test.go` (persist + apply zone +
  reject invalid value).
- [x] T012 — MQTT base topic, wildcard subscription and filtering; tests `internal/mqtt/mqtt_test.go`
  (one subscription, echo/unknown filtering, remove-topic barrier, reconnect, base-topic mapping,
  race suite).
- [x] T013 — MQTT TLS env config and hub wiring; tests `internal/mqtt/mqtt_test.go` (empty, missing
  file, half pair, valid CA, cleartext rejection).
- [x] T014 — Frontend contracts/types/store and "Hub & MQTT" section; tests
  `src/__tests__/components/hub/settings/sections.test.ts`, `domain/settings/policy.test.ts`,
  `store/modules/appconfig/index.test.ts`, and the Settings browser spec (desktop + mobile).
- [x] T015 — Display-time helper and history/date formatting; tests
  `src/__tests__/utils/display-time.test.ts`, `utils/date.utils.test.ts`,
  `domain/history/format.test.ts`; DeviceMetrics browser spec desktop + mobile.

## Coverage and implementation — bundle B

- [x] T020 — Compose router/protected middleware once; test
  `internal/api/routes_test.go:TestRouterComposesMiddlewareOnce`.
- [x] T021 — Remote hook broadcasts the struct; test
  `utils/logger_test.go:TestRemoteHookBroadcastsStructuredMessage`.
- [x] T022 — Cached `hub/devices`/`hub/deviceMap` getters and hot-path migration; store/composable
  suites pass (173 suites, 1175 tests under Node 24).
- [x] T023 — Bundle/AC-19 evidence: `vite build` succeeded; largest chunks:
  `index-Co7Je9c6.js` 458.11 kB (152.65 gzip), `GroupDashboard` 250.69 kB (85.16), `chart`
  208.27 kB (71.53), `SpatialPanel` 80.54 kB (27.08), `DevicePage` 73.68 kB (25.11). All imported
  font weights are referenced (Figtree 400/500/600/700/800, Lexend 300/500), so none were removed.

## Handoff

- [x] T030 — Backend: `go build ./...` PASS; `go vet ./...` PASS; `go test ./...` PASS except one
  transient `internal/services` failure that passed on rerun; affected `-race` packages PASS
  (`mqtt`, `controllers`, `api`, `utils`, `automations`, `settings`).
- [x] T031 — Frontend: `npm ci` PASS; `npm test -- --runInBand` PASS with Node 24
  (173 suites / 1175 tests; Node 18 cannot run the ICU/File suites); `npm run lint` PASS
  (0 errors); `npm run build` PASS under Node 24; `npm run type-check:e2e` PASS.
- [x] T032 — Browser: `Settings.spec.ts` desktop + mobile PASS (6 each), `DeviceMetrics.spec.ts`
  desktop PASS (13) and mobile PASS (13), `layout.spec.ts` desktop PASS (5).
- [x] T033 — Docs updated (`docs/improvement-plans` README/03/04/09, `docs/setup.md`); MINOR bump
  `frontend/package.json` 2.2.0 → 2.3.0.
- [x] T034 — Final diff review in progress; findings recorded in the summary.
