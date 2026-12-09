# Plan: Per-worker browser isolation and performance follow-ups

Spec: [spec.md](spec.md) | Status: Implemented (local checks; first two-worker CI run pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)
Programme source: [plan 03 PERF-03/PERF-05](../../docs/improvement-plans/03-performance.md),
[plan 10 E2E-09](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)

## Context and design

Observed in the current tree:

- `frontend/playwright.config.ts:30-89` starts one Node mock (4110), one Go fixture
  (4120) and `vite preview` (4100) in the global `webServer`, and sets `workers: 1`.
  `frontend/e2e/support/fixtures.ts:3,137` holds module-level API bases; the
  `signInAutomationHub` shim rewrites HTTP and WebSocket traffic to 4120.
- `frontend/tools/server/config.mjs:5-6` already accepts `NODEHERDER_MOCK_PORT` and
  `NODEHERDER_MOCK_CORS_ORIGIN`; the mock state is process-local.
- `backend/internal/hub_test.go:59-263` hardcodes the Go listener on 4120, the OAuth
  callback on 4120 and the frontend origin on 4100. `newRouter` only substitutes
  `{PORT}` in `OAUTH_CALLBACK_URL`.
- `utils/storage/key-value.go` has no path/reopen API; `internal/storage/compaction`
  is an offline file rewrite. `MetricsRepo` has `writeMu` for writes but no gate for
  readers.
- `internal/mqtt/mqtt.go` filters through `topics map[string]struct{}`; `AddTopic` is
  called during bridge registration and `RemoveTopic` only during rename. The remove
  handler never clears the name.
- `frontend/src/components/hub/settings/StorageSettings.vue` already owns retention,
  purge confirmation and a read-only usage card; `internal/api/system_storage.go`
  serves usage from a 30-second cached provider.

### Bundle A — E2E worker isolation

Use a cookie-routed proxy instead of rewriting every test URL:

1. `webServer` starts `frontend/tools/server/proxy.mjs` on 4110 and `vite preview` on
   4100. The proxy answers `/__proxy/health` itself.
2. A worker-scoped fixture starts the Node mock on `4210 + 20*slot` and the Go
   fixture on `4220 + 20*slot`, verifies both `/api/__test/health` responses
   (`fixture` and `run_id`), and tears them down with SIGTERM/SIGKILL. The slot is
   Playwright's `parallelIndex`, not the global `workerIndex`, because the latter grows
   across worker restarts.
3. The page fixture sets `nh-e2e-worker=<slot>` for `http://localhost:4110`.
   The proxy reads that cookie for HTTP and WebSocket upgrades and forwards to the
   worker's mock. `page.request`, `route.fetch()` and the browser therefore share one
   routing rule without editing the 35 `route.fetch()` call sites.
4. `AUTOMATION_HUB_API` becomes a worker-scoped live binding set by the fixture.
   `signInAutomationHub` keeps its page route and rewrites the WebSocket port from the
   same value. Mock tests continue to use the compiled 4110 origin.
5. `global-setup.ts` prebuilds `backend/e2e-hub.test` when no binary is supplied, so a
   worker fixture never waits for a cold Go compile inside a 15 s test. External mode
   skips the build and the proxy.
6. The Go fixture reads `NODEHERDER_E2E_HUB_PORT` and
   `NODEHERDER_E2E_FRONTEND_ORIGIN`; defaults remain 4120/4100.

Why a proxy: `page.route` does not intercept `page.request` or `route.fetch()`, and
rewriting those calls would touch every spec. The proxy keeps the compiled app origin
and the test fixtures on one contract.

### Bundle B — Online metrics compaction

1. Move the file rewrite from `internal/storage/compaction.Database` into
   `utils/storage.CompactFile` (same symlink, free-space, ownership, fsync and atomic
   rename behaviour). Keep `compaction.Database`/`Directory` as the offline facade so
   spec 088's CLI and manager behaviour are unchanged.
2. Add a lifecycle gate to `BoltKeyValueDatabase`. Ordinary reads and writes take a shared
   `RWMutex`; snapshots are admitted through a counter/drain channel and refused while a
   swap is pending. `Close` and `Compact` block new snapshots, wait a bounded interval for
   open ones without pausing ordinary operations, then take the exclusive lock for the
   copy/swap/reopen. A snapshot that outlives the window yields `ErrDatabaseBusy`.
3. `Compact` closes the handle, calls `CompactFile`, reopens the same path with the
   existing bbolt options and reinitialises the root bucket. On failure it reopens the
   current file (the original before the rename, the compacted copy after it) and returns
   the error; a failed compaction before the rename leaves the original readable.
4. `MetricsRepo.Compact` flushes pending samples, then delegates to the database. The
   domain `Repository`, `AppStore` and `NopMetricsRepo` gain the operation.
5. `POST /api/system/storage/compact` is protected, rate-limited (one per 10 s, like
   history purge), returns `{before,after,freed}`, and invalidates the storage usage
   cache. The UI adds a confirmed action to Storage & retention and refreshes usage.
6. The offline path and the `manage-stack.sh compact` action remain the only way to
   compact the other six databases; this is recorded as debt.

### Bundle C — Registry-backed MQTT topics

1. Add `mqtt.TopicAuthority` and `WithTopicAuthority`; `isKnownTopic` checks the fixed
   bridge set first and then the authority. A nil authority accepts only bridge topics,
   which is the safe default for isolated tests.
2. Add `AppStore.HasDeviceFriendlyName`: resolve the name through the mapper without a
   hash/log fallback, then accept a stored Zigbee2MQTT device whose current name matches or
   an active bridge device that has not been stored (for example a zero-expose device).
   Removed and renamed names follow the next `bridge/devices` refresh, matching the prior
   `AddTopic` behaviour; provider-only names are rejected.
3. Remove `topics`, `mu`, `newKnownTopicSet`, `AddTopic` and `RemoveTopic` from
   `MqttService` and the `MqttClient` contract. Remove the controller calls and the
   rename handler's dependency on the MQTT client; the registry is authoritative.
4. Inject the authority at the composition root (`internal/hub.go`) and in
   `testing/hubharness` so `KnowsTopic` remains the readiness signal. Update mocks and
   MQTT tests to use a small fake authority, including concurrent update/delivery.

### Alternatives considered

1. Rewrite every `page.route`/`route.fetch()` URL to a worker port. Rejected: 35
   `route.fetch()` calls and the module-level `HUB_API` constants would need edits, and
   `page.request` still bypasses routes.
2. Start four mock/Go pairs in the global `webServer`. Rejected: local one-worker runs
   would pay for unused servers, and the config cannot map a worker to a pair.
3. Use `bbolt.Compact` against the live file and rename without closing. Rejected: the
   open handle would keep writing the old inode, silently losing post-swap writes.
4. Add a global lifecycle coordinator for all seven databases now. Rejected for scope:
   the per-database gate solves metrics, the largest store; the other owners keep the
   offline path and a follow-up can reuse the gate.
5. Keep `AddTopic`/`RemoveTopic` as bookkeeping and only add an authority. Rejected:
   the stale map is the defect; the controller registry is already authoritative.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 101, plan and tasks; one branch for the three requested follow-ups | PASS | pending |
| NH-02 | No device update, command or automation semantics change; compaction only rewrites the metrics file | PASS (design) | pending |
| NH-03 | Compaction route is authenticated and rate-limited; no paths/values in responses; test proxy is loopback-only | PASS (design) | pending |
| NH-04 | MQTT authority and storage lifecycle boundaries documented in [ADR-001](adr-001-compaction-and-topic-authority.md); compaction route additive; no wire-format change | PASS (design) | pending |
| NH-05 | Regression tests for worker isolation, compaction and topic filtering; race and full suites recorded | PASS (design) | pending |
| NH-06 | Compaction is non-destructive and recoverable; the snapshot drain gate prevents the swap under a reader; failures leave the original; durability window unchanged | PASS (design) | pending |
| BE-01 | MQTT authority injected at composition; store owns name validation | PASS (design) | pending |
| BE-02 | No `DeviceLifetimeService`, debounce or automation input change | N/A | N/A |
| BE-03 | Worker fixture lifecycle, DB snapshot-drain gate and shutdown ownership defined; race tests planned | PASS (design) | pending |
| BE-04 | Storage format unchanged; compaction preserves keys; query meaning unchanged | PASS (design) | pending |
| BE-05 | New route documents auth/error/success; no device values exposed | PASS (design) | pending |
| FE-01 | Storage action stays in the existing settings component; no new state module | PASS (design) | pending |
| FE-02 | Compaction response is additive; no changed device payload | PASS (design) | pending |
| FE-03 | Busy/success/error states; confirmation; usage refresh | PASS (design) | pending |
| FE-04 | Existing button/confirm controls; keyboard path and desktop/mobile layout checked | PASS (design) | pending |
| FE-05 | No household data in the proxy or compaction response | PASS (design) | pending |

## Contracts, data, rollout

- **Browser test infrastructure:** test-only cookie, proxy and ports; no production
  route or payload. `E2E_EXTERNAL_SERVERS` remains the escape hatch.
- **HTTP:** `POST /api/system/storage/compact` is additive. Success:
  `{"before":<bytes>,"after":<bytes>,"freed":<bytes>}`. Failure:
  `{"error":"<bounded category>"}` with 429 for the rate limit, 409 for an open snapshot
  that did not drain, or 500 for a compaction failure. It requires the normal session.
- **Persistence:** no format change; the compacted file is an ordinary bbolt database
  readable by older binaries. A failure leaves the original in place.
- **MQTT:** no broker contract change; filtering is internal. A hub restart is not
  required to observe a device removal because the registry is read live.
- **Versioning:** the Storage action is a new user-visible capability → MINOR
  (`3.2.0` in `frontend/package.json`). Test infrastructure and MQTT filtering alone
  would be PATCH; the bundle takes the higher bump.
- **Rollback:** revert the branch; the compacted database remains readable by the
  previous binary. The proxy/worker fixtures are test-only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-06, FR-01…FR-04 | `frontend/playwright.config.ts`, `frontend/e2e/support/fixtures.ts`, `frontend/tools/server/proxy.mjs`, `backend/internal/hub_test.go` | `E2E_WORKERS=2 npx playwright test --project=desktop`; two consecutive runs; worker server failure test | PASS (local): two workers started disjoint mock/Go pairs; cookie 0/1 routed to different mocks; Go fixture served on 4220; desktop StorageSettings/SystemHealth/automations/home/ExposeControl/NotificationBell and mobile StorageSettings/SystemHealth passed. Identity mismatch fails fast; a negative startup injection test is UNRUN. |
| AC-07, AC-09, AC-13, FR-05…FR-07 | `backend/utils/storage`, `backend/internal/metrics/storage`, `backend/internal/api/system_storage.go`, `frontend/src/components/hub/settings/StorageSettings.vue` | `go test ./utils/storage ./internal/metrics/storage ./internal/api ./store`; Storage-settings browser flow | PASS (local): snapshot-drain gate keeps reads/writes moving, 409 busy path, size/data and retained-reading checks, API success/failure/rate-limit tests, and browser success/failure/usage-refresh flows pass |
| AC-08, AC-11 | `backend/utils/storage`, `backend/internal/metrics/storage` | snapshot read/write progress, busy timeout, rate-limit test | PARTIAL (local): read/write progress and busy/rate-limit paths pass; concurrent prune/rollup during the swap is not separately exercised |
| AC-10 | `backend/utils/storage`, `backend/internal/storage/compaction` | `CompactFile` symlink/locked-file failures; API fake failure | PARTIAL (local): symlink refusal and locked-file behaviour pass; a real copy/sync/rename failure injection is UNRUN |
| AC-12 | `frontend/src/components/hub/settings/StorageSettings.vue`, `frontend/e2e/StorageSettings.spec.ts` | desktop/mobile compaction success/failure/usage refresh | PARTIAL (local): success, failure and usage-refresh flows pass; the loading/busy phase is not asserted |
| AC-14…AC-19, FR-08/FR-09 | `backend/internal/mqtt`, `backend/internal/controllers`, `backend/store`, `backend/testing/hubharness` | `go test -race ./internal/mqtt/... ./internal/controllers/... ./internal/services/... ./repository/...` | PASS (local): nil-authority, bridge allow-list, active zero-expose bridge, removed/renamed, provider rejection, reconnect and store-backed race tests pass |
| NFR-01/SC-01 | `frontend` | two-worker desktop and mobile suites; no cross-worker state | PASS (local): full desktop 234 passed/9 skipped and full mobile 89 passed with two workers; repeated-run/CI evidence still pending |
| NFR-02/SC-02 | backend storage tests | compacted fixture size drops; all keys readable; failure path | PASS (local): retained readings counted after compaction, storage size/data tests, API failure/409 tests |
| NFR-03/SC-03 | MQTT tests | authority lookup is a map + store lookup; race suite | PASS (local): no hash/log fallback on unknown names; affected `-race` packages green |

Commands: `cd backend && go build ./... && go test ./...`; affected
`go test -race ./internal/mqtt/... ./internal/metrics/... ./utils/storage/... ./internal/api/... ./store/...`;
`cd frontend && npm test -- --runInBand && npm run lint && npm run build && npm run type-check:e2e`;
`E2E_WORKERS=2 npx playwright test --project=desktop` and `--project=mobile` for changed
pages.

## Debt, risks, exceptions

- Online compaction is metrics-only. Other databases still require the offline action;
  a shared all-owner coordinator is a follow-up.
- Compaction pauses ordinary metrics reads/writes and the flush loop during the file copy,
  close, swap and reopen, so a large file can extend the normal one-second durability window.
  This is bounded, maintenance-only and recorded as a limitation; the normal-path window is
  unchanged.
- A reopen after a swap retries briefly. If the transient lock outlives the retries, metrics
  operations report unavailable until an admin retries compaction (which reopens) or the hub
  restarts.
- `Close` serializes behind an in-flight `Compact`; if open snapshots outlive its five-second
  drain window it returns `ErrDatabaseBusy` and leaves the database open. Shutdown logs the
  error; the process still exits.
- Compaction waits for an open snapshot without pausing ordinary reads/writes. A snapshot
  that outlives the bounded drain window yields 409 `compaction_busy`; the action can be
  retried.
- The E2E proxy is an extra test process. It binds loopback only and is not shipped.
- Per-worker Go fixtures multiply process startup; the prebuilt binary keeps this
  small. CI worker count is measured before raising it.
- The MQTT authority does one store lookup per message. The store path is a mapper map
  plus a memory-repo map; it is not a full scan.
- No exceptions requested.

## Completion

Implemented locally on 2026-12-09. Backend `go build`, `go vet`, the broad package suite
and affected race suites pass; frontend Jest (175 suites, 1209 tests), lint (0 errors),
`type-check:e2e` and the production build pass under Node 24 (the default Node 18 shell
cannot run the Vite config). Both full browser suites passed with two workers: desktop 234
passed/9 skipped and mobile 89 passed, including the compaction
success/failure/usage-refresh flows and the Go automation hub. One earlier desktop run had
a LoggerSettings disconnect flake; it passed in isolation and on the full rerun. The first
two-worker CI run and the nightly lane remain UNRUN. Version: MINOR (`3.2.0`).
