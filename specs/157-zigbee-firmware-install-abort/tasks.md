# Tasks: Zigbee firmware update install and abort

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented locally — checks recorded; maintainer review pending | Updated: 2026-12-29

- [x] T001 Add transient `FirmwareUpdateRequest` summary overlay + clone helpers and clear stale check metadata when installed version changes.
- [x] T002 Extend firmware service with install/abort eligibility, battery safeguard, one-update coordination, timeouts, response correlation and overlay callbacks.
- [x] T003 Allow-list update/abort response topics, route through controller handlers, wire hub service send/list/overlay callbacks and shutdown.
- [x] T004 Add authenticated POST `/api/zigbee/firmware/update` and `/update/abort` with strict body, CSRF/Origin/header, error mapping, CORS and tests.
- [x] T005 Extend frontend types/contracts/service/domain, FirmwareRow install/abort confirmations/progress/errors and read-only device page overlay.
- [x] T006 Extend mock server with simulated install/progress/abort and browser tests (desktop/mobile battery/confirmation flow).
- [x] T007 Update OpenAPI/API README/WebSocket docs and README feature copy.
- [x] T008 Run Go/Jest/lint/build/E2E/OpenAPI checks and record results.
