# Plan: Persisted last-known device state

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Observed facts (2026-12-09 code read):

- `devices.Repository` (`models/devices/repository.go`) has one implementation,
  `MemoryDeviceRepo` (`repository/device_memory.go`); `store.Create`
  (`store/initialiser.go:13`) wires it unconditionally. The old `FileDeviceRepo`
  was deleted by spec 075; FEAT-04 starts from scratch (plan 02 BEC-11 option (a)).
- Startup today: empty repo → retained `bridge/devices` →
  `RegisterBridge` creates placeholders (values nil, availability `offline`) for
  unknown devices and skips expose rebuild for existing ones
  (`device_registrar.go:143-184`); first live payload seeds via
  `DeviceLifetimeService.Seed` (sets `online`, fires automation with the payload,
  primes the publisher, which itself primes its filter from current values).
- `appStore.StoreDevice` (`store.go:313-328`) is the single funnel every accepted
  update passes after automation/metrics, serialized by `deviceWriteMu`; it is
  called under the observation publisher's mutex (sync disk there would stall
  publication — hence async coalescing off-lane).
- Availability-only changes go through `handleDeviceAvailabilityChanged`
  (broadcast + `NotifyDeviceStateChanged`, no `StoreDevice`).
- `Device.MarshalJSON` snapshots under lock; `EntityData` codec is value-only —
  a persisted `Device` JSON is self-rendering (bridge info is not in `HubState`).
- Persistence precedents: settings/assistant file repos (JSON in bbolt via
  `utils/storage`, `DATA_DIR` paths, constructor injection for tests) and the
  metrics PERF-02 buffered writer (1 s flush, bounded latest-wins pending,
  requeue-on-failure with counters, flush-on-close). File repo copies both.
- `appStore.CloseContext` joins metrics/settings/assistant but never closes the
  device repo today (memory `Close()` is a no-op) — wiring must add it.

Design (smallest suitable; ADR-001):

1. `repository.FileDeviceRepo` embeds/delegates to `MemoryDeviceRepo` for the
   in-memory map, adds a bbolt `KeyValueDatabase` (`devices.db`, bucket
   `devices`), a mutex-guarded pending map (ID → marshaled snapshot) plus pending
   delete set, a 1 s flush ticker writing each record in its own transaction
   (`Set`/`DeleteKey` — the kvdb batch API targets child buckets, not the root
   layout settings-style repos use), flush counters, and `Snapshot()`
   passthrough. Constructor loads all records,
   forcing `Availability=unknown`, skipping corrupt records with a log count.
   An unopenable DB returns an error; `store.Create` fails fast like other repos.
2. `Store` override: memory store first, then marshal-and-enqueue snapshot
   (serialization errors logged, never returned to the lane). `Remove` override:
   memory remove, drop pending set entry, add tombstone delete. `Close`: stop
   ticker, final flush, close DB.
3. Availability-only persistence: `handleDeviceAvailabilityChanged` calls the
   existing store path for the device so the transition snapshot is scheduled
   (single funnel preserved; ADR-001).
4. `RegisterBridge`: when the device already exists, reconcile exposes from the
   fresh definition — rebuild via `CreateEntityFromExpose` for the new schema and
   carry values over by expose name (pattern: `preserveProviderBinaryValues`).
   Values for retained names, nil for new, dropped for removed.
5. `store.Create` wires `NewFileDeviceRepo()` (path from `utils.GetDataDir()`);
   `appStore.CloseContext` closes the device repo under the existing 5 s budget;
   `BackupSources()` adds `devices.db` via the repo's `Snapshot()`; stale
   "memory-only" comments in `store.go`/`hub.go` corrected.
6. Load tolerance: `BridgeInfo` lists stay memory-only; mapper configure on first
   `StoreBridgeInfoList` as today; `HasDeviceFriendlyName` already accepts
   stored devices without a bridge record.
7. Frontend: `DeviceCard` freshness mode becomes `seen` for every non-`online`
   status (unknown included) so restored devices read "last known"; tiles already
   use seen mode and show values for `unknown`; `DeviceStatusChip` already shows
   `Unknown`. No contract change.

Rejected: persisting inside `DeviceLifetimeService.Update` (duplicates the funnel,
risks BE-02 ordering); synchronous writes per report (lane stall under publisher
mutex); a `restored` wire flag (Q5); ghost pruning (Q2).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md with AC-01…11, Q1–Q5 resolved | PASS (design) | pending |
| NH-02 | Hydration bypasses Seed/Update; load forces `unknown`; commands stay gated on `online`; no automation/metrics from restore (AC-04/05) | PASS (design) | pending |
| NH-03 | No new routes/exposure; `devices.db` holds household state already served by protected hubstate; backup entry rides existing protected backup auth | PASS (design) | pending |
| NH-04 | Repository boundary reused (no new package); significant storage decision in ADR-001; backup compat additive | PASS (design) | pending |
| NH-05 | Restart round-trip, tombstone, corrupt-record, race (incl. blocked DB commit windows) and registrar tests below; no household devices in tests | PASS (design) | PASS (local checks 2026-12-09; evidence in Completion) |
| NH-06 | One-batch flush (no torn records), ≤1 s loss window like PERF-02, delete-on-remove, backup/restore recovery | PASS (design) | pending |
| BE-01 | Persistence behind `devices.Repository`; handlers unchanged | PASS (design) | pending |
| BE-02 | No DeviceLifetimeService change; StoreDevice funnel + availability scheduling only; existing BE-02 witness tests must stay green | PASS (design) | pending |
| BE-03 | Flush goroutine owned by repo with Close; race tests with fake clock/interval | PASS (design) | pending |
| BE-04 | New `devices.db` is a new file (no migration); load tolerates corrupt records; defaults documented in ADR | PASS (design) | pending |
| BE-05 | No route changes; hubstate payloads unchanged in shape | PASS (design) | pending |
| FE-01 | Vuex untouched; presentation-only freshness mode change | PASS (design) | pending |
| FE-02 | No contract change (`unknown` already in types/contracts) | PASS (design) | pending |
| FE-03 | Restored ≠ confirmed: `unknown` chip + seen-mode label; commands gated as today | PASS (design) | pending |
| FE-04 | No new controls; status never colour-alone (text chip + label) | PASS (design) | pending |
| FE-05 | No new browser persistence | PASS (design) | pending |

## Contracts, data, rollout

- Persistence: new `DATA_DIR/devices.db` (bbolt, 0600 via `utils/storage`).
  Downgrade: ignored. Upgrade: created empty on first boot; pre-FEAT-04 installs
  simply start blank as today until devices report once.
- Backup: additive `data/devices.db` entry (spec 089 archive v1 unchanged —
  manifest `sources` gains an entry; restore already accepts any `data/*.db`
  against known roots… verify against `restore.go` entry rules at implementation
  and extend the allowed set if it enumerates names).
- Rollout: ships in the same MINOR as spec 103 (3.3.0). Rollback: revert binary;
  `devices.db`/archive entry are inert to older builds.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01/02, SC-01 | `repository/device_file.go`, `device_file_test.go` | Close/reopen round-trip: values+last_seen equal, availability forced `unknown`; corrupt record skipped (AC-11) | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-05/06/07, NFR-03 | `services/device_lifetime_test.go`, `repository/device_file_internal_test.go`, race run | BE-02 suite green; seeded-restored-device test; failing-flush retry + blocked-DB remove/re-add crash-window tests; `go test -race` on repository/store/services | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-07 | `device_file_test.go`, `device_file_internal_test.go` | Store → remove before flush → reopen: device absent; remove/re-add landing mid-flush cannot be undone by the stale DB op | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-09 | `services/device_registrar_test.go` | RegisterBridge twice with changed definition; values preserved by name | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-10 | `internal/backup/backup_test.go`, `store_test.go` | Archive listing contains `devices.db`; restore round-trip loads unknown devices | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-03, FR-08 | `DeviceCard.vue`, e2e `devices.spec.ts` | Browser: unknown device with old last_seen shows "Last known" wording and values | PASS (local checks 2026-12-09; evidence in Completion) |
| SC-02 | backend/ + frontend/ | `go test ./...`, `go build ./...`, `go vet ./...`; `npm test -- --runInBand`, lint, build, desktop e2e for devices pages | PASS (local checks 2026-12-09; evidence in Completion) |

## Debt, risks, exceptions

- Ghost devices (removed from Z2M while down) restore until manually removed —
  recorded exclusion (Q2), follow-up spec if it bites.
- Debounced values lag one emit behind disk (Q4) — bounded by publisher cadence.
- Automation *conditions* can now read restored non-nil values on `unknown`
  devices (previously nil). Commands remain `online`-gated; this matches today's
  behaviour for offline devices with retained values. Flagged in ADR-001.
- No exceptions requested.

## Completion

Implemented 2026-12-09 (local checks; maintainer review pending). Evidence:
backend enumerated packages pass (`go test` per package tree — the literal
`./...` pattern cannot scan this checkout's container-owned `backend/data`
directory, a pre-existing local artifact; CI has no such directory);
`go build`/`go vet` clean; `-race` clean on repository/store/backup/api/
services/settings/devices; frontend Jest 176 suites, lint 0 errors, build and
type-check:e2e pass; desktop `StorageSettings` (12) and `devices` (12) specs
and mobile subsets pass. Docs updated: spec 089 superseded note, plan 09
FEAT-04 status, `specs/README.md` 102 row, `TODO.md` FEAT-04 line removed.
Hubstate examples unchanged (no contract change).
