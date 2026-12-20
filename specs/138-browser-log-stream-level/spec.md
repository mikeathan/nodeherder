# Spec: Browser log stream follows the hub log level

ID: 138 | Status: Implemented (local checks) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 | Components: backend, frontend

## Problem, scope, exclusions

Users enable **Logs → Logs & diagnostics → Send hub logs to this browser**, set
**Minimum level** to `debug`, and still see an empty **Logs** page. The hub writes debug
messages locally, but the remote log hook applies a separate, hidden browser floor
(`warning` unless `LOG_STREAM_LEVEL` is set), so info/debug entries never reach the browser.
Deployed 3.20.0 evidence: backend logs show `Remote logger enabled: true, level: debug` and
subsequent `[DEBUG] WebSocket` lines while the Logs page shows `No logs yet`; the backend
environment has no `LOG_STREAM_LEVEL`.

One logger level should govern both hub output and the browser stream. The **Minimum level**
control already defines what the hub emits; the browser should receive exactly those entries
while remote logging is enabled.

In scope: backend remote-logger filtering and configuration docs; logger settings copy;
Logs empty-state explanation. Out of scope: replaying historical logs, changing the
1,000-message browser buffer, changing log archive download, changing log message schema,
or adding per-tab stream settings.

## Scenarios and acceptance

### US-01 — One log level controls hub logs and browser stream (priority P1)

Independent verification: `backend/utils/logger_test.go`,
`backend/internal/controllers/hub-controller_test.go`, and affected browser specs.

- AC-01: Given the hub minimum level is `info` and remote logging is enabled, when debug,
  info, warning and error entries are logged, then the browser stream receives info, warning
  and error entries and not debug.
- AC-02: Given the user changes the hub minimum level to `debug` in Settings, when a debug
  entry is subsequently logged, then it streams to the browser; trace entries remain
  filtered by the same level.
- AC-03: Given the hub minimum level is `warning`, when info, warning and error entries are
  logged, then only warning and error entries stream.
- AC-04: Given a legacy `LOG_STREAM_LEVEL` environment variable is present, when remote
  logging is enabled, then it does not impose a separate browser floor; the configured hub
  minimum level still controls the stream and one bounded deprecation warning is logged,
  even when the configured hub minimum level is `error` or `fatal`.
- AC-05: Given remote logging is disabled, when entries are logged, then no browser log
  frames are sent until remote logging is enabled.
- AC-06: Given the Logs page is empty, then the empty state states that streaming is off
  when remote logging is disabled, or names the hub minimum level that new messages must
  meet when streaming is enabled. Logger settings help states that the browser stream
  follows the minimum level.

## Requirements and success

- FR-01: The configured hub logger level (`hub.logger.level`) MUST be the single threshold
  for both local hub logs and the remote browser log stream; acceptance: AC-01…AC-03.
- FR-02: The remote logger MUST NOT maintain a separate level threshold or read
  `LOG_STREAM_LEVEL` as a filter; if the legacy variable is set, the hub MUST ignore it and
  log one bounded warning at hook registration regardless of the configured log level;
  acceptance: AC-04.
- FR-03: Saving logger settings MUST apply the selected level and enabled state to
  subsequent log entries without a restart; acceptance: AC-02, AC-05.
- FR-04: Logger settings and Logs empty-state copy MUST explain the single-level behavior;
  acceptance: AC-06.
- FR-05: The existing `logger` WebSocket event schema, browser 1,000-message bound and
  local Logs-page filtering MUST remain unchanged; acceptance: AC-01, AC-05.
- NFR-01: No new logs, payload fields, persistence, or household data exposure is added;
  the hub's configured level already gates emitted entries before the remote hook.
- SC-01: A settings save to `debug` followed by a debug log produces a browser `logger`
  frame with level `debug`; verified by backend unit/integration tests and frontend copy
  checks.

## Entities and external interfaces

- `hub.logger` (`LoggerConfig`) keeps `{ enableRemoteLogger: boolean, level: string }`; no
  wire or persistence change.
- WebSocket `logger` event keeps `{ level, message, timestamp }` (millisecond epoch);
  entries emitted at or above the hub's configured logger level are streamed when remote
  logging is enabled.
- `LOG_STREAM_LEVEL` is retired; existing deployments that set it are ignored with one
  startup warning. No migration is required.

## Questions and assumptions

- Q1 — Should `LOG_STREAM_LEVEL` remain as an optional override? Resolution: No. Keeping a
  second threshold caused this failure; the Settings minimum level is the single source of
  truth. Existing occurrences are ignored and reported once.
- Q2 — Is the backend local level applied before hooks? Resolved in code: logrus filters
  by logger level before invoking hooks, so the remote hook can forward every entry it
  receives.
- Assumption: deployments relying on the old default warning floor can choose `warning`
  in Settings; no real household device is required for verification.
