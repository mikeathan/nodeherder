# Spec: Native deployment templates and upgrade runbook

ID: 098 | Status: Implemented (local; review pending) | Owner: engineering | Updated: 2026-12-08
Constitution: 1.0.0 (proposed) | Components: deployment documentation and tooling; no backend/frontend behavior

Implements **DEP-08** and **DEP-09** from
[plan 05](../../docs/improvement-plans/05-deployment.md). This is NH-01 lightweight work:
documentation, service examples, an nginx example and a Makefile. No production Go or Vue
behavior changes.

## Problem, scope, exclusions

Native (non-container) deployment guidance in the repository is stale and unsafe to copy:

- `docs/service/*` hard-code a personal home path and user name, use the
  old `node-herder` name, run a personal `npm start` frontend, and include both a
  `nodeherder.service` and `nodeherder-backend.service` for the same job (the former on the
  obsolete port 9080). None use an environment file, a dedicated service user, hardening,
  or journald.
- `docs/nginx/nodeherder_config` proxies `/ws/` while the app registers `/ws`, sends
  `Connection $http_connection` for the SPA and a hard-coded `"Upgrade"`, and proxies the
  frontend to a Node port instead of documenting a static-root choice.
- The root `makefile` removes `./nodeherder` at the repository root (the build writes
  `backend/nodeherder`), uses `npm install`, and has a commented-out `run` target that cannot
  work.
- There is no upgrade runbook for either Compose or native installs. Operators must infer
  ordering, pinned-image bumps, Zigbee2MQTT major-upgrade changes and rollback from release
  notes and older setup sections.

In scope: replace the native systemd examples with a hardened backend unit, environment
example, target and install notes for `/opt/nodeherder`; correct the nginx example for the
real routes; replace the Makefile with working, documented targets; add an upgrade runbook;
link the new material from setup/README/repository-map and update DEP-08/09 traceability.

Out of scope: changing backend routes, ports, auth, storage or frontend behavior; adding a
new service manager abstraction; packaging `.deb`/container-native installers; changing
Compose topology or image pins; automated upgrade orchestration; Windows/macOS service
managers.

## Scenarios and acceptance

### US-01 — A native install can be reproduced from the repository (P1)

Independent verification: read the units, run `systemd-analyze verify`, follow the install
steps on a disposable Linux host.

- AC-01: `nodeherder-backend.service` uses `User=nodeherder`, `Group=nodeherder`,
  `WorkingDirectory=/opt/nodeherder/backend`, `EnvironmentFile=/etc/nodeherder/nodeherder.env`
  and `ExecStart=/opt/nodeherder/backend/nodeherder -port 4110`; it contains no personal
  path, user name or old `node-herder` branding.
- AC-02: The unit sets `ProtectSystem=strict`, `ReadWritePaths=` for the data, log and
  configuration directories, `StateDirectory=nodeherder` for keyrings, `NoNewPrivileges=true`,
  `ProtectHome=true`, a bounded `Restart=on-failure`/`RestartSec=`, journald output and a
  graceful stop timeout.
- AC-03: `nodeherder.target` groups the backend, can be enabled at boot and stops it as a
  unit; the redundant `nodeherder.service` and the npm-based frontend unit are removed.
- AC-04: `docs/service/README.md` documents the `/opt/nodeherder` layout, service user,
  directory ownership, environment file, keyring location, nginx static root and the rule
  not to run native and container deployments against the same ports or databases.
- AC-05: `docs/service/nodeherder.env.example` lists required production values without
  secrets, including `DATA_DIR`, `LOGS_DIR`, `CONFIGS_DIR`, MQTT URL and keyring directories
  under `StateDirectory=nodeherder`.

### US-02 — The nginx example matches the application (P1)

Independent verification: `nginx -t` on the example in a temporary wrapper; review against
`backend/internal/hub.go` and `frontend/config/nginx.conf`.

- AC-06: The example serves the built SPA from `/opt/nodeherder/frontend/dist` with an SPA
  fallback, revalidates `index.html`, long-caches only hashed `/assets/`, and states the
  static-root choice in a comment.
- AC-07: `/api/` proxies to the backend on `127.0.0.1:4110` with `^~`; `/api/mcp/events`
  disables buffering and uses a long read timeout; `/ws` (not only `/ws/`) uses
  `proxy_http_version 1.1`, a `map`-derived `Upgrade`/`Connection` pair, and bounded
  read/send timeouts.
- AC-08: The example sets the same security headers and edge `X-Forwarded-For` handling as
  the container nginx config, and does not proxy `/healthz`/`/readyz` publicly.
- AC-09: `nginx -t` accepts the example; if nginx is unavailable the check is recorded as
  UNRUN with the reason.

### US-03 — Common build tasks work from the repository root (P2)

Independent verification: `make -n` for each target; one real `make build-backend` if the
Go toolchain is available.

- AC-10: `make build` builds `backend/nodeherder` and `frontend/dist`; `build-frontend` uses
  `npm ci`; `clean` removes only those build outputs; `dev`, `run-backend`, `run-frontend`,
  `test`, `lint` and `help` are either implemented or absent (no dead target).
- AC-11: `make -n <target>` prints the documented commands without executing them, and
  `backend/README.md`/`docs/setup.md` no longer reference removed target names.
- AC-12: The Makefile is documented as a development convenience; release/deployment
  commands remain `scripts/manage-stack.sh` and the systemd/nginx templates.

### US-04 — Operators can upgrade and roll back (P1)

Independent verification: review against `scripts/manage-stack.sh`, `compose.yml`, the
systemd units and existing backup docs.

- AC-13: `docs/upgrade.md` covers a pre-upgrade backup for Compose and native installs
  (including keyrings), archive verification and the stop/restart consequences.
- AC-14: It describes the pinned-image bump path (Compose third-party pins and published
  `nodeherder` image tags), the native/compose upgrade order (back up, backend first, then
  frontend/nginx), and rollback by image tag or previous binary/dist plus backup restore.
- AC-15: It has Zigbee2MQTT major-upgrade notes: stop and back up `${DATA_ROOT}/zigbee2mqtt-data`,
  read upstream breaking changes, handle removed/relocated keys such as `permit_join`,
  preserve the `mqtt.baseTopic` prefix, and verify devices after the upgrade.
- AC-16: It lists post-upgrade verification: service/container status, logs, `/healthz` and
  `/readyz`, sign-in, WebSocket updates, device control, automations, metrics/history,
  integrations and a fresh backup.
- AC-17: `docs/setup.md`, `README.md`, `docs/sdd/repository-map.md` and the deployment plan
  link the runbook and the native templates; DEP-08/09 traceability records passed and
  unrun checks.

## Requirements and success

- FR-01: Replace `docs/service/*` with the backend unit, target, environment example and
  native install README; remove the redundant single-service and npm frontend units.
- FR-02: Replace `docs/nginx/nodeherder_config` with a static-root SPA plus API/MCP/WS proxy
  example for `/opt/nodeherder`.
- FR-03: Replace the root `makefile` with working development targets and document them.
- FR-04: Add `docs/upgrade.md` and link it from setup/README/repository map.
- FR-05: Update `docs/improvement-plans/05-deployment.md` and its index status for DEP-08/09.
- NFR-01: Templates contain placeholders or documented install values, never real secrets,
  personal home paths or household data.
- NFR-02: Service hardening does not require capabilities: the backend listens on 4110 and
  needs only its data, logs, configuration and state directories writable.
- NFR-03: Documentation distinguishes Compose, published-image and native paths; a command
  shown for one path is not presented as valid for another.
- SC-01: `systemd-analyze verify` parses both units; `nginx -t` accepts the example; every
  Makefile target passes `make -n`; `git diff --check` is clean; all new local links resolve.
- SC-02: An operator following `docs/upgrade.md` can name the backup, upgrade order,
  Zigbee2MQTT major-change step, rollback command and post-upgrade checks without reading
  the implementation.

## Entities and external interfaces

- Systemd units: `docs/service/nodeherder-backend.service` (service) and
  `docs/service/nodeherder.target` (target). Consumers: an operator copying them to
  `/etc/systemd/system/`. Required host contract: `nodeherder` user; `/opt/nodeherder`
  layout; `/etc/nodeherder/nodeherder.env`; `/var/lib/nodeherder` state directory.
- Environment file: `/etc/nodeherder/nodeherder.env`, read by systemd before the service
  drops privileges. Existing application variables (`DATA_DIR`, `LOGS_DIR`, `CONFIGS_DIR`,
  `MQTT_URL`, `INTEGRATION_KEYRING_DIR`, `DEVICE_PROVIDER_KEYRING_DIR`, auth/CORS values).
- nginx site: `docs/nginx/nodeherder_config`, installed under `sites-available`; frontend
  static root `/opt/nodeherder/frontend/dist`; backend upstream `127.0.0.1:4110`.
- Makefile: root `makefile`; target names are a developer interface. Deployment remains
  `scripts/manage-stack.sh` and the native templates.
- Runbook: `docs/upgrade.md`; commands reference `manage-stack.sh`, Compose image tags,
  `journalctl`, `systemctl` and `nginx -t`.

Compatibility: no HTTP/WS/MQTT/MCP, persistence or configuration contract changes. The
systemd units use the application's existing default port and environment variables. The
nginx example preserves existing route/auth behavior.

## Questions and assumptions

- Q1 — Should the native frontend keep a Node service? Decision: no. nginx serves the built
  SPA from disk, which removes a second runtime and matches the chosen static-root nginx
  example. Operators who want a Node server can keep using `cd frontend && npm start` outside these
  templates; the repository no longer ships a unit for it.
- Q2 — Should the Makefile be deleted? Decision: keep a small development Makefile. Existing
  backend docs referenced it and the corrected targets are cheap, testable with `make -n`,
  and do not overlap deployment (`manage-stack.sh`/systemd).
- Q3 — Are the hardening directives safe for this process? Assumption: `make build-backend`
  produces a static Go binary with `CGO_ENABLED=0`; it listens on an unprivileged port and only
  writes `DATA_DIR`, `LOGS_DIR`, `CONFIGS_DIR` and the state keyring directory. `PrivateDevices`,
  empty `CapabilityBoundingSet` and `MemoryDenyWriteExecute` are therefore acceptable. Validate
  on the target host if a future backend dependency changes this.
- Q4 — Does the runbook duplicate setup? Decision: it links to setup/backup/stack-manager
  sections for detail and owns only the upgrade sequence and rollback decisions.
