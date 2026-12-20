# Tasks: Device availability liveness from Zigbee2MQTT

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm affected paths, existing availability monitor and spec
  102/111/121/122 constraints; record spec, ADR and plan before production edits;
  IDs: NH-01, NH-04; done: spec/ADR/plan/tasks created before backend edits.

## Coverage and implementation

- [x] T002 — Add model availability parser and table tests;
  IDs: FR-02, AC-10; done: `models/devices/availability.go` + `availability_test.go`
  cover documented JSON, legacy tokens, malformed/unknown/empty/wrong types.
- [x] T003 — Add MQTT availability callback/routing and update/extend MQTT tests;
  IDs: FR-01, AC-09; done: `OnDeviceAvailabilityHandler` routes known
  `<device>/availability` only to the dedicated callback; unknown devices and
  state separation covered, including a device name ending in `/availability`.
- [x] T004 — Add lifetime liveness method, broker-managed authority, processor
  creation for pre-state availability and tests; IDs: FR-03..05, AC-01..08; done:
  online/offline/heartbeat/duplicate, expose `state` preservation, no
  state/metrics/automation callbacks, pre-state online then normal Update, and
  broker-managed local-timeout suspension tests pass.
- [x] T005 — Wire controller availability ingest/handler and integration test for
  persistence, broadcast, no-expose/no-automation/no-metrics and unknown/disabled
  handling; IDs: FR-03, AC-01, AC-02, AC-05, AC-08, AC-11; done:
  `IngestDeviceAvailability` → ingress/device lane → handler → processor →
  lifetime; hubharness test proves real MQTT-to-store path and rejected frames.
- [x] T006 — Update `specs/README.md` and record evidence; IDs: NH-01/NH-05; done.

## Handoff

- [x] T007 — Verification with Go toolchain: explicit backend package set
  (`. ./configs/... ./internal/... ./mocks/... ./models/... ./repository/...
  ./store/... ./testing/... ./utils/...`) passes `go test`, `go build` and
  `go vet`; `go test -race ./internal/mqtt/... ./internal/controllers/...
  ./internal/services/... ./models/devices/...` passes. Literal `go test ./...`
  cannot expand because ignored runtime `backend/data/device-providers` is
  unreadable by the workspace user; no runtime data was touched.
- [x] T008 — Review diff for NH-02/BE-02/BE-03, GoDoc/comments and stale
  assumptions; done: availability stays separate from state, metrics and
  automations; unknown names cannot create devices; broker-managed flag is
  session-only and unmanaged devices keep the existing timeout; no unresolved
  findings.
