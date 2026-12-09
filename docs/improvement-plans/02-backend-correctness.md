# Plan: Backend correctness

Status: Implemented by [spec 075](../../specs/075-security-backend-hardening/spec.md) | Updated: 2026-12-03
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Backend correctness (BEC)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Fix verified backend defects that cause stale data, silent data loss, startup hangs, data races
or misleading API errors, each with a regression test first (NH-05).

## Current behaviour (verified unless marked)

| Finding | Evidence |
| --- | --- |
| `EnsureDir` silently falls back to `os.TempDir()` when a data/log dir does not exist and cannot be created; DBs then live in /tmp | [utils/enviroment.go:147-160](../../backend/utils/enviroment.go); used by `GetDataDir`/`GetLogsDir` and `NewBoltKeyValueDatabase` |
| Log list cache is not invalidated on delete; live log content cached 1 min; `ListFiles`/`ListFilesWithExtension` share a cache key (latent: `ListFiles` has no callers) | [internal/fs/filesystem.go:123-170](../../backend/internal/fs/filesystem.go) |
| Log routes read the constant `logs` while the writer uses `GetLogsDir()` (`LOGS_DIR`) | [utils/logger.go:16,72](../../backend/utils/logger.go), [internal/api/routes.go](../../backend/internal/api/routes.go) list handlers |
| `/api/logfile` load/delete accept any relative `.log` path under the working directory | [internal/api/routes.go:364](../../backend/internal/api/routes.go) |
| `LOGS_DIR` from `.env` ignored natively: `InitFileLogger()` runs before `LoadEnviromentConfig()` | [main.go:20](../../backend/main.go) |
| HubState cache: settings saves never mark it dirty (only `StoreDevice`/`RemoveDeviceById`), so `/api/hubstate` can serve stale `appConfig` for up to 15 min; a dirty flag set during refresh is lost | [internal/api/routes.go:481-525](../../backend/internal/api/routes.go), [store/store.go:84,176,190](../../backend/store/store.go) |
| MQTT: `m.topics` mutated by `AddTopic` (bridge-devices handler) while paho's OnConnect iterates it; `mu` unused | [internal/mqtt/mqtt.go:212,241,266](../../backend/internal/mqtt/mqtt.go), [controllers/handlers.go:88](../../backend/internal/controllers/handlers.go) |
| MQTT: `Connect()` runs synchronously in `RegisterHubController`; with `ConnectRetry` the token waits for a connection, so the HTTP server never starts while the broker is down | [controllers/hub-controller.go:158](../../backend/internal/controllers/hub-controller.go), mqtt.go `Connect` |
| MQTT: connection loss logged at Debug; `Publish` QoS 0, token ignored | mqtt.go:67,169 |
| Exact `Content-Type == "application/json"` rejects `; charset=utf-8` (7 handlers incl. MCP) | routes.go:340,406,599,666,718; api/maintenance.go:41; mcp/transport/http/handler.go:36 |
| Schedules: `time.LoadLocation("Europe/London")` error ignored; nil location panics in `ParseInLocation`; hard-coded zone | [internal/automations/scheduler.go:281-282](../../backend/internal/automations/scheduler.go) |
| `setup-backend.sh` rewrites every `port:`/`user:`/`password:` line (incl. Z2M `frontend: port: 8080`), prints the password, GNU-only `sed -i`, writes `permit_join: true` | [backend/scripts/setup-backend.sh:105,145-159](../../backend/scripts/setup-backend.sh) |
| Shutdown uses `httpServer.Close()` (drops in-flight requests) | [internal/api/server.go:66](../../backend/internal/api/server.go) |
| Status codes: logout without cookie → 500; automation trigger errors → 412 (incl. not found); metrics budget errors → 500 with internal text | [auth/handlers.go:18](../../backend/internal/auth/handlers.go), routes.go trigger/metrics handlers |
| Assistant proxy stores the user message before calling upstream (orphans on failure); forwards upstream `Content-Type` unchecked | routes.go `AssistantMessageHandler` |
| Rate limiters: `DeviceRateLimiter` map keyed by client-supplied `automationId` never evicts; public context endpoint uses one global key; metrics limiter is global 4/s | [internal/ratelimiter/ratelimiter.go:22](../../backend/internal/ratelimiter/ratelimiter.go), routes.go:557, hub.go |
| Device repository is memory-only; `markProviderDevicesOffline` runs on the empty repo (no-op); `FileDeviceRepo` unused with hard-coded `data` path | [store/initialiser.go:13](../../backend/store/initialiser.go), [internal/hub.go:129](../../backend/internal/hub.go), [repository/device_file.go:26](../../backend/repository/device_file.go) |
| `/api/system/storage` retention captured at startup | [internal/hub.go:89](../../backend/internal/hub.go) |
| `GetTimestampFromkey` slices `[:30]` without a length check (panic on a short key during prune/query) | [internal/metrics/domain/key_generator.go:47](../../backend/internal/metrics/domain/key_generator.go) |
| Dead code: `internal/api/fileserver.go` (contains `panic`), `auth.OfflineStartProxyHandler`, unused `-buildType` flag, `os.Exit(-1)` | [backend/args.go](../../backend/args.go) |

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| BEC-01 | Fail fast instead of temp-dir fallback | M | S | — |
| BEC-02 | Log viewer: logs-dir root, `os.Root`, cache invalidation, `LOGS_DIR` consistency, logger init order | M | S | — |
| BEC-03 | HubState cache correctness (config invalidation, generation fence, singleflight) | M | S | — |
| BEC-04 | MQTT client: topic synchronisation, non-blocking startup with readiness, error visibility | M | M | FEAT-01 for readiness surface |
| BEC-05 | Media-type parsing helper for JSON endpoints | M | S | — |
| BEC-06 | Configurable hub timezone for schedules | M | M | FEAT-02 |
| BEC-07 | Fix and test `setup-backend.sh` | H | S | — |
| BEC-08 | Graceful HTTP shutdown | M | S | — |
| BEC-09 | HTTP status codes and error text | L | S | — |
| BEC-10 | Bounded, per-client rate limiters | M | S | — |
| BEC-11 | Device repository decision (persist last-known state or delete dead path) | M | M | FEAT-04 |
| BEC-12 | Small defects and dead code (storage retention, key guard, fileserver, args) | L | S | — |

## Design

**BEC-01.** `EnsureDir` returns `(string, error)`; startup fails with a clear message naming the
path and the env var. Remove the temp fallback entirely; tests that need temp dirs already pass
explicit paths. Existing-but-unwritable dirs keep failing at open (unchanged).

**BEC-02.** One `LogDirectory` owner constructed from `GetLogsDir()` after env loading. Open it
with `os.OpenRoot` (Go ≥1.24) and resolve request names inside it (`root.Open`, `root.Remove`),
so `..`, absolute paths and symlinks out are rejected by the OS layer. API accepts base names
(`nodeherder.log`, `nodeherder-<ts>.log`); keep accepting `logs/<name>` for one release (BE-05
compatibility). Drop the content cache (files are ≤2 MB; reads are rare); keep a short list cache
invalidated by `Delete`. Move `InitFileLogger()` after `LoadEnviromentConfig()` and log env-load
messages to stderr until then.

**BEC-03.** Replace the bool with a `uint64` generation: `setDirty` increments; refresh captures the
generation before `LoadHubState` and stores it with the bytes; serve the cache only if the stored
generation equals the current one. Coalesce concurrent refreshes with `singleflight`
(`golang.org/x/sync` is already an indirect dependency). Make `AppConfigCache` save paths call the
store's dirty callbacks (one notification point in `models/settings/cache.go`). PERF-04 later
reduces how often device writes invalidate it.

**BEC-04.**
- Guard `topics` with `mu`; `subscribeTopics` copies under the lock. Prefer subscribing `<base>/#`
  once (PERF-05) which removes per-device topic bookkeeping.
- Start the hub without waiting for MQTT: `Connect` returns once the client is created; connection
  state is tracked (`Connected()`, last error, reconnect count) and exposed through FEAT-01 `/readyz`
  and a `bridgeConnection` WS event. `bridge/devices` is requested from OnConnect, not after `Connect`.
- Log connection loss at Warn, reconnect at Info (bounded).
- `Publish` returns an error: QoS 1 for `/set` commands with a bounded `WaitTimeout`, propagate
  failures to the WS caller as `operationFailed` (with correlation once PERF-01 lands).
  NH-02: no automatic command retry; failure is surfaced, not repeated.

**BEC-05.** `api.requireJSON(r) bool` using `mime.ParseMediaType`, accepting `application/json`
with parameters; reuse in all handlers and the MCP transport.

**BEC-06.** Hub setting `hub.timezone` (IANA name; default from `TZ` env, else `UTC` with a startup
warning when unset — existing UK installs set `TZ=Europe/London` in Compose so behaviour is unchanged).
`import _ "time/tzdata"` so distroless/static images always resolve zones. Validate on save.
Scheduler recomputes next fire times after DST transitions and on timezone change (*needs check*
of the current recompute logic when the spec is written). Frontend shows times in the hub zone.

**BEC-07.** Rewrite the Z2M patch with section-aware edits: use `yq` via the already-used
`docker run` pattern (`mikefarah/yq`) to set `.mqtt.server`, `.mqtt.user`, `.mqtt.password`,
`.serial.port`; never touch `.frontend.port`. Do not print the password (print where it was written).
Portable in-place edits (`sed -i.bak` + remove, or yq). Fresh config: no `permit_join` (removed in
Z2M 2.x; pairing is enabled from the UI), set `frontend.auth_token` (SEC-07). Add shellcheck (CI-05)
and a golden-file test (TST-05).

**BEC-08.** `context.AfterFunc` calls `Shutdown(ctx with 10s)`, then `Close()` on timeout. WS/SSE
long-lived connections are closed by their owners' context (already wired) so `Shutdown` completes.

**BEC-09.** Logout without a session → 204 (idempotent). Trigger: map "not found" → 404, invalid
trigger → 422, keep 503 for busy lanes. Metrics: budget/validation errors → 400/422 with a stable
code; internal errors → 500 with generic text (log details locally). Assistant: persist the user
message only after a 2xx upstream reply (store both in one call), force `Content-Type: application/json`
or reject non-JSON upstream replies with 502. Document all in `docs/integrations.md` (BE-05).

**BEC-10.** One limiter package with per-key token buckets, bounded size (LRU eviction), keyed by
authenticated principal (or client IP for public routes). Metrics: per-principal budget sized for a
full dashboard (*measure* the number of concurrent chart queries first).

**BEC-11.** Decide in the spec: (a) persist last-known device snapshots in bbolt (enables
FEAT-04 and makes `markProviderDevicesOffline` meaningful), or (b) delete `FileDeviceRepo` and
`markProviderDevicesOffline`. Recommendation: (a), with writes coalesced (PERF-03) so persistence
does not add SD-card wear. Requires BE-04 migration/fixture evidence.

**BEC-12.** Storage handler reads retention per request (cache 15 s as now). Key parsing returns an
error for keys shorter than the timestamp prefix. Delete `fileserver.go`, `OfflineStartProxyHandler`,
`-buildType`; `os.Exit(2)` with stderr message for invalid ports.

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Behaviour changes (BEC-04, 06, 09, 11) get specs; BEC-12 may be lightweight | PASS (plan) | pending |
| NH-02 | BEC-04 surfaces publish failures, adds no retries; confirmations unchanged | PASS (design) | pending |
| NH-03 | BEC-02 narrows file access to the logs directory | PASS (design) | pending |
| NH-04 | Status-code and log-route changes documented with consumers (frontend `services/logs.ts`, assistant UI) | PASS (design) | pending |
| NH-05 | Regression test first per item (see traceability) | PASS (design) | pending |
| NH-06 | BEC-01 prevents silent loss; BEC-11 needs migration/recovery; shutdown bounded | PASS (design) | pending |
| BE-01 | Media-type helper and limiter in `internal/api`; rules in services | PASS (design) | pending |
| BE-02 | BEC-11 touches persistence after `DeviceLifetimeService`; must re-verify dedup/debounce/automation reads | PASS (design) | pending |
| BE-03 | MQTT state, singleflight, limiter eviction: ownership + race tests with controlled clocks | PASS (design) | pending |
| BE-04 | BEC-06 time boundaries/timezones specified; BEC-11 storage fixtures | PASS (design) | pending |
| BE-05 | Route error changes documented | PASS (design) | pending |

## Contracts, data, rollout

- Log routes: accept both `logs/<name>` and `<name>` for one MINOR; frontend switches to base names.
- `hub.timezone` is an additive setting; default preserves Compose deployments (`TZ` set).
- Status-code changes are visible to the frontend (`src/services/*`): update handlers in the same PR.
- Startup no longer waits for MQTT: health/readiness (FEAT-01) becomes the signal; Compose healthcheck uses `/readyz`.

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| BEC-01 | utils/enviroment.go | `utils/enviroment_test.go`: missing uncreatable dir returns error | pending |
| BEC-02 | internal/fs, internal/api, main.go, utils/logger.go | `internal/fs/filesystem_test.go` (list after delete, live freshness); `internal/api/routes_test.go` (`../`, symlink, other dir rejected; `LOGS_DIR` honoured) | pending |
| BEC-03 | internal/api/routes.go, models/settings/cache.go | `routes_test.go`: dirty during refresh; config save invalidates | pending |
| BEC-04 | internal/mqtt, internal/controllers | `internal/mqtt/mqtt_test.go` authority/race tests; startup with broker down serves HTTP | Resolved by spec 101: `AddTopic`/`RemoveTopic` removed, registry-backed authority and race tests pass |
| BEC-05 | internal/api, internal/mcp/transport/http | table test with `charset`, wrong type | pending |
| BEC-06 | internal/automations/scheduler.go | `scheduler_test.go`: DST spring/autumn, non-London zone, invalid zone rejected | pending |
| BEC-07 | backend/scripts/setup-backend.sh | golden-file test on a sample Z2M config (TST-05); shellcheck | pending |
| BEC-08 | internal/api/server.go | `server_test.go`: in-flight request completes on cancel | pending |
| BEC-09/10/12 | internal/api, internal/auth, internal/ratelimiter, metrics/domain | table tests per status; limiter eviction; short key error | pending |
| BEC-11 | repository, store | storage fixtures, restart test, BE-02 regression set | pending |

Commands: `go build ./...`, `go test ./...`, `go vet ./...`, `go test -race ./internal/mqtt/... ./internal/api/... ./internal/fs/...`.

## Debt, risks, exceptions

- Non-blocking MQTT startup changes observable startup order; covered by readiness and tests.
- Timezone default change could shift schedules for native (non-Compose) UK installs without `TZ`;
  mitigate with the startup warning and release note.
- No exceptions requested.
