# Spec: Single Compose project and real-stack smoke

ID: 084 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: deployment, frontend (nginx config), CI, backend (runtime networking)

## Problem, scope, exclusions

Deployment still needs two Compose files joined by the manager, nginx reaches the backend
through `host.docker.internal`, and the manager discovers the proxy gateway/container
address at startup to build `TRUSTED_PROXY_CIDRS`. There is no CI job that starts the
real stack. DEP-03 and CI-06 in [plan 05](../../docs/improvement-plans/05-deployment.md)
remove that topology workaround and prove the stack end to end. Spec 083 already added
the healthchecks and non-root image that this work relies on.

Current evidence (read 2026-12-05):

- `scripts/manage-stack.sh` joins `docker-compose.backend.yml` and
  `docker-compose.frontend.yml`, resolves proxy peers by inspecting the Compose network
  and frontend container, writes `.generated/compose.proxy-allowlist.yml`, and appends
  that override.
- `frontend/config/nginx.conf` proxies `/api/` and `/ws` to
  `http://host.docker.internal:4110`; `docker-compose.frontend.yml` adds
  `host.docker.internal:host-gateway`.
- The backend publishes `4110:4110`; the frontend publishes `80:80`; MQTT/Z2M keep their
  configurable bind addresses.
- CI builds images and probes one no-broker container, but never starts the Compose
  stack or proves the nginx proxy.
- `setup-backend.sh` independently generates the broker password and patches Z2M; those
  files and service hostnames are outside this change.

In scope: one Compose project with `core`/`ui` profiles; fixed internal edge network and
static proxy trust; nginx → `backend` service; backend port unpublished; manager/profile
mapping and migration docs; a CI real-stack smoke job for MQTT + backend + frontend.
Out of scope: changing MQTT/Z2M credential or configuration generation, service names,
images, data paths, device behaviour, DEP-06 image publishing, DEP-07 backup/restore,
TLS (SEC-08), and narrowing MQTT/Z2M ports (SEC-07).

## Scenarios and acceptance

### US-01 — One stack, same commands and data (P1)

Independent verification: Compose model tests, manager tests and manual/compose smoke.

- AC-01: Given the repository, when Compose is configured, then one `compose.yml`
  declares profiles `core` (backend, mqtt, zigbee2mqtt) and `ui` (frontend), keeps the
  existing service names, env files, bind mounts and named volumes, and keeps
  `docker-compose.connections.yml` as an override.
- AC-02: Given `manage-stack.sh start|rebuild backend|frontend|all`, then the scope maps
  to the same services and flags; `start frontend` also starts backend and mqtt so
  nginx can resolve its static upstream, while stop/down/logs/status keep their scoped
  service lists.
- AC-03: Given MQTT/Z2M setup, then `setup-backend.sh` still generates the broker
  credentials and patches Z2M exactly as before; service hostnames remain `mqtt` and
  `zigbee2mqtt`, so `MQTT_URL=tcp://mqtt:1883` needs no change key or config rewrite.

### US-02 — Internal networking and trusted proxy (P1)

Independent verification: Compose model test and a proxy/auth smoke request.

- AC-04: Given the Compose project, then frontend and backend share a dedicated `edge`
  network with a fixed subnet; MQTT and Z2M do not join it; nginx proxies to
  `backend:4110`; no `host.docker.internal` mapping remains.
- AC-05: Given `TRUSTED_PROXY_CIDRS` is not explicitly configured, then the backend
  trusts only the edge subnet; an explicit value still wins. The `.generated` proxy
  files and network/container discovery are removed.
- AC-06: Given the default stack, then backend `4110` is not published; the frontend
  `80`, MQTT and Z2M configured ports are unchanged; `/api/system/health`,
  `/api/mcp` and `/ws` still work through the frontend proxy.
- AC-07: Given a local sign-in request through the frontend proxy, then the backend sees
  the trusted frontend peer and local sign-in remains available under the existing
  auth rules.

### US-03 — Real-stack CI smoke (P1)

Independent verification: CI job starting the actual stack.

- AC-08: Given a CI run, then a smoke job starts `mqtt`, `backend` and `frontend`
  (without Z2M or a serial device) from the built images, waits for the backend
  healthcheck, and proves the broker link is ready.
- AC-09: Given the running smoke stack, then `GET /` through nginx returns the frontend,
  `GET /api/system/health` returns the auth challenge rather than a proxy/404 error,
  and the auth-mode route resolves through the proxy.
- AC-10: Given the smoke job, then it tears the stack and its temporary volumes down,
  uses dummy credentials/config and no household device, and joins the existing
  aggregate required-check job.

### US-04 — Migration and rollback (P2)

Independent verification: docs review and manual upgrade procedure.

- AC-11: Given an existing two-file deployment, then the upgrade notes say to
  `down`/recreate once, keep the same Compose project name, and that data/volumes are
  preserved; rollback restores the previous files and recreates the containers.
- AC-12: Given external clients using `host:4110` directly, then the upgrade notes name
  that exposure change and the supported nginx paths (`/api/`, `/ws`, `/api/mcp`) so
  consumers move before the port is removed.
- AC-13: Given docs and scripts, then every `docker-compose.backend.yml` /
  `docker-compose.frontend.yml` reference is replaced by `compose.yml` + profiles, and
  the release stays MAJOR (`2.0.0`) because the Compose file/port layout changes.

## Requirements and success

- FR-01: MUST consolidate to one `compose.yml` with `core`/`ui` profiles and preserve
  service names, data, env and manager semantics; acceptance: AC-01/02.
- FR-02: MUST move nginx to the `backend` service and remove `host.docker.internal`;
  acceptance: AC-04/06.
- FR-03: MUST use a dedicated fixed-subnet edge network for proxy trust and retire
  `.generated` discovery; acceptance: AC-05/07.
- FR-04: MUST leave MQTT/Z2M credentials, keys and configuration generation unchanged;
  acceptance: AC-03.
- FR-05: MUST add a CI smoke job for MQTT + backend + frontend; acceptance: AC-08–AC-10.
- FR-06: MUST document the one-time migration, direct-port removal and rollback;
  acceptance: AC-11–AC-13.
- NFR-01: The smoke stack MUST start from cold in CI within 10 minutes and leave no
  containers/volumes after success or failure.
- NFR-02: No new public port is added; the backend port is removed from the host.
- NFR-03: The fixed edge subnet MUST be documented and overridable if it conflicts.
- NFR-04: Existing auth, WS, MCP, device and metrics contracts MUST not change.
- NFR-05: MQTT/Z2M service hostnames and env contracts MUST remain compatible.
- SC-01: Compose model tests prove profiles, networks, ports, mounts, env and absence of
  `host.docker.internal`.
- SC-02: The CI smoke stack reaches backend health, proxy and auth checks and tears down.
- SC-03: Backend/frontend unit, build, lint, browser and deployment tooling checks pass.

## Entities and external interfaces

Compose:

```
compose.yml
  profiles: core -> backend, mqtt, zigbee2mqtt ; ui -> frontend
  networks: core (backend/mqtt/z2m), edge (backend/frontend, fixed subnet)
  backend: no published port; TRUSTED_PROXY_CIDRS defaults to edge subnet
  frontend: 80 -> nginx -> backend:4110
  mqtt: existing bind-address port; zigbee2mqtt: existing bind-address port
  volumes/env files: unchanged
docker-compose.connections.yml: unchanged override
```

HTTP/WS: unchanged. nginx continues to serve `/api/`, `/api/mcp` (including
`/api/mcp/events`) and `/ws`; direct backend access becomes container-internal.
Health: unchanged `/healthz`, `/readyz`, `/api/system/health`.

MQTT/Z2M: `MQTT_URL=tcp://mqtt:1883`, service names, generated credentials and
`setup-backend.sh` behavior unchanged.

Rollout: same project name; `manage-stack.sh down` then `rebuild`/`up` replaces
containers. Data/volumes survive. Keep `compose.yml` and profiles; do not keep the old
files. Rollback: restore old files/tags and recreate. Release stays MAJOR.

## Questions and assumptions

- Q1 — Fixed subnet. Resolution: use `172.30.0.0/24` for `nodeherder_edge`, overridable
  through `NODEHERDER_EDGE_SUBNET`; document conflicts. Consequence: a host already
  using that range must override it.
- Q2 — Direct backend access. Resolution: remove the published port; supported external
  paths are the frontend proxy (`/api/`, `/ws`, `/api/mcp`). Consequence: direct
  `host:4110` scripts and health probes must move to container health or nginx.
- Q3 — Profiles vs explicit services. Resolution: `core`/`ui` profiles with the manager
  passing the profile flags; explicit service names still work for one-off commands.
- Q4 — Z2M in smoke. Resolution: exclude Z2M (serial device); the broker, backend and
  proxy cover the deployable path. Consequence: Z2M startup is a deployment-host check.
- Q5 — MQTT/Z2M credentials. Resolution: unchanged; setup script and configuration
  patching stay as they are (AC-03). Consequence: this spec must not touch key/config
  generation.
- Q6 — Release. Resolution: keep `2.0.0`; the Compose file/port layout is a breaking
  deployment contract.
