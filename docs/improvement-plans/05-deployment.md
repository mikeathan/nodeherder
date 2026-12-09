# Plan: Deployment

Status: Draft; DEP-01…05 implemented by specs 083–084; DEP-06 by [spec 090](../../specs/090-published-images/spec.md); DEP-07 by [spec 089](../../specs/089-backup-and-restore/spec.md); DEP-08/09 by [spec 098](../../specs/098-native-deployment-templates/spec.md) (local checks; merge review pending) | Updated: 2026-12-08
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Deployment (DEP)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Reproducible, least-privilege, observable deployments that work on amd64 and arm64 hosts, with
backup/restore and fewer moving parts in the stack manager.

## Current behaviour (verified 2026-12-03 baseline)

- Backend image: `golang:1.26` builder while `go.mod` pins Go 1.26.11 (CI reads go.mod);
  runtime `gcr.io/distroless/static-debian12` as root since spec 078 (was `base-debian12`; the
  static image needs embedded tzdata, now imported in `main.go`); no `-trimpath`/`-ldflags`; no
  version stamp; no `HEALTHCHECK` ([backend/Dockerfile:2,17](../../backend/Dockerfile)).
- No health/readiness endpoint exists in the backend.
- Compose: `koenkk/zigbee2mqtt` (latest), `nginx:alpine`, `eclipse-mosquitto:2` unpinned; `depends_on`
  without health conditions; default json-file logging without size limits; `TZ: Europe/London` hard-coded
  in backend, Z2M and frontend services ([compose.yml](../../compose.yml)).
- The previous two Compose files each declared a `nodeherder` network; nginx proxied to
  `host.docker.internal:4110` ([frontend/config/nginx.conf](../../frontend/config/nginx.conf)), so the
  backend saw the bridge gateway as the peer. DEP-03 replaced this with one `compose.yml` and
  a fixed edge subnet.
- nginx: `index.html` not marked no-cache; `expires max` also covers non-hashed favicon/svg/manifest;
  the regex static location beats the `/api/` prefix for `.js/.svg`-suffixed API paths (use `^~`);
  `Connection "Upgrade"` hard-coded; no SSE-specific buffering settings; no security headers (SEC-08).
- CI builds amd64 images and never publishes; hosts build locally via `manage-stack.sh rebuild`.
- No backup/restore for `backend/data` (bbolt) and `backend/configs`.
- Stale native assets (resolved by spec 098): `docs/service/*` previously hard-coded a personal
  home path and the old `node-herder` name; `docs/nginx/nodeherder_config` proxied `/ws/` while
  the app uses `/ws`; `makefile` removed `./nodeherder` at the repo root instead of
  `backend/nodeherder` and used `npm install` ([makefile](../../makefile)).
- `setup-backend.sh` defects: see BEC-07.

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| DEP-01 | Hardened backend image (nonroot static, pinned builder, trimmed, versioned) | M | S | — |
| DEP-02 | Health/readiness endpoints + container healthchecks | M | S | FEAT-01 |
| DEP-03 | Single Compose project with profiles; nginx → `backend` service; simplify proxy trust | M | M | — |
| DEP-04 | Pin third-party images; log rotation; configurable TZ | M | S | — |
| DEP-05 | nginx caching/routing fixes | L | S | — |
| DEP-06 | Multi-arch images published to GHCR on tag; `manage-stack.sh` pull mode | M | M | CI-07 |
| DEP-07 | Backup/restore (+ compaction hook) | H | M | PERF-03 |
| DEP-08 | Native deployment assets: systemd/nginx templates and makefile | L | S | — |
| DEP-09 | Upgrade runbook (incl. Zigbee2MQTT majors) | M | S | DOC-03 |

## Design

**DEP-01.** `FROM golang:<go.mod toolchain>` (single source: read in CI; Renovate keeps aligned),
`go build -trimpath -ldflags "-s -w -X main.version=$APP_VERSION"`, runtime
`gcr.io/distroless/static-debian12:nonroot` (CGO is already off), `USER nonroot`. Data/log/config
mounts need ownership `65532`: `manage-stack.sh` checks and prints a `chown` hint (no silent chmod).
`import _ "time/tzdata"` (BEC-06). Backend logs `version` at startup and in `/readyz`.

**DEP-02.** `/healthz` (process alive, public, no data) and `/readyz` (auth-protected detail or
public boolean only: MQTT connected, DBs open, WS diagnostics counts). `nodeherder -healthcheck`
performs a loopback GET (distroless has no curl). Compose `healthcheck` + `depends_on: condition:
service_healthy`; mosquitto healthcheck via `mosquitto_sub -t '$SYS/#' -C 1 -W 3`.

**DEP-03.** One `compose.yml` with profiles `core` (mqtt, zigbee2mqtt, backend) and `ui` (frontend);
`docker-compose.connections.yml` stays as an override. nginx `proxy_pass http://backend:4110`; trusted
proxy = the frontend container's network range, set once (e.g. a dedicated `internal` network with a
fixed subnet), so `prepare_proxy_allowlist` and `.generated/` can be retired. 4110 then unpublished
(SEC-02 step 2). Keep `manage-stack.sh` actions/flags unchanged (wrapper keeps `backend|frontend|all`
mapping to profiles). Existing installs: one-time `down` + `up`; volumes and bind mounts unchanged.

**DEP-04.** Pin `koenkk/zigbee2mqtt:<major.minor>`, `eclipse-mosquitto:2.0.x`, `nginx:1.x-alpine` (Renovate
updates via PR, DEP-06/CI-03). `x-logging` anchor: `json-file`, `max-size: 10m`, `max-file: 3`.
`TZ: ${TZ:-UTC}` in all services; `.env.example` documents it.

**DEP-05.** `location ^~ /api/`, `location = /index.html { add_header Cache-Control no-cache; }`,
long cache only for hashed `/assets/`; `map $http_upgrade $connection_upgrade`; for
`/api/mcp/events`: `proxy_buffering off; proxy_read_timeout 1h;`; WS `proxy_read_timeout 120s`.

**DEP-06.** Buildx multi-arch (`linux/amd64,linux/arm64`) images pushed to `ghcr.io/<owner>/nodeherder-{backend,frontend}`
on `v*` tags, with SBOM + provenance attestations. `manage-stack.sh pull|start --image-tag X.Y.Z`
uses published images (the image tag drops the git `v`); `rebuild` keeps local builds. Publishing
runs in a parallel job from native builder stages (spec 091). arm64 is built by Buildx; a QEMU runtime smoke was deferred (spec 090).

**DEP-07.** Implemented as `GET /api/system/backup` (session-authenticated, per-DB bbolt
`tx.WriteTo` snapshots + configs) and offline `nodeherder -backup`/`-restore`, driven by
`manage-stack.sh backup --to DIR` / `restore --from FILE` while the backend is stopped.
Restore validates the archive and version before swapping contents, keeps rollback
directories, and restores managed keyrings only with `--include-keys` (NH-03). Archive
rotation and a browser restore action remain open. Restore drill is in the CI smoke job.

**DEP-08.** Native assets in [docs/service/](../service/README.md): a hardened backend unit for user `nodeherder`,
`WorkingDirectory=/opt/nodeherder/backend`, `EnvironmentFile=/etc/nodeherder/nodeherder.env`,
`ProtectSystem=strict`, `StateDirectory=nodeherder` and `ReadWritePaths=` for data/logs/configs, plus
`nodeherder.target`. nginx serves `frontend/dist` and proxies `/api/`, `/api/mcp/events` and
`/ws` to `127.0.0.1:4110`. The Makefile keeps development targets (`build`, `dev`, `test`,
`lint`, `clean`) and never replaces `manage-stack.sh` for deployment.

**DEP-09.** The [upgrade runbook](../upgrade.md): pre-upgrade backup (compose/native, keyrings), pinned-image
bump, backend-before-frontend order, Z2M major upgrade notes (config keys removed, e.g.
`permit_join`), rollback by tag/image/binary, and post-upgrade verification.

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | DEP-02/03/06/07 specs; DEP-04/05/08 lightweight | PASS (plan) | pending |
| NH-02 | No device behaviour change | N/A — deployment only | N/A |
| NH-03 | Nonroot image, unpublished ports, backups exclude keys by default | PASS (design) | pending |
| NH-04 | Compose topology change documented with migration; health endpoints documented | PASS (design) | pending |
| NH-05 | Compose tests, smoke stack (CI-06), restore drill | PASS (design) | pending |
| NH-06 | Backup/restore recovery path; log limits bound disk use | PASS (design) | pending |
| BE-04 | Startup/config changes (TZ default, ownership) documented | PASS (design) | pending |
| BE-05 | Health/backup routes document auth and payloads | PASS (design) | pending |

## Contracts, data, rollout

- Nonroot image requires host directory ownership change → release note + stack-manager check (MINOR with warning; MAJOR if enforced).
- Compose consolidation: container names kept (`nodeherder-backend` etc.) so logs/status commands keep working.
- Rollback: previous tag images (DEP-06) + previous compose files; this deployment change does not alter storage. A rollback across the 3.0.0 metrics migration still requires the matching pre-upgrade backup.

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| DEP-01 | backend/Dockerfile | container job: `docker run --user` check, `-version` output | PASS by spec 083 |
| DEP-02 | internal/api, main.go, compose | `routes_test.go` health/readiness; smoke stack waits on healthy | PASS by spec 083 |
| DEP-03/04 | compose files, manage-stack.sh, nginx.conf | `scripts/manage-stack.test.cjs`, `manage-stack.compose.test.cjs` updated; `--dry-run` output reviewed | PASS by specs 083–084 |
| DEP-05 | frontend/config/nginx.conf | `nginx -t`; curl header/route assertions in smoke stack | PASS by spec 083 |
| DEP-06 | .github/workflows | tag dry-run on a fork or `workflow_dispatch`; arm64 QEMU smoke | PASS by spec 090 for multi-arch publish/pull mode; UNRUN: first main-push publish, arm64 runtime smoke |
| DEP-07 | internal/backup, internal/api/system_backup.go, manage-stack.sh | backup → wipe → restore drill in CI smoke (TST-06) | PASS by spec 089 locally; UNRUN: the new CI drill |
| DEP-08/09 | docs/service, docs/nginx, makefile, docs/upgrade.md | review; `systemd-analyze verify` on templates; `nginx -t`; `make -n`; link/anchor checks | PASS (local) by [spec 098](../../specs/098-native-deployment-templates/plan.md): units parse (staged verify exit 0), nginx test successful with a non-root wrapper, all Make targets dry-run and `make build-backend` pass, `git diff --check` and local links clean. UNRUN: target-host install/sandbox, root `nginx -t`/reload, live Z2M major and Compose/native upgrade drill. |
