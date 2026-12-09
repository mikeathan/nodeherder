# Spec: Per-worker browser isolation and performance follow-ups

ID: 101 | Status: Implemented (local checks; first two-worker CI run pending) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend, frontend, CI

## Problem, scope, exclusions

Three remaining items from the performance programme are independent but share one
branch because they close the same review findings:

- **E2E-09 — per-worker browser isolation.** `frontend/playwright.config.ts` starts one
  Node mock on 4110 and one Go fixture on 4120 for the whole job and forces
  `workers: 1` because their state is shared. PR browser jobs are still the CI critical
  path (spec 096 recorded 1m40s–2m44s against a 2.5 min target). Workers cannot increase
  until every worker owns its servers and the page traffic is routed to them.
- **PERF-03 follow-up — online metrics compaction.** Compaction exists only as the
  offline `nodeherder -compact` / `manage-stack.sh compact` path (spec 088). Reclaiming
  space requires stopping the hub. bbolt cannot have its file renamed under an open
  handle, so an online path needs a per-database lifecycle gate, a close/swap/reopen
  sequence and a protected maintenance action.
- **PERF-05 follow-up — MQTT topics from the controller registry.** The wildcard
  subscription still filters through an in-memory `AddTopic`/`RemoveTopic` set. Removed
  devices are not deleted from it (the remove handler never calls `RemoveTopic`), and a
  renamed device can linger. The registry (`AppStore`) is the authoritative device list.

In scope: a worker-scoped server/proxy fixture for E2E, the Go fixture's port
parameterisation, a per-database compaction lifecycle for `metrics.db`, a protected
compaction route and Storage-settings action, and a registry-backed MQTT topic
authority.

Out of scope: online compaction of the other six databases (offline compaction still
covers them), changing retention defaults, changing device update/automation semantics,
per-worker test scheduling beyond Playwright's worker model, and removing the
`AddTopic`/`RemoveTopic` interface methods from external consumers beyond this repo.

## Scenarios and acceptance

### US-01 — Browser shards run more than one isolated worker (priority P1)

Independent verification: Playwright suite with two workers, plus two workers in the
Go fixture; no test may observe another worker's state.

- AC-01: Given a normal E2E run, when a worker starts, then it owns a Node mock and a
  Go fixture on disjoint loopback ports and the fixture handshake (`run_id` and fixture
  name) succeeds for both.
- AC-02: Given two workers in one job, when each page makes API, `page.request` and
  WebSocket traffic to the compiled `localhost:4110` origin, then the request reaches
  that worker's servers only; no response or socket frame from the other worker is
  observed.
- AC-03: Given a test uses `signInAutomationHub`, when the page loads, then its HTTP and
  WebSocket traffic reaches that worker's Go fixture while ordinary mock tests continue
  to use the worker's Node mock.
- AC-04: Given `E2E_EXTERNAL_SERVERS=1`, when the suite runs, then it uses the documented
  external servers on 4110/4120 with one worker and does not start local servers.
- AC-05: Given a worker server fails to start or reports the wrong run id, then the
  affected tests fail with the captured server output instead of silently mutating a
  different fixture.
- AC-06: Given `E2E_WORKERS` is unset, then CI uses two workers per shard; the value can
  be raised to four without code changes.

### US-02 — Operators can compact the metrics database online (priority P1)

Independent verification: storage/API tests and a Storage-settings browser flow.

- AC-07: Given an authenticated user, when they call `POST /api/system/storage/compact`,
  then the metrics database is compacted into a temporary file, synced, atomically
  renamed and reopened, and the response reports before/after/freed bytes.
- AC-08: Given concurrent metrics writes, reads, a prune or a rollup, when compaction
  runs, then no operation observes a closed database; writers resume after the reopen
  and no stored reading is lost.
- AC-09: Given a backup snapshot is open, when compaction is requested, then it waits
  a bounded interval for the snapshot to close without blocking ordinary reads; if the
  snapshot outlives the interval, the action returns a bounded busy response and leaves
  the database open.
- AC-10: Given a failure while copying, syncing or renaming, then the original database
  remains readable, the temporary file is removed, and the action returns a bounded
  error.
- AC-11: Given a second compaction request while one runs, then the requests serialize
  or the later request receives a bounded rate-limit response; no two swaps overlap.
- AC-12: Given the Storage settings page, when the user chooses "Compact database" and
  confirms, then the button shows busy/success/error state, the reclaimed bytes are
  shown, and the usage report refreshes.
- AC-13: Given the offline `-compact` and `manage-stack.sh compact` paths, when they run,
  then their behaviour and output are unchanged.

### US-03 — MQTT accepts only current registry devices (priority P1)

Independent verification: MQTT, controller and store tests with a fake authority.

- AC-14: Given a device is registered in the store, when its topic message arrives, then
  the handler receives it without an `AddTopic` call.
- AC-15: Given a device is removed or renamed, when the next `bridge/devices` refresh
  arrives, then the old name is dropped and the new name is accepted; before that refresh
  the old name may still be accepted, matching the prior AddTopic behaviour.
- AC-16: Given `bridge/state`, `bridge/devices`, bridge response and logging topics, when
  they arrive, then they remain accepted regardless of the device registry.
- AC-17: Given an unknown topic, `.../set`, `.../get` or a provider-only device name,
  when it arrives, then it is dropped without creating a device or logging a routing
  error.
- AC-18: Given reconnect, when the wildcard subscription is restored, then filtering
  still uses the current registry and no per-topic broker subscription is created.
- AC-19: Given concurrent registry writes and message delivery, when `-race` runs, then
  no data race is reported.

## Requirements and success

- FR-01: Playwright starts a worker-scoped Node mock and Go fixture; the global
  `webServer` owns only the UI preview and a routing proxy.
- FR-02: A per-worker cookie identifies the worker; the proxy forwards HTTP and
  WebSocket traffic from the compiled `localhost:4110` origin to that worker's mock.
- FR-03: The Go browser fixture reads its listen port and frontend origin from the
  environment; its OAuth callback follows the same port.
- FR-04: `E2E_WORKERS` selects the worker count; CI defaults to two and the nightly lane
  keeps its current one-worker behaviour unless configured otherwise.
- FR-05: `KeyValueDatabase` exposes a `Compact` operation that quiesces the database,
  swaps the file and reopens it; `MetricsRepo` exposes the operation through
  `domain.Repository` and `AppStore`.
- FR-06: A protected, rate-limited `POST /api/system/storage/compact` action returns
  before/after/freed bytes and a bounded error category.
- FR-07: Storage settings exposes the action with confirmation, busy state and usage
  refresh; no device command or state is involved.
- FR-08: `mqtt.MqttService` accepts a `TopicAuthority`; bridge topics remain a fixed
  allow-list and device topics are resolved from the store.
- FR-09: `AddTopic`/`RemoveTopic` are removed from the MQTT client contract and their
  controller call sites; the store verifies the current friendly name.
- NFR-01: Two workers per shard must not produce cross-worker state leakage in repeated
  full-suite runs.
- NFR-02: Compaction must not lose a committed reading; the normal durability window
  remains the existing one-second metrics buffer. The file copy/swap pauses ordinary
  reads/writes and the flush loop, so a large database can extend that window while
  maintenance runs; the plan records this as a bounded maintenance limitation rather than a
  normal-path change.
- NFR-03: Topic filtering is a map lookup plus one store lookup per message; no full
  device scan.
- SC-01: Desktop and mobile browser suites pass with `E2E_WORKERS=2`; a second
  consecutive run passes.
- SC-02: A metrics fixture with free pages shrinks after online compaction and every
  stored key remains readable.
- SC-03: `go test -race ./internal/mqtt/... ./internal/metrics/... ./utils/storage/...`
  and the frontend lint/build/type-check pass.

## Entities and external interfaces

- **Worker routing:** `frontend/e2e/support/fixtures.ts` owns the worker fixture and
  page cookie. `frontend/tools/server/proxy.mjs` is a test-only HTTP/WebSocket proxy on
  4110. Worker mock ports start at 4210 and Go ports at 4220, stride 20, so the proxy and
  worker 0 cannot collide.
- **Go fixture:** `backend/internal/hub_test.go` reads `NODEHERDER_E2E_HUB_PORT` and
  `NODEHERDER_E2E_FRONTEND_ORIGIN`; defaults keep 4120/4100 for manual runs.
- **Storage:** `utils/storage.KeyValueDatabase.Compact() (CompactionResult, error)`;
  `domain.Repository.Compact()`; `AppStore.CompactMetrics()`. `CompactionResult`
  carries path, before and after bytes.
- **HTTP:** `POST /api/system/storage/compact` returns
  `{before, after, freed}` on success and `{error}` on failure; it requires the normal
  session, uses the same rate-limit pattern as history purge, returns 409 when snapshots
  do not drain, and never exposes paths.
- **MQTT:** `mqtt.TopicAuthority` with `IsKnownTopic(name string) bool`;
  `mqtt.WithTopicAuthority`. `AppStore.HasDeviceFriendlyName(name string) bool`
  resolves the mapper entry and verifies the current stored device or active bridge record,
  so active zero-expose devices remain accepted and provider/disabled names are rejected.
- **Compatibility:** the compaction route is additive (MINOR). Storage format is
  unchanged. MQTT filtering is internal; the broker contract stays
  `<baseTopic>/#`.

## Questions and assumptions

- Q1 — Worker count. Resolution: CI defaults to two; `E2E_WORKERS=4` is supported and
  measured before changing the default. The 2.5 min target is re-checked from the run
  summary, not assumed.
- Q2 — Proxy versus page rewriting. Resolution: a cookie-routed proxy is used because
  Playwright's `page.route` does not intercept `page.request` or `route.fetch()`, and a
  URL-rewriting fixture would require editing every fixture call and intercept.
- Q3 — Online compaction scope. Resolution: `metrics.db` only. The other databases keep
  the offline path; extending the lifecycle to all owners needs its own spec.
- Q4 — Compaction versus backup. Resolution: compaction admits no new snapshots and waits
  a bounded interval for open ones to drain, without blocking ordinary reads/writes. A
  snapshot that outlives the interval yields a 409 `compaction_busy`; the database stays
  open and the action can be retried.
- Q5 — Topic authority. Resolution: use `AppStore.HasDeviceFriendlyName` rather than the
  lazily populated `DeviceProcessor` registry; provider-only names are rejected because
  they are not Zigbee2MQTT topics.
