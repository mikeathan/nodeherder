# Plan: System health and status page

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)
Programme source: [plan 09 FEAT-01](../../docs/improvement-plans/09-features.md), with
[DEP-02](../../docs/improvement-plans/05-deployment.md) consuming the same health source later.

## Context and design

Observed facts:

- `internal/ws/websocket.go` already owns `BroadcastDiagnostics` with four monotonic counters and
  reads them without logging; this is the only component-level health signal that exists.
- `internal/mqtt/mqtt.go` subscribes `bridge/devices` and bridge response/logging topics, but not
  `bridge/state`; connection callbacks only log. `MqttService.topics` is the reconnect
  subscription list, so adding a topic changes the expected subscription count in
  `mqtt_test.go` (currently six).
- `internal/lanes/lanes.go` tracks `rejected` atomically and `Busy()` under `mu`; queued depth is
  only visible per lane inside `run`.
- `internal/metrics/storage/metrics.go` implements `Prune` through `KeyValueDatabase.Prune`;
  `store/tasks.go` calls it on the configured history interval and only logs errors.
- `internal/api/system_storage.go` computes sizes with a 15-second handler-local cache and walks
  the data/log directories; it does not know about prune state.
- `internal/integrations/runtime/service.go` owns `availability`, `queue` and `running`; `Catalog()`
  exposes availability but not scheduler depth.
- `internal/hub.go` is the composition root. It creates the event hub, MQTT client, store,
  controller, integrations and optional providers, then builds the router and registers event-hub
  callbacks in `controllers.HubController.registerEventHubEvents`.
- The frontend WS module is the single route for hub messages (`src/store/modules/ws/index.ts`):
  `actionEvents`/`mutationEvents` dispatch untrusted payloads to the owning store module.
  `loadMCPStatus` is requested on every socket open, which is the closest existing pattern.
- Settings sections are registered in `src/components/hub/settings/sections.ts`; the retired
  `system` id currently aliases to `storage`, so making `system` a real section is an intentional
  deep-link change. The header renders `ConnectionStatus` in `src/components/shell/AppHeader.vue`.

Design:

### 1. MQTT and Zigbee2MQTT observability (`internal/mqtt`)

Extend `MqttClient` with `Status() Status`. `MqttService` gains a status mutex and records:

- `connected` on `OnConnect`, `lastConnectedAt`, and `connections` (reconnects = connections − 1);
- on `OnConnectionLost`: `connected=false`, `lastLostAt`, a sanitized error category;
- `lastMessageAt` in the default publish handler;
- `bridge/state` payload mapped to `online|offline|unknown` (retained standard topic), and
  `lastDevicesAt` when `zigbee2mqtt/bridge/devices` arrives.

`bridge/state` is handled inside the MQTT client and not forwarded to the controller, matching its
role as link metadata rather than a device event. The full error is logged as today; `Status()`
returns only a bounded category (`connection_lost`, `connection_refused`, `timeout`,
`not_authorized`, `unknown`) so broker URLs or payload text cannot leak. `Connect()` records the
attempt time for the startup `unknown` window.

### 2. Metrics maintenance (`internal/metrics`, `store`)

Add a small `domain.MaintenanceStatus` (`LastStartedAt`, `LastFinishedAt`, `LastError`) and make
`MetricsRepo.Prune` record it under a mutex before/after the existing prune call. Expose it through
a narrow `Maintenance()` method on `domain.Repository` and delegate from `AppStore`, so the health
source does not reach into bbolt. `NopMetricsRepo`/`NopAppStore` return the zero value. A failed
prune is visible until a later success, matching the actual retained-history condition.

### 3. Lane and WebSocket counters (`internal/lanes`, `internal/ws`)

Add `Executor.Stats() Stats` with `Busy`, `Queued`, `Capacity`, `Rejected`. Compute queued under the
existing mutex, never return lane keys. Reuse `WebSocket.Diagnostics()`; add `Diagnostics()` to the
`EventHub` interface and delegate, so the composition root does not type-assert a concrete hub.
Both are process-lifetime values and are labelled as such.

### 4. Integration status (`internal/integrations/runtime`)

Add `Status() StatusDTO` with `Available`, sanitized `Error`, `QueueDepth`, `Running`, `Capacity`.
Read `availability`, `len(queue)`, `len(running)` under the existing mutex. No provider call and no
connection inputs are returned.

### 5. Cached storage usage (`internal/api`, `internal/systemhealth`)

Extract the size/disk logic from `system_storage.go` into a reusable provider with a single
30-second cache and one walk at a time. Keep `/api/system/storage`'s existing fields intact and
add `id`/`lowDisk` additively; both the existing route and the health collector use the same
provider. The provider never returns paths or file contents. This avoids a second directory walk
for every 5-second health poll.

### 6. Collector and monitor (`internal/systemhealth`)

New package with:

- `Snapshot` (the shared JSON shape from the spec) and component structs;
- narrow source functions in `Sources` (MQTT, storage, maintenance, lanes, WebSocket, integrations);
- `Collector.Snapshot(now)` pure over those sources, producing `ok|degraded|unknown`, component
  statuses and a change signature excluding volatile fields (uptime, generated time, sizes,
  counters, message time);
- `Monitor` owning one goroutine and one timer chain. `Poll()` is callable directly by tests.
  `Start(ctx)` polls every 5 seconds, broadcasts only when the signature changes, and exits on
  `ctx.Done`; `Wait()` lets tests and shutdown join it.

Aggregate rules: `unknown` until MQTT has evidence or the 30-second startup window expires;
`degraded` when
MQTT is disconnected, Z2M is explicitly offline, the integration runtime is unavailable, the last
metrics prune failed, or disk is below 5% free; otherwise `ok`. Counters and stale timestamps are
informational. Recovery follows the next successful poll. A 5-second poll keeps broker loss well
inside the 15-second acceptance bound.

### 7. HTTP and WS transport (`internal/api`, `internal/ws`, `internal/hub.go`)

- `api/system_health.go`: protected handler returning `systemhealth.Snapshot` with
  `Content-Type: application/json`; no error body beyond the established responses.
- `ws/eventhub.go`: add `LoadSystemHealth = "loadSystemHealth"`, `SystemHealth = "systemHealth"`,
  `OnLoadSystemHealth`, and a `case` using `eventExecutorOptionsWithResult(nil, wrapNoPayload(...),
  SystemHealth)` so the reply is correlated to the requesting session.
- `hub.go`: build the sources after the store/controller/integrations exist; register the load
  callback; start the monitor with the hub context; register `GET /api/system/health` with the
  other protected routes. Pass `version` from `main.go`, whose default is `dev` and reads
  `APP_VERSION`.
- `backend/Dockerfile`: declare `ARG APP_VERSION=dev` and `ENV APP_VERSION=${APP_VERSION}` so the
  existing Compose build argument reaches the runtime. This is minimal version plumbing, not the
  DEP-01 image work.
- Event-hub tests use fakes; the monitor is not started in unit tests.

### 8. Frontend

- `src/contracts/system-health.ts`: types plus `parseSystemHealth(unknown)`. Validate enums,
  finite non-negative numbers, bounded arrays and nullable timestamps; unknown fields are ignored.
- `src/types/system-health.ts`: the validated view type.
- `hub-state` module: `systemHealth` state, getter, `setSystemHealth` mutation that ignores invalid
  payloads, and clearing on logout. Keep it out of `resetSnapshot` because a device-snapshot reload
  does not invalidate hub health; request it on reconnect.
- `ws` module: leave the automatic `loadSystemHealth` request untracked like `loadMCPStatus` (no
  duplicate reconnect banner), map `systemHealth` to `hub/setSystemHealth`, and request it on socket
  open. The System page owns a local watchdog for a missing reply.
- `Settings → System`: add `system` to `SETTINGS_SECTIONS` (hub group, using a new health icon or
  the existing `settingsUsage` glyph), remove `system: 'storage'` from the alias map while keeping
  `history`, and update `sections.test.ts` plus the comment about retired ids.
- `SystemHealthSection.vue`: cards/sections for aggregate, MQTT/Z2M, storage, lanes/WS and
  integrations. Status is text + icon, not colour alone; unknown/loading/unavailable are explicit.
  No independent polling; the hub pushes changes, and the page shows the last update time.
  A manual "Refresh" requests `loadSystemHealth` only when the socket is open.
- `SystemHealthIndicator.vue` in `AppHeader.vue`: a labelled link rendered only for `degraded`,
  with `aria-label`/title naming the failed checks and a link to `/settings?section=system`.
- Mock server: implement `loadSystemHealth` with a deterministic fixture and a controlled
  degraded/ok switch usable by the browser spec, plus reset support.

### Alternatives considered

- Compute the snapshot inside the HTTP handler: rejected — duplicates transport logic, cannot feed
  the WS event, and is hard to test without the whole router.
- Poll the REST endpoint from the UI: rejected — adds traffic and cannot update the header when the
  Settings page is closed.
- Add `/healthz`/`/readyz` now: deferred to DEP-02, which can call the same collector.
- Persist health history: out of scope; this is an operator snapshot, not a metrics series.
- Put the indicator only inside the existing connection dialog: rejected — a broker outage would
  be hidden behind a transport-focused surface; the dedicated indicator is clearer. Both remain
  truthful during simultaneous outages.
- Debounce degraded→ok transitions: not adopted; the spec wants fast failure visibility, and a
  single healthy poll is sufficient to recover. Flicker risk is noted below.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 082 + this plan + tasks; feature behavior has acceptance and exclusions | PASS (artifacts) | PASS (checks) |
| NH-02 | Health is read-only; no device commands, state writes, automation inputs or feedback loops; new MQTT subscription changes no device state | PASS (design) | PASS (checks) |
| NH-03 | Route uses protected middleware; WS requests stay on the authenticated socket; payload excludes device identifiers/values/topics/URLs/raw errors; no new public route | PASS (design) | PASS (checks) |
| NH-04 | New `systemhealth` boundary, additive HTTP/WS contract, no persistence/format change; no ADR required because no storage/trust/dependency decision changes (rationale recorded here) | PASS (design) | PASS (checks) |
| NH-05 | Tests listed per component; fake broker/fakes only; payload privacy and size tests; desktop + mobile browser spec | PASS (checks) | PASS (checks) |
| NH-06 | Read-only snapshot; bounded poll/cache; monitor owns shutdown; failed prune is surfaced, not hidden; no new durable state; limits/time units documented | PASS (design) | PASS (checks) |
| BE-01 | Collector domain in `internal/systemhealth`; transports adapt; sources are narrow interfaces; tests use fakes, no broker | PASS (design) | PASS (checks) |
| BE-02 | No change to `DeviceLifetimeService`, dedup, debounce or automation inputs; `bridge/state` is filtered out of controller ingestion | PASS (design) | PASS (checks) |
| BE-03 | `Monitor` owns one goroutine/timer and exits on context; status/maintenance/lane reads are mutex-safe; race tests on affected packages | PASS (checks) | PASS (checks) |
| BE-04 | Metrics maintenance adds no query/key change, only status about the existing prune; retention semantics stay in settings | PASS (design) | PASS (checks) |
| BE-05 | Route auth/error/payload documented; no assistant/MCP change | PASS (design) | PASS (checks) |
| FE-01 | Snapshot lives in the existing `hub` module; one header component and one Settings section; no competing device truth or transport logic | PASS (design) | PASS (checks) |
| FE-02 | Shared types/contracts under `src/contracts`/`src/types`; runtime parser validates untrusted WS payload; mock server updated | PASS (design) | PASS (checks) |
| FE-03 | Page distinguishes loading, unknown, unavailable and degraded; no device commands or retries; `since hub start` labels counters | PASS (design) | PASS (checks) |
| FE-04 | Header link and page controls keyboard operable with names/focus; status text + icon; desktop/mobile browser verification | PASS (checks) | PASS (checks) |
| FE-05 | No secrets or household values in the snapshot; no new browser persistence; authenticated fetch via existing WS/API helpers | PASS (design) | PASS (checks) |

## Contracts, data, rollout

HTTP (new, additive):

```
GET /api/system/health                  (protected)
200 application/json
{
  "status": "ok|degraded|unknown",
  "generatedAt": "2026-12-05T12:00:00Z",
  "uptimeSeconds": 1234,
  "version": "1.2.3",
  "mqtt": {"status":"connected","reconnects":0,...},
  "zigbee2mqtt": {"status":"ok","state":"online", ...},
  "storage": {"entries":[{"id":"metrics","label":"Metrics database","bytes":123,"retentionDays":10}], ...},
  "lanes": {"busy":1,"queued":0,"capacity":1024,"rejected":0},
  "websocket": {"sessionErrors":0,"clientDrops":0,"droppedFrames":0,"oversizedFrames":0},
  "integrations": {"status":"ok","queueDepth":0,"running":0,"capacity":64}
}
```

WS (new, additive):

```
-> {"type":"loadSystemHealth","id":"<uuid>"}
<- {"type":"systemHealth","replyTo":"<uuid>","payload":{...same snapshot...}}
<- {"type":"systemHealth","payload":{...}}          // only on meaningful change
```

Consumers: the HTTP route is for scripts/operators and future DEP-02 healthchecks; `systemHealth`
is consumed by the `hub` store, Settings System page and header indicator. Producers: the health
monitor and the event-hub callback. Existing messages are unchanged. The frontend mock server is a
consumer for development and browser tests and must return the same shape.

MQTT: one added subscription, `zigbee2mqtt/bridge/state`, no publishes. Deployment: backend image
gains `APP_VERSION`. Persistence: none. Rollback: revert the code and image; no data migration.
Release: MINOR (`X.Y.0` in `frontend/package.json`), reported in the PR. If a schema member must be
removed later, treat it as MAJOR per AGENTS.md.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/04, AC-05–09 | `backend/internal/mqtt/mqtt.go`, `backend/mocks/paho.go` | `go test ./internal/mqtt/...`: fake connect/loss/reconnect, bridge state online/offline/unknown, retained device timestamp; update the six-topic helper to seven | PASS (checks) |
| FR-05, AC-10–12 | `backend/internal/metrics/domain`, `backend/internal/metrics/storage/metrics.go`, `backend/store/store.go` | `go test ./internal/metrics/... ./store/...`: prune success/failure status, delegation, zero-value mock | PASS (checks) |
| FR-06, AC-13/14 | `backend/internal/lanes/lanes.go`, `backend/internal/ws/eventhub.go` | `go test ./internal/lanes/... ./internal/ws/...`: queued/busy/rejected, diagnostics delegation; no keys in `Stats` | PASS (checks) |
| FR-07, AC-15 | `backend/internal/integrations/runtime/service.go` | `go test ./internal/integrations/runtime/...`: available/degraded status, queue depth | PASS (checks) |
| FR-01/11, AC-16/18/19 | `backend/internal/systemhealth/collector.go`, `monitor.go` | `go test ./internal/systemhealth/...`: status rules, startup unknown, signature excludes volatile fields, broadcast count, payload size/privacy, fake clock | PASS (checks) |
| FR-02, AC-01/02 | `backend/internal/api/system_health.go`, `backend/internal/hub.go` | `go test ./internal/api/...`: authenticated 200 shape, unauthorized rejection, content type | PASS (checks) |
| FR-03/09, AC-17/19 | `backend/internal/ws/eventhub.go`, `backend/internal/hub.go` | `go test ./internal/ws/...`: `loadSystemHealth` targeted reply, unknown event unchanged; monitor broadcast once | PASS (checks) |
| FR-10 | `backend/main.go`, `backend/Dockerfile`, health response | unit test of version fallback; review that Compose `APP_VERSION` reaches the image | PASS (checks) |
| FR-02/08/09, AC-03/04 | `frontend/src/contracts/system-health.ts`, `frontend/src/types/system-health.ts`, `frontend/src/store/modules/hub-state/*`, `frontend/src/store/modules/ws/index.ts`, `frontend/src/components/hub/settings/SystemHealthSection.vue`, `frontend/src/components/hub/settings/sections.ts`, `frontend/src/components/shell/SystemHealthIndicator.vue`, `frontend/src/components/shell/AppHeader.vue` | `npm test -- --runInBand` for contract/parser/store/section/indicator; `npm run lint`; browser spec desktop + mobile | PASS (checks) |
| NFR-01/02/03 | `backend/internal/systemhealth`, `backend/internal/api/system_storage.go` | cached storage source called once per window, fake-clock poll cadence, payload <8 KiB | PASS (checks) |
| NFR-04 | System section, indicator, AppHeader | keyboard tab/Enter, visible focus, status text, desktop and mobile viewport | PASS (checks) |
| NFR-05 | HTTP/WS contracts | old event list unchanged; new request optional; no removed keys | PASS (checks) |
| FR-12 | `backend/docs/architecture.md`, `frontend/package.json`, plan statuses | review route/event docs; MINOR bump; improve-plan status updated after merge | PASS (checks) |

Selected checks (run from the component directories, record exact output):

- `backend/`: `go test ./...`, `go build ./...`, `go vet ./...`, and
  `go test -race ./internal/systemhealth/... ./internal/mqtt/... ./internal/lanes/... ./internal/ws/... ./internal/metrics/... ./store/...`.
- `frontend/`: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`; browser `npm run test:e2e -- --project=desktop` plus
  `--project=mobile` for the new page/indicator (layout and header work).
- No real broker, device, integration provider or household data in routine tests.

## Debt, risks, exceptions

- `bridge/state` is assumed standard and retained. If a deployment does not publish it, the state
  remains `unknown`; the aggregate must not infer health from silence. Validate during
  implementation and document the fallback.
- MQTT error categories lose detail in the browser; full errors stay in logs. This is deliberate
  for NH-03. If operators need more, add an authenticated log link rather than raw text.
- The health page can show lifetime counters that remain non-zero after recovery. The UI label and
  spec make this explicit so it is not mistaken for current failure.
- The 5-second poll plus 30-second storage cache bounds cost, but each poll still locks several
  components briefly. Keep collectors copy-and-return; no I/O.
- Status flapping can make the header indicator blink during an unstable broker. Immediate failure
  and one-poll recovery are intentional; if it proves noisy, add a spec amendment for hysteresis
  rather than hiding failures in code.
- Metrics-only prune visibility leaves spatial/observation maintenance in logs (Q5). Record as
  follow-up debt, not a hidden success.
- Version plumbing in the backend image overlaps DEP-01. Keep it to `ARG`/`ENV`; DEP-01 owns
  hardening, non-root, trimming and `-ldflags` decisions.
- No exceptions requested and no maintainer approval claimed. Constitutions are proposed.
- Existing `docs/improvement-plans` README statuses are programme tracking, not approval; update
  them only when the implementation actually lands.

## Completion

Implemented on `feat/system-health` (spec 082). Actual checks run from the component directories:

- Backend: `go build ./...`, `go vet ./...`, `go test ./... -count=1` — pass.
- Backend race: `go test -race ./internal/systemhealth/... ./internal/mqtt/... ./internal/lanes/... ./internal/ws/... ./internal/metrics/storage/... ./store/... -count=1` — pass.
- Frontend: `npm test -- --runInBand` (172 suites, 1168 tests), `npm run lint` (0 errors; existing warnings), `npm run build` — pass.
- Browser: `npm run test:e2e -- --project=desktop` (229 passed, 9 skipped) and the new spec on
  `--project=mobile` — pass. Settings and System health specs passed on both projects.
- Privacy/size: `internal/systemhealth` payload test asserts under 8 KiB and rejects
  topics/paths/passwords/tokens/household identifiers; MQTT and storage errors are bounded categories.
- Version: `frontend/package.json` and lockfile are `1.2.0` (MINOR). Backend `APP_VERSION`
  is passed through the image; `resolveVersion` falls back to `dev`.

Unrun: no real broker, Zigbee2MQTT or device was used (CI-safe fakes only). Plan 09/README status
updates are left for the merge commit so the programme record does not claim unmerged work.
`bridge/state` behavior against a real Z2M instance remains a deployment validation; the fake
broker covers online/offline/unknown and silence stays informational.
