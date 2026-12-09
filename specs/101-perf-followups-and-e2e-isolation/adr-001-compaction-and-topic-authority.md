# ADR 001: Online metrics compaction and registry-backed MQTT topics

Status: Proposed (implementation evidence recorded in the plan/tasks) | Date: 2026-12-09 | Spec: [spec.md](spec.md)

## Context

Two performance follow-ups change boundaries that were previously implicit:

- Compaction existed only as an offline file rewrite because an open bbolt handle pins
  the old inode. Reclaiming space without stopping the hub needs a lifecycle contract
  between readers, writers, snapshots, `Close` and the file swap.
- The MQTT wildcard handler filtered device topics through an in-memory
  `AddTopic`/`RemoveTopic` set. That set could retain removed names and had no owner
  outside the MQTT service.

## Decision

### Online metrics compaction

- `utils/storage.CompactFile` is the single file-rewrite implementation. The offline
  `internal/storage/compaction` facade delegates to it.
- `BoltKeyValueDatabase` owns a lifecycle gate:
  - ordinary reads and writes take a shared `RWMutex`;
  - snapshots are admitted through a counter/drain channel, and new snapshots are refused
    while a swap is pending;
  - `Compact` waits a bounded interval for snapshots to drain without blocking ordinary
    reads/writes, then takes the exclusive lock for the file copy, close, swap and reopen;
  - a snapshot that outlives the window yields `ErrDatabaseBusy` (HTTP 409).
- Online compaction is scoped to `metrics.db`. The other six databases keep the offline
  `-compact`/manager path. A future all-owner coordinator can reuse the same gate.
- The API action is authenticated, rate-limited and returns only before/after/freed bytes.

### MQTT topic authority

- `mqtt.TopicAuthority` resolves device names from the controller registry. The fixed
  bridge-topic allow-list stays in the MQTT package.
- `AppStore.HasDeviceFriendlyName` resolves the mapper entry without hash fallback, then
  accepts either a stored Zigbee2MQTT device whose current name matches, or an active
  bridge device that has not been stored (for example a device with no exposes). Provider
  devices are rejected.
- `AddTopic`/`RemoveTopic` are removed from the MQTT client contract and controller call
  sites. The broker still sees one `<baseTopic>/#` subscription.

## Alternatives considered

1. **Keep the in-memory MQTT map and add an authority.** Rejected: the stale map is the
   defect, and it duplicates the registry.
2. **Use a plain `RWMutex` for compaction.** Rejected: a waiting writer blocks all new
   readers, so a long backup snapshot would stall metrics ingestion.
3. **Compact all seven databases online.** Rejected for this spec: it needs a coordinator
   and pause/reopen capability for every owner; metrics is the largest store.
4. **Rename without closing the bbolt handle.** Rejected: the open handle keeps writing the
   old inode, silently losing post-swap writes.

## Consequences

- Compaction can pause ordinary reads/writes and the flush loop during the file copy/swap,
  so a large file may exceed the normal one-second durability window while maintenance runs.
  This is documented as a bounded maintenance limitation.
- A leaked snapshot makes compaction return 409 after the drain window; the database and
  ordinary operations stay usable.
- MQTT accepts active bridge devices even when they are not stored, preserving the old
  AddTopic behaviour for zero-expose devices.
- Renamed and removed names follow the next `bridge/devices` refresh; the previous
  AddTopic map had the same removal latency, while a stored device disappearing without a
  bridge refresh is no longer trusted solely by the mapper.
