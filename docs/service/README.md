# Native deployment assets

Day-to-day health, logs, backup and incident response: [operations runbook](../operations.md).

These files describe a native (non-container) Linux install for an operator. They are
examples, not an installer: copy them, replace `nodeherder.local`/URLs with your values,
and keep secrets out of the repository. Compose remains the default deployment; see
[setup](../setup.md). Do not run this stack and Compose against the same ports, databases
or broker.

## Layout

| Path | Contents | Owner/mode |
| --- | --- | --- |
| `/opt/nodeherder/backend/nodeherder` | backend binary | root `0755` |
| `/opt/nodeherder/backend/configs/` | automations and integration definitions (writable for definition updates) | `nodeherder:nodeherder` `0750` |
| `/opt/nodeherder/backend/data/` | settings, metrics, assistant, spatial and integration databases | `nodeherder:nodeherder` `0750` |
| `/opt/nodeherder/backend/logs/` | application logs (`LOGS_DIR`) | `nodeherder:nodeherder` `0750` |
| `/opt/nodeherder/frontend/dist/` | built SPA served by nginx | root `0755` |
| `/opt/nodeherder/docs/upgrade.md` | runbook referenced by the units | root `0644` |
| `/etc/nodeherder/nodeherder.env` | environment file read by systemd | root:nodeherder `0640` |
| `/var/lib/nodeherder/` | `StateDirectory`: integration/device-provider keyrings | `nodeherder:nodeherder` `0700` |

The systemd unit runs as the system user `nodeherder`, with `ProtectSystem=strict`. Only
`backend/data`, `backend/logs`, `backend/configs` and `StateDirectory=/var/lib/nodeherder`
are writable. nginx serves the SPA from `frontend/dist`; there is no Node process in this
layout.

> **Network exposure.** `-port 4110` binds all interfaces. nginx is on the same host, so
> restrict inbound 4110 to loopback unless another host genuinely needs the API directly.
> For example, with ufw: `sudo ufw allow from 127.0.0.1 to any port 4110 proto tcp` and
> `sudo ufw deny 4110/tcp` (adjust for your firewall; keep broker/outbound traffic working).
> `/healthz` and `/readyz` are not proxied by nginx; probe them on loopback.

## Install

```bash
# 1. Service user and directories (idempotent on a fresh host or an existing user).
id -u nodeherder >/dev/null 2>&1 || sudo useradd --system --user-group \
  --home-dir /var/lib/nodeherder --shell /usr/sbin/nologin nodeherder
sudo install -d -o root -g root -m 0755 /opt/nodeherder /opt/nodeherder/backend /opt/nodeherder/frontend
sudo install -d -o nodeherder -g nodeherder -m 0750 \
  /opt/nodeherder/backend/data /opt/nodeherder/backend/logs
sudo install -d -o root -g nodeherder -m 0750 /etc/nodeherder

# 2. Build and install the backend plus configuration.
make build-backend
sudo install -d -o root -g root -m 0755 /opt/nodeherder/docs
sudo install -o root -g root -m 0644 docs/upgrade.md /opt/nodeherder/docs/upgrade.md
sudo install -o root -g root -m 0755 backend/nodeherder /opt/nodeherder/backend/nodeherder
sudo install -d -o nodeherder -g nodeherder -m 0750 /opt/nodeherder/backend/configs
sudo cp -a backend/configs/. /opt/nodeherder/backend/configs/
sudo find /opt/nodeherder/backend/configs -name '*.go' -delete
sudo chown -R nodeherder:nodeherder /opt/nodeherder/backend/configs

# 3. Build and install the SPA. Vite variables are embedded at build time.
make build-frontend
sudo install -d -o root -g root -m 0755 /opt/nodeherder/frontend/dist
sudo cp -a frontend/dist/. /opt/nodeherder/frontend/dist/
sudo chown -R root:root /opt/nodeherder/frontend/dist

# 4. Create the environment file and replace every placeholder/secret.
# First install only: rerunning the install block must not overwrite a live env file.
if ! sudo test -e /etc/nodeherder/nodeherder.env; then
  sudo install -o root -g nodeherder -m 0640 \
    docs/service/nodeherder.env.example /etc/nodeherder/nodeherder.env
fi
sudoedit /etc/nodeherder/nodeherder.env

# 5. Install and start the units.
sudo install -m 0644 docs/service/nodeherder-backend.service \
  docs/service/nodeherder.target /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now nodeherder.target

# 6. Install the nginx site from docs/nginx/nodeherder_config.
sudo cp docs/nginx/nodeherder_config /etc/nginx/sites-available/nodeherder
sudo ln -sfn /etc/nginx/sites-available/nodeherder /etc/nginx/sites-enabled/nodeherder
sudo nginx -t
sudo systemctl reload nginx
```

The install block is first-install only. Use the [upgrade runbook](../upgrade.md) for an
existing deployment; it does not overwrite bundled configs or the environment file.

If the broker disables anonymous access, set `MQTT_USER`/`MQTT_PASS` (and optionally
`MQTT_CLIENT_ID`) in the environment file; copy the credentials from the Compose
`backend/.env` when they are already configured there.

The backend needs a reachable MQTT broker and, for Zigbee devices, Zigbee2MQTT. Those are
separate host services in native mode; the units here manage NodeHerder only. `MQTT_URL` in
the environment file must match the broker. Native keyrings are created on first start under
`/var/lib/nodeherder/keys/`; back them up separately from `backend/data`, or include them in a
native backup with `--include-keys`.

## Operate

```bash
systemctl status nodeherder.target
journalctl -u nodeherder-backend -f
curl -fsS http://127.0.0.1:4110/healthz
curl -fsS http://127.0.0.1:4110/readyz
sudo systemctl restart nodeherder-backend
```

`/healthz` is process liveness; `/readyz` returns success only while the broker is connected.
nginx does not proxy either probe, so use loopback. Follow
[the upgrade runbook](../upgrade.md) for backups, ordered upgrades and rollback.

## Notes and limits

- The `nodeherder` account has a `nologin` shell; use `sudo` for administrative
  commands.
- `nodeherder.target` stops/starts the backend as a group. nginx and the broker are
  host-level services and are intentionally outside the target.
- The environment example uses `TRUSTED_PROXY_CIDRS=127.0.0.1/32` because nginx is on the
  same host. Change it if nginx runs elsewhere; see
  [proxy trust and recovery](../runtime-reliability.md#nginx-trust-and-coordinated-upgrade).
- Native and Compose deployments use the same data-layout concepts. Compose does not publish
  4110; running both against one host risks port 80/edge conflicts and split data/broker state.
- The `--tls` Caddy profile is Compose-only. A native nginx install can terminate TLS with
  its own certificate and must then set `AUTH_COOKIE_SECURE=true` and the HTTPS
  `FRONTEND_BASE_URL`/`FRONTEND_ALLOWED_ORIGINS`/`OAUTH_CALLBACK_URL` values.
- These examples target systemd on Linux. macOS and other init systems are not covered.
