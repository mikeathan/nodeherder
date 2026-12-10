# Spec: Persisted last-known device state across restarts

ID: 102 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Follow-up: [spec 111](../111-restored-device-availability/spec.md) refines the presentation of restored `unknown` devices (Starting / Not reporting), without changing this spec's persistence or availability contract.
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Device state is memory-only (`backend/store/initialiser.go` uses
`repository.NewMemoryDeviceRepo()`; `store.StoreDevice` comments and backup wiring in
`store.go:462-465,510-512` and `internal/hub.go:353-354` state this deliberately).
After every restart the UI shows blank values until Zigbee2MQTT replays retained
state and each device reports again; battery devices may stay blank for hours.
Spec 075 removed the old unused `FileDeviceRepo` and explicitly deferred this
feature (FEAT-04; plan 09 rank 4). PERF-02 buffered writes (spec 094) now provide
the coalescing pattern the plan requires.

In scope: a file-backed devices repository persisted coalesced (latest-wins per
device) into `DATA_DIR/devices.db`; preload at startup with availability forced to
`unknown`; expose-schema reconciliation from the fresh bridge definition on
`RegisterBridge`; inclusion of `devices.db` in backups (spec 089 source list);
frontend freshness wording for restored (`unknown`) devices.

Out of scope: persisting bridge inventory (`BridgeInfo` is rebuilt from the
retained `bridge/devices` message within seconds); deleting devices that vanished
from Zigbee2MQTT while the hub was down (they restore as `unknown` ghosts the user
can remove — pruning needs a definitive-absence rule of its own); any change to
dedup, debounce, automation, metrics or command semantics (BE-02); a new wire
field marking restores (availability `unknown` + preserved `last_seen` already
distinguish unconfirmed values, NH-02).

## Scenarios and acceptance

### US-01 — Dashboards show real values immediately after restart (priority P1)

Independent verification: repository restart round-trip tests; store/hubstate
tests; browser flow against a device whose live report is withheld.

- AC-01: Given devices stored before shutdown, when the backend restarts, then
  `GET /api/hubstate` serves those devices with their pre-shutdown expose values
  and `last_seen` before any new MQTT report arrives.
- AC-02: Given a restored device, when it is served, then its availability is
  `unknown` (never the persisted `online`), values are not hidden, and commands
  remain gated off because `canControl`/`IsAvailable()` require `online`.
- AC-03: Given a restored device rendered in the device list, when its
  availability is `unknown` with a past `last_seen`, then the freshness label
  reads as last-known (seen mode), not "updated"; a device with no `last_seen`
  still reads "No updates yet".
- AC-04: Given the first live report for a restored device, when it is processed,
  then the existing creator path seeds it (availability `online`, publisher primed
  from restored values) exactly as for a placeholder device today; no automation
  fires from hydration itself.

### US-02 — Persistence never perturbs live semantics (priority P1)

Independent verification: `device_lifetime` BE-02 regression tests unchanged;
repository tests with a failing database; `-race` on affected packages.

- AC-05: Given repeated identical events, unchanged state and debounced values,
  when reports arrive, then dedup/debounce/automation reads behave exactly as
  before (spec 075/005 evidence still passes); hydration bypasses `Seed`/`Update`
  so restored values trigger no automation, metrics or `deviceAdded` broadcast.
- AC-06: Given a disk write failure during flush, when reports continue, then
  automation, metrics and broadcast are unaffected, the failure is logged and
  counted, and the latest snapshot retries at the next flush (unclean shutdown
  loses at most the coalescing window).
- AC-07: Given a device removed from the store, when a coalesced write is still
  pending, then the pending write is tombstoned and the device does not reappear
  after restart; removal deletes the persisted record.
- AC-08: Given unclean shutdown, when the backend restarts, then at most the
  last ~1 s flush window of snapshots is lost and no partially written record is
  served (each record writes in its own bbolt transaction, so a record is
  all-or-nothing even though devices may mix ages).

### US-03 — Restored schema is reconciled, backups include the new store (priority P2)

Independent verification: registrar tests with a changed bridge definition;
backup archive test listing `devices.db`.

- AC-09: Given a device restored with an old expose set and a bridge definition
  that renamed/added/removed exposes while the hub was down, when
  `RegisterBridge` runs, then exposes match the fresh definition, values survive
  by expose name, new exposes start empty and removed exposes are dropped.
- AC-10: Given `GET /api/system/backup` (live or offline), then the archive
  contains `data/devices.db` as a consistent snapshot, and a restore onto an
  empty data dir brings the devices back as `unknown`.
- AC-11: Given a corrupt record in `devices.db`, when startup loads it, then that
  record is skipped and logged, other devices load, and startup proceeds; an
  unopenable database fails startup fast (spec 075 storage-dir precedent).

## Requirements and success

- FR-01: `devices.Repository` gains a file-backed implementation
  (`backend/repository/device_file.go`, `devices.db` in `DATA_DIR` via
  `utils.GetDataDir()`); `store.Create` wires it in place of the memory repo.
- FR-02: Writes are coalesced latest-wins per device ID on a ~1 s flush (one
  bbolt transaction per record), flushing on close; scheduling happens after the
  in-memory store succeeds and never on the automation/metrics path.
- FR-03: Availability-only transitions schedule a persist of the current snapshot.
- FR-04: Loading happens in the repository constructor; every loaded device's
  availability is forced to `unknown` (`LastSeen` and expose values preserved).
- FR-05: `RegisterBridge` reconciles the expose schema of an existing device from
  the fresh bridge definition while preserving values by name.
- FR-06: Removal deletes the persisted record, tombstoning any pending write.
- FR-07: `devices.db` joins the backup source list; the "memory-only" comments in
  store/hub wiring are corrected.
- FR-08: Frontend treats `unknown` devices with a `last_seen` as last-known in
  list freshness labels (seen mode); tiles/pages already show values for `unknown`.
- NFR-01: Persistence adds no *durability wait* to the per-device lane:
  marshaling happens at schedule time and the flush runs off-lane on its
  ticker. The flush holds the repository mutex across each bbolt commit so a
  concurrent `Store` cannot land between a state re-check and its DB write
  (crash-window integrity, AC-07). A `Store` that overlaps a flush therefore
  briefly waits for at most one small bbolt transaction; this bounded wait is
  an explicit integrity-over-latency tradeoff, not a disk write on the lane.
- NFR-02: Flush failures are observable (log + counter) and retry latest-wins;
  pending state is bounded by the device count, not the report rate.
- NFR-03: No DeviceLifetimeService, dedup, debounce, automation or metrics
  behaviour change; `go test -race` clean on repository/store/services.
- SC-01: Restart round-trip: store devices, close, reopen — values and `last_seen`
  equal, availability `unknown`.
- SC-02: `go test ./...` (backend), frontend unit tests and the desktop browser
  suite for changed pages pass.

## Entities and external interfaces

- **Storage:** `repository.FileDeviceRepo` over `utils/storage` bbolt database
  `devices.db`, bucket `devices`, key = device ID, value = `Device` JSON
  (existing `MarshalJSON`; values are value-only per `EntityData` codec).
- **Repository:** `devices.Repository` is unchanged; the file implementation
  additionally flushes/closes via its existing `Close()` and exposes `Snapshot()`
  for backups (concrete-type capability, like settings/assistant repos).
- **HTTP/WS:** no contract change. `/api/hubstate` simply serves preloaded devices;
  `unknown` availability already exists in both contracts
  (`types/device.d.ts`, `DeviceAvailabilityTypes`).
- **Backup (spec 089):** additive archive entry `data/devices.db`; old archives
  without it restore as today (empty device repo), new archives restore into the
  file repo. Supersedes spec 089's "none is persisted today" note.
- **Compatibility:** additive persistence (MINOR). A downgrade ignores
  `devices.db`. ADR-001 records the hook-point and reconciliation decisions.

## Questions and assumptions

- Q1 — Load availability. Resolution: always `unknown`, even if the device was
  `offline` at shutdown (plan 09: "starts `unknown`/`offline`"; `unknown` keeps
  values visible, `offline` hides them). Confirmed by `online` gating forbidding
  commands.
- Q2 — Ghost devices removed from Z2M while down. Resolution: excluded (see
  scope); they restore as `unknown` and are user-removable. A pruning rule needs
  its own spec because `RegisterBridge` lists must be proven definitive.
- Q3 — Persist bridge inventory too? Resolution: no; retained `bridge/devices`
  repopulates within seconds and `HasDeviceFriendlyName` works from stored
  devices alone. Revisit only if first-seconds topic filtering proves wrong.
- Q4 — Debounced/jitter-suppressed values reach disk only at the next emitted
  update (the `StoreDevice` funnel). Resolution: accepted; snapshots are
  last-known, and the next emitted update is normally seconds away. Scheduling
  from `Update` post-automation was rejected to keep one funnel (ADR-001).
- Q5 — Freshness marking strength. Resolution: no new wire field; `unknown` +
  seen-mode freshness in the device list. Stronger marking can ride a later
  additive field if users find `unknown` ambiguous.
