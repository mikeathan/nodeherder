# Plan: Single Compose project and real-stack smoke

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)
Programme source: [plan 05 DEP-03 / plan 06 CI-06](../../docs/improvement-plans/05-deployment.md).

## Context and design

Observed facts:

- `scripts/manage-stack.sh` builds one Compose invocation from two files when the scope is
  `all`, discovers the gateway/frontend address and writes
  `.generated/compose.proxy-allowlist.yml`.
- The backend is published on `4110:4110`; the frontend uses
  `host.docker.internal:4110`; nginx repeats proxy headers by hand.
- `docker-compose.connections.yml` is already an override and only changes backend
  environment/mounts.
- `setup-backend.sh` owns broker password generation and Z2M patching; service names
  `mqtt` and `zigbee2mqtt` are referenced from `MQTT_URL` and Z2M config.
- CI has separate `containers` and `frontend-e2e` jobs but no Compose smoke; the
  `test` aggregate lists every required job.
- The image already runs as nonroot and pre-creates data/log/keyring directories; spec
  083 covers ownership.

Design:

### 1. `compose.yml`

Create one file replacing `docker-compose.backend.yml` and
`docker-compose.frontend.yml`:

- `x-logging` anchor unchanged.
- `backend`: `profiles: ["core"]`, build, `image:
  ${NODEHERDER_BACKEND_IMAGE:-nodeherder-backend:local}`, no published port, env files,
  bind mounts, keyring volumes, `user: "65532:65532"`, healthcheck, `TZ`, logging,
  `depends_on: mqtt: service_healthy`, networks `core` and `edge`, and
  `TRUSTED_PROXY_CIDRS: ${TRUSTED_PROXY_CIDRS:-${NODEHERDER_EDGE_SUBNET:-172.30.0.0/24}}`.
- `mqtt`: `profiles: ["core"]`, existing image/pins, bind-address port, logging, TZ,
  healthcheck, network `core`.
- `zigbee2mqtt`: `profiles: ["core"]`, existing image/pins, bind-address port, device,
  data mounts, TZ, logging, `depends_on: mqtt: service_healthy`, network `core`.
- `frontend`: `profiles: ["ui"]`, build, `image:
  ${NODEHERDER_FRONTEND_IMAGE:-nodeherder-frontend:local}`, port 80, TZ, logging,
  network `edge`, no `extra_hosts`. nginx uses the static Compose DNS name; the manager
  starts backend and mqtt alongside `start frontend` so the name exists before nginx.
- `networks`: `core` (default bridge) and `edge` (bridge with
  `${NODEHERDER_EDGE_SUBNET:-172.30.0.0/24}`).
- volumes: `integration-secrets`, `device-provider-secrets`.

`docker-compose.connections.yml` stays; its service key is `backend`, which still exists.

`docker-compose.backend-dev.yml`: keep for native backend development; it is not part of
the production manager. Update only docs references if needed.

### 2. nginx

Change both API/SSE/WS proxy targets from `http://host.docker.internal:4110` to the
Compose `backend` service. The manager starts backend and mqtt alongside `start frontend`
so the static name resolves before nginx config load. Remove the frontend Compose
`extra_hosts`; no other nginx caching/header change.

### 3. `manage-stack.sh`

- Compose array: `-f "$ROOT_DIR/compose.yml"` only; keep the optional connections
  override.
- Profile mapping: backend scope → `--profile core`; frontend → `--profile ui`; all →
  both. Add profile args to every compose command (`up`, `pull`, `ps`, `logs`, `down`,
  `config`).
- Remove `PROXY_OVERRIDE`, `proxy_allowlist_configured`, `addressed_cidr` and
  `prepare_proxy_allowlist`; remove `.generated` creation and the trust warning.
- Keep `prepare_backend_storage` and build/version logic.
- `down` with `all` runs one `down`; partial down keeps the current stop/remove
  semantics. Do not delete volumes/network implicitly.
- Usage text: `compose.yml`, profiles, fixed edge network and the backend port removal;
  no proxy discovery note.
- `validate` still runs `config --quiet` with profiles so required variables are checked.

### 4. Tests

- `scripts/manage-stack.test.cjs`: update fixtures to one `compose.yml`; replace proxy
  discovery tests with profile/network assertions; keep scope, failure, dry-run, storage
  ownership and version tests. Assert no `.generated` path.
- `scripts/manage-stack.compose.test.cjs`: fixture copies `compose.yml`; assert
  profiles, service names, edge subnet, backend has no published port, frontend
  `80`, MQTT/Z2M bind ports, nginx no `host.docker.internal`, `TRUSTED_PROXY_CIDRS`
  default, connections overlay, pins/logging/TZ/user/healthchecks.
- `frontend/config/nginx.test.cjs`: assert both proxy targets are `backend:4110` and no
  `host.docker.internal`.
- `scripts/manage-stack.test.cjs` no longer exercises `MOCK_GATEWAY` etc.

### 5. CI-06 smoke job

Add a `smoke` job:

- checkout, setup buildx, build backend/frontend images with tags
  `nodeherder-backend:ci` / `nodeherder-frontend:ci` (or compose build with those image
  names).
- create temporary `backend/.env` / `.env.production` with dummy `JWT_SECRET_KEY` (≥32
  bytes), `OAUTH_CALLBACK_URL`, `APP_ENV=production`, and `DATA_ROOT` fixture with an
  anonymous Mosquitto config; `backend/data`, `backend/logs` chowned to 65532.
- `NODEHERDER_BACKEND_IMAGE=nodeherder-backend:ci
  NODEHERDER_FRONTEND_IMAGE=nodeherder-frontend:ci
  docker compose --profile core --profile ui up -d mqtt backend frontend`
- wait for `docker compose ps --format json` backend health `healthy` and
  `docker compose exec -T backend /backend/nodeherder -healthcheck`.
- `curl http://127.0.0.1/` 200; `curl /api/system/health` → 401 (proxy reaches auth);
  `curl /api/auth/mode` → 200.
- `docker compose ... down -v --remove-orphans` in a trap; remove temporary dirs.
- add `smoke` to the `test` aggregate `needs`.
- document in `docs/ci.md` with no household device and dummy credentials.

### 6. Migration and docs

- `docs/setup.md`: replace two-file commands with `compose.yml` + profiles; document the
  one-time recreate, same project name, data preservation, backend 4110 removal and
  supported nginx paths; update manual equivalent and stack manager table.
- `docs/runtime-reliability.md`: update nginx target and proxy trust description.
- `docs/connections.md`: direct Compose users use `-f compose.yml -f
  docker-compose.connections.yml`; managed key volumes unchanged.
- `README`/`docs` grep for old filenames; update.
- `.env.example`: add `NODEHERDER_EDGE_SUBNET` note.
- Plan 05/06 status after merge only.

### Alternatives considered

- Keep two files and only change nginx: rejected; proxy discovery remains and CI smoke
  would not prove a single project.
- Trust all Docker private ranges: rejected for NH-03; use one dedicated edge subnet.
- Keep backend 4110 published for compatibility: rejected as DEP-03's intent; consumers
  move to nginx and the migration is documented.
- Use a fixed subnet immediately: accepted with override; conflicts are documented.
- Start Z2M in smoke: rejected (serial device); Z2M startup remains a host check.
- Use `docker compose build` in smoke: accepted only if buildx cache keeps it within
  budget; prefer pre-built image tags.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 084 + plan + tasks; deployment/CI has acceptance and exclusions | PASS (artifacts) | pending |
| NH-02 | No device/MQTT publish, state, metrics or automation change; smoke never uses a real device | PASS (design) | pending |
| NH-03 | Backend port removed; fixed edge subnet is the only trusted proxy range; no secrets in smoke beyond dummy values | PASS (design) | pending |
| NH-04 | Compose file/profile/port contract documented; MQTT/Z2M names and env preserved; MAJOR rollout | PASS (design) | pending |
| NH-05 | Compose model, manager, nginx and CI smoke tests; no household device | PASS (plan) | pending |
| NH-06 | One-time recreate documented; data/volumes preserved; smoke tears down; rollback by restoring files | PASS (design) | pending |
| BE-01 | No handler/domain change; only network reachability and trusted proxy config | PASS (design) | pending |
| BE-02 | No device update semantics change | N/A | N/A |
| BE-03 | No new goroutine/timer; healthcheck unchanged | PASS (design) | pending |
| BE-04 | No storage/data path change | PASS (design) | pending |
| BE-05 | Existing routes/contracts unchanged; proxy trust documented | PASS (design) | pending |
| FE-01/03/04 | No Vue source/UI change | N/A | N/A |
| FE-02 | Existing API/WS contracts unchanged; nginx target only | PASS (design) | pending |
| FE-05 | No secrets enter browser config; smoke uses dummy values | PASS (design) | pending |

## Contracts, data, rollout

Compose (breaking deployment contract): one `compose.yml`; `core` = backend/mqtt/z2m,
`ui` = frontend; networks `core`/`edge`; backend no published port; frontend 80; MQTT/Z2M
ports unchanged. Probe consumers move to container health or nginx paths.

MQTT/Z2M: `setup-backend.sh`, `MQTT_URL=tcp://mqtt:1883`, broker credentials, Z2M
config and keys unchanged.

Migration: stop/recreate once with the same project name; data/volumes survive.
Rollback: restore old files/tags and recreate. Release: MAJOR `2.0.0` (already set).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/02, AC-01/02/04/06 | `compose.yml`, `scripts/manage-stack.sh`, manager/Compose tests | profile/network/port/mount/env assertions; manager command matrix | PASS |
| FR-03/AC-05/07 | `compose.yml`, nginx, manager tests | fixed subnet/trusted CIDR tests; proxy/auth smoke | PASS (local smoke) |
| FR-04/AC-03 | `backend/scripts/setup-backend.sh`, `MQTT_URL` | unchanged script/config test; no MQTT/Z2M key changes | PASS (unchanged) |
| FR-05/AC-08–10 | `.github/workflows/ci.yml`, `docs/ci.md` | smoke job green; teardown; aggregate includes job | local equivalent PASS; CI job unrun |
| FR-06/AC-11–13 | `docs/setup.md`, `docs/runtime-reliability.md`, `docs/connections.md`, `README`, `.env.example` | docs grep, manual upgrade procedure | PASS (review) |
| NFR-01/02/03 | compose/CI | timeout/teardown assertions; no 4110 publish; subnet override | PASS (local smoke; CI unrun) |
| NFR-04/05 | nginx, compose | existing contracts/E2E and MQTT/Z2M hostnames unchanged | PASS |

Selected checks: `go test ./...`, `go build ./...`, `go vet ./...`; frontend tests/lint/
build/type-check and targeted desktop E2E for proxy paths; `node --test` manager/nginx/
compose suites; `NODEHERDER_COMPOSE_TESTS=1` with a real Compose binary; `actionlint`;
`shellcheck`; real Compose smoke locally and in CI. No household devices.

## Debt, risks, exceptions

- Fixed subnet may conflict on a host; `NODEHERDER_EDGE_SUBNET` is the escape hatch.
- Removing 4110 is a real break for host-side scripts; docs name the migration.
- The first recreate drops old containers; data/volumes are untouched.
- `docker-compose.backend-dev.yml` remains a separate native-dev file; keep its docs
  clear.
- MQTT/Z2M key/config generation intentionally unchanged; if service names ever change,
  `MQTT_URL` and Z2M config must move in the same spec.
- No exceptions requested; constitutions proposed.

## Completion

Implemented on `feat/deployment-hardening` (spec 084). Actual checks:

- `node --test scripts/manage-stack.test.cjs frontend/config/nginx.test.cjs` — 67 passed.
- `NODEHERDER_COMPOSE_BINARY=$(command -v docker-compose) NODEHERDER_COMPOSE_TESTS=1
  node --test scripts/manage-stack.compose.test.cjs` — 20 passed. Asserts profiles,
  `core`/`edge` networks, fixed subnet, no backend published port, frontend 80,
  MQTT/Z2M ports, trust default/override, mounts/volumes, pins/logging/TZ/user/
  healthchecks, connections overlay and `backend:4110` nginx targets.
- `bash -n` and `shellcheck scripts/manage-stack.sh` — pass; `actionlint` — pass.
- Local real-stack smoke (Colima, amd64 emulated on arm64): built `nodeherder-backend:ci`
  and `nodeherder-frontend:ci`; started `mqtt`, `backend`, `frontend` with disposable
  volumes, anonymous test broker and dummy env; backend health became `healthy`;
  `docker exec backend /backend/nodeherder -healthcheck` exited 0; `GET /` through nginx
  was 200; `GET /api/system/health` through nginx was 401; `GET /api/auth/mode`
  returned `{"mode":"local"}`; `nc -z` and an anonymous MQTT publish/subscribe round-trip
  in the broker container succeeded. Stack and temporary volumes were removed.
- MQTT/Z2M: `setup-backend.sh`, `MQTT_URL=tcp://mqtt:1883`, service names, credentials,
  keys and Z2M patching are unchanged; only the Compose topology changed.

CI: PR run 47537912777 passed every check. `Real Stack Smoke` passed on the first run
(2m36s) and again after a job rerun (3m10s), including backend readiness, nginx proxy,
auth mode and the MQTT round-trip. The earlier failures came from Docker embedded DNS
returning SERVFAIL for nginx dynamic upstream resolution on the runner; nginx now uses a
static Compose upstream and `start frontend` includes backend/mqtt so the name exists at
config load.

Unrun: Z2M startup with a real serial device. The old two-file stack is intentionally
removed; rollback is restoring the previous files and tags.
