# Plan: Deployment hardening and health probes

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)
Programme source: [plan 05 DEP-01/02/04/05](../../docs/improvement-plans/05-deployment.md);
consumes the health collector from [spec 082](../082-system-health/spec.md).

## Context and design

Observed facts:

- `backend/Dockerfile` builds with `golang:1.26` and copies the binary into
  `gcr.io/distroless/static-debian12`, so the process runs as root. `APP_VERSION` is a
  build arg and runtime env already; `main.resolveVersion` reads it and falls back to
  `dev`, but the binary itself is unstamped.
- `main.readArgs` already parses `-port`, then `prepareRuntime` loads env files and
  ensures data/log directories before the store opens. A probe must branch before that.
- `internal/systemhealth.Collector` computes MQTT state with a 30-second startup window
  and is already injected into the router through `WithSystemHealth` (`optionsConfig`).
  `newRouter` has the collector before registering `/api/system/health`, so the public
  routes can use the same value.
- `Router.PublicGET` bypasses `authProvider.Middleware()`; the protected middleware is
  applied per route, so public routes are explicit and do not read cookies.
- Compose backend bind-mounts `./backend/data` and `./backend/logs`. Docker creates a
  missing bind-mount directory as root, so a non-root process cannot write it. The
  deployment target is Linux (docs/setup.md); Docker Desktop on macOS usually remaps
  bind-mount permissions.
- Mosquitto is configured with `allow_anonymous false` and a password file
  (`backend/scripts/setup-backend.sh`), so a `$SYS` healthcheck would need credentials.
- `frontend/config/nginx.conf` is a `conf.d` server file, so a `map` block may sit beside
  the server block (included in `http`). `expires` sets cache headers without `add_header`,
  which preserves the server-level security-header inheritance.
- `frontend/Dockerfile` copies only `config/nginx.conf`; any new nginx snippet would need
  an extra COPY. This plan avoids a snippet by using `expires` instead of per-location
  `add_header`.
- CI's container job builds both images with `--network none` and only runs `-h`/`nginx
  -t`/asset checks. `workflow-lint` already installs Go, so it can compare the Dockerfile
  builder with `go.mod`.

Design:

### 1. Backend image and version (`backend/Dockerfile`, `backend/main.go`)

- Builder: `FROM golang:1.26.11 AS builder` (exact `go` directive from `go.mod`;
  Renovate keeps them aligned). Build with
  `CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=${APP_VERSION}" -o nodeherder .`.
- Runtime: `gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab`,
  `USER nonroot:nonroot`,
  `WORKDIR /backend`, `HEALTHCHECK --interval=15s --timeout=5s --start-period=60s --retries=3 CMD ["/backend/nodeherder","-healthcheck"]`.
  The image pre-creates `/backend/data`, `/backend/logs` and both keyring `managed`
  directories owned by 65532 (keyring `managed` directories at mode 0700) so new named
  volumes inherit that owner and mode; existing keyring volumes need the documented
  one-time chown.
- `main.go`: `var version = "dev"`; `resolveVersion` returns `APP_VERSION` when set,
  otherwise the stamped variable; log `NodeHerder <version> starting` before opening
  the store. The env value keeps the existing Compose behaviour; the stamped value makes
  a bare image report its build.
- New `healthcheck.go` (package `main`): `probeReadiness(client, url)` with a 3-second
  client timeout and one GET to `/readyz`; `runHealthcheck(port)` returns the process exit
  code. `main` branches immediately after `readArgs` and never loads env or opens stores
  in probe mode.
- `args.go`: add `-healthcheck` bool and keep `-port`. Help text documents it.
- No entrypoint or shell is added; the probe is the binary itself.

### 2. Public liveness and readiness (`internal/api`, `internal/systemhealth`, `hub.go`)

- Add `Collector.MQTTState(now)` returning the same computed
  `connected|disconnected|unknown` used by the snapshot. It calls only the injected MQTT
  source; no storage walk, filesystem access or network call.
- `internal/api/health.go`:
  - `NewLivenessHandler()` writes `200 {"status":"ok"}`.
  - `NewReadinessHandler(collector)` maps the MQTT state: connected → `200 ok`;
    disconnected → `503 degraded`; unknown → `503 unknown`. A nil collector is
    `unknown`.
  - Both set `Content-Type: application/json` and `Cache-Control: no-store`; neither
    reads the request body, cookies or auth state.
- `internal/hub.go`: register `PublicGET("/healthz", ...)` and
  `PublicGET("/readyz", NewReadinessHandler(health))` next to the protected
  `/api/system/health` route. The authenticated snapshot is unchanged.
- The readiness response deliberately omits version, uptime and component detail; those
  remain in `/api/system/health` (spec 082).

### 3. Compose health, ownership and pins

- `docker-compose.backend.yml`:
  - `backend.user: "65532:65532"` documents the image user even though the image sets it.
  - `backend.healthcheck` uses `["CMD","/backend/nodeherder","-healthcheck"]` with
    interval 15s, timeout 5s, retries 3, start_period 60s.
  - `depends_on`: `mqtt: condition: service_healthy`,
    `zigbee2mqtt: condition: service_started`. `mqtt` gains a TCP healthcheck
    `["CMD","nc","-z","127.0.0.1","1883"]` (interval 10s, timeout 3s, retries 5,
    start_period 10s); `zigbee2mqtt` depends on `mqtt: service_healthy`.
  - `image: eclipse-mosquitto:2.0.23`, `koenkk/zigbee2mqtt:2.14.4`, `TZ: ${TZ:-UTC}`.
  - One `x-logging` anchor (`json-file`, `max-size: 10m`, `max-file: 3`) applied to
    every service.
- `docker-compose.backend-dev.yml` gets the same `user`, `TZ` default and logging
  anchor; no broker healthcheck because the dev file has no broker.
- `docker-compose.frontend.yml` gets `TZ: ${TZ:-UTC}` and the same logging anchor.
- `frontend/Dockerfile`: `FROM node:24.23.0-alpine` and `FROM nginx:1.31.10-alpine`.
- `backend/scripts/setup-backend.sh`: use `eclipse-mosquitto:2.0.23` for the password
  helper so setup and runtime match.
- `scripts/manage-stack.sh`: `prepare_backend_storage` runs for `start`/`rebuild` when
  the backend is in scope and not `--dry-run`. It `mkdir -p`s `backend/data` and
  `backend/logs`; on Linux it reads the owner UID with `stat -c %u` and, when it is not
  65532, exits with the exact one-time `sudo chown -R 65532:65532 ...` command. It never
  chowns. It also rejects an owner that lacks write permission. Other platforms skip the
  check because Docker Desktop remaps ownership. The usage text names the check.
- `.env.example` (new, root): `DATA_ROOT`, `Z2M_DEVICE`, `Z2M_SERIAL_PORT`, `TZ`,
  `MQTT_BIND_ADDRESS`/`Z2M_BIND_ADDRESS` with the `TZ` default and a note to set
  `TZ=Europe/London` to preserve the previous hard-coded value.

### 4. nginx (`frontend/config/nginx.conf`)

- Add `map $http_upgrade $connection_upgrade { default upgrade; '' close; }`.
- Keep the server-level security headers; use `expires` rather than `add_header` in
  locations so the headers stay inherited.
- `location ^~ /api/` proxies the API before any static-extension regex; the regex static
  location is removed.
- `location = /index.html { expires -1; }` (no-cache) and
  `location ^~ /assets/ { expires 1y; access_log off; }` for hashed output. The SPA
  fallback remains `try_files $uri $uri/ /index.html` under `location /`; favicon,
  manifest and other non-hashed files therefore get no long cache.
- `location /ws`: `proxy_http_version 1.1`, `Upgrade $http_upgrade`,
  `Connection $connection_upgrade`, `proxy_read_timeout 120s`.
- `location = /api/mcp/events`: same proxy target/headers plus
  `proxy_buffering off`, `proxy_cache off`, `proxy_read_timeout 1h`,
  `proxy_set_header X-Accel-Buffering no`.
- Keep gzip, `server_name`, proxy headers and the existing upstream
  `host.docker.internal:4110` (DEP-03 owns the service-name change).

### 5. CI and documentation

- `workflow-lint`: after shellcheck, compare `go.mod`'s version with the backend
  Dockerfile builder, e.g. `grep -F "FROM golang:${version} AS builder"`.
- `stack-tools`: run the new `frontend/config/nginx.test.cjs` assertions (API prefix
  precedence, index no-cache, `/assets/` cache, upgrade map, SSE settings, header
  inheritance) alongside the existing tool tests.
- `containers` backend step: start the image with tmpfs (or CI-owned) data/log dirs,
  a read-only `backend/configs` mount and no broker; wait for `/healthz`; assert
  `/readyz` is 503 and `-healthcheck` exits non-zero; assert
  `docker inspect --format '{{.Config.User}}'` is `nonroot:nonroot` and
  `docker inspect --format '{{.Config.Healthcheck.Test}}'` names the probe. Keep the
  existing `-h` check.
- `docs/setup.md`: add a "Container user and health" section with the one-time chown
  command, the health URLs, probe behaviour, `TZ` default and the pinned versions;
  correct the stale "Go 1.25" line to the `go.mod` version.
- `docs/ci.md`: describe the started-container probe/non-root check, the Dockerfile
  toolchain pin check and the nginx config test; update the "Dockerfiles retain their
  builder versions" wording to say the builder is pinned to `go.mod`.
- `docs/improvement-plans/05-deployment.md`: mark DEP-01/02/04/05 implemented after
  merge (task deliberately post-merge); no approval is claimed.

### Alternatives considered

- Run the image as the host UID (`${PUID}:${PGID}`) to avoid chown: rejected for this
  slice. It changes the image's user contract and the Compose model, and would make the
  image be tested under a different user than it ships with. Recorded as a possible
  follow-up if the chown step proves too costly.
- Make `/readyz` an authenticated detail route: rejected. Container healthchecks cannot
  authenticate without embedding a token, and the authenticated `/api/system/health`
  already holds the detail. Public boolean matches plan 05's option.
- Use the aggregate health status for readiness: rejected. The aggregate degrades when
  the optional integration runtime is unavailable, which would make an optional service
  a container dependency (NH-06). Readiness uses the MQTT link only.
- Add an nginx include snippet for security headers: rejected. It needs another COPY
  and a second file; `expires` preserves inheritance with no duplication.
- Add healthchecks to Z2M/frontend: Z2M has no stable unauthenticated endpoint in this
  slice; nginx already fails its own startup if the config is invalid. Out of scope.
- Docker `HEALTHCHECK` only, no Compose healthcheck: rejected because `depends_on`
  conditions need a Compose-level healthcheck and the start period should be explicit.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 083 + plan + tasks; each workstream has acceptance and exclusions; plan 05 is the programme source | PASS (artifacts) | pending |
| NH-02 | No device command, state, metrics, automation or feedback-loop path changes; readiness reads the existing MQTT status; restart policy untouched | PASS (design) | pending |
| NH-03 | New public routes return fixed booleans only; no cookies/body read; no secrets in healthcheck commands; image runs non-root; no new published port | PASS (design) | pending |
| NH-04 | Additive HTTP/flag contract, no persistence change; deployment/config/image user changes documented; nginx paths preserved. No ADR: the alternatives are recorded here and no domain boundary changes | PASS (design) | pending |
| NH-05 | Handler/probe/collector/Compose/nginx tests listed in traceability; CI starts the real image; no broker or household device needed | PASS (plan) | pending |
| NH-06 | Readiness is bounded and side-effect-free; healthchecks do not restart containers; optional integrations excluded; image/data ownership migration has an explicit recovery command; log rotation bounds disk | PASS (design) | pending |
| BE-01 | Handlers adapt HTTP; readiness uses the `systemhealth` collector; no store/repository or domain change | PASS (design) | pending |
| BE-02 | No `DeviceLifetimeService`, dedup, debounce, automation or MQTT publish change | N/A — no device semantics | N/A |
| BE-03 | Probe is synchronous with a 3-second client timeout and no goroutine; readiness reads a copy under the existing status lock; no new shared state | PASS (design) | pending |
| BE-04 | No storage key/query/retention change; ownership migration is documented; startup errors still name the path | PASS (design) | pending |
| BE-05 | New public routes documented with auth/payload; MQTT healthcheck has no credentials; authenticated health payload unchanged | PASS (design) | pending |
| FE-01 | No Vue store/component change; nginx is deployment config | N/A — no frontend state | N/A |
| FE-02 | API/WS payloads and consumers unchanged; public routes are operator/deployment contracts, documented | PASS (design) | pending |
| FE-03 | No UI control or network-state behaviour change; readiness is consumed by Docker only | N/A — no browser flow | N/A |
| FE-04 | No interactive control or layout change; SPA fallback covered by the existing layout spec | N/A — no UI control | N/A |
| FE-05 | No secret enters `VITE_*`, bundles, Compose healthcheck commands or public bodies | PASS (design) | pending |

## Contracts, data, rollout

HTTP (new, public, no auth):

```
GET /healthz   -> 200 {"status":"ok"}
GET /readyz    -> 200 {"status":"ok"} | 503 {"status":"degraded"} | 503 {"status":"unknown"}
```

Both are `application/json` with `Cache-Control: no-store`. Consumers: Compose
healthcheck via the `-healthcheck` CLI and future CI-06 smoke. No existing route or WS
event changes; `/api/system/health` stays authenticated and unchanged.

CLI: `nodeherder -healthcheck [-port N]`, exit 0 only on a 200 from `/readyz`.

Configuration/deployment:

- Runtime images pinned as in the spec; `TZ` defaults to `UTC`; JSON logs capped at
  3 × 10 MiB per service.
- Backend image user changes from root to `nonroot` (65532). One-time host migration:
  `sudo chown -R 65532:65532 backend/data backend/logs` on Linux; Docker Desktop is
  expected to remap and only warns.
- Compose healthchecks add startup gating: mqtt healthy → z2m/backend; backend starts
  after mqtt is healthy. Backend may be unhealthy (503 readiness) while the broker is
  down; `restart: unless-stopped` does not restart on unhealthy.
- Rollback: restore the previous Dockerfile/Compose/nginx files and image tag; no data
  migration. Release: MAJOR (`frontend/package.json` 2.0.0). The health routes and CLI flag are
  additive, but the non-root image requires a one-time host/keyring ownership migration
  and the default `TZ` changes, which is plausibly breaking until reviewed.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01–AC-03, AC-05 | `backend/Dockerfile`, `backend/main.go`, `backend/args.go`, `backend/healthcheck.go` | `go test .` for probe/version; `go build ./...`; CI builds the image, inspects `Config.User`/`Config.Healthcheck` and runs `-healthcheck` | PASS (local image run) |
| FR-02, AC-06–AC-09 | `backend/internal/api/health.go`, `backend/internal/systemhealth/collector.go`, `backend/internal/hub.go` | `go test ./internal/api/... ./internal/systemhealth/...`: liveness/readiness status matrix, no-store, no detail, recovery; `go test -race` on those packages | PASS |
| FR-03, AC-10–AC-12 | `docker-compose.backend.yml`, `scripts/manage-stack.compose.test.cjs` | Compose model test asserts healthchecks, conditions, user and commands; started-container CI step checks `/healthz` 200, `/readyz` 503 and probe exit | PASS (model + started container) |
| FR-04, AC-13–AC-16 | `docker-compose.backend.yml`, `docker-compose.backend-dev.yml`, `docker-compose.frontend.yml`, `frontend/Dockerfile`, `backend/scripts/setup-backend.sh`, `.github/workflows/ci.yml` | Compose model test asserts exact image tags, logging options and `TZ`; workflow-lint compares `go.mod` with the Dockerfile | PASS (model; CI pin step added) |
| FR-05, AC-17–AC-21 | `frontend/config/nginx.conf`, `frontend/config/nginx.test.cjs`, `frontend/Dockerfile` | `node --test frontend/config/nginx.test.cjs`; container `nginx -t` and index check; existing `layout.spec.ts` SPA fallback | PASS (`nginx -t` + config/browser) |
| FR-06, AC-04, AC-22 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs`, `docs/setup.md` | Mocked script tests for the Linux UID/mode pass/fail/hint and the dry-run skip; manual review of the command | PASS |
| FR-07, AC-23/24 | `docs/setup.md`, `docs/ci.md`, `docs/improvement-plans/05-deployment.md`, `frontend/package.json`, lockfile | docs review; `npm test`/`npm run build`; MINOR bump recorded in the PR | PASS locally; plan 05 status post-merge |
| NFR-01/02 | `backend/internal/api/health.go` | handler tests with a fake collector source; assert body size, no-store, <1s on a fake clock; no storage source called | PASS |
| NFR-03/04 | Dockerfile, Compose | image inspection and Compose model test; assert no new ports and the start period | PASS (model + image inspection) |
| NFR-05, SC-03 | nginx config, frontend image | `nginx -t`, built index, `npm run build`, and the existing browser layout spec | PASS (`nginx -t` + build/browser) |

Selected checks (run from the component directories; record exact results in Completion):

- `backend/`: `go test ./... -count=1`, `go build ./...`, `go vet ./...`,
  `go test -race ./internal/api/... ./internal/systemhealth/...`.
- `frontend/`: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`; `npm run test:e2e -- --project=desktop` for the nginx/SPA
  fallback path (add `--project=mobile` only if layout changes; this plan changes no UI).
- Repo: `node --test frontend/config/nginx.test.cjs`,
  `NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs`,
  `node --test scripts/manage-stack.test.cjs`.
- Container/manual: build the backend and frontend images; inspect user/healthcheck;
  run the backend without a broker and check the three readiness outcomes; run
  `nginx -t`; no real broker, Zigbee2MQTT, serial device or household data.

## Debt, risks, exceptions

- The 65532 chown is a migration step, including the two pre-existing keyring volumes.
  Missing it produces a clear startup error or unavailable integrations; manage-stack
  covers the bind mounts and docs cover the volumes and external `--connections` keys.
  Docker Desktop may mask it. If it proves common, host-UID mapping needs its own spec.
- `backend/scripts/setup-backend.sh` repeats the Mosquitto tag. The Compose model test
  now fails if it drifts from `docker-compose.backend.yml`; Renovate updates the Compose
  file, so a tag bump needs the setup script updated in the same PR. The Dockerfile and
  Compose healthcheck timings are also checked for drift.
- `nc -z` proves the broker listens, not that auth succeeds. Backend readiness covers the
  authenticated link; a future broker-side probe would need a dedicated credential.
- Readiness depends on the broker by design. During a broker outage the backend reports
  unhealthy but keeps serving; no auto-restart is configured, so this is observational.
- Pinned tags go stale until Renovate opens a PR. The security trade-off is deliberate
  (reproducible upgrades) and owned by CI-03.
- `TZ` default changes from Europe/London to UTC for installs without `.env`. Log and Z2M
  timestamps can shift by an hour; documented in the upgrade note, not silently hidden.
- nginx `expires` must keep security-header inheritance; the config test checks the
  structure and the container smoke test checks `nginx -t`. A future move to
  `add_header` per location must repeat headers.
- The public body is fixed, but the routes are reachable wherever port 4110 is published.
  SEC-07 narrows that port later; no household data is exposed.
- No exceptions requested and no maintainer approval claimed. Constitutions are
  proposed.
- Programme statuses in `docs/improvement-plans` are updated only after merge.

## Completion

Implemented on `feat/deployment-hardening` (spec 083). Actual checks run locally:

- Backend (`backend/`): `go test ./... -count=1` — pass; `go build ./...` and
  `go vet ./...` — pass; `go test -race ./internal/api/... ./internal/systemhealth/...`
  — pass; `golangci-lint run --new-from-rev=origin/main ./...` (v2.15.0) — 0 issues.
- Frontend (`frontend/`): `npm test -- --runInBand` — 172 suites / 1169 tests pass;
  `npm run lint` — 0 errors (110 existing warnings); `npm run build` — pass;
  `npm run type-check:e2e` — pass.
- Browser: full `npm run test:e2e -- --project=desktop` — 229 passed, 9 skipped
  (3.5 m); no UI source changed, so the mobile project was not repeated.
- Workflow: `actionlint .github/workflows/ci.yml` — pass.
- Deployment tooling: `node --test frontend/config/nginx.test.cjs
  scripts/manage-stack.test.cjs` — 74 passed;
  `NODEHERDER_COMPOSE_BINARY=$(command -v docker-compose) NODEHERDER_COMPOSE_TESTS=1
  node --test scripts/manage-stack.compose.test.cjs` — 18 passed; `bash -n` and
  `shellcheck` on the changed scripts — pass.
- Built images (Colima `colima-nhci`, Docker 29.2.1, arm64): backend
  `nodeherder-backend:ci` built from `APP_VERSION=ci-local`; frontend
  `nodeherder-frontend:ci` built in production mode.
- Backend image: `Config.User=nonroot:nonroot`; both keyring volumes initialise with
  `managed/` at UID 65532 mode 0700, which the repository first-run key check requires;
  healthcheck test is
  `["CMD","/backend/nodeherder","-healthcheck"]` with 15s/5s/60s/3; startup log shows
  `NodeHerder ci-local starting`.
- No broker: `/healthz` `200 {"status":"ok"}`; `/readyz` `503 {"status":"unknown"}`;
  `docker exec ... -healthcheck` exits 1 with `readiness status 503`.
- With `eclipse-mosquitto:2.0.23` on a user-defined network: `/readyz`
  `200 {"status":"ok"}` and the in-image probe exits 0. The broker container's
  `nc -z 127.0.0.1 1883` healthcheck succeeds, confirming BusyBox `nc` is present.
- Broker stopped: `/readyz` became `503 {"status":"degraded"}` in 1s; broker restarted:
  `200 {"status":"ok"}` in 2s, with no backend restart (AC-09).
- Supply chain: the distroless runtime is pinned to the multi-arch digest
  `sha256:afa5c872...`, and the Node builder is `24.23.0-alpine`.
- Frontend image: `nginx -t` passes, built `index.html` exists, and the rendered config
  contains `location ^~ /api/` and the upgrade map. Served responses keep both security
  headers on `/`, `/index.html`, hashed assets and proxied API errors; the shell and
  non-hashed files are `no-cache`, while `/assets/` is `max-age=31536000`.

Limitations: the GitHub Actions workflow itself was not executed locally (actionlint and
all equivalent local commands passed); the mobile E2E project was not repeated because no
UI source changed. No real Zigbee2MQTT/serial device or household data was used. Existing
root-owned keyring volumes are not auto-detected by `manage-stack.sh`; the documented
one-time chown and the integrations startup log remain the signal. Plan 05 status is
intentionally left for the merge commit.
