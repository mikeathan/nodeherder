# Plan: Device availability liveness from Zigbee2MQTT

Spec: [spec.md](spec.md) | ADR: [adr-001](adr-001-broker-availability-authority.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed paths:

- `backend/internal/mqtt/mqtt.go`: wildcard handler sanitizes `<base>/...`, drops
  `/set`, `/get` and unknown topics; `known/availability` is currently dropped by
  `TestWildcardDropsEchoesAndUnknownTopics`.
- `backend/internal/controllers/hub-controller.go`: `route` resolves handlers and
  submits to device lanes keyed by topic/device name; availability transitions use
  `handleDeviceAvailabilityChanged` to broadcast, persist and invalidate cache.
- `backend/internal/controllers/handlers.go`: bridge and device handlers.
- `backend/internal/services/device_lifetime.go`: `Seed`/`Update` own state and
  start a per-device `last_seen` availability monitor; `ProviderOffline` is the
  existing liveness-only pattern; `resetAvailabilityTimer` and
  `startAvailabilityMonitoringLocked` own the timeout worker.
- `backend/internal/services/device_processor.go`: lazily creates one
  `DeviceLifetimeService` per device; availability may arrive before any state
  report for a registered bridge placeholder.
- Frontend already consumes `device.availability` and `device.last_seen` from
  `deviceUpdated`; no frontend change is required.

Design:

1. **Model parser** (`models/devices/availability.go`): `ParseReportedAvailability`
   accepts JSON `{state: online|offline}` and trimmed/lowercased plain legacy
   tokens; rejects empty/malformed/unknown/extra-type input with a bounded error.
2. **MQTT routing** (`internal/mqtt/mqtt.go`): add optional
   `OnDeviceAvailabilityHandler(func(deviceName string, payload []byte))`. In
   `messagePubHandler`, after `set`/`get` filtering, detect suffix `/availability`
   and forward only when the base name is accepted by `TopicAuthority`; call the
   availability handler (if set) and return without invoking the normal message
   handler. Nil authority / unknown base names drop. `KnowsTopic` reports
   availability topics as accepted when their base is known. Unknown/bridge/set/get
   behavior stays unchanged.
3. **Controller lane** (`hub-controller.go`, `handlers.go`): type-assert the MQTT
   client for `OnDeviceAvailabilityHandler` at registration and call
   `IngestDeviceAvailability(friendlyName, payload)`. That submits to the ingress
   lane, then submits an availability handler closure to the existing device lane
   keyed by the friendly name (same key as state reports, preserving order). The
   handler parses the payload and calls `DeviceProcessor.ApplyDeviceAvailability`.
4. **Lifetime** (`device_lifetime.go`, `device_processor.go`):
   - Add `brokerAvailability bool` guarded by `monitorMu`. It starts false per
     lifetime and is set when a valid availability frame is applied.
   - Update `startAvailabilityMonitoringLocked`/`resetAvailabilityTimer` to no-op
     (and stop any worker) when broker-managed.
   - Add `ApplyDeviceAvailability(state)` on `DeviceLifetimeService` returning
     whether an availability update was emitted. Online: set `last_seen` from
     `d.clock.Now().UTC()`, set availability online, mark broker-managed, stop
     local monitor, emit `UpdatePackage{Id, LastSeen, Availability:online}` via
     `OnDeviceAvailabilityChanged`, and republish spatial targets if mapped.
     Offline: if already offline mark managed/stop monitor and return false;
     otherwise set offline, clear publisher/spatial, emit `UpdatePackage` with
     preserved `last_seen` and offline availability. Neither path calls
     `OnDeviceUpdated`, `OnDeviceAutomationTriggered`, or
     `OnDeviceMeasurementsUpdated`, and neither touches exposes.
   - `DeviceProcessor.ApplyDeviceAvailability(friendlyName, state)` resolves an
     existing registered MQTT device through the registrar; ignores provider
     devices, disabled devices and unknown names; reuses an active lifetime or,
     on the serialized device lane, creates one (not in `creating` state) so a
     first-ever availability message can make a registered placeholder online.
5. **Tests**: model parser table tests; MQTT tests for known/unknown availability
   and separation from state handler; lifetime tests for online/offline/duplicate/
   disabled/provider/no-state-first/local-timeout-authority/no-automation/no-metrics
   and expose `state` preservation; processor test for unknown name; controller
   integration test using an availability-capable MQTT stub to assert ordered
   ingest, broadcast snapshot, persistence and untouched device state.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 133 ACs, ADR and plan recorded before production edits | PASS | PASS |
| NH-02 | Availability is liveness-only: availability + last_seen; no exposes, commands, metrics or automation inputs; online/offline separately specified | PASS (plan) | PASS (unit + controller/lane tests) |
| NH-03 | Existing MQTT broker trust boundary; unknown topics dropped, payload validated before state change, no new access | PASS (plan) | PASS |
| NH-04 | Existing MQTT/controller/service/store boundaries; ADR records alternatives; no dependency or schema change | PASS | PASS |
| NH-05 | Pure parser tests, MQTT/lifetime/controller tests, race tests, full Go suite/vet/build | PASS (plan) | PASS (local checks below) |
| NH-06 | No destructive behavior, no storage format change; offline preserves values/last_seen; in-memory flag resets on restart | PASS | PASS |
| BE-01 | Parse in model, transport routing in MQTT/controller, rules in lifetime; unit tests use fakes | PASS | PASS |
| BE-02 | Separate availability path; repeated online/offline, disabled, seed/update and automation/metric paths verified | PASS (plan) | PASS (lifetime + integration tests) |
| BE-03 | Reuses ingress/device/lane + monitorMu lifecycle; no new goroutines/subscriptions; race tests on affected packages | PASS (plan) | PASS (race run) |
| BE-04 | No storage/query/config default change | N/A | N/A |
| BE-05 | No API/assistant contract change | N/A | N/A |

## Contracts, data, rollout

- Inbound MQTT: `<base>/<friendly>/availability` with documented JSON or legacy
  exact tokens. Unknown device names are not accepted; no wildcard subscription
  change.
- Outbound WS: existing `deviceUpdated` availability snapshot fields
  (`availability`, `last_seen`); no new fields.
- Persistence: existing device store snapshot; no schema change. Broker-managed
  liveness is session memory.
- Rollback: revert backend source/spec diff; no migration needed.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-09 | `internal/mqtt/mqtt.go`, `mqtt_test.go` | MQTT wildcard routing: known availability callback, unknown/base filtering, state separation, no handler drop | PASS (all `internal/mqtt` tests) |
| FR-02/AC-10 | `models/devices/availability.go`, `availability_test.go` | Table tests valid JSON/legacy, malformed, unknown, empty, wrong types | PASS (5 valid + 16 invalid cases) |
| FR-03/AC-01,05,08,11 | `internal/controllers/hub-controller.go`, `handlers.go`, controller tests | Integration test: online/offline ingest, broadcast, persistence, no state/automation mutation; unknown/disabled/provider ignored | PASS (`TestBridgeAvailabilityUpdatesLivenessWithoutTouchingState`) |
| FR-04/AC-01..07 | `internal/services/device_lifetime.go`, `device_processor.go`, service tests | Unit tests: online, heartbeat, offline, duplicate, expose `state`, no callbacks, first-before-state, pre-state online then Update | PASS (5 new lifetime tests) |
| FR-05/AC-04,08 | lifetime tests | Local timeout expires unmanaged device; broker-managed stays online; restart/new lifetime falls back | PASS (broker-managed 1.2s guard; existing timeout tests unchanged) |
| NFR-01/02,SC-01 | affected backend packages | `go test ./...`, `go vet ./...`, `go build ./...`, `go test -race` on mqtt/controllers/services/models | PASS (explicit package set; see tasks for data-dir permission note) |

## Debt, risks, exceptions

- Risk: broker stops publishing offline after being marked managed. Mitigation:
  session-only flag, documented ADR consequence, hub restart restores fallback;
  follow-up could add stale-check policy if observed.
- Risk: retained online replay from broker after hub reconnect. Treated as
  current bridge state (same as retained bridge/devices); availability online
  refreshes last_seen at receipt.
- Risk: lane ordering between availability and state. Mitigation:
  `deviceLaneKey` gives availability and state the same friendly-name lane key,
  covered by the controller integration test and race run.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Implemented and verified with local backend checks; maintainer review remains
pending. The explicit package set was used for full-suite/vet/build because the
ignored runtime `backend/data/device-providers` directory is unreadable by the
workspace user and makes `./...` pattern expansion fail. No runtime data or
device configuration was modified.
