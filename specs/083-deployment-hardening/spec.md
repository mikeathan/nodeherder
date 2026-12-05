# Spec: Deployment hardening and health probes

ID: 083 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: backend, frontend (nginx config), deployment/CI

## Problem, scope, exclusions

The container stack still runs the application image as root, builds with a floating Go
image, emits no version stamp and has no health endpoints or healthchecks. Compose pulls
mutable third-party tags, keeps unbounded JSON logs and hard-codes the timezone. nginx
caches the SPA shell, lets a static-extension regex beat the API prefix, and has no SSE
settings. These are DEP-01, DEP-02, DEP-04 and DEP-05 in
[plan 05](../../docs/improvement-plans/05-deployment.md); FEAT-01 (spec 082) deliberately
left `/healthz`, `/readyz` and container healthchecks to DEP-02.

Current evidence (read 2026-12-05):

- `backend/Dockerfile` uses `golang:1.26` while `backend/go.mod` pins Go 1.26.11; the
  runtime is `gcr.io/distroless/static-debian12` (root), the build has no `-trimpath` or
  `-ldflags`, and no `HEALTHCHECK`.
  ([Dockerfile](../../backend/Dockerfile), [go.mod](../../backend/go.mod))
- No liveness or readiness route exists. The authenticated aggregate snapshot is
  `GET /api/system/health`; the collector already computes MQTT state, storage,
  maintenance, lanes, WebSocket and integration status.
  ([hub.go](../../backend/internal/hub.go), [collector.go](../../backend/internal/systemhealth/collector.go))
- Compose publishes the backend port, uses `koenkk/zigbee2mqtt` and
  `eclipse-mosquitto:2` without a patch tag, has `depends_on` without health conditions,
  no log rotation and `TZ: Europe/London` hard-coded in three services.
  ([docker-compose.backend.yml](../../docker-compose.backend.yml),
  [docker-compose.frontend.yml](../../docker-compose.frontend.yml))
- `frontend/Dockerfile` uses `nginx:alpine`; `frontend/config/nginx.conf` has
  `location /api/` (a regex static location wins for `.js`/`.svg` API paths), no
  `index.html` no-cache rule, `expires max` for every matching asset, a hard-coded
  `Connection "Upgrade"` and no buffering/timeouts for `/api/mcp/events`.
- `scripts/manage-stack.sh` resolves proxy peers but does not prepare or check the
  bind-mounted `backend/data` and `backend/logs` for the image user's UID.
- CI builds and smoke-tests the images without starting them, so the probe and non-root
  user are untested; CI also does not compare the Dockerfile Go version with `go.mod`.

In scope: DEP-01, DEP-02, DEP-04 and DEP-05 as one deployment slice. Out of scope:
single-project Compose profiles and nginx → `backend` service (DEP-03), multi-arch
publishing and pull mode (DEP-06), backup/restore (DEP-07), TLS/security-header expansion
(SEC-08), the full smoke stack (CI-06), configurable hub timezone semantics (BEC-06/
FEAT-02), and changes to device, metrics or automation behaviour.

## Scenarios and acceptance

### US-01 — Run the backend as a versioned, non-root image (P1)

Independent verification: Docker image inspection and a started container in CI.

- AC-01: Given the production backend image, when it is inspected or run, then its
  configured user is the distroless non-root user (`nonroot`/65532) and the process can
  serve `/healthz` with bind-mounted data and log directories owned by 65532.
- AC-02: Given a build with `APP_VERSION=1.2.3`, when the image runs without a runtime
  override, then the version reported by the authenticated health snapshot and the
  startup log is `1.2.3`; a source build without the value reports `dev`.
- AC-03: Given the same image, when the binary is built, then the build uses
  `-trimpath` and `-ldflags "-s -w -X main.version=..."`, and the builder image tag
  equals the `go` directive in `backend/go.mod` (1.26.11).
- AC-04: Given a Linux host whose `backend/data` or `backend/logs` is not owned by
  65532, when `scripts/manage-stack.sh start|rebuild backend|all` runs, then it stops
  before starting the containers and prints the exact one-time `chown` command; it never
  changes ownership silently. A host where both directories are already owned by 65532
  starts normally.
- AC-05: Given the backend container, when its healthcheck runs, then it uses the
  image's own `-healthcheck` probe (no shell or `curl` in the image), and the probe exits
  non-zero when the hub is not ready.

### US-02 — Expose public liveness and readiness booleans (P1)

Independent verification: handler tests and the started container in CI.

- AC-06: Given any request to `GET /healthz` without a session, then the response is
  `200 application/json` with only `{"status":"ok"}` and `Cache-Control: no-store`; it
  does not read cookies or any component state.
- AC-07: Given `GET /readyz` without a session, then it is `200` with
  `{"status":"ok"}` only while the MQTT broker link is connected; it is `503` with
  `{"status":"degraded"}` when disconnected, and `503` with `{"status":"unknown"}`
  before the first broker result during the 30-second startup window.
- AC-08: Given either public route, then the body contains no version, uptime, device,
  topic, path, error, credential or integration detail. The authenticated
  `GET /api/system/health` snapshot keeps its existing fields and auth behaviour.
- AC-09: Given the broker reconnects, when the next readiness request arrives, then the
  route returns `200` without restarting the backend.

### US-03 — Give Compose readiness-aware startup (P1)

Independent verification: Compose model test and started-container CI check.

- AC-10: Given the backend service, then Compose declares a healthcheck using
  `/backend/nodeherder -healthcheck` with an interval, timeout, retries and a
  start period longer than the 30-second MQTT unknown window.
- AC-11: Given the MQTT service, then Compose declares a broker healthcheck that does
  not embed credentials; Zigbee2MQTT and the backend wait for it with
  `depends_on: condition: service_healthy`.
- AC-12: Given a stopped broker, then the backend becomes unhealthy after the configured
  retries and reports the same condition through `/readyz`; no container is restarted
  automatically by the health status alone.

### US-04 — Pin the runtime supply chain and bound logs (P2)

Independent verification: Compose model test, image inspection and CI check.

- AC-13: Given the deployment files, then external runtime images use exact tags:
  `eclipse-mosquitto:2.0.23`, `koenkk/zigbee2mqtt:2.14.4`,
  `nginx:1.31.10-alpine`, and the backend builder is `golang:1.26.11`. The distroless
  runtime is pinned by digest, the Node builder uses an exact patch tag, and the setup
  script uses the same mosquitto tag. No service uses `latest` or a bare major tag.
- AC-14: Given every service in both Compose files, then JSON-file logging is bounded
  to `max-size: 10m` and `max-file: 3` through one shared anchor per file.
- AC-15: Given any service, then its timezone is `${TZ:-UTC}`; the root `.env.example`
  documents `TZ` and the upgrade notes call out the default change from Europe/London.
- AC-16: Given a dependency update PR, then Renovate updates the pinned tags; CI fails
  when the backend Dockerfile Go tag and `backend/go.mod` diverge.

### US-05 — Fix nginx routing and caching without weakening headers (P2)

Independent verification: config test, `nginx -t` and existing browser layout spec.

- AC-17: Given an API path ending in `.js`, `.svg` or another static extension, then it
  is proxied to the backend, not served from the frontend root.
- AC-18: Given the SPA shell, then `/index.html` and any history route serving it are
  `no-cache`; only hashed `/assets/` files receive a long cache. Non-hashed favicon,
  manifest and other files are not given `max` caching.
- AC-19: Given a WebSocket upgrade, then `Connection` is derived from
  `$http_upgrade` and the read timeout is bounded; given `/api/mcp/events`, then proxy
  buffering is disabled and the read timeout is one hour.
- AC-20: Given every response served by nginx, then `X-Content-Type-Options: nosniff`
  and `Referrer-Policy: same-origin` remain present (spec 075 AC-29), including static
  files and proxied responses.
- AC-21: Given the frontend image, then `nginx -t` and the built `index.html` smoke
  check still pass, and the SPA fallback still serves deep links.

### US-06 — Document and roll out the change safely (P2)

Independent verification: docs review and upgrade procedure.

- AC-22: Given an existing Linux installation, then the upgrade notes state the
  one-time `sudo chown -R 65532:65532 backend/data backend/logs`, the new default `TZ`,
  the pinned image versions and how to roll back by reverting the Compose/Dockerfile
  tags.
- AC-23: Given `docs/setup.md` and `docs/ci.md`, then they describe the health routes,
  non-root ownership, configurable `TZ`, the probe in CI and the current Go/Node
  versions; the stale "Go 1.25" text is removed.
- AC-24: Given the release, then `frontend/package.json` and its lockfile move to the
  next MAJOR (`2.0.0`). The additive health routes alone would be MINOR, but the
  non-root image requires a one-time host/keyring ownership migration and the Compose
  default timezone changes from Europe/London to UTC, which AGENTS.md treats as
  plausibly breaking until reviewed.

## Requirements and success

- FR-01: MUST harden the backend image: non-root distroless runtime, pinned builder
  matching `go.mod`, trimmed/stripped build, version stamp and image healthcheck;
  acceptance: AC-01–AC-03, AC-05.
- FR-02: MUST add public, data-free `GET /healthz` and `GET /readyz`; readiness follows
  the MQTT link state; acceptance: AC-06–AC-09.
- FR-03: MUST add Compose healthchecks and readiness-aware `depends_on` without
  credential-bearing commands; acceptance: AC-10–AC-12.
- FR-04: MUST pin third-party runtime images, bound JSON logs and make `TZ`
  configurable; acceptance: AC-13–AC-16.
- FR-05: MUST fix nginx API-prefix precedence, shell caching, WebSocket/SSE proxying
  while preserving security headers; acceptance: AC-17–AC-21.
- FR-06: MUST prepare/check backend bind-mount ownership and document the migration;
  acceptance: AC-04, AC-22–AC-23.
- FR-07: MUST document the routes and deployment changes and bump MINOR;
  acceptance: AC-22–AC-24.
- NFR-01: `/healthz` and `/readyz` MUST respond within 1 second without a broker and
  MUST NOT perform filesystem walks or external I/O; readiness reads only the
  collector's in-memory MQTT source.
- NFR-02: The public route bodies MUST stay below 256 bytes; no household data, secrets
  or raw errors may appear (NH-03).
- NFR-03: The image MUST remain non-root at runtime; no new published port is added.
- NFR-04: Healthchecks MUST tolerate the existing 30-second startup window and MUST NOT
  restart containers by themselves.
- NFR-05: The existing nginx security headers, gzip, SPA fallback, API and WebSocket
  contracts MUST remain backward compatible.
- SC-01: The CI container job starts the backend without a broker, sees `/healthz`
  `200`, `/readyz` `503`, `-healthcheck` exit non-zero, and `Config.User=nonroot:nonroot`.
- SC-02: The Compose model test asserts healthchecks, pinned images, logging, `TZ` and
  `depends_on` conditions.
- SC-03: `nginx -t`, the built-asset smoke check, backend tests/build/vet and the
  frontend build/lint/test suites pass.

## Entities and external interfaces

HTTP (new, public, additive):

```
GET /healthz
200 application/json
{"status":"ok"}

GET /readyz
200 application/json  {"status":"ok"}        // MQTT connected
503 application/json  {"status":"degraded"}  // MQTT disconnected
503 application/json  {"status":"unknown"}   // before first broker result
```

Both responses are `Cache-Control: no-store`; no request body, cookies or auth header
are read. `/api/system/health` is unchanged and remains authenticated.

CLI (new flag):

```
nodeherder -healthcheck [-port N]
```

Performs one GET to `http://127.0.0.1:<port>/readyz` with a 3-second total timeout and
exits 0 only for HTTP 200. It does not load env files, open stores or start goroutines.

Image/deployment:

- Backend image runs as `nonroot:nonroot` (65532); bind mounts `backend/data` and
  `backend/logs` must be writable by that UID. The distroless base is pinned by digest.
  The image pre-creates those directories and
  the two keyring `managed` directories with the same owner (keyring directories mode
  0700) so new named volumes inherit them; existing keyring volumes need the one-time
  chown in the upgrade notes.
- Healthcheck default: interval 15s, timeout 5s, retries 3, start period 60s.
- Mosquitto healthcheck: `nc -z 127.0.0.1 1883` (TCP listener). The broker uses
  password auth, so a `$SYS` probe would need credentials in the command; this spec
  deliberately tests listener liveness instead.
- Pinned tags as listed in AC-13; Renovate owns future bumps.
- `TZ` defaults to `UTC` for Compose services; `backend` scheduling logic is unchanged
  until BEC-06/FEAT-02.

Boundary ownership: the new handlers live in `internal/api`; the collector exposes a
side-effect-free `MQTTState` view. The CLI probe lives in package `main`. Compose,
Dockerfile, nginx and `manage-stack.sh` remain deployment adapters. No domain state,
persistence format or device command changes.

Compatibility: additive HTTP routes and flag; hardened image user is a one-time host
ownership migration; pinned tags are narrower but API-compatible; nginx config keeps
existing paths and headers. Rollback: restore the previous image/Compose/nginx files;
data format is unchanged. Release: MINOR.

## Questions and assumptions

- Q1 — What does readiness mean? Resolution: the broker link only, because it is the
  core device path and cheap to read. Optional integrations, lanes, disk and WebSocket
  counters stay in the authenticated snapshot; making an optional assistant service a
  readiness dependency would violate NH-06. Consequence: a hub with a healthy broker but
  an unavailable integration is ready and shows degraded detail in the UI.
- Q2 — Public route exposure. Resolution: both routes are public booleans with no data.
  Container healthchecks cannot authenticate, and the backend port is already reachable
  on the deployment network. The response reveals only process readiness. The future
  SEC-07 port narrowing is unaffected. Owner: engineering.
- Q3 — Version in `/readyz`. Resolution: no. DEP-01's intent (version stamped in the
  image and logged at startup, available in the authenticated health snapshot) is met
  without public fingerprinting. Consequence: operators use `/api/system/health` or logs.
- Q4 — Non-root ownership. Resolution: run as 65532, pre-create and check the two
  writable bind mounts, and fail with an explicit chown command on Linux. An automatic
  host-UID mapping was rejected for this slice: it changes the image's user contract and
  the Compose service model, and needs its own review. Consequence: existing Linux
  deployments need one privileged command during upgrade.
- Q5 — Mosquitto probe. Resolution: TCP listener check (`nc -z`) because the broker
  requires a password and secrets must not enter Compose healthcheck commands. It does
  not prove auth succeeds; the backend readiness check does. Consequence: a broker that
  listens but rejects auth is healthy at the broker layer and not ready at the backend.
- Q6 — Image tags. Resolution: pin the exact versions observed in the registries on
  2026-12-05 (`2.0.23`, `2.14.4`, `1.31.10-alpine`, `1.26.11`). Renovate updates them via
  PR. Consequence: manual upgrades need a tag change, which is the intent.
- Q7 — Default timezone. Resolution: `TZ` defaults to `UTC` as plan 05 specifies;
  existing installs that relied on the hard-coded Europe/London must set `TZ` in `.env`.
  Consequence: recorded as a rollout note, not a silent change.
