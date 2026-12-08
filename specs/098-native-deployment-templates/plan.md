# Plan: Native deployment templates and upgrade runbook

Spec: [spec.md](spec.md) | Status: Implemented (local; review pending) | Author: engineering | Updated: 2026-12-08
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

DEP-08/09 are documentation/mechanical work under NH-01's lightweight path. The only
executable artifacts are service units, an nginx example and a Makefile; no production Go
or Vue code changes.

Current evidence (read 2026-12-08):

- `docs/service/` held four units: a backend unit with `/home/mikeathan/dev/node-herder`
  and `User=mikeathan`, an npm `start` frontend unit, a duplicate single-service unit on
  port 9080, and a target using `Requires=`.
- `docs/nginx/nodeherder_config` proxied `/` to a Node port, used `Connection
  $http_connection` and a hard-coded `"Upgrade"`, and matched only `/ws/`.
- `backend/internal/hub.go` registers `GET /ws` and `/api/...`; `frontend/config/nginx.conf`
  is the working Compose template: `^~ /api/`, exact `/api/mcp/events`, `/ws`, `map
  $http_upgrade $connection_upgrade`, hashed `/assets/`, `index.html` revalidation, security
  headers.
- `makefile` removed `./nodeherder` at the repository root, used `npm install`, and had a
  dead commented `run` target. `backend/README.md` referenced `make build_backend` and
  `make run_backend`.
- `docs/setup.md` had a broken `service/info` link and no upgrade runbook. `README.md` and
  `docs/sdd/repository-map.md` had no upgrade entry.

Design decisions:

1. **Backend-only systemd service + target.** nginx serves the built SPA from
   `/opt/nodeherder/frontend/dist`, so the npm frontend unit is removed rather than ported.
   The duplicate 9080 unit is removed. The backend unit uses `/opt/nodeherder/backend`,
   `nodeherder`/`nodeherder`, `/etc/nodeherder/nodeherder.env`, port 4110,
   `ProtectSystem=strict`, `ReadWritePaths=` for data/logs/configs, `StateDirectory=nodeherder`
   for keyrings, `Restart=on-failure`, journald, a graceful stop timeout and no capabilities.
   Configs are writable because integration definition activation can rewrite them, matching
   the Compose rw mount.
   `nodeherder.target` groups the backend and is enabled via `multi-user.target`.
2. **Environment example, not a secret file.** `docs/service/nodeherder.env.example` sets
   data/log/config paths, MQTT URL, keyring directories under `/var/lib/nodeherder`, proxy
   trust for same-host nginx and auth placeholders. `JWT_SECRET_KEY` remains an obvious
   placeholder.
3. **Static-root nginx example.** The example mirrors the container routing that matters:
   SPA fallback, revalidated `index.html`, long-cached `/assets/`, `^~ /api/`, unbuffered
   `/api/mcp/events`, and `/ws` with the `map`-derived upgrade header pair. It deliberately
   does not proxy `/healthz`/`/readyz`.
4. **Keep a small Makefile.** `build`, `build-backend`, `build-frontend`, `dev`,
   `run-backend`, `run-frontend`, `test`, `lint`, `clean`, `help`. `build-frontend` uses
   `npm ci`; `clean` targets `backend/nodeherder` and `frontend/dist`. Deployment remains
   `scripts/manage-stack.sh` or the native templates.
5. **One runbook.** `docs/upgrade.md` owns the sequence; setup/backup/stack-manager sections
   remain the detail. It separates Compose published/local/native paths and the Zigbee2MQTT
   major path, and states rollback by tag/image/binary before data restore.
6. **Navigation.** `docs/setup.md`, `README.md`, `docs/sdd/repository-map.md`, the deployment
   plan and its index point at the runbook/templates.

Alternatives considered:

- Keep a frontend systemd unit: rejected; duplicates nginx and adds a Node runtime for a
  static SPA.
- Delete the Makefile: rejected; existing backend docs reference it and a corrected
  development helper is cheap and testable with `make -n`.
- Proxy the frontend to `npm start`: rejected; it has no API proxy and adds a second service.
- Copy the Compose nginx config verbatim: rejected; the upstream names/ports differ and the
  native example needs a static root.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec + plan + tasks; documentation/mechanical lightweight path; no code behavior change | PASS (artifacts) | PASS (local) |
| NH-02 | No device/event/automation behavior change; templates only | N/A | N/A |
| NH-03 | No personal paths/secrets in templates; example secret is a placeholder; keyrings are separate and excluded by default; health probes stay off nginx | PASS (design) | PASS (local) |
| NH-04 | No HTTP/WS/MQTT/MCP/persistence contract change; native layout, env contract and rollback documented | PASS (design) | PASS (local) |
| NH-05 | Exact commands/results below; native host install, live nginx reload and a real Z2M major remain UNRUN | PASS (plan) | PASS with UNRUN items recorded |
| NH-06 | Runbook starts with backup/verification and keeps rollback data; restart is bounded; no persistence change | PASS (design) | PASS (local) |
| BE-03 | No goroutine/timer/lifecycle code change; unit restart/stop behavior documented | N/A | N/A |
| BE-04 | No configuration default or storage behavior change; environment example is documentation | N/A | N/A |
| BE-05 | No route/auth change; nginx example preserves `/api/` auth and `/ws`; probes stay local | N/A | N/A |
| FE-02 | No browser payload/WS contract change; SPA is served unchanged | N/A | N/A |
| FE-05 | No `VITE_*`/bundle change; secrets stay in the host env file, not the frontend | N/A | N/A |

## Contracts, data, rollout

- Host contract for native installs: `nodeherder` user, `/opt/nodeherder` layout,
  `/etc/nodeherder/nodeherder.env`, `/var/lib/nodeherder` state. Documented in
  `docs/service/README.md`; no application contract changes.
- nginx contract is unchanged: `/` serves the SPA, `/api/` and `/ws` proxy to 4110. The
  example corrects `/ws/` to `/ws` and derives the upgrade headers.
- Make targets are developer-facing only; `scripts/manage-stack.sh` and systemd remain the
  deployment paths.
- Rollback: previous binary/dist and env file; Compose previous image tag; data restore only
  when a migration/corruption is proven. No data format change in this spec.
- Version bump: **PATCH** (documentation, examples and a development Makefile); no
  `frontend/package.json` change.

## Traceability and verification

| IDs | Paths | Procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-03 | `docs/service/nodeherder-backend.service`, `nodeherder.target`; removed `nodeherder.service`, `nodeherder-frontend.service` | read; `systemd-analyze verify` | PASS (local parse): units parse; `verify` exits 1 only with `Command /opt/nodeherder/backend/nodeherder is not executable: No such file or directory` because the template path is not installed on this host. A staged copy with `ExecStart=/bin/true`, `WorkingDirectory=/tmp/opencode`, `ReadWritePaths=/tmp/opencode` verifies exit 0. |
| AC-04…AC-05 | `docs/service/README.md`, `nodeherder.env.example` | read; install steps reviewed; no personal paths/secrets | PASS (local): install/layout/env example present; `JWT_SECRET_KEY` is a placeholder. |
| AC-06…AC-09 | `docs/nginx/nodeherder_config` | route review against `hub.go`/`frontend/config/nginx.conf`; `nginx -t` wrapper | PASS (local): `/ws` matches, `/api/`/MCP locations and upgrade map present; `nginx -t` says syntax ok/test successful with a temporary wrapper using `listen 18080` (no root to bind 80). |
| AC-10…AC-12 | `makefile`, `backend/README.md`, `docs/setup.md` | `make -n` for every target; `make help`; `make build-backend` | PASS (local): all targets print expected commands; `make help` lists them; real `make build-backend` exit 0 (artifact removed). `build-frontend`/`test`/`lint` not run. |
| AC-13…AC-16 | `docs/upgrade.md` | review against `manage-stack.sh`, `compose.yml`, backup docs and service units | PASS (local): backup (Compose/native/keyrings), pinned bump, backend-first order, Z2M majors (`permit_join`), rollback and verification are present. |
| AC-17 | `docs/setup.md`, `README.md`, `docs/sdd/repository-map.md`, `docs/improvement-plans/05-deployment.md`, `docs/improvement-plans/README.md` | relative-link and local-anchor check scripts | PASS (local): all relative links resolve; all local fragments resolve. |

Commands run:

```text
systemd-analyze verify docs/service/nodeherder-backend.service docs/service/nodeherder.target
  -> exit 1 (missing /opt/nodeherder binary; no syntax errors)
systemd-analyze verify <staged copies with existing paths>
  -> exit 0
nginx -t -p /tmp/opencode -c /tmp/opencode/nginx-test.conf
  -> syntax ok, test successful (wrapper; listen 80 -> 18080)
make -n build build-backend build-frontend dev run-backend run-frontend test test-backend test-frontend lint clean help
  -> all printed expected commands
make help
  -> listed targets
make build-backend
  -> exit 0
git diff --check
  -> exit 0
relative-link/anchor checker over changed docs
  -> all links and local fragments resolve
```

UNRUN and reasons:

- Native install/start on a disposable Linux host (no `nodeherder` user or `/opt` layout
  here); `systemd-analyze verify` covers parsing, not runtime sandbox behavior.
- Live `nginx -t` as root/port 80 and reload; unavailable without sudo. The wrapper proves
  syntax, not binding or upstream reachability.
- `make build-frontend`, `make test`, `make lint`: no source changed; running `npm ci`/both
  suites would churn the shared worktree while other workers edit frontend/e2e files.
- Actual Zigbee2MQTT major upgrade and live Compose/native upgrade drill; documented only.

## Debt, risks, exceptions

- `systemd-analyze verify` cannot confirm `ReadWritePaths`/`StateDirectory` at runtime; a
  target-host install must confirm directory ownership and that the backend can write data,
  logs and keyrings under the sandbox.
- The nginx check substitutes the listen port to run unprivileged. A real host still needs
  `nginx -t` with the installed site and a reload; `/ws` behaviour should be checked with a
  browser connection.
- The runbook relies on upstream Zigbee2MQTT release notes for the exact removed keys per
  major; `permit_join` is the known example, not an exhaustive list.
- `make run-frontend` serves the built SPA on 9080 with no API proxy; `make dev` or nginx is
  the complete local path. This is documented rather than changed.
- Link checking is a local script, not a CI gate (DOC-02/CI-07 remain open). No exceptions;
  constitutions are proposals.

## Completion

Implemented locally on `ops/097-e2e-and-release-readiness` as spec 098. Changed docs,
native service templates, nginx example and Makefile; no production Go/Vue diff. Review the
local checks and the UNRUN host/runtime items above before merge.
