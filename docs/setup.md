# Setup and deployment

[Project overview](../README.md) · [Operations runbook](operations.md) · [API reference](api/README.md) · [API/MCP examples](integrations.md)

## Requirements

For real devices: an Ubuntu/Linux host with Docker Engine and the Compose v2 plugin,
a compatible Zigbee coordinator,
and device access. The setup script uses Bash, OpenSSL, `realpath`, and GNU `sed`;
run it on the Linux host. For native development, use Go from
[`backend/go.mod`](../backend/go.mod) and Node from [`.nvmrc`](../.nvmrc).
UI-only exploration uses the [mock-server path](../README.md#explore-the-ui-without-hardware).

## Configure the host

Create `.env` at the repository root, replacing the coordinator path:

```dotenv
DATA_ROOT=/opt/nodeherder
Z2M_DEVICE=/dev/serial/by-id/your-zigbee-dongle
Z2M_SERIAL_PORT=/dev/ttyUSB0
```

`DATA_ROOT` holds broker/Zigbee2MQTT data outside the repo; it must be writable.
`Z2M_DEVICE` identifies the host device; `Z2M_SERIAL_PORT` is its container path.
Compose rejects missing/empty values rather than silently mounting data under `/mqtt`.

From the repository root:

```bash
./backend/scripts/setup-backend.sh
```

This creates broker directories/config/passwords, writes `MQTT_USER`, `MQTT_PASS`,
and `MQTT_URL=tcp://mqtt:1883` to `backend/.env`, and creates or patches
Zigbee2MQTT's MQTT/serial configuration. Existing Zigbee2MQTT configuration is backed
up before patching. The script regenerates credentials on every run and prints the
password; avoid sharing its output. Restart affected services after credential changes.

On a fresh or reset `DATA_ROOT`, run setup before starting the stack. `manage-stack.sh
start`, `rebuild` and `restart` preflight the host before pulling or launching containers:

- `${DATA_ROOT}/mqtt/config/mosquitto.conf` and `password.txt` must exist
  (`password.txt` non-empty), and `${DATA_ROOT}/zigbee2mqtt-data/configuration.yaml`
  must exist.
- `backend/.env` must contain non-empty `MQTT_USER`, `MQTT_PASS` and `MQTT_URL` values.
- `Z2M_DEVICE` must not be the example placeholder and must exist on the host.

If anything is missing, the manager stops before Compose changes containers and lists
all missing paths/keys together with the exact fix: run `./backend/scripts/setup-backend.sh`
(and fix `DATA_ROOT` ownership if needed), or set `Z2M_DEVICE` to an available
`/dev/serial/by-id/*` device. Credential values are never printed. `--dry-run`,
`validate`, `status`, `logs`, `stop`, `down`, `pull` and `build` do not require these
setup files.

## Notifications (optional)

Settings → Notifications configures one ntfy channel used by automation
“Send notification” actions, system-health alerts and optional device alerts
(offline/recovery and low battery below 20%). Use the public `https://ntfy.sh`
server or your own; subscribe to the same topic in the ntfy app. On public
servers the topic acts as the secret — prefer a long random topic. Nothing is
transmitted until the channel is enabled and saved; device alert options are
off by default and hub restarts establish a silent baseline (including a brief
startup settle window) rather than replaying devices already offline or low. Delivery failures stay visible in
System health (see the [notifications runbook](operations.md#notifications-not-arriving)).

## Container user and health

The backend image runs as the distroless `nonroot` user (UID/GID 65532). On Linux the
writable bind mounts must be owned by that user; `start`/`rebuild` creates missing
directories and stops with this command when ownership differs:

```bash
sudo chown -R 65532:65532 backend/data backend/logs
```

Automation recipes are stored under `backend/data/automations` (spec 106), inside
the gated data mount. On the first start of the version that moved them, recipes
still found in the legacy `backend/configs/automations` are copied across once
data/automations is empty; the legacy files are left untouched, so downgrading
still reads them (stale after later edits in the new location). Fresh checkouts do
not include sample recipes after spec 109; this migration applies to existing
installations that still have their own legacy files.

For a release upgrade, the manager can perform that bounded repair and the managed
keyring volume repair explicitly:

```bash
./scripts/manage-stack.sh rebuild all --fix-ownership
```

It uses a temporary `alpine:3.24` helper, touches only `backend/data`,
`backend/logs` and existing managed keyring volumes, and never changes an external
`--connections` keyring. Without the flag, the manager fails with the manual command
instead of changing ownership silently.

Docker Desktop usually remaps bind-mount permissions, so the manager skips the Linux UID check.
In the container layout, `backend/configs` is read by the process; persistent runtime data
goes to `backend/data`.

Existing keyring volumes were created root-owned before the non-root image. On Linux,
fix them once so integrations and device providers can write their managed keys:

```bash
docker run --rm -v nodeherder_integration-secrets:/secrets alpine:3.24 sh -c 'chown -R 65532:65532 /secrets && chmod 700 /secrets/managed'
docker run --rm -v nodeherder_device-provider-secrets:/secrets alpine:3.24 sh -c 'chown -R 65532:65532 /secrets && chmod 700 /secrets/managed'
```

If `COMPOSE_PROJECT_NAME` is not `nodeherder`, prefix both volume names with that
project name. New installations initialise these volumes with the image's ownership.

The image uses its own probe; there is no shell or `curl` in the runtime image:

- `GET /healthz` is a public liveness boolean, `200 {"status":"ok"}`.
- `GET /readyz` is a public readiness boolean: `200` only while the MQTT broker is
  connected, otherwise `503` with `degraded` or `unknown`. Optional integration
  services do not affect readiness.
- `GET /api/system/health` is the authenticated detail snapshot used by the
  Settings → System page.
- `backend/nodeherder -healthcheck [-port N]` performs one `/readyz` request and exits
  non-zero when it is not ready. Compose uses it as the backend healthcheck.

These probe paths are served by the backend inside the Compose project. The backend
port is no longer published on the host, and nginx does not proxy them, so use the
container health status or
`docker compose --profile core exec backend /backend/nodeherder -healthcheck` instead
of probing a host port. Native backend runs still listen on 4110.

Compose services default to `TZ=UTC`. The previous hard-coded value was
`Europe/London`; set `TZ=Europe/London` in the root `.env` to keep it.

## Backend environment

For Compose, create `backend/.env.production`:

```dotenv
APP_ENV=production
FRONTEND_BASE_URL=http://nodeherder.local
FRONTEND_ALLOWED_ORIGINS=http://nodeherder.local
OAUTH_CALLBACK_URL=http://nodeherder.local/api/auth/callback
JWT_SECRET_KEY=<replace-with-random-secret>
GOOGLE_CLIENT_ID=<your-google-client-id>
GOOGLE_CLIENT_SECRET=<your-google-client-secret>
# false uses Google; true permits eligible local clients (see proxy settings below).
OFFLINE_STRICT_LOCAL=false
# When enabling local sign-in behind Nginx, the edge-subnet default applies:
# TRUSTED_PROXY_CIDRS=
# Enable only if HTTPS terminates at the proxy:
# AUTH_COOKIE_SECURE=true
```

Use a strong random JWT secret, for example output from `openssl rand -base64 32`.
For HTTPS deployments, replace both URLs with the actual HTTPS origin/callback. The
Compose TLS profile does this automatically (spec 108); native/manual terminators still
need the values updated here.

Optional machine-to-machine credentials:

```dotenv
SERVICE_CLIENTS=llm-proxy
SERVICE_SECRET_llm_proxy=<your-service-secret>
```

Client IDs use hyphens if desired; secret variable names replace hyphens with underscores.
Add comma-separated IDs and one secret per client. `FRONTEND_ALLOWED_ORIGINS` must
list allowed browser origins, comma-separated; `FRONTEND_BASE_URL` alone does not
configure CORS. For HTTPS, update the allowed origin too.

For native development, create `backend/.env.development`:

```dotenv
APP_ENV=development
FRONTEND_BASE_URL=http://localhost:4100
FRONTEND_ALLOWED_ORIGINS=http://localhost:4100
OAUTH_CALLBACK_URL=http://localhost:4110/api/auth/callback
JWT_SECRET_KEY=<replace-with-random-secret>
OFFLINE_STRICT_LOCAL=true
# Direct HTTP defaults: no trusted proxy and no Secure-cookie override.
# TRUSTED_PROXY_CIDRS=
# AUTH_COOKIE_SECURE=false
```

### Local and proxy settings

For local sign-in, use OFFLINE_STRICT_LOCAL=true and the matching configuration:

| How requests reach the backend | TRUSTED_PROXY_CIDRS | AUTH_COOKIE_SECURE |
| --- | --- | --- |
| Direct localhost/LAN over HTTP, without Nginx | Unset/empty | Unset/false |
| Docker Nginx over HTTP via `scripts/manage-stack.sh` | Edge subnet default (`172.30.0.0/24`) | Unset/false |
| Docker Nginx over HTTP started by hand | Edge subnet default | Unset/false |
| Docker Caddy TLS via `--tls` | Edge subnet default | true (set by the overlay) |
| Nginx terminating HTTPS | Edge subnet default | true |

The code defaults are empty proxy trust and false for the Secure-cookie override;
direct HTTPS always sets Secure. OFFLINE_STRICT_LOCAL=false uses Google regardless
of the local/proxy settings. Checked-in backend env files include commented examples,
so they do not override deployment values supplied in backend/.env. Remove inherited
proxy/HTTPS overrides from backend/.env or the shell when switching to direct local HTTP.

`compose.yml` puts the frontend and backend on a dedicated edge network with a fixed
subnet (default `172.30.0.0/24`, override with `NODEHERDER_EDGE_SUBNET`). The backend
trusts only that subnet by default, so a clean install signs in locally without
discovering container addresses or writing `.generated` overrides. Set
`TRUSTED_PROXY_CIDRS` explicitly in the shell or backend/.env to replace the default
(for example when overriding the subnet). Inspect the value with
`docker inspect nodeherder-backend --format '{{range .Config.Env}}{{println .}}{{end}}' | grep TRUSTED_PROXY_CIDRS`.
Never trust all private ranges.

For local sign-in behind Docker Nginx, no extra setting is normally needed. If the
default subnet conflicts with the host or an explicit value was previously set, change
`NODEHERDER_EDGE_SUBNET`; the trust default follows it. Set `TRUSTED_PROXY_CIDRS` only for
a deliberate override. Follow the
[proxy identification, verification and recovery steps](runtime-reliability.md#nginx-trust-and-coordinated-upgrade).

`APP_ENV` selects development/staging/production; callback URLs support `{PORT}`.
Offline mode chooses the local login flow for requests the backend recognizes as local.
Online login requires Google credentials.

The sign-in screen asks the backend which mode applies to the current request:
local access shows **Continue on local network**, without Google. Direct local sign-in
is also restricted to requests eligible for that mode. Session cookies survive browser
restarts until the token expires (24 hours); existing cookies become persistent after
the next sign-in. Temporary connection/server failures keep cached sign-in and offer
retry, including automatic checks when the browser returns to the foreground or online.
Expired/rejected sessions still require sign-in. HTTPS and longer token lifetimes are
not part of this change. Deploy the backend before the frontend for the new mode endpoint.

For Google sign-in, create an OAuth client in
[Google Cloud Console](https://console.cloud.google.com/). Set the actual frontend
origin and authorized callback URI; development uses `http://localhost:4100` and
`http://localhost:4110/api/auth/callback`. Keep client credentials on the backend.

## Stack manager

After configuring the host and environment files:

```bash
./scripts/manage-stack.sh --help
./scripts/manage-stack.sh validate all
./scripts/manage-stack.sh rebuild all --dry-run
./scripts/manage-stack.sh rebuild all
./scripts/manage-stack.sh status
./scripts/manage-stack.sh logs backend --tail 50 --follow
```

The script targets Ubuntu/Linux using Bash and standard `dirname`/`basename`/`sed`/`stat`/`id`/`date`; it has no
macOS/Homebrew dependency. Docker/Compose must be accessible to the calling user.
Host Node/Git are optional for deployment; Node from `.nvmrc` is needed for script tests.

| Action | Effect |
| --- | --- |
| `start` | Create/start services; build missing application images |
| `stop` | Stop services, retain containers |
| `down` | Stop/remove selected containers, retain persistent data |
| `restart` | Restart existing containers; no rebuild/configuration update |
| `pull` | Refresh images; with `--image-tag` also pulls published application images |
| `build` | Build application images; no restart |
| `rebuild` | Pull/build first, then replace changed containers |
| `backup` | Stop the backend, write an archive, restart it |
| `restore` | Stop the backend, replace data/config from an archive, restart it |
| `compact` | Stop the backend, compact its databases, restart it |
| `tls-ca` | Write the internal CA certificate to `--to FILE` (TLS mode) |
| `status` | Show running and stopped containers |
| `logs` | Last 100 lines per service; optional `--tail N\|all`/`--follow` |
| `validate` | Quiet configuration check; no Docker daemon needed |

Scope defaults to `all`; `backend` includes backend, Mosquitto, and Zigbee2MQTT;
`frontend` selects only nginx/frontend. Absolute script paths work from any directory.
`core`/`ui` profiles combine into one project for `all`; the default project is
`nodeherder`, overridable with `COMPOSE_PROJECT_NAME`. Keep the same project name
as existing deployments. Backend scope reads `backend/.env` and
`backend/.env.production`; container `APP_ENV` is production. Frontend-only commands
do not require backend env files, but `start frontend` also starts backend and mqtt so
nginx can resolve the upstream, and the one Compose file still interpolates the root
`DATA_ROOT`, `Z2M_DEVICE` and `Z2M_SERIAL_PORT`, so the root `.env` must define them.

`--dry-run` prints commands without invoking Docker or checking configuration/daemon;
it is a preview, not validation. `validate` avoids printing resolved configuration;
service logs may still contain sensitive information. `--no-color`/`NO_COLOR` disable
terminal colors; redirected output is plain. `--no-cache` applies to build/rebuild.
`--tls` adds the Caddy HTTPS edge for `frontend`/`all` scope (see
[HTTPS with the TLS profile](#https-with-the-tls-profile)); `tls-ca` writes the
internal root certificate to the path given with `--to`.

Partial `down` uses stop/remove, retaining the shared network for the other stack.
Full `down` removes the combined project's containers/network. Neither deletes
volumes, bind-mounted data, images, or orphan containers. Rebuild leaves existing
containers untouched if pull/build fails; replacement can briefly interrupt service.
There is no automatic rollback or readiness guarantee; inspect status/logs afterward.

Build/rebuild embed the frontend version: `APP_VERSION` overrides it, otherwise the
Node helper derives it from Git/package metadata; without host Node, package version
is used. `start` does not inject a version when building missing images. Docker builds
use Node 24 and the Go version pinned in `go.mod` (the backend builder and the
`golang` image tag are checked in CI). Runtime images are pinned in the Compose files:
Mosquitto `2.0.23`, Zigbee2MQTT `2.14.4`, nginx `1.31.10-alpine`, Caddy
`2.10.2-alpine` (TLS profile); Renovate updates them through pull requests.
Context-specific `.dockerignore` files exclude backend secrets/data and frontend
dependencies/output; production Vite env files remain build inputs. Never put secrets
in browser configuration.

Manual equivalent for starting/building both services (without manager version injection):

```bash
docker compose --profile core --profile ui -f compose.yml up -d --build
```

Integrations now use a separate persistent Docker key volume by default. First startup creates a
private storage key; normal start/rebuild commands do not need `--connections` or host Node.
That flag is only for an existing, pre-provisioned read-only host keyring. When updating from the
initial v0.15.0 configuration, rebuild/recreate the backend with the updated image and Compose
files; a restart alone keeps the old mounts. Preserve the Compose project name and back up the
key separately from data. See [integration setup and recovery](connections.md) before moving a DB,
changing key custody or removing Docker volumes.

### Backup, restore and compaction

Archives contain `backend/data` (settings, assistant conversations, metrics, persisted
device state, automation run history, spatial and observation history, encrypted
integration/provider state, revoked sessions) and `backend/configs` (automations and
integration files). Bridge inventory is memory-only and is rebuilt from MQTT after a
restore. Each database snapshot is internally consistent, but the databases are not one
household-wide transaction.

```bash
# Authenticated, stop-free download of the same layout (409 while another runs)
curl -f -b cookies.txt -o backup.tar.gz http://<host>/api/system/backup

# Host manager: stops only the backend, archives, then restarts it
./scripts/manage-stack.sh backup --to backups
./scripts/manage-stack.sh backup --to backups --include-keys

# Restore stops the backend, validates the whole archive, swaps contents and restarts
./scripts/manage-stack.sh restore --from backups/nodeherder-2.2.0-20261206T120000Z.tar.gz

# Offline compaction of every database (including encrypted integration databases);
# requires free space for the largest database
./scripts/manage-stack.sh compact

# Online compaction while the hub runs: Settings → Storage & retention, or:
# POST /api/system/storage/compact/all (all databases, including encrypted integration/provider files)
# POST /api/system/storage/compact (metrics only)
```

Keyring volumes are excluded by default. `--include-keys` archives the managed
`integration-secrets` and `device-provider-secrets` volumes so encrypted integration/provider
rows remain readable after restore. Native installs without `DEVICE_PROVIDER_KEYRING_DIR` use
`<user-config>/nodeherder/device-provider/device-provider-keyring.json`; a legacy keyring at
the parent directory is migrated there once on the first start after upgrade (a no-clobber
copy, then a best-effort removal; the old file may remain harmlessly), and `--include-keys`
archives that managed directory. External `INTEGRATION_KEYRING_FILE`/
`DEVICE_PROVIDER_KEYRING_FILE` paths are operator-owned and are never archived or rewritten;
keep them in your own secret backup. Without the matching key, restored encrypted rows report
an unavailable state rather than being silently recreated with a new key. Restoring an
archive that contains managed keys therefore requires the managed key directories; a host
that has switched to an external keyring file cannot both keep that override and accept the
archive's keys (restore refuses rather than writing a key the hub will not read).

Restore keeps the previous contents in `backend/data/.restore-old-<timestamp>` and
`backend/configs/.restore-old-<timestamp>` (and inside managed key volumes). Once the hub has
started and been verified, remove those directories; they contain household data and, with
`--include-keys`, private keys. Archives are mode `0600`; move them to encrypted storage. The
host `backup`, `restore` and `compact` commands stop the backend (the HTTP endpoint does not);
the manager owns that ordering and the one-shot commands refuse to touch a locked database.
A database that failed to open when the hub started is not in the archive; the hub logs the
failure and the remaining state is still backed up, so repair storage before relying on that
archive as a complete recovery point.

### Deploy a published image

Merges to `main` publish `ghcr.io/<owner>/nodeherder-{backend,frontend}:X.Y.Z` for
`linux/amd64` and `linux/arm64` with SBOM and provenance attestations. The image tag drops
the `v` from the git release tag (`v2.2.0` → image `2.2.0`), matching local image tags. A
host with no Go or Node toolchain can deploy the release:

```bash
./scripts/manage-stack.sh start all --image-tag 2.2.0 --registry ghcr.io/<owner>
./scripts/manage-stack.sh pull all --image-tag 2.2.0 --registry ghcr.io/<owner>
```

The release workflow publishes backend and frontend in parallel from native builder
stages, so a merge no longer pays the arm64 emulation cost; only the frontend nginx stage
needs QEMU. If the GHCR package is private, run `docker login ghcr.io` on the host (or
make the package public) before pulling.

`--registry` may be replaced by `NODEHERDER_IMAGE_REGISTRY`. `--image-tag` is valid for
`start` and `pull` only; those actions set both image names and pass `--no-build`, so a local
build cannot silently replace the release. `rebuild` remains the local-source path. Roll back
by running `pull`/`start` with the previous tag; data formats are compatible except across
the 3.0.0 metrics migration, which needs the matching pre-upgrade backup. For the full
backup → upgrade → verify → rollback sequence, including Zigbee2MQTT majors, use the
[upgrade runbook](upgrade.md).

Mocked CLI tests run without Docker/devices: `node --test scripts/manage-stack.test.cjs`.
Real configuration checks use temporary dummy env files and an unreachable daemon:

```bash
NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs
```

They require a discoverable `docker compose`; alternatively set
`NODEHERDER_COMPOSE_BINARY` to an absolute standalone Compose executable path.
Neither suite starts containers or uses production credentials. CI runs both and
Bash syntax checks on Ubuntu. Real container builds/device startup remain separate
deployment-host checks. Lifecycle choices follow
[Docker Compose](https://docs.docker.com/reference/cli/docker/compose/).

### HTTPS with the TLS profile

The default Compose deployment is HTTP. `--tls` adds a Caddy edge on ports 80/443,
redirects HTTP to HTTPS, terminates TLS and proxies `/api/*` and `/ws` to the backend
while nginx keeps serving the SPA. The application contract does not change.

Configure the root `.env`:

```dotenv
# Lowercase DNS name, no trailing dot, resolving to this host (mDNS .local, router DNS
# or /etc/hosts).
NODEHERDER_HOSTNAME=nodeherder.local
# internal = Caddy private CA; acme = public certificate (needs TLS_EMAIL).
TLS_MODE=internal
# TLS_EMAIL=ops@example.com
```

Then start or rebuild both stacks:

```bash
./scripts/manage-stack.sh rebuild all --tls
# or, when images already exist:
./scripts/manage-stack.sh start all --tls
```

**Keep `--tls` on every manager command for this stack**, including routine upgrades,
restarts, status and logs:

```bash
./scripts/manage-stack.sh pull all --tls          # refresh images
./scripts/manage-stack.sh rebuild all --tls       # pull/build and recreate
./scripts/manage-stack.sh status all --tls
./scripts/manage-stack.sh logs frontend --tls
./scripts/manage-stack.sh restart all --tls
./scripts/manage-stack.sh stop all --tls
./scripts/manage-stack.sh down all --tls
```

Without `--tls`, Compose does not load the overlay: Caddy is treated as an orphan and
the frontend would try to publish port 80 again. The manager prints a warning when it
detects a leftover `nodeherder-caddy`, but it still cannot manage it without the flag.

Before pulling, building or touching containers, the manager validates the hostname,
`TLS_MODE`, ACME `TLS_EMAIL` and the debug port. An invalid value stops with a non-zero
exit and no containers changed. `tls-ca` also refuses ACME mode because that deployment
has no internal CA. Build/pull failures stop before `up`; a failure during `up` is
reported by Compose and later steps are not run.

This is **one-off configuration, repeated flag**: the hostname/mode in `.env`, the CA
and certificates under `${DATA_ROOT}/caddy`, and the trusted root certificate on each
device survive restarts and image upgrades. You only re-import the CA if you delete that
data directory, change the hostname, or recreate the CA. ACME certificates renew
automatically.

In TLS mode the manager binds nginx to `127.0.0.1:${FRONTEND_HTTP_PORT:-8080}` for
debugging and gives ports 80/443 to Caddy. `http://<hostname>/` redirects to HTTPS. The
overlay owns that loopback port itself, so a manual Compose invocation does not need
extra variables; it requires Compose 2.24+ for the `!override` merge.

Export and trust the internal root certificate:

```bash
./scripts/manage-stack.sh tls-ca --to nodeherder-ca.crt
```

Only the public certificate is copied; the CA key stays in
`${DATA_ROOT}/caddy/data`. Trust the file on each client:

- **Linux / Chrome / Edge:** import it into the OS trust store (or use
  `curl --cacert nodeherder-ca.crt` for scripted checks).
- **Firefox:** it has its own store: Settings → Privacy & Security → Certificates →
  View Certificates → Authorities → Import.
- **Android:** Settings → Security → Encryption & credentials → Install a certificate →
  CA certificate. Some Chrome versions only trust the system store; policy varies.
- **iOS/iPadOS:** install the profile (AirDrop/email → Settings → General → VPN & Device
  Management), then enable full trust in Settings → General → About → Certificate Trust
  Settings.
- **macOS:** Keychain Access → System → import → Always Trust.

Restart the browser or device after installing. A certificate warning before trust is
expected for the internal CA.

ACME mode (`TLS_MODE=acme`) requires a public FQDN in `NODEHERDER_HOSTNAME`, `TLS_EMAIL`
and inbound 80/443. Caddy obtains and renews a publicly trusted certificate using the
standard HTTP-01/TLS-ALPN challenges and sends HSTS. DNS-01 is not supported by the
stock Caddy image. Check `./scripts/manage-stack.sh logs frontend --tls` if issuance fails.

The overlay sets `FRONTEND_BASE_URL`, `FRONTEND_ALLOWED_ORIGINS` and
`OAUTH_CALLBACK_URL` to `https://<hostname>`. Add
`https://<hostname>/api/auth/callback` to the Google OAuth client and remove the old HTTP
entry once HTTP no longer serves the app. The built frontend uses same-origin API calls
and derives `ws`/`wss` at runtime, so switching schemes does not need an image rebuild;
explicit `VITE_API_BASE_URL`/`VITE_WS_BASE_URL` overrides still win.

Caddy data persists under `${DATA_ROOT}/caddy/{data,config}`. Losing it regenerates the
CA and requires re-trusting devices; it is not part of the backend backup archive. If
you copy it to keep the trust relationship, treat the copy as a secret: the directory
contains the internal CA private key, while `tls-ca` exports only the public root
certificate. To return to HTTP, remove the Caddy containers and start without the overlay:

```bash
./scripts/manage-stack.sh down all --tls
./scripts/manage-stack.sh start all
```

Caddy data stays on disk for a later re-enable. Remove HTTPS-only values from
`backend/.env` if they were added by hand. Troubleshooting: a certificate warning usually
means the CA is untrusted or the hostname does not match; mixed-content errors usually
mean an old image built with absolute `http://` Vite URLs; 502/504 means the backend or
frontend is not ready.

## Persistent data

| Host path | Contents |
| --- | --- |
| `${DATA_ROOT}/mqtt/{config,data,log}/` | Broker configuration, credentials, data, logs |
| `${DATA_ROOT}/zigbee2mqtt-data/` | Zigbee network/configuration |
| `${DATA_ROOT}/caddy/{data,config}/` | Optional TLS CA/certificates and Caddy autosave |
| `backend/configs/` | Application configuration |
| `backend/data/` | Metrics and assistant history databases |
| `backend/logs/` | Application logs |

Back up configuration and persistent data before migration or destructive changes.

## Run the backend natively

With Mosquitto/Zigbee2MQTT running, stop the container backend to free port 4110:

```bash
docker compose --profile core -f compose.yml stop backend
cd backend
go build -o nodeherder .
APP_ENV=development MQTT_URL=tcp://localhost:1883 ./nodeherder -port 4110
```

Build the complete Go package (`.`), not only `main.go`. Environment files load beside
the executable; `go run` uses a temporary executable location. Exported variables
take precedence over files. The MQTT host override is needed because `mqtt` is a
Compose DNS name. Generated user/password still come from `backend/.env`.
Native data/log paths default to `data/` and `logs/`; override with `DATA_DIR`/`LOGS_DIR`.

`docker-compose.backend-dev.yml` defines only the backend, not a complete broker/Zigbee
stack. Do not assume it starts those dependencies.

## Run backend and frontend together

After completing the native backend configuration above, install frontend dependencies
with `npm ci` in `frontend/` and configure its [local API/WebSocket URLs](#frontend).
From the repository root, run:

```bash
MQTT_URL=tcp://localhost:1883 node scripts/dev.mjs
```

`make dev` runs the same launcher from the repository root. `make build` builds
`backend/nodeherder` and `frontend/dist`; `make help` lists the other development targets.
Deployment still uses `manage-stack.sh` or the native templates.

The launcher builds `backend/nodeherder`, starts it from `backend/`, and runs Vite
from `frontend/` in the same terminal. It uses existing environment files and exported
variables; `APP_ENV` defaults to `development`. Omit the `MQTT_URL` override if your
existing configuration already points to the correct broker.

Open [localhost:4100](http://localhost:4100). Ctrl+C stops both services and their
subprocesses. If either service exits, the other stops too; shutdown is forced after
five seconds if necessary. Backend edits require restarting the launcher; frontend
edits hot reload. Vite fails if its configured port is occupied rather than choosing
another port.

Requires macOS/Linux, Go from `backend/go.mod`, and Node from `.nvmrc`. The launcher
does not install dependencies or start Docker, MQTT, Zigbee2MQTT, or the mock server.
Keep ports 4100/4110 free and stop any other backend using the same data files.

## Frontend

Create `frontend/.env.development.local`:

```dotenv
VITE_API_BASE_URL=http://localhost:4110/api
VITE_WS_BASE_URL=ws://localhost:4110/ws
```

From `frontend/`, run `npm ci`, then `npm run dev`. Vite serves port 4100;
the configured API base must include `/api`, and WebSocket URL `/ws`.
Vite's dev port is configured in `vite.config.js`, not the old documented `PORT` variable.

For production, configure `frontend/.env.production.local` with actual `https://...` API
and `wss://...` WebSocket URLs, then build:

```bash
docker compose --profile ui -f compose.yml up -d --build
```

Alternatively, use `./scripts/manage-stack.sh rebuild frontend` from the repository root.

In HTTP mode it serves nginx on host port 80 and proxies `/api/` and `/ws` to
`backend:4110` on the Compose edge network; with `--tls`, Caddy owns 80/443 and nginx
listens on loopback (see [HTTPS with the TLS profile](#https-with-the-tls-profile)).
Vite variables are embedded at build time; the production default is same-origin, and
changing container environment alone does not update explicit `VITE_*` overrides. For a
Node preview rather than the native nginx template, `npm run build` then `npm start`,
which requires `.env.production` and uses `PORT` (default 9080); it has no nginx API proxy.
Because the production default is same-origin `/api`, add a `.env.production.local` with
an absolute `VITE_API_BASE_URL`/`VITE_WS_BASE_URL` when previewing without a proxy.
The supported native layout is in [`docs/service/`](service/README.md).

## Panel navigation

The compact panel toolbar switches between **Rooms** and **Status**. On phones, the
pin icon saves this view as the browser's startup view; **Exit panel** returns to Home.
Room tabs support Left/Right arrows and Home/End, with keyboard focus following the
selected room. Room shortcuts pause while interacting with controls or dialogs.
Connection notices appear above the toolbar without moving the page content.

## Recent activity search

On **Overview → Recent activity**, type part of a device name to filter the list.
Matching ignores case and surrounding spaces. The count shows displayed events out of
matching retained events; up to 60 rows are displayed from the latest 200 recorded events.
Use the filter's × button or Escape to show all devices again. Filtering keeps recording
all devices and is not saved. The header **Clear** button clears all recorded activity,
including events currently hidden by the filter.

## Sensor reporting settings

Open **Settings → Device Defaults** for shared settings, or a device's **Settings**
tab for changes that affect only that device.

Under **Dashboard & activity updates**, each category offers **Use shared default**
(on a device), **Every change**, or **Custom interval…**. For example, set Diagnostics
to a custom **10 seconds** on one device to reduce its default 30-second wait.
Measurements have no delay by default; choosing **5 seconds** on a device limits only
that device's numeric measurement updates. Select **Use shared default** to reset a
category override. The latest qualifying reading is delivered at the deadline even
if the sensor stops reporting.

Under **Sensor adjustments**, choose a sensor and set **Ignore changes smaller than**
in its own unit. For target distance, `0.2` m hides changes smaller than 20 cm compared
with the last displayed value; `0` shows every actual change. Blank uses the inherited
rule. Adding a row saves nothing until edited. **Advanced update timing** optionally
limits that sensor's frequency. **Reset … adjustment** removes only its live rules.

Individual sensor rules take priority over category rules: device sensor, shared
sensor, device category, shared category, then every change. No default minimum-change
thresholds apply to measurements. Explicit zero always remains a real setting.

**History recording** is collapsed separately. It has its own category timing and
sensor inclusion controls, and recording must also be enabled for the device. History
saves the first eligible change in each interval, without a trailing flush. Measurements
are included by default; diagnostics require a sensor inclusion rule. Resetting a live
adjustment preserves history settings, and resetting history preserves live settings.
**Restore device defaults** removes every override for that device after confirmation.

These filters affect dashboard/activity output and history, not raw state or automation
inputs. Presence events, discrete states and command confirmations remain immediate.
**Advanced → Command confirmation** contains the separate confirmation timeout.

## ESPHome devices

ESPHome devices are added from **Devices → Add ESPHome device**; Zigbee devices keep the
existing **Permit join** flow. Onboarding accepts an optional name, a numeric private address,
a TCP port (default `6053`) and an optional Native API encryption key (padded standard Base64
encoding of exactly 32 bytes). Without a key the connection is plaintext and unauthenticated on the LAN, so prefer
encryption when the device supports it.

Only RFC 1918 IPv4 and RFC 4193 IPv6 unique-local unicast addresses are accepted. Hostnames,
loopback, link-local, multicast, unspecified and public addresses are rejected, and the
validated literal is dialled without DNS. Optional mDNS discovery returns unverified
candidates that still pass the same checks; it never enrolls or connects automatically.
Docker bridge networks need a route to the device (host networking or a routable subnet);
mDNS multicast may not cross the bridge, in which case enter the address manually.

Enrollment configuration and the keyring are stored separately from public device state:
the encrypted database lives under `DATA_DIR/device-providers/` and the keyring under
`DEVICE_PROVIDER_KEYRING_DIR` (Docker volume) or the native default described in
[Backup, restore and compaction](#backup-restore-and-compaction). Nothing is probed before
enrollment; availability and discovery arrive after the background connection starts.
A device is online only after its inventory and subscriptions are ready; disconnect marks it
offline and retries with capped backoff. Commands are requests, not confirmed state, and are
never replayed automatically.

Back up the encrypted database and its keyring together with `--include-keys`. Deleting an
enrollment stops its session and removes the active enrollment/credential, but old database
pages and backups may retain encrypted copies; historical metrics remain under their existing
retention policy.

## Native systemd examples

[`docs/service/`](service/README.md) contains a native backend unit, environment example
and target for `/opt/nodeherder`, user `nodeherder` and `EnvironmentFile=/etc/nodeherder/nodeherder.env`.
It is not Compose management: nginx serves the built SPA from `/opt/nodeherder/frontend/dist`,
and the unit runs the backend as an unprivileged service with `ProtectSystem=strict` and
write access only to its data/log/config/state directories. Follow the install steps in
[`docs/service/README.md`](service/README.md). Do not run native units and containers
against the same ports or databases. The stack manager does not manage systemd units.
Upgrade native and Compose installs with the [upgrade runbook](upgrade.md).

## Deployment and access

| Service | Host port | Interface |
| --- | --- | --- |
| Vite development UI | 4100 | HTTP |
| Backend | none (Compose internal) | HTTP/WebSocket/MCP via nginx or Caddy |
| Mosquitto | 1883 | MQTT, published by Compose |
| Zigbee2MQTT UI | 8089 | HTTP |
| Container frontend | 80 (HTTP mode); `127.0.0.1:8080` with `--tls` | HTTP/nginx |
| Caddy (optional, `--tls`) | 80/443 | HTTP redirect and HTTPS |

Use the [TLS profile](#https-with-the-tls-profile) for HTTPS/WSS and appropriate
reverse-proxy/firewall controls for deployment.
Device context and MCP routes are open to loopback, private (RFC1918/ULA) and IPv6
link-local callers and need a bearer token from anywhere else (`MCP_ACCESS`, see
[integrations](integrations.md#mcp));
protected APIs accept session cookies or bearer tokens. Local sign-in can be narrowed with
`LOCAL_SIGNIN_CIDRS` and protected with `LOCAL_SIGNIN_PIN` (the login page then asks for it).
`OFFLINE_STRICT_LOCAL=false` alone does not establish an internet-safe deployment.

Optional hardening settings (all default to the previous behaviour):

| Variable | Where | Effect |
| --- | --- | --- |
| `MCP_ACCESS`, `MCP_ALLOWED_CIDRS` | backend/.env | MCP/context access policy (`local` default) |
| `LOCAL_SIGNIN_CIDRS` | backend/.env | Only these ranges are offered local sign-in |
| `LOCAL_SIGNIN_PIN` | backend/.env | Local sign-in requires this PIN (5 wrong tries per minute per client) |
| `HUB_TIMEZONE` | backend/.env | Seed IANA zone when `hub.timezone` is unset; saved settings win (fallback: `TZ`, then Europe/London) |
| `MQTT_BASE_TOPIC` | backend/.env | Seed Zigbee2MQTT prefix when `mqtt.baseTopic` is unset (default `zigbee2mqtt`); saved settings win |
| `MQTT_TLS_CA_FILE`, `MQTT_TLS_CERT_FILE`, `MQTT_TLS_KEY_FILE`, `MQTT_TLS_SERVER_NAME` | backend/.env | Optional MQTT TLS root CA, client certificate/key and server name. Configured-but-invalid files stop startup; secrets stay out of settings and the browser |
| `MQTT_BIND_ADDRESS`, `Z2M_BIND_ADDRESS` | root .env | Host address for ports 1883/8089 (default `0.0.0.0`) |
| `NODEHERDER_DEV_ALLOWED_HOSTS` | shell | Extra Vite dev-server host names (localhost, `*.local` and IPs always work) |
| `NODEHERDER_IMAGE_REGISTRY` | shell | Registry for `--image-tag` when `--registry` is omitted (e.g. `ghcr.io/<owner>`) |

Settings → Hub & MQTT edits the saved `hub.timezone` and `mqtt.baseTopic`. The timezone applies
to new and rebased automation schedules immediately; a base-topic change is applied by the next hub
restart (the UI says so). If `MQTT_TLS_*` is set, the broker URL must use `ssl://`, `tls://` or
`wss://`; a cleartext URL with TLS configured is rejected at startup rather than downgraded.

`JWT_SECRET_KEY` shorter than 32 bytes logs a startup warning. Logouts are remembered in
`DATA_DIR/revoked-sessions.json` (token hashes and expiry only) so they survive restarts.
Keep secrets out of git, browser variables, and shared logs. Do not assume every
environment filename is ignored: inspect the diff before committing.

### Upgrade notes (specs 083/084, 088–090, 092, 094/095)

The [upgrade runbook](upgrade.md) owns the ordered backup/upgrade/rollback procedure. These
notes list the changes an upgrade from an older release must account for.

- Spec 094/095 add metrics storage v2 and long-range rollups. Downgrading across the 3.0.0
  storage migration cannot see post-migration readings; restore the matching pre-upgrade
  backup instead. See [retention, storage and backup](history.md#retention-storage-and-backup).
- Spec 092 adds saved `hub.timezone` and `mqtt.baseTopic`. Existing records resolve
  `HUB_TIMEZONE`/`TZ` and `MQTT_BASE_TOPIC` on first start and are rewritten on the next
  save. Changing the base topic needs a hub restart.
- The backend image now runs as non-root UID 65532. On Linux, run
  `sudo chown -R 65532:65532 backend/data backend/logs` once before the first start;
  `manage-stack.sh` refuses to start with the exact command when ownership differs.
  Existing keyring volumes also need the one-time chown commands in
  [Container user and health](#container-user-and-health).
- Compose services now default to `TZ=UTC`; set `TZ=Europe/London` (or another IANA zone)
  in the root `.env` to keep the previous value.
- Mosquitto, Zigbee2MQTT, nginx and the Go builder are pinned to exact tags. Roll back by
  restoring the previous Dockerfile/Compose files and image tags; no data format changed.
- Local image tags now include the build version (`nodeherder-*:2.2.0`). `start` builds a
  missing versioned image, but an existing checkout still needs `rebuild` after changing
  tags/releases; use the image label or `rebuild` when the sidebar version looks stale.
- For an upgrade from a root-owned deployment, `./scripts/manage-stack.sh rebuild all
  --fix-ownership` repairs the managed directories/keyring volumes before continuing.
- Deployment uses one `compose.yml` with `core`/`ui` profiles. Stop the old two-file stack
  once, then start the new one with the same Compose project name; containers are
  recreated, data and volumes survive.
- Backend port 4110 is no longer published. Move host-side scripts and MCP/context
  clients to the frontend proxy (`http://<host>/api/...`, `/ws`, `/api/mcp`) or use
  container health/exec. The old `.generated/compose.proxy-allowlist.yml` is obsolete;
  remove any stale `TRUSTED_PROXY_CIDRS` value that names the previous gateway unless you
  intentionally override the new edge-subnet default.
- Retention pruning now commits in bounded batches; readings and query results are
  unchanged. `compact` is new and offline; it reclaims the space that deleted history
  leaves inside bbolt files.
- `backup`/`restore` are new manager actions; see
  [Backup, restore and compaction](#backup-restore-and-compaction). Take one before
  changing data directories or key custody.
- Releases now publish multi-arch images with unprefixed tags (`v2.2.0` → `2.2.0`).
  `start`/`pull --image-tag` deploy them without a local build; omit the flag to keep the
  existing local-build workflow.

## Troubleshooting

- Health: use the container health status or
  `docker compose --profile core exec backend /backend/nodeherder -healthcheck`; the
  backend port is not published. `/api/system/health` remains the authenticated detail
  view. The backend container is unhealthy while readiness is `503`; this does not
  restart it.
- CORS/login: match frontend origin and callback URLs; include extra origins through
  `FRONTEND_ALLOWED_ORIGINS` (including the main frontend origin). Google callback
  URLs must match the authorized URI.
- MQTT: check `docker compose --profile core -f compose.yml logs mqtt backend`;
  native backend uses `localhost`, containers use `mqtt`. Check credentials privately.
- Zigbee2MQTT: check `docker compose --profile core -f compose.yml logs zigbee2mqtt`
  and `ls -l /dev/serial/by-id/`; verify the coordinator mapping and device permissions.
  On Linux, grant the deployment user the appropriate serial-device group if needed.
- Empty charts: metrics recording defaults off; enable it for the relevant devices.
- MCP unavailable: enable it in Settings → MCP Server; there is no `--mcp` flag.
- Version shown is older than the tag: check the image label and rebuild. `start` only
  builds missing images; use `rebuild` after checking out a release. Then hard-refresh
  the browser because the old SPA shell may still be cached.

  ```bash
  docker image inspect nodeherder-frontend:2.2.0 --format '{{index .Config.Labels "org.opencontainers.image.version"}}'
  ./scripts/manage-stack.sh rebuild all
  ```
- Restore failed or the hub looks wrong after it: the backend is left stopped. The previous
  contents are in `.restore-old-<timestamp>` directories inside `backend/data`, `backend/configs`
  and any managed key volume; move them back while the backend is stopped, then start it.
- Compact fails with a locked database: the backend was not stopped or another process holds
  `backend/data`; stop the backend and retry. A permission error on the temporary file means
  the data directory is not owned by UID 65532; see `--fix-ownership`.
- Port conflict: the real backend and frontend mock both use 4110; run one at a time.
