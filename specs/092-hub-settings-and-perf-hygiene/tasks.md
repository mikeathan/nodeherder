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

## Review follow-ups

- [x] T040 — Move display-zone application from mutations to a store subscriber; test replay
  mutation purity and reset/clear behaviour in `hub-state/index.test.ts`; IDs: FR-06, AC-16.
- [x] T041 — Validate `MQTT_BASE_TOPIC` and saved timezone/base-topic values with safe fallbacks;
  tests in `models/settings/cache_test.go`; IDs: FR-01/FR-03.
- [x] T042 — Remove the optimistic `setHubSettings` commit; the `appConfig` broadcast is the
  authoritative update; IDs: FR-01, FE-03.
- [x] T043 — Reload automations only when the timezone changes; IDs: FR-01.
- [x] T044 — Replace the known-topic slice with a map under `RWMutex`; IDs: FR-04/PERF-05.
- [x] T045 — Single owners: `settings.FallbackHubTimezone`, `settings.DefaultMQTTBaseTopic`,
  `DEFAULT_MQTT_BASE_TOPIC` and `useHubTimezone`; IDs: NH-04.
- [x] T046 — Settings-form edited flag, help copy and `aria-describedby`; IDs: FE-03/FE-04.
- [x] T047 — Remove unused `formatSmartDate`; IDs: NH-01.
- [x] T048 — Make TLS/remove-topic/base-topic tests deterministic; IDs: NH-05.
- [x] T049 — Correct programme-doc statuses for PERF-08 and FEUI-07 partial coverage.
- [x] T050 — MCP explicit range: optional `from`/`to`, hub-zone parsing, pair/order/limit
  validation, explicit-range precedence, hub-zone `today`/`yesterday`; IDs: FR-08,
  AC-20…AC-24; tests in `internal/mcp/{intent,tools,timescope,resources}`; range offsets,
  hub-zone scopes, date-only boundaries, pair/order/limit failures and tool validation pass.
- [x] T051 — Zone calendar helper for start-of-day, calendar-day addition and
  `datetime-local` conversion with DST gap/overlap handling; IDs: FR-09, AC-25;
  tests in `src/__tests__/domain/datetime/zone-calendar.test.ts` cover London/New York/
  Kathmandu, DST gap/overlap and skipped midnight.
- [x] T052 — Hub-zone history ranges: Today/Yesterday, custom inputs, daily buckets;
  IDs: FR-09, AC-25; tests `src/__tests__/domain/history/range.test.ts` and `stats.test.ts`
  plus the non-hub `timezoneId` DeviceMetrics browser flow.
- [x] T053 — Remaining household time surfaces: panel, spatial, banners, relative-time
  title, observation focus, integration timestamps and chart ticks; IDs: FR-10, AC-26;
  panel/home/wireless/browser suites
  and component type-check pass.
- [x] T054 — Chart options accept the zone and depend on it; IDs: FR-10, AC-27; Jest options
  test plus a non-hub `timezoneId` DeviceMetrics flow; chart options re-render from the
  zone dependency.
- [x] T055 — Low-risk cleanup: validate MQTT TLS before starting the event hub, log the
  invalid hub timezone after releasing the schedule lock, reject an invalid MCP range before
  device resolution, and remove an unused composable return.
- [ ] T056 — Remaining low-risk cleanup: router registration after serve and dropped-topic
  `LastMessageAt` semantics.
- [x] T057 — Second review pass: the hub-settings status now waits for the `appConfig`
  confirmation (a rejected save no longer reads as applied), a fully skipped calendar date
  resolves to the next existing date, custom-range inputs link to the zone hint, and the new
  zone parameters are documented; IDs: FR-01, FE-03, FR-09, AC-25.

## Handoff

- [x] T030 — Backend: `go build ./...` PASS; `go vet ./...` PASS; `go test ./... -count=1` PASS
  (after review follow-ups); affected `-race` packages PASS (`mqtt`, `controllers`, `api`, `utils`,
  `automations`, `settings`, `mcp`). One earlier `internal/services` failure was transient and
  passed on rerun.
- [x] T031 — Frontend: `npm ci` PASS; Jest PASS with Node 24 (175 suites / 1195 tests after the
  follow-up tests; Node 18 cannot run the ICU/File suites); `npm run lint` PASS (0 errors);
  `npm run build` PASS under Node 24; `npm run type-check:e2e` PASS.
- [x] T032 — Browser: full desktop suite PASS 231 / 9 skipped / 0 failed and full mobile suite
  PASS 240 / 0 failed. `Settings.spec.ts` and `DeviceMetrics.spec.ts` pass 6/6 and 14/14 per
  project. The suites now run on Linux because the formerly hard-coded screenshot paths and the
  logger disconnect race are fixed (T059/T060). Running desktop and mobile projects in one
  command can race the shared mock’s hub settings; run projects separately as the repository
  commands do.
- [x] T033 — Docs updated (`docs/improvement-plans` README/03/04/09, `docs/setup.md`); MINOR bump
  `frontend/package.json` 2.2.0 → 2.3.0.
- [x] T034 — Final diff review complete; findings fixed in T040–T057 and recorded in `plan.md`.
- [x] T058 — Verified the review findings: `TestIntentHandler_InvalidRangePrecedesResolution`
  fails when the early range check is removed, the skipped-date zone test fails against a
  UTC-midnight fallback (both restored after the check), and the explicit-zone unit tests pass.
  The named browser specs were re-run on both projects, and the full desktop and mobile suites
  are green after T059/T060.
- [x] T059 — Replaced the `ConnectionsPage` spec's hard-coded `/private/tmp` screenshot paths with
  `testInfo.outputPath`, so the browser suite writes into `test-results/` and passes on any host
  instead of only macOS.
- [x] T060 — Hardened `LoggerSettings.spec.ts`: the disconnect test closed a socket handle that
  mount could arm after the test reached it, so the close silently no-opped. It now waits for the
  intercepted socket; verified with an injected 1.5 s connect delay, then re-run without it.
- [x] T061 — CI repair: the shared display formatters now force a 24-hour clock (an en-US runner
  rendered "10:00 AM" against the 24-hour assertions), `formatLocalDateTime` uses the same cycle
  and lost its duplicated doc comment, and the two new lint findings are cleared (unchecked
  `wsConn.Close` and gosec G304 on the operator-supplied CA path). Verified with
  `LC_ALL=en_US.UTF-8` Jest and browser runs plus `golangci-lint --new-from-patch`.
