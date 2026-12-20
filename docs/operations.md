# Operations runbook

Day-to-day operation, health checks, logs, backups and first-response procedures for a
NodeHerder hub. Installation and environment configuration live in [Setup and
deployment](setup.md); the ordered upgrade and rollback sequence lives in the [upgrade
runbook](upgrade.md). This page links to those rather than duplicating them.

The default stack is a trusted-LAN deployment. Review [SECURITY.md](../SECURITY.md) before
exposing it beyond the LAN.

## Service map

| Component | Container (Compose) | Default host port | Purpose |
| --- | --- | --- | --- |
| nginx / SPA | `nodeherder-frontend` | `80` (HTTP mode); `127.0.0.1:8080` with `--tls` | Serves the UI; in HTTP mode proxies `/api/`, `/api/mcp*`, `/metrics` and `/ws` to the backend (Caddy does this with `--tls`) |
| Caddy (optional) | `nodeherder-caddy` | `80/443` | TLS termination and HTTP→HTTPS redirect with `--tls` |
| Backend | `nodeherder-backend` | none (internal `:4110`) | HTTP/WebSocket/MCP, automations, storage, health |
| Mosquitto | `nodeherder-mqtt` | `1883` | MQTT broker for Zigbee2MQTT and the backend |
| Zigbee2MQTT | `zigbee2mqtt` | `8089` | Zigbee bridge and device network |

Compose uses the `core` and `ui` profiles under one project (default `nodeherder`).
`manage-stack.sh` combines them for `all`; `backend` includes Mosquitto and Zigbee2MQTT.
The backend port is deliberately unpublished; use the frontend proxy (or Caddy with
`--tls`) or container exec.

Persistent state:

| Host path | Contents |
| --- | --- |
| `backend/data/` | Settings, metrics/history, assistant, automation run history, spatial, observations, revoked sessions |
| `backend/configs/` | Automations and integration configuration |
| `backend/logs/` | Application log files |
| `${DATA_ROOT}/mqtt/` | Broker configuration, credentials, data and logs |
| `${DATA_ROOT}/zigbee2mqtt-data/` | Zigbee network and Zigbee2MQTT configuration |
| `${DATA_ROOT}/caddy/` | Optional TLS CA/certificates and Caddy autosave (not in backend backups) |
| Docker volumes `nodeherder_integration-secrets`, `nodeherder_device-provider-secrets` | Managed keyrings (excluded from backups by default) |

## Daily checks

From the repository root:

```bash
./scripts/manage-stack.sh status
docker compose --profile core exec backend /backend/nodeherder -healthcheck
./scripts/manage-stack.sh logs backend --tail 100
```

For a `--tls` deployment, add `--tls` to every manager command (`status all --tls`,
`logs frontend --tls`, and so on). Without it the manager does not load the overlay and
only warns that `nodeherder-caddy` is still running.

A healthy hub shows:

- the core containers running (four, plus `nodeherder-caddy` with `--tls`) or the
  native target active;
- `manage-stack.sh status` exit 0;
- the backend healthcheck exit 0;
- no repeating error/reconnect loop in the backend or Zigbee2MQTT logs.

The UI's Settings → System page is the authenticated detail view. It shows MQTT/bridge
state, storage usage, retention, lane queues and WebSocket diagnostics.

## Health and readiness

| Endpoint | Auth | Meaning |
| --- | --- | --- |
| `GET /healthz` | Public | Process is alive; `200 {"status":"ok"}` |
| `GET /readyz` | Public | `200` only while the MQTT broker is connected; otherwise `503` with `degraded` or `unknown` |
| `GET /api/system/health` | Session/bearer | Full snapshot used by Settings → System |
| `GET /metrics` | Session/bearer | Prometheus text exposition of operational counters (no household data) |
| `GET /api/system/storage` | Session/bearer | Cached data/log size and disk usage |
| `POST /api/system/storage/compact/all` | Session/bearer | Online compaction of all supported databases, including encrypted integration/provider storage |

`/healthz` and `/readyz` are served by the backend inside the Compose project and are not
proxied by nginx. Use the container health status or:

```bash
docker compose --profile core exec backend /backend/nodeherder -healthcheck
```

Optional integrations do not affect readiness. A `503` means the broker link is not
ready, not that the process is dead. The container becomes unhealthy but is not restarted
automatically.

Native installs listen on `:4110`; probe directly:

```bash
curl -fsS http://127.0.0.1:4110/healthz
curl -fsS http://127.0.0.1:4110/readyz
```

## Start, stop and rebuild

```bash
./scripts/manage-stack.sh start all
./scripts/manage-stack.sh stop all
./scripts/manage-stack.sh down all
./scripts/manage-stack.sh restart all
./scripts/manage-stack.sh rebuild all
./scripts/manage-stack.sh rebuild backend
./scripts/manage-stack.sh rebuild frontend
```

- `start` creates/starts services and builds missing images.
- `rebuild` pulls/builds first, then replaces changed containers. It is the normal path
  after checking out a release.
- `restart` does not rebuild or apply configuration changes.
- `down` removes containers and the project network; it keeps volumes and bind-mounted
  data.
- `--dry-run` previews commands without Docker; `validate` checks configuration without a
  daemon.

For a published image:

```bash
./scripts/manage-stack.sh pull all --image-tag X.Y.Z --registry ghcr.io/<owner>
./scripts/manage-stack.sh start all --image-tag X.Y.Z --registry ghcr.io/<owner>
```

The image tag drops the git `v`. `--image-tag` implies `--no-build`, so a local build
cannot silently replace the release. See [Deploy a published image](setup.md#deploy-a-published-image).

## Logs

```bash
./scripts/manage-stack.sh logs backend --tail 100
./scripts/manage-stack.sh logs backend --tail 200 --follow
docker compose --profile core -f compose.yml logs --tail 100 backend mqtt zigbee2mqtt
```

- Log files are written under `backend/logs/` (or `LOGS_DIR`) and rotate automatically.
- The UI's log viewer lists archived files; the browser log stream follows the hub's
  Minimum level in Settings → Logs & diagnostics while remote logging is enabled.
- Logs may contain device names and household context. Redact before sharing; never post
  credentials or full backups.
- Docker json-file logs are capped at 10 MB × 3 per service. Check disk usage if a
  container restarts repeatedly.

## Backup, restore and compaction

Take a verified backup before any upgrade, data-directory change or key-custody change.
The manager stops only the backend, writes the archive, and restarts it.

```bash
./scripts/manage-stack.sh backup --to backups
./scripts/manage-stack.sh backup --to backups --include-keys

ARCHIVE=$(ls -t backups/nodeherder-*.tar.gz | head -1)
tar -tzf "$ARCHIVE" | head
tar -xOzf "$ARCHIVE" manifest.json

./scripts/manage-stack.sh restore --from backups/nodeherder-<version>-<timestamp>.tar.gz
./scripts/manage-stack.sh compact
```

- Archives contain `backend/data` and `backend/configs`; managed keyrings are excluded
  unless `--include-keys` is used. That includes the native default
  `<user-config>/nodeherder/device-provider/` keyring and the Docker volumes. External keyring
  files are never archived.
- The HTTP endpoint `GET /api/system/backup` streams the same layout without stopping the
  backend; it returns `409` while another backup runs.
- Settings → Storage → Backup offers the same download, scheduled backups every 24 hours
  to `DATA_DIR/backups/` (newest N kept, default 7), and restore from file. A browser
  restore uploads the archive for validation, then stages it; it applies at the next
  backend start before any database opens — restart the backend yourself (for example
  `docker compose restart backend` or the systemd unit), then verify sign-in and devices.
  Discard a staged restore from the same card before restarting to cancel it. A staged
  archive that fails at startup is quarantined as `staged-restore.failed-<timestamp>.tar.gz`
  in the backups directory and the hub starts on its existing data. The one fatal case: if a
  restore fails *after* swapping and its automatic rollback also fails, the backend refuses to
  start rather than serve mixed old/new data — the boot log names the `.restore-old-*` directories
  for manual repair; fix or remove the affected directories, then restart. Archives containing
  managed keyrings are refused by the browser flow; use the offline `-restore` path (with
  `--include-keys` backups) for key-bearing archives.
- Restore validates the whole archive before swapping contents and keeps
  `.restore-old-<timestamp>` directories. Verify the hub, then remove them. Note the swap
  moves the whole `DATA_DIR/backups/` directory into the rollback tree, so scheduled
  archives from before the restore live under `.restore-old-<timestamp>/backups/`.
- `compact` stops the backend and rewrites all databases offline; it needs free space for the
  largest database. While the hub is running, Settings → Storage & retention can compact the
  metrics database or **Compact all databases** (`POST /api/system/storage/compact/all`) for
  the key-value databases (metrics, device state, settings, assistant, spatial history,
  observation summaries and automation run history) plus encrypted integration and
  device-provider storage when those optional stores opened successfully. Snapshots are
  drained with a bounded wait; a busy or failed database returns a bounded error and leaves
  the original file readable. Degraded optional stores are skipped rather than shown as empty.
- `GET /metrics` exposes Prometheus text metrics with the same session/bearer auth as the
  health API. For Prometheus, obtain a service token from `POST /api/auth/token` and configure
  an `authorization` bearer credential (there is no separate `ops:read` scope; see
  `docs/api/README.md`).
- Archives are mode `0600` and contain household data (and keys with `--include-keys`).
  Move them to encrypted storage off the host.

Full detail: [Backup, restore and compaction](setup.md#backup-restore-and-compaction) and
[Integrations key custody](connections.md#back-up-restore-and-rotate).

## Upgrade and rollback

Use the [upgrade runbook](upgrade.md) for the full sequence. The short version:

1. Identify the current version and deployment shape.
2. Back up and verify the archive; copy environment files and keys separately.
3. Choose the target tag (published image, local source, or native binary).
4. Upgrade the backend before the frontend/nginx; keep the window short.
5. Verify sign-in, devices, live updates, automations, history and integrations.
6. Roll back software first; restore data only for a proven migration/corruption.

Do not combine a NodeHerder release with a Mosquitto or Zigbee2MQTT major upgrade in one
window unless you can separate failures during verification.

## Incident playbooks

### UI unreachable or `502 Bad Gateway`

1. `./scripts/manage-stack.sh status`; start the stack if it is down.
2. Check `docker compose --profile core -f compose.yml logs --tail 100 frontend backend`.
3. Confirm nginx can resolve `backend` on the Compose edge network; a frontend-only
   start also starts the backend and mqtt for this reason.
4. Check host port 80 and any upstream reverse proxy.
5. If the backend is up but unhealthy, check MQTT/broker readiness below.

### TLS certificate, redirect or trust problems

1. Confirm the deployment uses `--tls` and `./scripts/manage-stack.sh status` includes
   `nodeherder-caddy`; read `./scripts/manage-stack.sh logs frontend --tls --tail 100`.
2. A browser warning in internal-CA mode is expected until the client trusts the root
   certificate. Export it with `./scripts/manage-stack.sh tls-ca --to nodeherder-ca.crt`
   and follow [HTTPS with the TLS profile](setup.md#https-with-the-tls-profile). Check
   that the URL hostname exactly matches `NODEHERDER_HOSTNAME`.
3. If HTTP does not redirect, another process owns port 80 or Caddy failed to start.
   Check `docker compose ... ps caddy` and the container logs.
4. In ACME mode, check public DNS for `NODEHERDER_HOSTNAME`, inbound ports 80/443 and
   `TLS_EMAIL`. HSTS is sent only after a publicly trusted certificate is issued. DNS-01
   is not supported by the stock image.
5. Mixed-content or `wss` failures usually mean the frontend bundle still contains an
   absolute HTTP `VITE_*` override; rebuild the frontend with the same-origin default or
   an HTTPS override.
6. Do not delete `${DATA_ROOT}/caddy` to fix a warning unless re-trusting every device is
   acceptable; it contains the internal CA and certificates, including the CA private
   key. Copying it is sensitive; use `tls-ca` when you only need the public certificate.

### Sign-in loops, CORS or callback errors

1. Match `FRONTEND_BASE_URL`, `FRONTEND_ALLOWED_ORIGINS` and `OAUTH_CALLBACK_URL` to the
   actual origin (including scheme and port).
2. For Google, the authorized callback URI must match exactly.
3. Behind nginx, the edge subnet is trusted by default. Set `TRUSTED_PROXY_CIDRS` only
   for a deliberate override; never trust all private ranges.
4. For local sign-in, check `OFFLINE_STRICT_LOCAL`, `LOCAL_SIGNIN_CIDRS` and
   `LOCAL_SIGNIN_PIN`. With a PIN set, GET `/api/auth/offline/start` is refused; use the
   login form.
5. Clear a stale session cookie if the token was revoked or the secret rotated.

See [Local and proxy settings](setup.md#local-and-proxy-settings) and
[Nginx trust and coordinated upgrade](runtime-reliability.md#nginx-trust-and-coordinated-upgrade).

### MQTT disconnected / readiness `503`

1. `docker compose --profile core -f compose.yml ps mqtt backend`.
2. Check broker logs: `docker compose --profile core -f compose.yml logs --tail 100 mqtt`.
3. Verify the backend and Zigbee2MQTT credentials match the broker configuration. Read
   them privately; do not paste them into an issue.
4. Confirm the broker listener on 1883 and the `MQTT_URL` host (`mqtt` in Compose,
   `localhost` for a native backend).
5. If TLS is configured, the broker URL must use `ssl://`, `tls://` or `wss://`; a
   cleartext URL with `MQTT_TLS_*` set is rejected at startup.
6. Readiness recovers automatically after reconnect; check the reconnect counter in
   Settings → System.

### Zigbee2MQTT down or devices missing

1. Check `docker compose --profile core -f compose.yml logs --tail 100 zigbee2mqtt`.
2. Verify the coordinator mapping: `ls -l /dev/serial/by-id/` and the root `.env`
   `Z2M_DEVICE`/`Z2M_SERIAL_PORT`.
3. Confirm the MQTT base topic matches the saved `mqtt.baseTopic` (default
   `zigbee2mqtt`). A mismatch makes the hub look empty while Z2M is healthy.
4. Allow time for the network to re-interview devices after a Z2M restart or upgrade.
5. For a major upgrade, follow [Zigbee2MQTT major upgrades](upgrade.md#5-zigbee2mqtt-major-upgrades).

### Device command not confirmed

1. Check the backend and MQTT logs for publish errors.
2. Confirm the device is online and the bridge is connected.
3. A command is not state until a report/confirmation arrives; the UI must not show it as
   confirmed. Do not retry automatically.
4. If only one tab is affected, refresh it; live state is broadcast, while correlated
   replies are per-socket.

### History empty, gaps or slow charts

1. Metrics recording is off by default; enable it for the relevant devices and check the
   device's history inclusion rules.
2. Check retention and storage in Settings → System; a full disk or low-disk warning can
   stop writes.
3. `compact` reclaims space after retention; it does not restore missing readings.
4. Long ranges use rollups; gaps stay gaps. Do not treat a missing sample as a measured
   zero.
5. See [Device history](history.md#retention-storage-and-backup).

### Disk full / low disk

1. Check `GET /api/system/storage` or Settings → System for the largest database/log.
2. Lower retention deliberately, then run `compact` with enough free space.
3. Rotate/delete old log archives through the UI or `backend/logs/`.
4. Move backups off the host; do not store them beside the live data.
5. Do not delete a live bbolt file or `backend/data` to free space.

### Database locked / compaction fails

1. Stop the backend before an offline operation; `backup`, `restore` and `compact` do
   this for you.
2. A permission error means the data directory is not owned by UID 65532 on Linux; run
   `./scripts/manage-stack.sh rebuild all --fix-ownership` or the printed `chown`.
   (Automation recipes save under `data/automations`, inside that same gated
   mount since spec 106 — a permission failure there in older versions came
   from the legacy `backend/configs/automations` location, which no longer
   needs ownership repair. Spec 109 removed the committed sample recipes;
   existing installations may still have their own legacy files.)
3. A database that failed to open at startup is absent from the archive; repair storage
   before relying on that backup.

### Restore failed or the hub looks wrong afterwards

1. The backend is left stopped. Do not start it over a partial restore.
2. Read the restore output; the previous contents are in `.restore-old-<timestamp>`
   directories inside `backend/data`, `backend/configs` and managed key volumes.
3. With the backend stopped, move the previous directories back, then start it.
4. If the archive contained keys but the host uses an external keyring file, the restore
   refuses rather than writing keys the hub will not read. Reconcile key custody first.

### Version label is older than the tag

`start` only builds a missing image. After checking out a release, run `rebuild`, then
hard-refresh the browser because the old SPA shell may be cached.

```bash
docker image inspect nodeherder-frontend:X.Y.Z \
  --format '{{index .Config.Labels "org.opencontainers.image.version"}}'
./scripts/manage-stack.sh rebuild all
```

### Port conflict

The native backend and the frontend mock both default to 4110; run one at a time. The
Vite dev server uses 4100 and auto-selects the next free port unless `strictPort` is
configured; the E2E preview is strict on 4100. Check host ports 80, 1883 and 8089 for
other services.

### Notifications not arriving

Settings → Notifications → **Send test** performs one real delivery through the
hub, so its result is authoritative: a hub error is reused in the UI, and
“duplicate suppressed” means an identical test was already sent within the
last minute. Common causes:

- **Channel not enabled or no topic** — the hub refuses to send and says so;
  nothing is transmitted while disabled.
- **Topic is wrong** — mobile/desktop clients must subscribe to the *exact*
  topic string. Topics are case-sensitive and limited to letters, digits,
  `-` and `_` (1–64 characters).
- **Public ntfy.sh caveat** — the topic is the only capability in v1 (there is
  no token auth yet). On the public server, anyone who guesses the topic can
  read it: use a long random topic or self-host, and never reuse a household
  name as the topic. The hub never logs the topic or provider response bodies.
- **Firewall/DNS** — the backend (not the browser) makes the outbound HTTPS
  request; a hub without egress cannot deliver. Delivery failures appear in
  Settings → System health as the bounded category `send_failed`.
- **Health alerts off** — automation “Send notification” actions still work;
  only automatic health transition alerts are muted.
- **Device alerts off** — offline and low-battery alerts are opt-in in
  Settings → Notifications and are separate from the main channel switch.
  They send after a real transition only: devices already offline or below 20%
  during the brief startup settle window (or when an option is enabled) are
  treated as a baseline and do not alert until they recover and change again.
  Saving notification settings also resets that in-memory baseline and cancels
  any undelivered device alert.

## Native installs

The native layout uses systemd and nginx from [docs/service](service/README.md). The
backend runs as `nodeherder` with `ProtectSystem=strict` and write access only to its
data/log/config/state directories. Do not run native units and containers against the same
ports or databases.

```bash
systemctl status nodeherder.target
journalctl -u nodeherder-backend -n 200 --no-pager
curl -fsS http://127.0.0.1:4110/readyz
sudo nginx -t && sudo systemctl reload nginx
```

Native backups/restores use `nodeherder -backup` / `-restore` while the target is stopped;
see [Upgrade runbook](upgrade.md#2-back-up-before-upgrading).

## Before escalating

Capture, with secrets and household identifiers redacted:

- the release/version and deployment shape (Compose, published image, native);
- `manage-stack.sh status` or `systemctl status` output;
- backend/frontend/MQTT/Z2M logs around the failure;
- `/api/system/health` (or Settings → System) and `/readyz`;
- what changed last (upgrade, config, key custody, disk, network);
- whether a backup exists and has been verified.

Open a normal issue for a bug or question. Report a suspected vulnerability privately per
[SECURITY.md](../SECURITY.md).
