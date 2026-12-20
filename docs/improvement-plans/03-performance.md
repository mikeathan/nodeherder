# Plan: Performance and optimisation

Status: Implemented (local checks; specs 076/088/092/094/095/101) | Updated: 2026-12-09
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Performance (PERF)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Reduce network fan-out, disk writes and query cost on small hosts (Raspberry Pi/SD card) with
measured before/after numbers. NH-06 requires measurable targets; each workstream starts by
adding a benchmark or a counter so the target can be stated in its spec.

## Current behaviour (verified)

- **WS replies are broadcast.** `handleHubEvents` answers requests with `c.Broadcast` to every
  session: `metrics` results (frames up to `maxBroadcastBytes` = 8 MiB), `automations`,
  `appConfig`, `dashboardGroups`, `mcpStatus`, and `operationFailed` text
  ([internal/ws/eventhub.go:387-560](../../backend/internal/ws/eventhub.go)). The browser routes every
  `operationFailed` to a toast and the notification inbox
  ([frontend/src/store/modules/ws/index.ts:103](../../frontend/src/store/modules/ws/index.ts)).
  Only device-config saves carry a `requestId`.
- **Metrics writes.** Each `Store` is one bbolt `Update` (fsync) ([utils/storage/key-value.go:113](../../backend/utils/storage/key-value.go)).
- **Metrics layout.** Keys are `<30-byte RFC3339Nano>_<expose>` inside one bucket per device
  ([internal/metrics/domain/key_generator.go](../../backend/internal/metrics/domain/key_generator.go)); a
  single-expose query scans every expose in the range; values are encoded by `utils.AnyToByteArray`.
- **Prune.** Visits every key of every device in one write transaction, with no early exit although
  keys are time-ordered ([key-value.go:236-262](../../backend/utils/storage/key-value.go)). bbolt files never shrink.
- **Hub state.** Every `StoreDevice` marks `/api/hubstate` dirty ([store/store.go:176](../../backend/store/store.go)),
  so on a busy hub each snapshot request re-reads all devices and re-marshals.
- **MQTT.** On reconnect each device topic is subscribed sequentially, waiting for each token
  ([internal/mqtt/mqtt.go:210-217](../../backend/internal/mqtt/mqtt.go)).
- **Router.** Global and protected middleware are re-wrapped per request; `CORS(next)` rebuilds the
  origin map from env per request ([internal/api/routes.go](../../backend/internal/api/routes.go) `ServeHTTP`/`applyProtected`, [middleware.go:39](../../backend/internal/api/middleware.go)).
- **Log hook.** Marshal → unmarshal round-trip per line, all levels ([utils/logger.go:195-205](../../backend/utils/logger.go)).
- **Frontend.** Vuex getters return closures (no caching), e.g. `listAllDevices()`
  ([store/modules/hub-state/index.ts](../../frontend/src/store/modules/hub-state/index.ts)); seven font-weight imports in
  `main.ts`; dead `moment-timezone`/`timeago` (FEUI-03). Bundle size not measured.

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| PERF-00 | Baselines: Go benchmarks + counters, bundle report | M | S | — |
| PERF-01 | Correlated WS request/reply delivered to the requesting session | H | M | — |
| PERF-02 | Batched metric writes (`db.Batch` or buffered writer) | M | S–M | PERF-00 |
| PERF-03 | Prune with early exit, chunked transactions, compaction | M | S | — |
| PERF-04 | Hub-state snapshot without full invalidation per device write | M | M | BEC-03 |
| PERF-05 | Single wildcard MQTT subscription | M | S | BEC-04 |
| PERF-06 | Metrics storage v2: per-expose buckets, binary keys, rollups | M | L | PERF-00, PERF-02 |
| PERF-07 | Router middleware composed once | L | S | — |
| PERF-08 | Log hook without JSON round-trip; level filter | L | S | SEC-09 |
| PERF-09 | Frontend getters, fonts, bundle split review | L | S | FEUI-03 |

## Design

**PERF-00.** Add `BenchmarkStore`, `BenchmarkQueryRange`, `BenchmarkPrune` (metrics storage),
`BenchmarkHubStateHandler`, `BenchmarkBroadcast` (N sessions × payload). Counters exposed via
FEAT-10 (`/metrics`) or `/readyz` diagnostics. Frontend: `rollup-plugin-visualizer` in an opt-in
`npm run build:analyze`. Record numbers on a Pi-class host if available, else CI runner.

**PERF-01.** Envelope: requests `{type, payload, id}`; replies `{type, payload, replyTo, ok, error}`.
`execute` writes the reply to the originating `*melody.Session` only (add a `Reply(session, …)`
path to `ws.WebSocket` that reuses the bounded queue; keep `Broadcast` for real state changes such as
`deviceUpdated`, `automationUpdated`, `dashboardGroups` after a save). Requests without `id`
keep today's broadcast behaviour for one release (compatibility for older tabs). Frontend: a small
request registry in the WS module (pending map, timeout, cleanup on disconnect) used by
`emit`; `operationFailed` with `replyTo` resolves only its caller; unsolicited failures still toast.
Contract per [fullstack rules](../../.agents/rules/fullstack-engineer.md); mocks in
`frontend/tools/server/ws.mjs` updated. Target: a metrics query from one tab adds zero bytes to other tabs.

**PERF-02.** Use `db.Batch` for `SetBatch` (bbolt coalesces concurrent writers, one fsync per batch),
or a 1–2 s buffered writer flushed on shutdown and on read of the affected device (keeps
read-your-writes for the tail cache). Spec must state the durability window (NH-06): at most N seconds
of samples lost on power cut. Target: fsyncs/minute reduced by ≥10× at 50 reporting sensors.

**PERF-03.** Per device bucket: cursor from `First()` while timestamp < cutoff, delete, stop at the first
newer key; commit every K deletions (e.g. 10 000) to bound transaction size and writer-lock time.
Add "Compact database" (online copy via `bbolt.Compact` into a temp file, fsync, atomic rename,
reopen) to Storage settings (admin, confirmation per FE-04/NH-06) and `manage-stack.sh compact`.

**PERF-04.** Serve devices from the in-memory repository snapshot and marshal per device lazily:
cache marshalled bytes per device (invalidated by that device's write) and the config section separately
(invalidated by config writes, BEC-03). Snapshot = concatenation. Target: `/api/hubstate` p95 under
load ≥5× faster (measured by PERF-00).

**PERF-05.** Subscribe `zigbee2mqtt/#` (base topic from FEAT-02) once with QoS 1; filter `/set`, `/get`
and unknown topics in the handler. Removes per-device subscription bookkeeping and the BEC-04 race
surface. Check message volume from `/availability` and logging topics (*needs check*).

**PERF-06.** New layout behind a storage version marker: `metrics/<device>/<expose>/<8-byte big-endian
unix nanos>` → compact value (float64/bool/enum index). Rollup buckets (1 min, 1 h: min/max/avg/count)
are generated by background resampling in spec 095; queries choose resolution by range. Migration: background, resumable, keeps the
v1 bucket readable until complete; rollback reads v1 (BE-04 fixtures for old files). ADR required (NH-04).

**PERF-07.** Compose middleware once at route registration; `CORS` reads origins once at construction
(config reload is a restart today).

**PERF-08.** Hook builds `logging.LogMessage` directly and broadcasts the struct. The warn+ default
was applied by spec 094 and later superseded by spec 138: the browser stream follows the hub's
configured logger level, with no separate floor or `LOG_STREAM_LEVEL` filter.

**PERF-09.** Convert hot closure getters (`listAllDevices`, `findDevice`) to cached getters or
composable-level `computed`; load only used font weights; review route chunks with the analyzer.

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | PERF-01, 02, 06 are behaviour/contract changes → specs; PERF-07/09 lightweight | PASS (plan) | pending |
| NH-02 | PERF-01 keeps `deviceUpdated` broadcast and command confirmation semantics; no optimistic state | PASS (design) | pending |
| NH-03 | PERF-01 stops leaking one user's results/errors to other sessions | PASS (design) | pending |
| NH-04 | WS envelope and storage v2 are contract/persistence changes → ADRs, producer/consumer lists | PASS (design) | pending |
| NH-05 | Benchmarks + regression tests; numbers recorded | PASS (design) | pending |
| NH-06 | Durability window (PERF-02), migration/rollback (PERF-06), compaction recovery (PERF-03) specified | PASS (design) | pending |
| BE-02 | PERF-04 must not change dedup/debounce/automation reads | PASS (design) | pending |
| BE-03 | Buffered writer and per-session replies: ownership, shutdown flush, race tests | PASS (design) | pending |
| BE-04 | Query meaning unchanged; rollup aggregation semantics defined | PASS (design) | pending |
| FE-01/02 | Request registry lives in the WS store module; contracts in `src/contracts` | PASS (design) | pending |
| FE-03 | Pending/failed requests observable; no silent retries | PASS (design) | pending |

## Contracts, data, rollout

- WS envelope is additive (`id`/`replyTo` optional) → MINOR. Old clients keep broadcast replies until removed (later MAJOR).
- Storage v2 is a persistence format change → MAJOR unless dual-read is kept; plan dual-read.
- Batched writes change the crash-durability window → documented in `docs/history.md`.

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| PERF-00 | internal/metrics/storage, internal/api, internal/ws | `go test -bench` baselines recorded in each spec | PASS by spec 094: Store/QueryRange/Prune/HubStateHandler/Broadcast benchmarks and health counters; v1 comparison recorded |
| PERF-01 | internal/ws, frontend/src/store/modules/ws, tools/server/ws.mjs | `eventhub_test.go`: two sessions, reply only to requester; `src/__tests__/store/modules/ws/index.test.ts`; full desktop/mobile e2e | PASS by spec 076: targeted replies, correlated failures, bounded pending registry, full suites |
| PERF-02/03 | utils/storage, internal/metrics/storage, store/tasks.go | `key-value_test.go`: batch durability on Close, prune early exit, chunk commits; `metrics_test.go` | PERF-03 PASS by spec 088; PERF-02 PASS by spec 094: bounded buffer, flush on Close, read-your-writes, purge drops pending, async failure counter; online metrics compaction PASS by spec 101: snapshot-drain gate, close/swap/reopen, protected route and Storage action; all-database online compaction (including encrypted integration/provider stores) PASS by specs 116/118 |
| PERF-04 | internal/api, store | `routes_test.go` invalidation per device/config; benchmark | PASS by spec 094: per-device fragment cache, revisions/tombstones, config revision, TTL fence, byte equality and race tests |
| PERF-05 | internal/mqtt | `mqtt_test.go` with fake client: one subscribe, filtering | PASS by spec 092: one `<baseTopic>/#` subscription, unknown/echo filtering, race suite; PASS by spec 101: registry-backed `TopicAuthority`, removed/renamed names rejected, no accepted-name map |
| PERF-06 | internal/metrics | migration fixture from v1 file, durable cursor resume/reopen, dual-read, rollup correctness | PASS by spec 094 for per-expose v2, binary keys, compact values, dual-write migration, retained v1 and prune; rollups by spec 095; durable resume cursor + newly-created-before-cursor recovery by spec 114 |
| PERF-07/08/09 | internal/api, utils/logger.go, frontend | existing route/logger tests; bundle report before/after | PASS by spec 092 for middleware/getters/bundle review; PERF-08 level policy and analyzer PASS by spec 094 |

Commands: `go test ./...`, `go test -race ./internal/ws/... ./utils/storage/... ./internal/metrics/...`, `go test -bench . -run ^$` on affected packages;
frontend `npm test -- --runInBand`, `npm run lint`, `npm run build`, e2e full desktop suite for PERF-01.

## Debt, risks, exceptions

- PERF-03 was implemented as an offline `-compact`/manager action in spec 088; spec 101 adds
  online compaction for `metrics.db` through a snapshot-drain gate and a Storage
  settings action. Spec 116 extends online compaction to the key-value-owned databases
  (devices, settings, assistant, spatial, observation summaries, automation history) through
  `POST /api/system/storage/compact/all`. Spec 118 adds a snapshot-draining lifecycle gate and
  online compaction for the encrypted integration and device-provider databases, including
  storage usage entries; degraded optional stores remain explicitly unavailable/unregistered
  rather than appearing empty.
- PERF-05 now opens one `<baseTopic>/#` subscription and resolves device names from the
  controller store through `mqtt.TopicAuthority` (spec 101). Removed and renamed names
  follow the next `bridge/devices` refresh, matching the previous AddTopic latency; the
  previous in-memory accepted-name map is gone. A base-topic change still needs a hub
  restart.
- PERF-02 buffers writes for up to one second; an unclean shutdown can lose that window. Clean
  shutdown and backups flush, overflow drops are logged, and failures and migration state are
  counted/exposed in health. v1 is retained for rollback but older binaries cannot read
  post-migration writes.
- PERF-01 touches every WS request path; stage by event type (metrics first, then config loads, then mutations).
- PERF-06 storage v2 is implemented by spec 094; rollups (1 m/1 h resolution and its aggregation
  semantics) are implemented by spec 095 (FEAT-08). Spec 114 adds a durable resume cursor for the
  idempotent background migration, including recovery for legacy buckets created after the first
  pass that sort before the cursor; revisit passes never move the durable cursor backwards.
