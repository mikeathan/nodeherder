# ADR-001: Broker availability owns liveness while reported

Status: Proposed | Date: 2026-12-20 | Spec: [spec.md](spec.md)

## Context

Zigbee2MQTT can own per-device availability with its own active/passive
check-in timeouts and publishes retained `online`/`offline` state on
`<base>/<friendly_name>/availability`. NodeHerder currently drops that topic and
uses a local `last_seen` timeout, so change-only Zigbee sensors are marked
offline while the bridge still considers them available.

Availability is liveness information, not sensor state. Passing it through the
normal device payload path would be unsafe because payloads carry a `state`
property and device exposes commonly include `state`.

## Decision

1. Route known-device `/availability` messages to a dedicated MQTT callback and
   controller lane handler; never through the normal state-report decoder.
2. Parse strictly (`{"state":"online"|"offline"}` or exact legacy tokens) and
   ignore invalid input.
3. On `online`: set availability online, set `last_seen` to receipt time, mark
   the device lifetime as broker-managed, stop the local timeout worker, emit
   and persist the existing availability snapshot. On `offline`: set availability
   offline, preserve `last_seen` and values, clear pending outputs, emit once.
4. Broker-managed liveness is in-memory for the hub session. Devices without any
   availability frame keep the existing local timeout; after restart, existing
   restore/local behavior applies until retained availability is received.
5. Availability never mutates exposes, metrics, spatial samples or automation
   inputs, and never creates unknown devices.

## Alternatives

- **Feed availability into `Device.Update` as `{"state":"online"}`**: rejected;
  corrupts any expose named `state` and could trigger automations/metrics.
- **Use a separate parallel timestamp/contract field (`last_heartbeat`) and UI
  changes**: rejected for this fix; expands the wire/storage/UI contract when the
  existing availability + `last_seen` fields already drive the UI and timers.
- **Keep the local timeout running alongside bridge availability**: rejected;
  NodeHerder's fixed 24h timeout can mark a device offline before Zigbee2MQTT's
  own passive timeout (25h) and contradicts the bridge's authoritative state.
- **Persist the broker-managed flag**: rejected; retained availability is
  replayed on reconnect, and persistence would require migration plus stale-flag
  recovery.

## Consequences

- Availability-enabled devices follow Zigbee2MQTT's active/passive decisions and
  stop showing false quiet/offline states caused by unchanged sensor values.
- A broker that stops sending its own offline state leaves a broker-managed
  device at its last reported state for that hub session; this is the same trust
  model Home Assistant uses for Zigbee2MQTT availability, and a hub restart
  clears the flag.
- No subscription, storage schema, HTTP/WS payload, metric, automation or command
  gating change is introduced.
