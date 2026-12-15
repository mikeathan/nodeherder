# Spec: Storage compaction completion and operator metrics

ID: 116 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Two remaining operational gaps after specs 101, 108 and 114:

- **Online compaction only covers `metrics.db`.** Every other database (`devices.db`,
  `settings.db`, `assistant.db`, `spatial.db`, `observation-summaries.db`, and the new
  `automation-history.db`) still requires the offline `-compact`/manager command, so operators
  cannot reclaim space from the running hub or the Settings UI. The bbolt lifecycle gate already
  exists on every `utils/storage` database; the owners just do not expose it.
- **There is no Prometheus scrape surface.** `GET /api/system/health` and WS `systemHealth`
  expose operator counters but require a browser-oriented request. FEAT-10 remains the one
  small unshipped feature from plan 09; operators need a standard text exposition with no
  household data or device names.

In scope:

- An online compaction coordinator and protected `POST /api/system/storage/compact/all`
  endpoint covering all key-value-backed databases, plus a Storage & retention action with
  per-database freed-byte results. The existing metrics-only endpoint/action stays compatible.
- Storage usage entries for the databases the coordinator covers, so Settings and health
  report where data grows.
- Protected `GET /metrics` Prometheus exposition derived from the existing
  `systemhealth.Snapshot` (process, MQTT, Zigbee2MQTT, storage/maintenance, lanes, WebSocket,
  integrations and notifications counters), documented for bearer/session auth.
- Nginx proxy location for `/metrics` so Compose deployments can scrape through the edge.

Out of scope:

- Compacting encrypted raw-bbolt integration/provider databases (`integrations.db` and
  `device-providers/integrations.db`); they remained offline-only in spec 116 and were
  resolved as follow-up debt by spec 118.
- New authentication scopes/roles (spec 075 ADR-001 descoped them) or public access.
- Changing metric retention, rollup semantics, Prometheus remote-write/recording rules, or
  exposing device values/names in metrics.
- New compaction scheduling/cron; operators trigger it via API/UI/manager.

## Scenarios and acceptance

### US-01 — Reclaim space from every key-value database online (priority P1)

Independent verification: Go storage/repository/API tests; `StorageSettings.spec.ts`.

- AC-01: Given a running hub with all key-value databases present, when an authenticated caller
  posts `POST /api/system/storage/compact/all`, then metrics, devices, settings, assistant,
  spatial, observation-summaries and automation-history databases are compacted sequentially,
  data remains readable, and the response reports per-database `{id,label,before,after,freed}`
  plus total `before`, `after`, `freed`.
- AC-02: Given the existing `POST /api/system/storage/compact` route, when called, then it still
  compacts only `metrics.db` with its existing request/response/error contract.
- AC-03: Given a database is unavailable at startup, a snapshot does not drain for a database
  (`ErrDatabaseBusy`), or compaction fails, then the all-compaction action does not hide the
  failure: busy returns `409 {"error":"compaction_busy"}`, other failures return bounded
  `500 {"error":"compaction_failed"}` without paths/raw errors, and the rate limit returns 429.
  No data is exposed or deleted by compaction.
- AC-04: Given Storage & retention while connected, when the user chooses `Compact all
  databases`, confirms the destructive-free maintenance dialog, and compaction succeeds, then
  the UI shows total reclaimed space and per-database results and refreshes usage. The action
  is disabled offline/busy; failures render inline; the existing metrics-only action remains.
- AC-05: Given the storage usage report, then the covered databases have bounded labels/ids and
  sizes (`metrics`, `spatial`, `logs`, plus `automation-history`, `devices`, `settings`,
  `assistant`, `observation-summaries`; missing files report 0) and cached usage is invalidated
  after compaction.

### US-02 — Prometheus can scrape operational metrics (priority P1)

Independent verification: `systemhealth` formatter tests; API handler/auth tests; docs review.

- AC-06: Given an authenticated scrape of `GET /metrics`, then the response has Prometheus text
  content type (`text/plain; version=0.0.4`), `Cache-Control: no-store`, and HELP/TYPE/value
  series for hub info/status/uptime, MQTT, Zigbee2MQTT, storage sizes and maintenance
  counters, lanes, WebSocket diagnostics, integrations and notifications (when present).
- AC-07: Given a request without a session cookie or valid bearer token, then `GET /metrics`
  returns 401 through the existing protected middleware; no new public route or scope is
  introduced.
- AC-08: Given a health snapshot containing household data-shaped fields or error text, then
  Prometheus output contains no device values, device names, topics, URLs, credentials or raw
  errors; labels are bounded enums (`status`, `state`, `id`) and values are escaped.
- AC-09: Given Compose/nginx deployment, then `/metrics` is proxied to the backend with the same
  auth headers as `/api/`; native deployments serve it directly on the backend port.

## Requirements and success

- FR-01: Expose `Compact()` on the key-value-backed stores (metrics existing, devices,
  settings, assistant, spatial history, observation summaries, automation history), serialised
  through each database's existing lifecycle gate; flush/write-behind owners before compacting.
  Acceptance: AC-01.
- FR-02: Add a single-flight online compaction coordinator and protected rate-limited
  `POST /api/system/storage/compact/all` endpoint with bounded error categories and usage-cache
  invalidation. Acceptance: AC-01, AC-03, AC-05.
- FR-03: Add the Storage & retention `Compact all databases` action and result display while
  keeping the existing metrics action. Acceptance: AC-04.
- FR-04: Add `systemhealth.Prometheus(snapshot)` and protected `GET /metrics` handler/route,
  exposing only bounded operational fields; add nginx location and docs. Acceptance: AC-06..09.
- NFR-01: No new database files/format or data migration; no device-control changes; lifecycle
  gate prevents snapshot/write races and bounded unavailable/busy errors.
- NFR-02: Prometheus output is deterministic, allocates bounded output proportional to fixed
  metric families + storage entries, and never exposes household data (NH-03).
- NFR-03: No new dependency; existing `systemhealth` snapshot remains the single source of
  truth for operator metrics and health.
- SC-01: Unit tests cover every repository's compact path, coordinator partial/failure/busy
  handling, response bytes, auth/content type and no-household-data formatting; browser spec
  covers compact-all success/failure/mobile.

## Entities and external interfaces

- New additive route `POST /api/system/storage/compact/all` (protected, 1/10 s): success
  `{results:[{id,label,before,after,freed}], before, after, freed}`; errors JSON
  `{error:"compaction_busy"|"compaction_failed"|"too_many_requests"}` consistent with the
  existing compact route.
- New additive route `GET /metrics` (protected, session cookie or `Authorization: Bearer` from
  `/api/auth/token`): Prometheus text exposition; no device identifiers/values.
- `StorageUsage.Entries` gains additive fixed entries; existing fields and ordering of metrics/
  spatial/logs remain compatible.
- Nginx config adds `location = /metrics` proxy pass with forwarded headers.

## Questions and assumptions

- Q-01 (resolved): Authentication for `/metrics` reuses the existing protected middleware rather
  than inventing an `ops:read` scope, because spec 075 ADR-001 descoped roles/scopes and a
  service token is issued by `/api/auth/token` and sent as a bearer token. Documented explicitly;
  maintainer may introduce scopes later.
- Q-02 (resolved): Encrypted integration/provider databases stayed out of online compaction in
  spec 116 and were recorded as debt; spec 118 adds them through a lifecycle gate while all
  `utils/storage` key-value databases remain covered.
- Q-03 (resolved): The all-compact route is additive; the existing metrics-only endpoint and UI
  action stay unchanged for compatibility and focused maintenance.
- Assumption: Nginx `/metrics` location is behind existing network exposure (port 80/443) and
  still requires auth at the backend middleware; no public metrics exposure is added.
