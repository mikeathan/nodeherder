# Plan: Security hardening

Status: Implemented by [spec 075](../../specs/075-security-backend-hardening/spec.md); SEC-08 TLS profile by [spec 108](../../specs/108-https-tls-profile/spec.md); current-tree household-data cleanup by [spec 109](../../specs/109-household-data-cleanup/spec.md) (credential rotation and history purge remain maintainer actions); SEC-03 (roles) dropped by the maintainer | Updated: 2026-12-10
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Security (SEC)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Close the household-data exposures and credential weaknesses found in review without breaking
existing sign-in, MCP clients or the Compose deployment. Every exposure change follows
[NH-03](../../.specify/memory/constitution.md) and [BE-05](../../backend/CONSTITUTION.md).

## Current behaviour (verified)

- `/api/context/devices` and `/api/mcp` (+ SSE) are registered as public routes
  ([internal/hub.go:103,110](../../backend/internal/hub.go)). The MCP server exposes one read-only
  metrics tool plus a prompt resource ([internal/mcp/server/server.go:255-280](../../backend/internal/mcp/server/server.go)).
  Public access was a recorded deferral ([runtime-reliability.md](../runtime-reliability.md#deferred-authentication-migration)).
  Presence/occupancy history is part of the metrics it can return.
- The routes are reachable through nginx `location /api/` on :80 and directly on :4110, which
  Compose publishes on all interfaces ([compose.yml](../../compose.yml)).
- `docs/notes` contains a broker username/password and a LAN address; `docs/auth/jwt` (98 bytes)
  may hold a token or secret (*needs check*, not opened); `docs/*.json` are real device dumps.
- Local sign-in, when `OFFLINE_STRICT_LOCAL=true`, grants a full session to any loopback/RFC1918/ULA
  client ([utils/network.go:118](../../backend/utils/network.go)).
- No authorisation model: any valid JWT — including service tokens minted by `/api/auth/token`
  with username `Service` — can use every protected HTTP route and WS operation (device remove,
  permit join, MCP stop, log delete).
- Service secrets compared with `==` ([utils/enviroment.go:59](../../backend/utils/enviroment.go));
  `/api/auth/token` has no rate limit.
- JWT parsing does not pin the algorithm or issuer ([internal/auth/tokens.go:81](../../backend/internal/auth/tokens.go));
  secret length is not checked; the revocation list is in memory, so revoked tokens are valid again
  after a restart until they expire (24 h).
- Mosquitto (1883) and the Zigbee2MQTT UI (8089) are published on 0.0.0.0
  ([compose.yml](../../compose.yml)).
- nginx sends no security headers ([frontend/config/nginx.conf](../../frontend/config/nginx.conf)); there is no TLS option
  (headers resolved by spec 075; optional TLS profile by spec 108).
- The remote log hook broadcasts every log level to every WS client ([utils/logger.go:162](../../backend/utils/logger.go));
  CORS logs each blocked origin through that hook ([internal/api/middleware.go](../../backend/internal/api/middleware.go)).
- The Vite dev server listens on 0.0.0.0 with `allowedHosts: true` ([frontend/vite.config.js:31](../../frontend/vite.config.js)).

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| SEC-01 | Remove committed secrets and household dumps; rotate; purge history | H | S | — |
| SEC-02 | Protect public context/MCP routes (revisit the deferral) | H | S–M | — |
| SEC-03 | Roles and scoped service tokens | H | L | SEC-02 |
| SEC-04 | Local sign-in subnet allowlist and optional PIN | H | M | — |
| SEC-05 | Service-token endpoint hardening | M | S | — |
| SEC-06 | JWT validation and durable revocation | M | M | — |
| SEC-07 | Unpublish broker and Z2M UI ports; Z2M auth token | M | S | DEP-03 |
| SEC-08 | nginx security headers and optional TLS profile (implemented: spec 108) | M | M | DEP-03 |
| SEC-09 | Remote log hook level/role filter; hook-free CORS warnings | L | S | SEC-03 for role part |
| SEC-10 | Vite dev server host restriction | L | S | — |

## Design

**SEC-01** (lightweight path; no code). Rotate the broker password first (generate a new one with
the existing `setup-backend.sh` flow once BEC-07 fixes it, or `mosquitto_passwd` by hand) and update
`backend/.env` and the Z2M config. Check `docs/auth/jwt`; if it is a secret, rotate `JWT_SECRET_KEY`
(invalidates sessions). Delete `docs/notes`, `docs/auth/jwt`, and replace `docs/*.json` with
synthetic fixtures (or move needed ones under `frontend/tools/metrics`-style fixtures). Purge history
with `git filter-repo` only after maintainer agreement, because it rewrites `main` and every clone;
rotation is the real fix, the purge limits further spread. Add a secret scanner (CI-04). The
current-tree cleanup is covered by spec 109; the remaining rotation/purge steps are in the
[SEC-01 runbook](../security/sec-01-rotation-and-history-purge.md).

**SEC-02.** Two steps so the UI never breaks:
1. Put the public routes behind authentication with a compatibility window: accept a service
   token (`Authorization: Bearer`) on `/api/mcp*` and `/api/context/devices`; add
   `PUBLIC_CONTEXT_ROUTES=true|false` (default `true` for one MINOR release with a startup warning,
   then `false`). Alternative considered: nginx-only CIDR allowlist (`location ^~ /api/mcp`) — cheaper,
   but leaves :4110 open and does not protect native deployments; keep it as an interim mitigation.
2. After DEP-03 moves nginx to `proxy_pass http://backend:4110` on the Compose network, stop
   publishing 4110 (or bind it to 127.0.0.1 for native debugging). Do **not** bind to 127.0.0.1
   before that: nginx currently reaches the backend through `host.docker.internal`.

**SEC-03.** Add `role` (`admin` | `viewer`) and `scopes` claims. Users: an `ADMIN_USER_IDS`
allowlist (Google IDs) plus `local` → admin by default, configurable. Service clients:
`SERVICE_SCOPES_<id>=metrics:read,context:read`. Enforce in one middleware (`RequireScope`) for HTTP
and in `ws/eventhub.go` per event type (read events vs mutations). Existing tokens without claims
are treated as admin until expiry (24 h) for compatibility. Needs an ADR (NH-04 trust decision).

**SEC-04.** `LOCAL_SIGNIN_CIDRS` (default: empty → current behaviour with a startup warning that
lists the effective ranges); optional `LOCAL_SIGNIN_PIN` checked by `/api/auth/offline/start` (POST,
constant-time compare, rate-limited). Converts the offline start from GET to POST, which also removes
login-CSRF; keep GET for one release behind a deprecation log.

**SEC-05.** `subtle.ConstantTimeCompare` for secrets, per-IP token-bucket limiter (e.g. 5/min) on
`/api/auth/token`, uniform 401 timing, audit log line (client id, never the secret).

**SEC-06.** `jwt.WithValidMethods([]string{"HS256"})`, `jwt.WithIssuer(Issuer)`, `jwt.WithLeeway(30s)`;
refuse to start with a secret shorter than 32 bytes (documented as a required configuration change
→ MAJOR per AGENTS.md versioning unless shipped as a warning first). Durable revocation: persist
the blacklist in the settings bolt DB with expiry-based pruning, or add a `sessionEpoch` claim
compared with a persisted epoch (simpler; "sign out everywhere" bumps it). Prefer the epoch.

**SEC-07.** Remove `ports` for mqtt and zigbee2mqtt in `compose.yml`, or bind to
`127.0.0.1`; document an opt-in override file for LAN MQTT clients. Set `frontend.auth_token` in
the generated Z2M config.

**SEC-08.** Security headers (`X-Content-Type-Options: nosniff`,
`Referrer-Policy: same-origin`) are implemented in nginx (spec 075); CSP remains a
follow-up. The optional TLS profile is implemented by
[spec 108](../../specs/108-https-tls-profile/spec.md): a Caddy edge with an internal CA
default or ACME, Secure cookies, HSTS only for ACME, and a documented root-certificate
export. DNS-01 is excluded because stock Caddy lacks provider plugins.

**SEC-09.** Hook levels configurable (default warn+; superseded by [spec 138](../../specs/138-browser-log-stream-level/spec.md): browser log streaming follows the configured hub logger level and has no separate stream floor); deliver log frames only to admin sessions once SEC-03 lands; switch the CORS blocked-origin warning to `LogLocalWarnf` with rate limiting.

**SEC-10.** Default `host: 'localhost'`, opt-in `VITE_DEV_HOST` for LAN testing; remove
`allowedHosts: true`. Keep `e2e` mode working (Playwright uses localhost).

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Each SEC workstream gets a spec; SEC-01 uses the lightweight path | PASS (plan) | pending |
| NH-02 | No device-command semantics change; SEC-03 only gates who may send commands | PASS (design) | pending |
| NH-03 | Core of this plan: narrows public exposure, removes committed secrets, adds authorisation | PASS (design) | pending |
| NH-04 | SEC-02/03/06 change auth contracts → ADR + documented producers/consumers (MCP clients, browser, assistant service) | PASS (design) | pending |
| NH-05 | Traceability below; route/middleware tests, Compose config tests | PASS (design) | pending |
| NH-06 | Secret rotation and history purge have explicit recovery (re-clone, re-issue tokens) | PASS (design) | pending |
| BE-01 | Enforcement in middleware/eventhub adapters; policy in `internal/auth` | PASS (design) | pending |
| BE-03 | Rate limiters: bounded maps with eviction | PASS (design) | pending |
| BE-05 | Every changed route documents auth/errors in `docs/integrations.md` | PASS (design) | pending |
| FE-05 | No secrets in `VITE_*`; PIN entry only via auth helpers | PASS (design) | pending |

## Contracts, data, rollout

- MCP/context clients must send a bearer token once `PUBLIC_CONTEXT_ROUTES=false`. Ship the switch
  default-on with a deprecation warning (MINOR), flip the default later (MAJOR — removed public contract).
- SEC-06 secret-length enforcement is a required configuration change → MAJOR, or warning-only MINOR first.
- SEC-03 adds JWT claims; old tokens remain valid (admin) until expiry. Rollback: older binaries ignore
  unknown claims.
- SEC-01 history rewrite: coordinate with every clone; announce; GitHub caches may retain old objects.

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| SEC-01 | docs/ | `git grep` for the old credential returns nothing; scanner (CI-04) clean; broker rejects old password (manual, maintainer) | pending |
| SEC-02 | internal/hub.go, internal/api, internal/mcp/transport/http | `internal/api/routes_test.go`: 401 without token when switch off; MCP SDK integration test with token | pending |
| SEC-03 | internal/auth, internal/ws | `internal/auth/middleware_test.go` scope matrix; `internal/ws/eventhub_test.go` viewer cannot `deviceRemove` | pending |
| SEC-04 | internal/auth, utils/network.go | `utils/network_test.go` CIDR cases; offline start POST + PIN tests | pending |
| SEC-05/06 | internal/auth | constant-time path, limiter, alg-confusion token, wrong issuer, epoch bump tests | pending |
| SEC-07/08 | docker-compose*.yml, frontend/config/nginx.conf | `scripts/manage-stack.compose.test.cjs` port assertions; `nginx -t`; header check with curl in smoke job (CI-06) | pending |
| SEC-09/10 | utils/logger.go, vite.config.js | `utils/logger_test.go` level filter; manual dev-server LAN check | pending |

Commands per component constitution: `go test ./...`, `go vet ./...`, `go test -race ./internal/auth/... ./internal/ws/...`;
frontend `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run test:e2e -- --project=desktop` (auth.spec.ts).

## Debt, risks, exceptions

- Flipping public routes breaks unauthenticated MCP clients; mitigated by the switch and docs.
- History purge is disruptive; rotation alone is acceptable if the maintainer declines the purge.
- No exceptions requested.

## Completion

Per workstream: spec link, ADRs (SEC-02, SEC-03, SEC-06), updated `docs/setup.md`, `docs/integrations.md`,
`docs/runtime-reliability.md`, a new `SECURITY.md` (DOC-04), and recorded check results.
