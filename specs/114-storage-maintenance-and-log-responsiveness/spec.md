# Spec: Storage maintenance and log responsiveness

ID: 114 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Three independent gaps remain after specs 070, 094, 095 and 101:

- **Position history cannot be purged early.** `spatial.db` records room positions with a fixed
  7-day retention (`spatialhistory.Retention`) and the recorder prunes automatically, but unlike
  metrics readings and archived logs there is no explicit user-requested delete. Position data is
  occupancy-sensitive household data (NH-03/NH-06), so an operator should be able to remove
  history before an explicit cutoff from Storage & retention.
- **Metrics v1→v2 migration repeats work after interruption.** `MetricsRepo.migrateLegacy`
  scans every metric device/row from the beginning after a restart, even after copying many
  batches. Spec 094 records this as debt; on a large database an interrupted migration delays v2
  activation and rollups (NH-06/BE-04).
- **The live log viewer renders every matching message.** The console store is bounded at 1,000
  rows, but `ConsoleViewer.vue` renders all matching rows, has no bounded window or "older" link,
  no per-level counts, and does not show how many new messages arrived while follow is paused.
  High-volume debugging makes the page heavy and hides new output while the user reads.

In scope:

- Authenticated, rate-limited, audited explicit cutoff purge for stored position history plus its
  Storage & retention UI.
- Durable progress cursor for the metrics v1→v2 migration, with safe resume and cleanup.
- Bounded log rendering window, correct level grouping/counts, and a new-message indicator with
  jump-to-latest in the log viewer.

Out of scope:

- Changing spatial retention policy, spatial recording format, or deleting metrics/config/logs
  through the position route.
- All-owner online compaction beyond `metrics.db` (still recorded debt from spec 101).
- Persisting automation run history, new log archive retention settings, or changing the logger
  wire contract.
- Restoring individual session points from a purged spatial chunk.

## Scenarios and acceptance

### US-01 — Delete position history before an explicit cutoff (priority P1)

Independent verification: Go handler/store/recorder tests; `StorageSettings.spec.ts`.

- AC-01: Given stored position chunks older and newer than a past RFC3339 cutoff, when an
  authenticated caller posts `{"before":"<RFC3339>"}` to `/api/spatial/history/purge`, then chunks
  whose start key is before the cutoff are deleted, newer chunks remain readable, and the response
  is `{"purgedBefore":"<UTC RFC3339>","purgedAt":"<UTC RFC3339>"}`.
- AC-02: Given buffered recorder points that started before the cutoff, when the purge runs, then
  the recorder flushes and prunes before acknowledging so those buffered points cannot be written
  back after the response; later frames continue recording normally.
- AC-03: Given a missing/malformed/future cutoff, non-JSON content type, repeated requests inside
  the 10-second rate window, or unavailable spatial storage, then the endpoint returns 400, 415,
  429 or 503 respectively and changes nothing; a storage failure returns 500 without leaking
  internals.
- AC-04: Given position history is purged, then metrics readings, device/config state, automation
  recipes and archived log files are unchanged; the action writes a warning audit log line and
  invalidates the cached storage-usage report.
- AC-05: Given Settings → Storage & retention while connected, when the user chooses a date up to
  today, confirms the destructive dialog naming the cutoff, and the hub succeeds, then the UI
  reports that position history before that date was deleted, clears the date, and refreshes
  usage. While offline or busy the controls are disabled; failures render an inline alert.
- AC-06: The UI explains that a recording chunk crossing the boundary is removed with the earlier
  data, and the existing metrics history purge controls/endpoints are unchanged.

### US-02 — Metrics migration resumes from persisted progress (priority P1)

Independent verification: metrics storage tests with injected failure/reopen and cursor probes.

- AC-07: Given a v1 database with multiple devices or batches, when a batch write fails or the
  process stops after at least one successful batch, then a root cursor value records the last
  completed device/key position and v1 remains authoritative with migration state `failed` or
  `canceled`.
- AC-08: Given that database is reopened and migration runs again, then completed devices and
  batches before the cursor are not scanned/copied again; migration copies the remaining rows,
  writes the v2 layout marker, activates v2 and removes the cursor.
- AC-09: Given partial v2 rows, missing/malformed cursor, or a cursor naming a removed device, then
  migration still completes idempotently with no loss of readings.
- AC-10: Given migration completes normally, then no cursor root value remains; pruning, queries
  and display-time reads ignore root values as before. Dual-write while v1 is authoritative is
  unchanged.
- AC-11: Given an older binary reads or writes the database, the extra cursor root value does not
  change the existing layout marker or raw/v2 reading contracts.

### US-03 — Log viewer stays responsive and truthful under high volume (priority P2)

Independent verification: `domain/logs.test.ts`; `ConsoleViewer.spec.ts` desktop + mobile.

- AC-12: Given more than 300 matching log rows, when the log viewer opens or filters change, then
  at most the newest 300 matching rows are rendered; the footer reports the visible/total count
  and offers "Show older" while earlier matches remain. Activating it reveals the next 300 and
  preserves the user's scroll position.
- AC-13: Given messages of `warning`/`warn`/`critical` and standard levels, then level options
  group them consistently (`warning` under warn, `critical` under fatal), show counts per level
  including all messages, and filtering matches the grouped level.
- AC-14: Given the user pauses follow or scrolls away from the bottom, when matching messages
  arrive, then the view does not steal scroll and shows "N new message(s)" with a "Jump to latest"
  action; activating it, reaching the bottom, or changing a filter follows the newest rows again
  and resets the count.
- AC-15: Given no messages or no matches, then the existing empty/no-match states remain; mobile
  layout has no horizontal page scroll and controls keep accessible names/keyboard operation.
- AC-16: No new timers/listeners are created beyond the existing shared stores/clocks; the store
  cap and wire `logger` event contract are unchanged.

## Requirements and success

- FR-01: Add protected `POST /api/spatial/history/purge` with JSON `{before}` (RFC3339, not future),
  independent 1/10 s rate limiter, same error categories as `/api/history/purge`, and a purger that
  serialises with the spatial recorder before pruning. Acceptance: AC-01–04.
- FR-02: Add `Purge position history` controls to Storage & retention with explicit cutoff,
  informed confirmation, inline result/error and usage refresh. Acceptance: AC-05, AC-06.
- FR-03: Persist a bounded migration cursor after each successful batch/device and resume from it;
  clear it on completion; tolerate absent/corrupt/stale cursors by restarting safely. Acceptance:
  AC-07–11.
- FR-04: Expose pure log-domain helpers for level canonicalisation, counting, filtering and
  windowing; render a bounded window with "Show older", count labels, and new-message indicator.
  Acceptance: AC-12–16.
- NFR-01: No change to existing metrics purge, logger settings/WS, backup, or spatial query
  contracts; new endpoint and UI controls are additive and documented in `docs/api/openapi.yaml`
  and `docs/api/README.md` limit table.
- NFR-02: Cursor writes are one root key update per batch (at most one batch of work is repeated
  after a crash); spatial purge runs in the recorder worker so no second writer races buffers.
- NFR-03: Log viewer DOM is bounded to 300 rows plus chrome; no additional interval/timer.
- SC-01: A reopened migration skips previously completed work in the injected-failure test; a
  spatial purge removes pre-cutoff chunks and leaves post-cutoff chunks; the browser spec proves
  the 300-row cap, "Show older", level counts and new-message state.

## Entities and external interfaces

- `POST /api/spatial/history/purge` request/response matches the existing metrics purge shape
  (`PurgeMetricsRequest`/`PurgeMetricsResponse` wire fields); plain-text errors for 400/415/429/500,
  503 when spatial history is unavailable. Protected by existing session/bearer middleware; no new
  public route. Chunks are keyed by their start time; a chunk whose start is before the cutoff is
  removed in full.
- Spatial recorder gains a serialized purge path used by the API; `HubController` exposes it to the
  router. Storage usage cache invalidation reuses the existing provider.
- Metrics database gains root value `metrics_migration_cursor` containing JSON `{device, afterKey?,
  deviceDone?}`. It is an internal storage detail, not a query/backup-schema change.
- Frontend `domain/logs.ts` owns log level mapping/filtering/windowing; `ConsoleViewer.vue` consumes
  it. No wire type changes.

## Questions and assumptions

- Q-01 (resolved): Spatial purge cutoff semantics. Delete chunks whose stored start key is before
  the cutoff; the UI says a recording crossing the boundary is removed with it rather than
  rewriting/splitting chunks. This matches existing `Store.Prune` retention semantics and avoids
  inventing partial-chunk recovery.
- Q-02 (resolved): Purge serialization. Flush the recorder's in-memory buffers and prune inside the
  recorder worker before responding, so buffered pre-cutoff points cannot be restored after the
  response.
- Q-03 (resolved): Migration cursor corruption/staleness. Treat malformed cursor as absent and
  restart safely; a cursor for a device no longer present resumes at the next sorted device. The
  copy is idempotent and v1 stays authoritative until the marker is written.
- Assumption: At most 300 rendered log rows is sufficient for live debugging; "Show older" reveals
  the rest in pages without changing the bounded store.
