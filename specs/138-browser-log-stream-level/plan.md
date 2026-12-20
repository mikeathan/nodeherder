# Plan: Browser log stream follows the hub log level

Spec: [spec.md](spec.md) | Status: Implemented (local checks) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0; backend 1.0.0; frontend 1.0.0

## Context and design

Current behavior (observed): `utils.RemoteHook` stores its own `levels` slice, defaulting
to warning-or-above and populated from `LOG_STREAM_LEVEL` at registration. The local
logrus logger separately applies `LoggerConfig.Level` through `utils.SetLogLevel`. Thus
`debug` in Settings widens local logging but not the browser stream. The remote hook's
`Fire` method filters again even though logrus only calls hooks for entries already
enabled by the logger's level.

Smallest design: remove the remote hook's independent level filter and environment
configuration. `RemoteHook.Fire` forwards every entry logrus delivers while the hook is
enabled and configured. `RemoteLoggerTask.Start` already applies
`EnableRemoteLoggerHook` and `SetLogLevel` on startup and after `SaveLoggerConfig`
(reloadTasks), so settings changes continue to take effect immediately. At
`RegisterRemoteLoggerHook`, if `LOG_STREAM_LEVEL` is non-empty, emit one bounded warning
that it is ignored; the warning writes through the shared formatter/output without the
configured level filter so it is visible even when the hub level is `error` or `fatal`.
The variable no longer changes filtering.

Frontend: update `LoggerSettings.vue` help text and `ConsoleViewer.vue` empty-state copy
to explain that the browser stream follows the hub minimum level and whether remote
streaming is off. No Vuex/WS contract change is needed; `hub/logger` already exposes the
current settings.

Affected paths: `backend/utils/logger.go`, `backend/utils/logger_test.go`,
`backend/internal/controllers/hub-controller_test.go` (regression for saving `debug`),
`frontend/src/components/hub/settings/LoggerSettings.vue`,
`frontend/src/components/hub/console/ConsoleViewer.vue`,
`frontend/e2e/ConsoleViewer.spec.ts`, `frontend/e2e/LoggerSettings.spec.ts`, and logger
documentation in `docs/setup.md`, `docs/operations.md`,
`docs/api/websocket-events.md`, `backend/README.md`, and
`docs/improvement-plans/03-performance.md`.

Alternatives considered:

- Keep the hook filter but default it to `info`: rejected because it still creates a
  second source of truth that disagrees when Settings is changed.
- Have the hook read `LoggerConfig.Level`: rejected because logrus already filters before
  hooks; duplicating the threshold adds state and races without benefit.
- Keep `LOG_STREAM_LEVEL` as an optional override: rejected to restore one configured
  level; a one-time warning protects operators upgrading with the variable still set.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks record reproduction, expected behavior and traceability before code | PASS (artifacts) | PASS (local) |
| NH-02 | Logging only; no device state, command, automation or dedup behavior changes | N/A (no device semantics) | N/A |
| NH-03 | No new entry points, secrets or payload fields; existing log content unchanged | PASS (design) | PASS (local) |
| NH-04 | Logger settings and WS `logger` schemas unchanged; retired env documented with warning | PASS (design) | PASS (local) |
| NH-05 | Backend unit/integration regressions, frontend targeted Jest/lint/build, affected Playwright; real checks recorded | PASS (plan) | PASS (local) |
| NH-06 | No persistence/background lifecycle changes; existing hook enable/disable and buffer bounds unchanged | PASS (design) | PASS (local) |
| BE-01 | Filtering remains in logger utility; controller/settings boundaries unchanged | PASS (design) | PASS (local) |
| BE-03 | Existing mutex/atomic hook synchronization retained; race test on `utils` | PASS (design) | PASS (local) |
| BE-04 | No config default change to persisted settings; legacy env behavior documented | PASS (design) | PASS (local) |
| BE-05 | No route or error contract change | N/A | N/A |
| FE-01 | Uses existing Vuex `hub/logger` getter and component-local copy | PASS (design) | PASS (local) |
| FE-02 | No API/WS payload or contract changes | PASS (design) | PASS (local) |
| FE-03 | Empty state distinguishes streaming off vs enabled level; no retries or optimistic state added | PASS (design) | PASS (local) |
| FE-04 | Copy-only changes preserve accessible labels, controls and responsive layout | PASS (design) | PASS (local) |
| FE-05 | Logs remain in-memory browser state; no new persistence or bundle secrets | PASS (design) | PASS (local) |

## Contracts, data, rollout

- No HTTP/WS/MQTT/MCP schema or persistence change. `logger` frames continue to use
  `{ level, message, timestamp }`.
- `LOG_STREAM_LEVEL` is retired. Deployments with it set receive one warning and should
  remove it; `hub.logger.level` in Settings controls the stream.
- Version bump: **PATCH** — bug fix correcting the browser stream to follow the existing
  minimum-level setting; no required configuration migration.
- Rollback: previous binary reads the same `LoggerConfig`; behavior returns to the old
  hidden warning floor.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-04 | `backend/utils/logger.go`, `backend/utils/logger_test.go`, `backend/utils/logger_internal_test.go` | `go test ./utils/...`, `go test -race ./utils/...`; level transitions, legacy env ignore, and unfiltered warning regressions | PASS (local, 2026-12-20): level transitions stream info/debug/warning/error exactly as configured; legacy env `error` no longer suppresses info; warning still writes at configured level `error`. |
| AC-02, FR-03 | `backend/internal/controllers/hub-controller_test.go`, `backend/store/tasks.go` | settings save to `debug` streams subsequent debug entries through tasks | PASS (local): `TestHubLoggerSettingsSaveStreamsDebug` streams one debug entry and suppresses trace; race targeted test passes. |
| AC-05 | `backend/utils/logger_test.go`, existing `TestEnableRemoteLoggerHook` | enable/disable emission tests | PASS (local): existing hook toggle test passes alongside new logger regressions. |
| AC-06 | `LoggerSettings.vue`, `ConsoleViewer.vue`, `frontend/e2e/ConsoleViewer.spec.ts`, `frontend/e2e/LoggerSettings.spec.ts` | targeted Jest, lint/build, affected Playwright desktop/mobile where applicable | PASS (local): targeted Jest 3 suites/20 tests; lint 0 errors; `npm run build` and `type-check:e2e` pass; Playwright ConsoleViewer + LoggerSettings 9 passed across desktop/mobile. |
| NH-04 | docs listed in context | docs review/diff check | PASS (local): stale env references removed from current setup/operations/WS/README docs; historical specs preserved. |

## Debt, risks, exceptions

- Legacy `LOG_STREAM_LEVEL` in existing deployment files is ignored; the one-time warning
  tells operators to remove it and use Settings. Users who depended on a browser noise
  floor can set the hub level to `warning`; that also narrows local logs, which is the
  documented single-level contract.
- No exceptions requested; constitutions are proposals and approvals are not claimed.

## Completion

Local checks on 2026-12-20 (Node 18.19.1 present; `.nvmrc` expects 24):

- Backend: `go test ./utils/... ./internal/controllers/... ./internal/meshmap/... ./internal/api/... ./internal/mqtt/... ./internal/ws/... -count=1` PASS; `go test -race ./utils/... ./internal/meshmap/... -count=1` PASS; targeted controller race test PASS; `go vet` on the same packages PASS; `go build ./internal/... ./models/... ./repository/... ./store/... ./utils/... ./testing/... .` PASS. Follow-up warning/isolation tests in `utils` and race pass after review.
- Frontend: targeted Jest (console/logs/commands) 3 suites, 20 tests PASS; full `npm test -- --runInBand` 195 suites passed with the 6 known pre-existing environment/locale failures (same baseline as spec 137); `npm run lint` 0 errors (existing warnings only); `npm run build` PASS; `npm run type-check:e2e` PASS; `npm run build:e2e` PASS.
- Browser: `npx playwright test e2e/ConsoleViewer.spec.ts e2e/LoggerSettings.spec.ts --project=desktop --project=mobile` 9 passed.
- No live broker or household device was contacted. No exceptions requested; maintainer approval is not claimed.
