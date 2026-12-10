# Security policy

NodeHerder is a self-hosted smart-home hub. It is not a multi-tenant service and the
default Compose profile does not terminate TLS. This policy describes the current
exposure model and how to report a problem; it is not a security audit or a guarantee.

The project constitutions are proposed for adoption, not ratified. See the
[project constitution](.specify/memory/constitution.md) and
[NH-03](.specify/memory/constitution.md) for the trust-boundary rules that apply to
changes.

## Supported versions

Security fixes are made on `main` and included in the next release. There is no LTS
branch and no guaranteed backport to older tags. Before reporting, upgrade to the latest
release if you can reproduce the issue there; include the version or commit you tested.

## Reporting a vulnerability

Use GitHub's **private vulnerability reporting** on the repository Security tab
(**Security → Report a vulnerability**). If that is unavailable, contact the maintainer
through the repository profile and ask for a private channel first.

Do **not** open a public issue for an unfixed vulnerability, and do not include
credentials, tokens, session cookies, household data, device dumps, LAN addresses or
backups in a public report. Use synthetic values and redact logs.

A useful report includes:

- affected version/commit and deployment shape (Compose, published image, or native);
- the endpoint, WebSocket event or MQTT path involved;
- reproduction steps with synthetic data, and whether a session or service token is needed;
- impact and any known mitigation;
- whether the issue is already public elsewhere.

Maintainers aim to acknowledge a private report within seven days and to agree a
disclosure timeline. This is a best-effort volunteer project, not a commercial SLA.
Credit is offered unless you ask to remain anonymous.

## Deployment assumptions

The default Compose stack is intended for a trusted home LAN behind a firewall or
reverse proxy. The backend is internal to the Compose project; nginx is the public HTTP
entry point. The MQTT broker and the Zigbee2MQTT UI are published on every interface by
default so existing LAN clients keep working.

The defaults are compatible with existing installs, not an internet-facing hardening
profile. If the hub is reachable from an untrusted network, put HTTPS and access control
in front of it and review the hardening checklist below.

## Rotating secrets and purging history

If a credential, household dump, real device recipe or captured metric history was
committed, rotate the affected credential first, then coordinate a history rewrite.
Rotation is the real fix; a rewrite only limits further copies. Follow the
[SEC-01 rotation and history-purge runbook](docs/security/sec-01-rotation-and-history-purge.md)
and treat it as a maintainer/operations action, not a routine PR step.

## Exposure matrix

| Surface | Default bind | Authentication | Notes |
| --- | --- | --- | --- |
| nginx / SPA (`:80`) | `0.0.0.0` | Static shell public; API/WS need a session cookie or bearer token | Serve over HTTPS in any non-trusted network |
| Backend (`:4110`) | Not published by Compose | Protected middleware; MCP/context policy below | Native runs listen on `:4110`; firewall or bind deliberately |
| WebSocket `/ws` | Through nginx | Session cookie | Correlated replies are per-socket; shared state is broadcast |
| MCP `/api/mcp`, `/api/mcp/events` | Through nginx | `MCP_ACCESS` (default `local`) | Loopback/RFC1918/ULA/IPv6 link-local callers need no token; other callers need a bearer token |
| Device context `/api/context/devices` | Through nginx | Same `MCP_ACCESS` policy | Rate-limited per client |
| `/healthz`, `/readyz` | Through nginx only if explicitly proxied | Public boolean only | No household data; detail is on `/api/system/health` |
| Auth endpoints `/api/auth/*` | Through nginx | Public by design | Service-token and local-PIN failures are rate-limited; secrets are compared in constant time |
| MQTT (`:1883`) | `0.0.0.0` | Broker username/password | Set `MQTT_BIND_ADDRESS=127.0.0.1` or firewall if no LAN MQTT clients |
| Zigbee2MQTT UI (`:8089`) | `0.0.0.0` | Zigbee2MQTT frontend settings | Set `Z2M_BIND_ADDRESS=127.0.0.1` or firewall; set a Z2M auth token |
| Backup `GET /api/system/backup` | Through nginx | Session or bearer token | Archive contains household data; move it to encrypted storage |

`MCP_ACCESS` values:

| Value | Loopback / RFC1918 / ULA / IPv6 link-local | Other callers |
| --- | --- | --- |
| `local` (default) | No token | Bearer token required |
| `token` | Bearer token required | Bearer token required |
| `public` | Open | Open |

`MCP_ACCESS=local` admits **any** loopback, RFC1918/ULA or IPv6 link-local
(`fe80::/10`) client, not only the Compose edge subnet. IPv4 link-local (`169.254.0.0/16`)
is not admitted by this rule. `MCP_ALLOWED_CIDRS` adds further ranges. Behind nginx, the
client address is taken from `TRUSTED_PROXY_CIDRS`; forged `X-Forwarded-For` headers from
untrusted peers are ignored. `TRUSTED_PROXY_CIDRS` controls which forwarding headers are
trusted, not which private clients may use MCP. Set `MCP_ACCESS=token` to require a token
from private clients too.

## Authentication modes

- **Google OAuth** (`OFFLINE_STRICT_LOCAL=false`): the backend keeps the client secret;
  the browser receives a session cookie.
- **Local sign-in** (`OFFLINE_STRICT_LOCAL=true`): eligible loopback/private callers can
  sign in without Google. Narrow it with `LOCAL_SIGNIN_CIDRS`; require a PIN with
  `LOCAL_SIGNIN_PIN`. With a PIN set, only a form `POST` to
  `/api/auth/offline/start` succeeds.
- **Service tokens**: `SERVICE_CLIENTS` plus `SERVICE_SECRET_<id>` mint a bearer token at
  `POST /api/auth/token`. Tokens carry the service identity but currently have the same
  access as a signed-in user; roles/scopes were descoped (spec 075 ADR-001).
- **Session lifetime**: 24 hours. Logout revokes the token in
  `DATA_DIR/revoked-sessions.json`, so revocation survives a restart until expiry.
- **JWT checks**: HS256 only, issuer pinned, 30-second leeway, short-secret startup
  warning. Use a random secret of at least 32 bytes.

The Home, ESPHome and Integrations mutation handlers require
`X-NodeHerder-Request: 1` and an allowed `Origin` when a session cookie is present. Other
cookie-authenticated mutations rely on the session cookie's `SameSite=Lax` behaviour
rather than that header check. Bearer-token clients do not send browser cookies and are
not subject to either check.

## Hardening checklist

1. Terminate HTTPS at nginx or a reverse proxy and set `AUTH_COOKIE_SECURE=true`.
2. Set `MQTT_BIND_ADDRESS=127.0.0.1` and `Z2M_BIND_ADDRESS=127.0.0.1` unless LAN clients
   need those ports; firewall them otherwise.
3. Set `MCP_ACCESS=token` if no unauthenticated LAN client needs MCP/context access.
4. Set `LOCAL_SIGNIN_CIDRS` and a strong `LOCAL_SIGNIN_PIN` if local sign-in is enabled.
5. Use a random `JWT_SECRET_KEY` of at least 32 bytes; keep all secrets out of git,
   browser variables and shared logs. Rotate a secret if it was ever exposed.
6. Keep `backend/data`, `backend/configs` and keyring volumes on trusted storage; back
   them up encrypted (mode `0600`) and exclude managed keys unless the restore needs them.
7. Review [Setup and deployment](docs/setup.md#deployment-and-access),
   [Integrations](docs/integrations.md#mcp) and the [operations runbook](docs/operations.md)
   before exposing the hub beyond the LAN.

## Out of scope

- Physical access, a compromised host, or a malicious administrator.
- Vulnerabilities in third-party images, Zigbee2MQTT, Mosquitto, Google OAuth or an
  external assistant service; report those upstream.
- The optional assistant service's own model safety. NodeHerder validates that responses
  are JSON and stores conversation history, but inference runs externally.
- Guarantees about unsupported forks or modified deployments.

## Related documents

- [Setup and deployment](docs/setup.md)
- [API reference](docs/api/README.md)
- [Runtime resource and session behavior](docs/runtime-reliability.md)
- [Improvement plan 01 — Security](docs/improvement-plans/01-security.md)
- [Spec 075 — Security and backend correctness hardening](specs/075-security-backend-hardening/spec.md)
