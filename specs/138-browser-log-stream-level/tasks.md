# Tasks: Browser log stream follows the hub log level

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

Each task maps to requirement/acceptance IDs or a constitutional gate.

## Preparation

- [x] T001 — Record reproduction and expected single-level behavior in `spec.md`; IDs: AC-01…AC-06; done: spec drafted with keystroke/env evidence.
- [x] T002 — Check applicable NH/BE/FE rules in `plan.md`; IDs: NH-01…NH-06; done: constitution check recorded.

## Coverage and implementation

- [x] T003 — Replace old stream-floor tests in `backend/utils/logger_test.go` with regressions for level-following and legacy env warning/ignore; IDs: AC-01…AC-04; done: pre-fix failures reproduced then fixed tests pass (`TestRemoteLoggerFollowsConfiguredLogLevel`, `TestRemoteLoggerIgnoresLegacyStreamLevel`).
- [x] T004 — Remove independent remote level filtering in `backend/utils/logger.go` and document the single-level contract; IDs: AC-01…AC-05, FR-01, FR-02, FR-05; depends: T003; done: `go test ./utils/...` and race pass.
- [x] T005 — Add settings-save regression proving `debug` streams after save; IDs: AC-02, FR-03; depends: T004; done: `TestHubLoggerSettingsSaveStreamsDebug` passes in controllers suite and targeted race.
- [x] T006 — Update logger settings/Logs empty-state copy in `frontend/src/components/hub/console/ConsoleViewer.vue` and `LoggerSettings.vue`; IDs: AC-06, FR-04; done: copy and Playwright tests updated/pass.
- [x] T007 — Update logger docs and remove stale `LOG_STREAM_LEVEL` control references; IDs: NH-04, AC-04; done: setup/operations/WS/README/improvement-plan updated and diff checked.

## Handoff

- [x] T008 — Run backend targeted tests, race, vet/build and frontend targeted Jest/lint/build plus affected Playwright specs; gate: NH-05; done: actual results recorded in plan.
- [x] T009 — Review final diff against NH/BE/FE rules and report passed/failed/unrun checks; IDs: all; done: final diff/rule review recorded in plan; known full-Jest baseline failures documented.
