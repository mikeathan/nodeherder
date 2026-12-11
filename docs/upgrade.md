# Upgrade runbook

Applies to Compose, published-image and native installs. It owns the upgrade **sequence**
and rollback decisions; installation detail lives in [setup](setup.md), day-to-day
operation and incident response in the [operations runbook](operations.md), backup detail
in [Backup, restore and compaction](setup.md#backup-restore-and-compaction), and native
units in [native deployment assets](service/README.md).

An upgrade changes running software and sometimes data. Take a backup you have verified
before changing anything. This runbook does not authorise skipping the repository's
spec/plan process for a code change.

## 1. Identify the current deployment and version

| Deployment | Current version | Data |
| --- | --- | --- |
| Compose local build | image label / sidebar version | `backend/data`, `backend/configs`, Docker volumes |
| Compose published image | `--image-tag` used at start, image label | same |
| Native | `/opt/nodeherder/backend/nodeherder` build/sidebar | `/opt/nodeherder/backend/{data,configs}`, `/var/lib/nodeherder` |

```bash
# Compose
./scripts/manage-stack.sh status
docker image ls --format '{{.Repository}}:{{.Tag}}' | grep nodeherder

# Native
systemctl status nodeherder.target
journalctl -u nodeherder-backend --no-pager -n 200 | grep 'NodeHerder .* starting' | tail -1
```

Read the target release notes/PR description. Note whether it contains a MAJOR/minor/patch
bump, a storage migration, a configuration change, or a Zigbee2MQTT/Mosquitto major. If a
change is plausibly breaking, treat it as MAJOR until reviewed.

## 2. Back up before upgrading

The backend must be stopped for an offline archive. Archives exclude logs and usually
managed keyrings; back up the environment files and keys separately.

### Compose

```bash
# Stops only the backend, writes an archive, restarts it.
./scripts/manage-stack.sh backup --to backups

# Include the managed integration/device-provider keyrings when encrypted rows must survive.
./scripts/manage-stack.sh backup --to backups --include-keys

# Verify the archive before relying on it.
ARCHIVE=$(ls -t backups/nodeherder-*.tar.gz 2>/dev/null | head -1)
test -n "$ARCHIVE" || { echo "no backup archive found" >&2; exit 1; }
tar -tzf "$ARCHIVE" | head
tar -xOzf "$ARCHIVE" manifest.json
```

Keep `backend/.env*`, the root `.env` and any external `INTEGRATION_KEYRING_FILE` /
`DEVICE_PROVIDER_KEYRING_FILE` in your own secret backup. External key files are never in
the archive. If the archive contains managed keys, store it as a secret (mode `0600`) and
move it to encrypted storage.

### Native

```bash
sudo install -d -o nodeherder -g nodeherder -m 0750 /var/lib/nodeherder/backups
sudo systemctl stop nodeherder.target
sudo -u nodeherder bash -c '
  set -a; . /etc/nodeherder/nodeherder.env; set +a
  cd /opt/nodeherder/backend
  ./nodeherder -backup /var/lib/nodeherder/backups/nodeherder-$(date -u +%Y%m%dT%H%M%SZ).tar.gz
'
sudo systemctl start nodeherder.target
```

Add `--include-keys` once `/var/lib/nodeherder/keys/` exists (it is created on first
start). The flag requires explicitly configured key directories to exist rather than
silently omitting them; a default device-provider directory is included only after its
keyring exists. Native installs without `DEVICE_PROVIDER_KEYRING_DIR` use
`<user-config>/nodeherder/device-provider/`; a pre-2026-12 keyring at the parent directory is
moved there on the first start of the upgraded backend. A pre-upgrade `--include-keys` archive
made by the old binary does not contain that legacy default keyring, so take a key-bearing
backup after the upgraded backend has started once. The migration normally removes the legacy
parent file; if a new-location key already existed or the unlink was refused, the old file may
remain harmlessly. Copy it before starting if you need a pre-upgrade copy.
Copy the external key file (not the managed directory) separately if you use
`INTEGRATION_KEYRING_FILE`/`DEVICE_PROVIDER_KEYRING_FILE`. Move completed archives off the host;
`/var/lib/nodeherder/backups` shares the same disk and does not protect against disk failure.

Verify the native archive before relying on it:

```bash
ARCHIVE=$(sudo -u nodeherder sh -c 'ls -t /var/lib/nodeherder/backups/nodeherder-*.tar.gz | head -1')
test -n "$ARCHIVE" || { echo "no backup archive found" >&2; exit 1; }
sudo -u nodeherder tar -tzf "$ARCHIVE" | head
sudo -u nodeherder tar -xOzf "$ARCHIVE" manifest.json
```

Copy `/etc/nodeherder/nodeherder.env`, `/var/lib/nodeherder/keys/`, any configured
external keyring files (`INTEGRATION_KEYRING_FILE`/`DEVICE_PROVIDER_KEYRING_FILE`), and the
current binary and `frontend/dist` to a rollback location. Stop the backend before copying
`data/` by hand; do not copy a running bbolt file.

## 3. Choose and pin the target

### Published images (recommended when no Go/Node toolchain is needed)

```bash
./scripts/manage-stack.sh pull all --image-tag X.Y.Z --registry 'ghcr.io/<owner>'
./scripts/manage-stack.sh start all --image-tag X.Y.Z --registry 'ghcr.io/<owner>'
```

The image tag drops the git `v` (`vX.Y.Z` → `X.Y.Z`). `--image-tag` is valid for `start` and
`pull` only and implies `--no-build`, so a local build cannot silently replace the release.
If the package is private, `docker login ghcr.io` first.

### Local-source Compose

```bash
git fetch --tags
git checkout vX.Y.Z
./scripts/manage-stack.sh rebuild all
```

`rebuild` pulls/builds first and replaces changed containers. `start` only builds a missing
image; use `rebuild` after checking out a release.

### Native

```bash
git fetch --tags
git checkout vX.Y.Z
make build-backend
make build-frontend
sudo systemctl stop nodeherder.target
sudo install -o root -g root -m 0755 backend/nodeherder /opt/nodeherder/backend/nodeherder
# Only when this release changes bundled definitions:
# sudo cp -a backend/configs/. /opt/nodeherder/backend/configs/
# sudo find /opt/nodeherder/backend/configs -name '*.go' -delete
# sudo chown -R nodeherder:nodeherder /opt/nodeherder/backend/configs
sudo systemctl start nodeherder.target
curl -fsS http://127.0.0.1:4110/readyz
sudo cp -a frontend/dist/. /opt/nodeherder/frontend/dist/
sudo chown -R root:root /opt/nodeherder/frontend/dist
sudo nginx -t && sudo systemctl reload nginx
```

### Third-party pins (Mosquitto, Zigbee2MQTT, nginx, Caddy)

[`compose.yml`](../compose.yml) pins Mosquitto `2.0.23` and Zigbee2MQTT `2.14.4`;
[`frontend/Dockerfile`](../frontend/Dockerfile) pins nginx `1.31.10-alpine`;
[`docker-compose.tls.yml`](../docker-compose.tls.yml) pins Caddy `2.10.2-alpine`.
Renovate opens PRs for updates; prefer those over hand-edits. To bump deliberately:

1. Change only the relevant image tag or Dockerfile base (one component per change).
2. `docker compose config -q` and `./scripts/manage-stack.sh validate all`.
3. Pull and recreate: `./scripts/manage-stack.sh rebuild all` (`rebuild` pulls/builds; use a
   scope for one component).
4. Follow the Zigbee2MQTT notes below for a major bump, not just a tag change.

Do not combine a NodeHerder release with a broker or Zigbee2MQTT major upgrade in one
window unless you can separate failures during verification.

## 4. Upgrade order

Back up first, then upgrade the backend before the frontend/nginx. Keep the short backend-first
window; if the release notes identify a contract change, do not run an old frontend against a
new backend for longer than the verification window.

| Deployment | Order |
| --- | --- |
| Compose (`all`) | Compose does not order the frontend after the backend or Mosquitto. To enforce the supported order, run `./scripts/manage-stack.sh rebuild backend`, verify `/readyz`, then `./scripts/manage-stack.sh rebuild frontend`. |
| Compose manual | Backend service first, then the frontend/nginx container. |
| Native | Stop target, install backend binary + configs, start backend, verify `/readyz`, then copy `frontend/dist` and reload nginx. |
| Zigbee2MQTT/Mosquitto major | Upgrade separately from the NodeHerder release; verify the broker/Z2M and devices before upgrading NodeHerder. |

Data formats are compatible across released tags except across the metrics storage v2
migration (spec 094, released 3.0.0). An older binary can read pre-migration data but cannot
see post-migration readings, so a rollback across that boundary is only lossless by
restoring the matching pre-upgrade backup. Release notes identify such a migration; normal
patch/minor upgrades do not need manual migration. See
[retention, storage and backup](history.md#retention-storage-and-backup).

## 5. Zigbee2MQTT major upgrades

Zigbee2MQTT majors occasionally remove or relocate configuration keys. For example,
`permit_join` was removed from the configuration file in the 2.x line; permit-join is now
controlled from the Zigbee2MQTT frontend. Upstream may also rename coordinator/advanced
keys. Treat the upstream release notes as authoritative for the exact version.

```bash
# Stop only Zigbee2MQTT; keep the broker and backend available for other traffic.
docker compose --profile core -f compose.yml stop zigbee2mqtt

# Back up the Zigbee network/configuration while it is stopped. Compose reads the root
# .env itself; load DATA_ROOT in this shell for the tar command.
set -a; . ./.env; set +a
mkdir -p backups
tar -C "${DATA_ROOT}" -czf "backups/zigbee2mqtt-data-$(date -u +%Y%m%dT%H%M%SZ).tar.gz" zigbee2mqtt-data

# Update the koenkk/zigbee2mqtt tag in compose.yml, then:
docker compose --profile core -f compose.yml pull zigbee2mqtt
docker compose --profile core -f compose.yml up -d zigbee2mqtt
docker compose --profile core -f compose.yml logs --tail 100 zigbee2mqtt
```

After it starts:

- Remove or fix keys the new major rejects (for example a leftover `permit_join`); use the
  frontend for permit-join and pairing.
- Keep the MQTT base topic aligned with NodeHerder's saved `mqtt.baseTopic` setting (default
  `zigbee2mqtt`). A mismatch makes the hub look empty even though Z2M is healthy.
- Allow time for the network to re-interview devices. Verify several devices and a command,
  then check automations and history.
- If the network is damaged, stop Z2M and restore the backed-up `zigbee2mqtt-data`
  directory before retrying.

## 6. Roll back

Roll back software first; restore data only when a migration or corruption is proven. A
software rollback with compatible data is faster and avoids losing post-upgrade history.

| Path | Rollback |
| --- | --- |
| Published image | `./scripts/manage-stack.sh start all --image-tag PREVIOUS --registry 'ghcr.io/<owner>'` |
| Local-build Compose | `git checkout PREVIOUS_TAG` (or previous commit) then `./scripts/manage-stack.sh rebuild all` |
| Compose data | `./scripts/manage-stack.sh restore --from backups/nodeherder-….tar.gz` (stops backend, validates, keeps `.restore-old-*`) |
| Native software | Reinstall the previous binary and `frontend/dist`, then `sudo systemctl restart nodeherder-backend` and reload nginx |
| Native data | Stop the target and run the explicit `-restore` recipe below, or move the previous `data`/`configs` directories back |
| Zigbee2MQTT | Restore the image tag, then the `zigbee2mqtt-data` backup if the network/config is wrong |

An older backend reads the default device-provider keyring from the parent `nodeherder`
directory. After a native software rollback, either move
`device-provider/device-provider-keyring.json` back to `device-provider-keyring.json` or set
`DEVICE_PROVIDER_KEYRING_DIR` to the new `device-provider` directory so the old binary finds
the same key.

Native restore recipe:

```bash
sudo systemctl stop nodeherder.target
sudo -u nodeherder bash -c '
  set -a; . /etc/nodeherder/nodeherder.env; set +a
  cd /opt/nodeherder/backend
  ./nodeherder -restore /var/lib/nodeherder/backups/nodeherder-YYYYMMDDTHHMMSSZ.tar.gz
'
sudo systemctl start nodeherder.target
```

`restore` replaces data and configs; it is destructive after validation. Verify the archive
and keep the `.restore-old-<timestamp>` directories until the hub is healthy.

## 7. Post-upgrade verification

For a `--tls` deployment, add `--tls` to every manager command in this section and in
the upgrade-order examples above; otherwise Compose does not manage the Caddy edge.

```bash
# Compose
./scripts/manage-stack.sh status
docker compose --profile core exec backend /backend/nodeherder -healthcheck
docker compose --profile core -f compose.yml logs --tail 100 backend frontend

# Native
systemctl status nodeherder.target
journalctl -u nodeherder-backend -n 100 --no-pager
curl -fsS http://127.0.0.1:4110/healthz
curl -fsS http://127.0.0.1:4110/readyz
```

Then check, in order:

1. Sign-in works (local or Google, matching the deployment's auth mode).
2. Devices are present/online and a control command reports confirmation.
3. Live updates over `/ws` appear (and reconnects after a browser refresh).
4. Automations still load and a manual trigger behaves as expected.
5. Metrics/history charts show new and retained data; no unexplained gaps.
6. Integrations and MCP still respond (if enabled).
7. The sidebar/version label shows the expected release.
8. Take a fresh backup and only then delete old rollback directories and `.restore-old-*`.

With `--tls`, also confirm `nodeherder-caddy` is running, HTTPS loads without a
certificate warning on a trusted device, HTTP still redirects, and the WebSocket
reconnects. Caddy data under `${DATA_ROOT}/caddy` is not rebuilt by an upgrade; leave it
in place to keep the existing internal CA. A Caddy image bump does not require re-trust,
but recreating that directory does.

If a check fails, capture `status`/logs, roll back the component, and do not overwrite the
pre-upgrade backup. Restore data only after identifying what changed.
