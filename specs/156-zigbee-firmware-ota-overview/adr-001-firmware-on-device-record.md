# ADR-001: Persist the last-known firmware summary on the device record

- Status: Proposed — implemented locally in spec 156 (maintainer review pending)
- Date: 2026-12-29
- Decision owner: engineering / maintainer review pending

## Context

Zigbee2MQTT publishes OTA state on the normal device topic as a top-level `update`
object. NodeHerder's device pipeline drops it today (composite/text exposes are
skipped and `collectUpdate` ignores unknown keys). We want a Settings → Devices →
Firmware overview and read-only device-page block that survive a hub restart and
are included in backups, without creating a competing device-state store.

Existing facilities:

- `devices.Device` is persisted by `StoreDevice` to `devices.db` on the normal
  update path (`broadcastAndStoreDevice`) and restored on startup (spec 102).
- `devices.db` is part of backup/restore sources in `backend/store/store.go`.
- `deviceUpdated` WS events carry `devices.UpdatePackage`; the frontend
  `hub-state` module owns the single device map.
- The mesh map (spec 137) uses a separate in-memory service/store because a map is
  not per-device state.

## Decision

Store a bounded, versioned `firmware` summary as an optional additive field on the
existing `devices.Device` JSON record (and include it in the `DeviceUpdate`
payload when it changes). The device record remains the single source of truth;
the Settings section and device page read the existing `hub-state` device map.
Only completed check results and last-reported firmware fields are persisted;
transient `checking` state lives only in the check coordinator and clears on
restart.

## Alternatives considered

1. **In-memory only** (like the mesh map): no storage change, but firmware
   versions/status disappear after every hub restart until Z2M republishes, which
   may take days for battery devices. Rejected.
2. **Dedicated firmware store/database**: separate lifecycle, backup source,
   cleanup on device removal, and a second place that must stay consistent with
   `Device`. More surface for little benefit because the data is per-device and
   small. Rejected.
3. **Model OTA data as normal exposes**: `update` is a composite/text structure
   the expose model rejects and flattening it would expose derived entities to
   automations/metrics/observations, changing device semantics. Rejected.

## Consequences

- Additive JSON field; old records load with no firmware summary (unknown) and no
  migration; old clients ignore the field.
- Firmware state is included automatically in backups and restored with devices;
  removing a device removes it.
- Firmware-only reports must persist/broadcast without altering existing expose
  deltas, availability, last-seen, automation, metrics or observation semantics.
- The firmware summary is display-only in this spec and is never used to authorize
  or start OTA commands.
