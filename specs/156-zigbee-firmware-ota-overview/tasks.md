# Tasks: Zigbee firmware/OTA overview and manual update checks

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | ADR: [adr-001-firmware-on-device-record.md](adr-001-firmware-on-device-record.md)
Status: Implemented locally — checks recorded; maintainer review pending | Updated: 2026-12-29

## Backend

- [x] T001 Add bounded firmware summary/check model, parser/merge helpers and
      device accessors in `backend/models/devices/firmware.go` (+ tests in
      `device_test.go` / `firmware_test.go`).
- [x] T002 Extend `UpdatePackage` with optional firmware and ingest `update`
      payloads in `DeviceLifetimeService` Seed/Update without changing expose,
      availability, last-seen, automation, metrics or observation semantics;
      publish firmware-only changes through the normal device update path.
- [x] T003 Populate `otaSupported`/manufacturer/model from bridge metadata in
      `HubRegisterService.RegisterBridge` and persist when changed.
- [x] T004 Add `backend/internal/firmware` check coordinator: validation,
      per-device/hub concurrency, rate limit, timeout timers, transaction
      correlation, sanitized failures and `Close` (+ fake clock/race tests).
- [x] T005 Allow only `bridge/response/device/ota_update/check` in MQTT and
      route it through the controller to the firmware service; wire the service in
      `hub.go` (publish check request, persist/broadcast completed results, broadcast
      checking state, shutdown hook).
- [x] T006 Add authenticated `POST /api/zigbee/firmware/check` handler with CSRF/
      Origin/`X-NodeHerder-Request`, strict JSON body, error mapping and no-store
      headers; register route; CORS preflight; tests.
- [x] T007 Update `docs/api/openapi.yaml`, `docs/api/README.md`,
      `docs/api/websocket-events.md` for firmware device field and check route.

## Frontend

- [x] T008 Add firmware types and `contracts/firmware.ts` runtime parser; merge/
      validate firmware at hub-state device ingress and `deviceUpdated`; tests.
- [x] T009 Add `services/zigbee-firmware.service.ts` POST check client with
      bounded error mapping and tests.
- [x] T010 Add `domain/zigbee/firmware.ts` classification, counts, filters,
      formatting and safe source handling; tests.
- [x] T011 Add Settings → Devices → Firmware section and register it (icon,
      group, wide layout, section tests), with summary/filters/rows/check action,
      release notes/source display, empty/unknown/stale/offline states.
- [x] T012 Add read-only device-page Firmware block linking to settings.
- [x] T013 Extend mock server (`frontend/tools/server/*`) with Zigbee firmware
      fixtures and simulated check completion.
- [x] T014 Add Playwright coverage for settings and device page (desktop,
      mobile, accessibility, no batch check, failure states).

## Verification and delivery

- [x] T015 Run backend `gofmt`, `go test ./...`, `go build ./...`, `go vet ./...`
      and race tests for affected packages; record results.
- [x] T016 Run frontend tests/lint/build/type-check/e2e (affected); record results.
- [x] T017 Commit on `feat/156-zigbee-firmware-ota-overview`, bump MINOR version,
      push and open a single PR with verification notes.
