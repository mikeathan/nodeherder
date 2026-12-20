# Spec: Device availability liveness from Zigbee2MQTT

ID: 133 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

NodeHerder currently ignores Zigbee2MQTT's per-device availability topic
(`<base>/<friendly_name>/availability`). Device online/offline state and the
`last_seen` timestamp therefore move only when a state report arrives, and the
local timeout eventually marks a quiet but healthy device offline. Battery
contact and motion sensors, which legitimately report state only on change, look
stopped even though Zigbee2MQTT is still receiving check-ins or availability
pings and declares the device online.

Zigbee2MQTT's availability feature (when enabled by the operator) owns per-device
liveness: it publishes a retained `online`/`offline` state to
`<base>/<friendly_name>/availability`, using Zigbee activity and its own
active/passive timeouts. NodeHerder should honour that status as liveness while
leaving state, commands, metrics and automation inputs untouched.

In scope:

- Recognise `<friendly_name>/availability` for registered MQTT devices from the
  existing wildcard subscription; no new subscription and no device creation from
  unknown availability topics.
- Validate and parse the documented availability payload; accept exact legacy
  plain `online`/`offline` tokens too. Reject anything else without state change.
- Apply `online` as a liveness heartbeat: availability `online`, `last_seen` set
  to receipt time, broker-managed liveness, UI-visible availability update and
  persistence. Apply `offline` as unavailable with `last_seen` and values
  preserved. Both are ordered on the device's existing lane with state reports.
- While a device is broker-managed, stop the local `last_seen` timeout from
  marking it offline; Zigbee2MQTT owns that decision. Devices with no
  availability message keep the existing local timeout behavior unchanged.
- Availability messages never change expose values, metrics, spatial samples or
  automation inputs, and never create a device or lifetime service duplicate.

Out of scope:

- Frontend changes, new API/WS fields, configuration defaults, or enabling
  Zigbee2MQTT's availability feature automatically.
- Provider (ESPHome/integration) availability, which remains session-owned.
- Changing state-report semantics, `last_seen` parsing on normal reports,
  run-history/automation behavior, command gating, or spec 102 restore behavior.
- Periodic polling of availability; Zigbee2MQTT publishes changes/retained state.

## Scenarios and acceptance

### US-01 — Healthy devices stay online from bridge availability (P1)

Independent verification: domain parse tests, MQTT routing tests,
`DeviceLifetimeService` tests and a controller integration test.

- AC-01: Given a registered MQTT device whose bridge availability is `online`,
  when a valid availability frame is processed, then device availability becomes
  `online`, `last_seen` advances to the receipt time, the device snapshot is
  persisted, and a `deviceUpdated` availability snapshot is broadcast. No expose
  value changes, no metrics sample is stored and no automation callback fires.
- AC-02: Given a device with an expose named `state` (or any other expose name),
  when availability payload `{"state":"online"}` arrives, then that expose keeps
  its previous value; availability never enters the state-report path.
- AC-03: Given an already-online broker-managed device, when another `online`
  availability frame arrives, then `last_seen` advances and a fresh availability
  snapshot is emitted; this remains a pure liveness update.
- AC-04: Given a device whose availability was last seen before the local
  timeout, when bridge `online` availability has been received, then the local
  timeout worker does not mark it offline. Given a device that never received
  availability, then the existing local timeout still expires it.
- AC-05: Given a registered MQTT device with no prior state report, when bridge
  `online` availability arrives, then the device becomes online with a fresh
  `last_seen` and can later accept a normal state report without losing the new
  lifetime; the state report then behaves as before.

### US-02 — Bridge offline is authoritative and non-destructive (P1)

Independent verification: `DeviceLifetimeService` and controller tests.

- AC-06: Given an online device with stored values and a recent `last_seen`, when
  bridge availability `offline` arrives, then availability becomes `offline`,
  existing values and `last_seen` are preserved, pending presentation/spatial
  output is cleared, and an availability snapshot is emitted; no automation,
  metrics or expose mutation occurs.
- AC-07: Given an already-offline device, when a duplicate `offline` frame
  arrives, then no duplicate availability callback is emitted.
- AC-08: Given a disabled device or a non-MQTT provider device, when availability
  arrives, then availability is ignored and provider/session semantics stay
  unchanged.

### US-03 — Unknown, malformed and ordering boundaries stay safe (P1)

Independent verification: MQTT tests, model parse tests and lane tests.

- AC-09: Given an availability topic for an unknown device, `/set`, `/get` or any
  bridge bookkeeping topic, when it arrives on the wildcard subscription, then it
  is dropped without reaching device state handling or creating a device.
- AC-10: Given a known device's availability topic with malformed JSON, an
  unknown state value, empty payload or unrelated object, when it is processed,
  then it is rejected/ignored with no availability, `last_seen`, value,
  broadcast or persistence change.
- AC-11: Given an availability frame and a state report for the same device,
  when both are in flight, then they process in arrival order on the same device
  lane; race-enabled tests report no data races.

## Requirements and success

- FR-01: The MQTT client MUST route `<known-friendly-name>/availability` to a
  dedicated availability callback, separate from normal device state messages,
  without adding subscriptions or changing state-topic filtering. Acceptance:
  AC-01, AC-02, AC-09.
- FR-02: A pure parser in the devices model MUST accept documented
  `{"state":"online"|"offline"}` (and exact plain legacy `online`/`offline`) and
  reject all other payloads. Acceptance: AC-10.
- FR-03: The controller MUST enqueue availability on the ordered ingress/device
  lanes using the friendly name as the lane key, resolve only an existing
  registered MQTT device, and ignore disabled/provider devices. It MUST NOT
  create devices or active checkpoints for unknown names. Acceptance: AC-01,
  AC-05, AC-08, AC-09, AC-11.
- FR-04: `DeviceLifetimeService` MUST expose a liveness-only availability method:
  online sets online + fresh `last_seen`, marks broker-managed liveness, stops the
  local timeout worker and emits an availability snapshot; offline sets offline,
  preserves `last_seen`/values, clears pending output and emits once; neither path
  touches exposes, metrics or automations. It creates a lifetime when the first
  availability arrives for a registered device with no state report yet.
  Acceptance: AC-01..08.
- FR-05: Broker-managed liveness MUST be in-memory per hub session so a restart
  falls back to existing restore/local-timeout behavior until retained
  availability arrives; unmanaged devices retain current behavior. Acceptance:
  AC-04.
- NFR-01: No new dependency, MQTT subscription, configuration option, API/WS
  payload, storage schema or automation/feedback-loop rule change. Availability
  uses existing `deviceUpdated` availability snapshots and device storage.
- NFR-02: Existing backend suites, MQTT safety tests, automation tests and race
  tests for touched packages pass (only the intentional `known/availability`
  drop assertion is updated to expect dedicated routing).
- SC-01: Valid online/offline updates, malformed/unknown rejection,
  no-automation/no-metrics guarantees, local-timeout authority switch and
  pre-state online behavior are covered by deterministic tests and `go test
  -race` on affected packages.

## Entities and external interfaces

- Inbound MQTT topic: `<base>/<friendly_name>/availability`.
- Payloads: `{"state":"online"}`, `{"state":"offline"}`; legacy plain `online`,
  `offline`. Invalid payloads are rejected.
- New internal MQTT optional callback:
  `OnDeviceAvailabilityHandler(func(deviceName string, payload []byte))`.
- New controller entry point `IngestDeviceAvailability(friendlyName, payload)`
  and internal availability handler; no HTTP/WS client contract change.
- `Device.UpdatePackage` continues to carry `availability` and `last_seen` on
  `deviceUpdated`; no new field.
- Device model parser and `DeviceLifetimeService` liveness method documented in
  code; no persistence format change.

## Questions and assumptions

- Q-01 (resolved by user): Use Zigbee2MQTT availability as liveness and stop the
  local timeout from declaring false offline while the bridge owns availability.
- Q-02 (assumed): Availability `online` refreshes `last_seen` because that is the
  existing user-visible "reporting/seen" timestamp; it does not claim expose
  values changed. No new timestamp field is added.
- Q-03 (assumed): Retained availability is replayed on MQTT (re)connect, so an
  in-memory broker-managed flag is sufficient per session; no storage migration
  is needed.
- Q-04 (assumed): Exact plain `online`/`offline` tokens are accepted for older
  bridge payloads in addition to documented JSON; any other payload is rejected.

## Success criteria

- A Zigbee2MQTT availability-enabled sensor that has not reported state for
  hours remains online and shows a fresh `last_seen` when bridge availability
  says online, and turns offline only when the bridge says offline.
- Availability frames never alter device state, metrics or automations.
- Existing non-availability deployments observe no behavior change.
