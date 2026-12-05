# Spec: System health and status page

ID: 082 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: backend and frontend

## Problem, scope, exclusions

Operators can see whether the browser WebSocket is connected and can inspect storage usage, but
the hub's own health is scattered across logs. A stopped broker, Zigbee2MQTT bridge offline, a
failing metrics prune, a saturated lane, dropped WebSocket clients or an unavailable integration
service is not visible in one place, and the header only reflects the browser link. FEAT-01 in
[plan 09](../../docs/improvement-plans/09-features.md) is the highest-ranked remaining feature and
unblocks DEP-02 healthchecks, CI-06 and E2E diagnostics.

Current evidence (read 2026-12-05):

- `GET /api/system/storage` is the only system-status route
  ([system_storage.go](../../backend/internal/api/system_storage.go)); it reports data-directory
  sizes and disk capacity, cached for 15 seconds, and is registered as a protected route
  ([hub.go](../../backend/internal/hub.go)).
- MQTT exposes no connection state or counters; `onConnectedHandler` and
  `connectionLostHandler` only log ([mqtt.go](../../backend/internal/mqtt/mqtt.go)). The bridge
  topics do not include `bridge/state`.
- `lanes.Executor` exposes `Rejected()` and `Busy()` but not queued depth
  ([lanes.go](../../backend/internal/lanes/lanes.go)).
- WebSocket failure counters already exist behind `Diagnostics()`
  ([websocket.go](../../backend/internal/ws/websocket.go)).
- The metrics cleanup task calls `Prune` but records neither the last run nor its error
  ([tasks.go](../../backend/store/tasks.go), [metrics.go](../../backend/internal/metrics/storage/metrics.go)).
- Integrations expose availability through `Catalog()` but not scheduler depth
  ([service.go](../../backend/internal/integrations/runtime/service.go)).
- The frontend has no system-health state, contract, settings section or header indicator
  ([sections.ts](../../frontend/src/components/hub/settings/sections.ts),
  [ConnectionStatus.vue](../../frontend/src/components/shell/ConnectionStatus.vue)).
- The backend has no build-version value; the frontend build reads `APP_VERSION`, and Compose
  already passes it as a build argument.

In scope: an authenticated aggregate health snapshot; additive HTTP and WebSocket contracts; the
minimum observability hooks needed to populate it; a Settings → System page; and a degraded-state
indicator in the application header. Out of scope: public `/healthz`/`/readyz` and container
healthchecks (DEP-02), metrics storage v2/compaction (PERF-03/PERF-06), alert delivery (FEAT-07),
authentication or role changes, and persisted health history.

## Scenarios and acceptance

### US-01 — See hub health at a glance (P1)

Independent verification: authenticated route test plus desktop/mobile browser spec.

- AC-01: Given an authenticated session, when it requests `GET /api/system/health`, then the
  response is `200` with an aggregate status, version, uptime and the component sections in
  [Entities](#entities-and-external-interfaces).
- AC-02: Given no session or an invalid session, when it requests the health route, then the
  protected middleware rejects it and no health data is returned.
- AC-03: Given the Settings page, when the operator opens `?section=system`, then the System page
  shows the aggregate status, version/uptime, MQTT/Zigbee2MQTT state, storage, lane/WebSocket
  counters and integration availability, with explicit loading, unavailable and unknown states.
- AC-04: Given a degraded snapshot, when the shell is visible, then the header shows a labelled
  warning indicator that links to the System page; when the snapshot returns to `ok`, the
  indicator disappears without a reload.

### US-02 — Diagnose MQTT and Zigbee2MQTT connectivity (P1)

Independent verification: fake-broker backend tests and browser spec with controlled fixtures.

- AC-05: Given a connected broker, when the connection is lost, then the next snapshot reports
  `mqtt.status=disconnected`, the aggregate `degraded`, a sanitized last-error category and the
  loss time within one keepalive interval (at most 15 seconds) without a reload.
- AC-06: Given a reconnect after a loss, then `mqtt.reconnects` increases, `lastConnectedAt`
  updates, and the aggregate returns to `ok` when the other checks are healthy.
- AC-07: Given Zigbee2MQTT publishes `bridge/state=offline`, then the snapshot reports
  `zigbee2mqtt.state=offline` and the aggregate `degraded`; `online` clears it. A missing or
  unrecognised state stays `unknown` and does not claim health or failure.
- AC-08: Given `bridge/devices` is received, then `zigbee2mqtt.lastDevicesAt` records the receipt
  time; a stale value is displayed but does not by itself degrade the aggregate.
- AC-09: Given startup before the first broker result, then the aggregate is `unknown`, not `ok` or
  `degraded`; after 30 seconds without a connection it becomes `degraded`.

### US-03 — Diagnose storage pressure and maintenance (P2)

Independent verification: metrics/storage tests and System page assertions.

- AC-10: Given stored history, then the snapshot reports the existing database/log sizes, data
  directory size, disk free/total, retention days and the last metrics-prune time and error.
- AC-11: Given a metrics prune fails, then the error remains visible and the aggregate is
  `degraded` until a later prune succeeds; a successful prune clears it.
- AC-12: Given free disk space below 5% of total, then the aggregate is `degraded` and the storage
  section identifies low disk space.

### US-04 — Diagnose queue and transport pressure (P2)

Independent verification: lane/WebSocket unit tests and System page assertions.

- AC-13: Given lane activity, then the snapshot reports busy lanes, queued tasks, per-lane
  capacity and rejected tasks since hub start without exposing lane keys or device identifiers.
- AC-14: Given WebSocket failures, then the existing diagnostic counters are reported. They are
  labelled "since hub start" and never change the aggregate status by themselves.

### US-05 — Integration and privacy guarantees (P1)

Independent verification: contract/privacy test, event-hub test and constitution review.

- AC-15: Given the integration runtime is unavailable, then the snapshot reports
  `integrations.available=false` with the sanitized failure message and the aggregate `degraded`.
- AC-16: Given any snapshot, then it contains no device names, device IDs, expose values, IEEE
  addresses, topic strings, credentials, tokens, broker URLs, file paths or raw MQTT payloads.
  Raw errors are logged only; the payload carries a bounded category.
- AC-17: Given a WebSocket client requests `loadSystemHealth`, then only that client receives the
  correlated `systemHealth` reply. A meaningful change is broadcast to connected sessions as one
  `systemHealth` frame; a reconnect requests a fresh snapshot and converges without duplicates.

### US-06 — Keep the snapshot cheap and bounded (P2)

Independent verification: collector tests with fakes and a payload-size assertion.

- AC-18: Given repeated collection, then the data-directory walk runs at most once per 30 seconds
  and no collector call contacts the broker, integration provider or metrics query path.
- AC-19: Given no meaningful change, then no `systemHealth` frame is broadcast; at most one frame
  is emitted per polling interval when the signature changes.

## Requirements and success

- FR-01: MUST provide an aggregate health snapshot with overall `ok|degraded|unknown` plus
  MQTT, Zigbee2MQTT, storage, lanes, WebSocket and integrations sections; acceptance: AC-01,
  AC-05–AC-15.
- FR-02: MUST expose the snapshot on authenticated `GET /api/system/health`; acceptance: AC-01/02.
- FR-03: MUST add the additive WS request `loadSystemHealth` and event `systemHealth`, with
  correlated replies and change-only broadcasts; acceptance: AC-17/19.
- FR-04: MUST track MQTT connected state, reconnect count, sanitized last error, last message time,
  Zigbee2MQTT bridge state and last device-list receipt; acceptance: AC-05–AC-09.
- FR-05: MUST record the last metrics-prune start/finish/error and expose it with existing storage
  usage; acceptance: AC-10–AC-12.
- FR-06: MUST expose lane busy/queued/capacity/rejected and the existing WS counters without
  identifiers; acceptance: AC-13/14.
- FR-07: MUST expose integration availability and scheduler depth; acceptance: AC-15.
- FR-08: MUST render a Settings → System section with accessible loading, unknown, unavailable and
  degraded states; acceptance: AC-03.
- FR-09: MUST show a labelled header indicator while degraded, linking to the System section;
  acceptance: AC-04.
- FR-10: MUST report backend version and uptime. Version comes from `APP_VERSION` with a `dev`
  fallback; acceptance: AC-01.
- FR-11: MUST keep the snapshot free of household data and secrets; acceptance: AC-16.
- FR-12: MUST document the routes/events and use a MINOR release bump; acceptance: NH-04.
- NFR-01: Snapshot collection MUST be safe for the request/event path: cached filesystem usage,
  no external I/O, no blocking waits; acceptance: AC-18.
- NFR-02: The monitor MUST poll no faster than every 5 seconds and MUST coalesce changes into one
  broadcast per interval; acceptance: AC-19.
- NFR-03: The serialized health payload MUST stay below 8 KiB; acceptance: AC-16 test.
- NFR-04: The System page and indicator MUST be keyboard operable, have accessible names, not rely
  on colour alone and fit the existing desktop and mobile layouts; acceptance: AC-03/04.
- NFR-05: The HTTP/WS additions MUST be backward compatible; no existing event or route changes
  meaning. Old clients simply never request the snapshot.
- SC-01: A lost broker is visible as `degraded` within 15 seconds and recovers to `ok` after a
  reconnect in the fake-broker test.
- SC-02: The privacy test enumerates the payload and fails on any forbidden identifier or value.
- SC-03: The full backend/frontend checks and the new browser spec pass; the payload is under
  8 KiB.

## Entities and external interfaces

Snapshot (one shared backend type; HTTP and WS use the same JSON shape):

- `status`, `generatedAt`, `uptimeSeconds`, `version`.
- `mqtt`: `status` (`connected|disconnected|unknown`), `reconnects`, optional `lastConnectedAt`,
  optional `lastErrorAt`, `lastError` (bounded category: `connection_lost|connection_refused|
  timeout|not_authorized|unknown`; historic and kept after recovery), optional `lastMessageAt`.
- `zigbee2mqtt`: `status`, `state` (`online|offline|unknown`), optional `stateAt`, optional
  `lastDevicesAt`.
- `storage`: `entries[]` (`id`, `label`, `bytes`, `retentionDays`), `dataDirBytes`,
  `diskFreeBytes`, `diskTotalBytes`, `metricsRetentionDays`, optional `lastMetricsPruneAt`,
  `lastMetricsPruneError`, `lowDisk`.
- `lanes`: `busy`, `queued`, `capacity`, `rejected`.
- `websocket`: `sessionErrors`, `clientDrops`, `droppedFrames`, `oversizedFrames` (all since start).
- `integrations`: `status`, `queueDepth`, `running`, `capacity`, optional `error`.

HTTP: `GET /api/system/health`, authenticated by the existing protected middleware, `200` with the
snapshot; `401`/`403` semantics are the middleware's existing behaviour. No request body.

WS: client request `loadSystemHealth` with an empty payload; server reply event `systemHealth` with
the snapshot, correlated when the request carries an `id`. Unsolicited `systemHealth` frames are
broadcast only after a meaningful signature change. Name collisions with existing events: none.

Boundary ownership: a new `internal/systemhealth` package owns collection, status aggregation and
change detection. It reads narrow source interfaces implemented by the MQTT client, metrics
store/repository, lane executors, event hub, integration runtime and a cached storage-usage
provider. Transports adapt it; they do not compute health. The frontend stores one validated
snapshot in the existing `hub` (hub-state) module and renders it from a Settings section and a
header component. Details stay in the snapshot; the UI does not poll independently.

Compatibility: additive only. No MQTT publish, storage-format, auth or existing event change. The
new `zigbee2mqtt/bridge/state` subscription receives a retained standard topic; it does not alter
device state. `APP_VERSION` is already a build argument; the backend image gains the matching
environment value. MINOR bump (`X.Y.0`) because this is a new user-visible capability and additive
contract.

## Questions and assumptions

- Q1 — Backend version source. Resolution: use `APP_VERSION` at runtime with `dev` fallback and add
  the Dockerfile `ARG`/`ENV` plumbing here; DEP-01 may later switch to `-ldflags -X`. Consequence:
  no version on source builds without the env, shown as `dev`.
- Q2 — Zigbee2MQTT `bridge/state` contract. Assumption: it is a retained `online|offline` topic in
  supported Z2M versions. Consequence if wrong: state stays `unknown`; the aggregate must not claim
  health or failure. Validate with the fake broker and a real Z2M instance is not required for
  CI; owner: implementer.
- Q3 — Header indicator placement. Resolution: a dedicated header component next to the existing
  connection pill, fed from the same snapshot, because the pill means browser transport. Consequence:
  two indicators can appear together during a simultaneous transport and hub outage; both are
  truthful and link to different details.
- Q4 — Lifetime counters and aggregate status. Resolution: lane rejections and WS failures are
  informational "since hub start" and never degrade the aggregate; only current conditions do.
  Consequence: a recovered burst remains visible as a counter but does not keep the hub flagged.
- Q5 — Prune coverage. Resolution: record the metrics prune (the DB governed by history retention);
  spatial/observation stores report size only in this slice. Consequence: their prune failures stay
  in logs until a later workstream adds maintenance status.
- Q6 — Disk threshold. Resolution: `lowDisk` when free space is below 5% of total; configurable
  only if a real deployment needs it, not in this slice. Consequence: very small test disks may
  report low disk; tests set explicit totals.
