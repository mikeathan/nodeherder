# Plan: HTTPS out of the box (TLS profile)

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Affected paths and current behaviour:

- `compose.yml` publishes `frontend` on `80:80` and has `core`/`ui` profiles, fixed
  `edge`/`core` networks and bounded logging. The backend is `core`+`edge`, nginx is
  `edge` only, and the backend trusts the edge subnet by default.
- `frontend/config/nginx.conf` serves the SPA, proxies `/api/`, `/api/mcp/events` and
  `/ws`, and sets `nosniff`/`same-origin`. `frontend/Dockerfile` copies that config into
  the nginx image.
- `frontend/.env.production` embeds `http://nodeherder.local/api` and
  `ws://nodeherder.local/ws`; `frontend/src/contracts/api.ts` joins that base with
  endpoints, and `store/modules/ws/index.ts` opens `new WebSocket(getEnv(...))`.
- `backend/internal/auth/tokens.go` sets `Secure` from `r.TLS` or
  `AUTH_COOKIE_SECURE=true`; `utils/network.go` resolves the client by walking
  `X-Forwarded-For` from a trusted peer, ignoring untrusted hops.
- `scripts/manage-stack.sh` builds one Compose invocation from profiles, validates with
  `compose config`, and has opt-in real-Compose tests and fake-Docker unit tests.
- No TLS service, certificate persistence, HSTS or HTTPS docs exist.

Design (proposal):

1. **Optional overlay** `docker-compose.tls.yml`:
   - `caddy` service, pinned `caddy:2.10.2-alpine`, `profiles` omitted (present whenever
     the overlay is included), bounded `json-file` logging, `edge` network, ports
     `80:80` and `443:443`.
   - Bind mounts `${DATA_ROOT}/caddy/data:/data` and
     `${DATA_ROOT}/caddy/config:/config`; read-only `${ROOT}/deploy/caddy:/etc/caddy`.
   - Environment `NODEHERDER_HOSTNAME`, `TLS_MODE`, `TLS_EMAIL`; command runs
     `deploy/caddy/entrypoint.sh`, which validates mode/hostname/email and selects
     `Caddyfile.internal.caddy` or `Caddyfile.acme.caddy`.
   - `depends_on` backend and frontend.
   - Backend overrides:
     `FRONTEND_BASE_URL=https://${NODEHERDER_HOSTNAME}`,
     `FRONTEND_ALLOWED_ORIGINS=https://${NODEHERDER_HOSTNAME}`,
     `OAUTH_CALLBACK_URL=https://${NODEHERDER_HOSTNAME}/api/auth/callback`,
     `AUTH_COOKIE_SECURE=true`.
   - Frontend stays `edge` only. The overlay replaces its base `80:80` publish with
     `127.0.0.1:${FRONTEND_HTTP_PORT:-8080}:80` using Compose `!override`, so Caddy owns
     80/443 and the HTTP profile keeps its original dual-stack `80:80` publish.
2. **Caddy routing** in both Caddyfiles:
   - `/api/mcp/events` → `backend:4110` with `flush_interval -1`.
   - `/api/*` and `/ws` → `backend:4110` with `X-Real-IP`/`X-Forwarded-For` from
     `{remote_host}`; Caddy ignores caller-supplied forwarding headers by default.
   - Everything else → `frontend:80` (existing nginx static/cache/header behaviour).
   - Both add conditional (`?`) `X-Content-Type-Options: nosniff` and
     `Referrer-Policy: same-origin` headers (no duplicates) and `encode zstd gzip`.
     `Caddyfile.internal.caddy` uses `tls internal`; the ACME file uses `{$TLS_EMAIL}`
     and adds `Strict-Transport-Security "max-age=31536000"`. Automatic HTTPS redirects
     port 80.
3. **Frontend scheme independence**:
   - `frontend/.env.production`: `VITE_API_BASE_URL=/api`, `VITE_WS_BASE_URL=` (explicit
     overrides still win).
   - New pure helper `resolveWebSocketUrl(raw, location)` in
     `frontend/src/utils/env.utils.ts`; returns `raw` when set, otherwise
     `${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/ws`. The ws
     store passes `window.location`.
   - No change to `apiUrl`: a relative `/api` base already produces same-origin URLs.
4. **Manager**:
   - `--tls` accepted by lifecycle actions; requires `frontend` or `all` because Caddy is
     the UI edge. Adds `-f docker-compose.tls.yml`, adds `caddy` to runtime services and
     pull/up/stop/status/logs, excludes it from builds, and exports a validated
     `FRONTEND_HTTP_PORT` (default 8080).
   - `NODEHERDER_HOSTNAME` defaults to `nodeherder.local`; the manager lowercases and
     strips one trailing dot, validates DNS labels and exports the result before Compose
     renders origins. The entrypoint mirrors the validation for manual overlay users and
     rejects ACME without a valid `TLS_EMAIL`.
   - When a previous TLS stack left `nodeherder-caddy` running and `--tls` is omitted,
     lifecycle/status/logs actions warn instead of silently leaving it behind.
   - `tls-ca` action writes `/data/caddy/pki/authorities/local/root.crt` from the
     running Caddy container to `--to FILE` atomically, validates the PEM first line,
     and removes the temp file on error; `--dry-run` prints the command.
5. **Docs**: setup TLS section (internal trust steps for desktop/Android/iOS/Firefox,
   ACME prerequisites, DNS-01 exclusion, OAuth/CORS, persistence, rollback,
   troubleshooting), operations/upgrade notes, `.env.example` variables, and the
   improvement-plan/spec indexes.

Alternatives considered: nginx-managed certificates (manual renewal), Traefik (extra
operational model), external-proxy-only documentation (untested trust path), and routing
all traffic through nginx (loses the real client address). Rationale and costs are in
[adr-001-tls-edge.md](adr-001-tls-edge.md).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec defines outcomes, exclusions and resolved Q1–Q6 before code | PASS | pending |
| NH-02 | No device command, state or automation semantics change; TLS only transports existing requests | PASS (design) | pending |
| NH-03 | New entry points terminate TLS; existing auth unchanged; client identity preserved by direct Caddy→backend routing; no secrets or CA keys in repo/bundle/logs; Secure cookies | PASS (design) | pending |
| NH-04 | Optional overlay, manager flags and HTTPS origins documented; Caddy/proxy trust decision has ADR-001; no HTTP/WS/MQTT/MCP schema change | PASS (design) | pending |
| NH-05 | Compose/manager/static tests plus a local TLS smoke and explicit manual device-trust procedure; no household devices in tests | PASS (design) | pending |
| NH-06 | CA/certificates persist under `DATA_ROOT`; rollback is removing `--tls`; ACME renewal automatic; lost CA recovery documented | PASS (design) | pending |
| BE-01…05 | No backend domain/transport/storage/API change; existing cookie and proxy-trust code reused | N/A (no backend source change) | pending |
| FE-01…05 | URLs stay in existing helpers/contracts; no new state owner; runtime scheme derivation tested; no sensitive data added to storage/bundle | PASS (design) | pending |

## Contracts, data, rollout

- HTTP/WS/MCP contracts unchanged. `frontend/.env.production` changes the default API
  base from an absolute host to `/api`; `VITE_API_BASE_URL`/`VITE_WS_BASE_URL` remain the
  override interface. Existing images and explicit env builds are unaffected.
- Root `.env` gains optional `NODEHERDER_HOSTNAME`, `TLS_MODE`, `TLS_EMAIL` and the
  manager-owned `FRONTEND_HTTP_PORT` (default 8080).
- Persistent data: `${DATA_ROOT}/caddy/data` (CA/certificates) and
  `${DATA_ROOT}/caddy/config` (Caddy autosave). No database or metrics migration.
- Deployment order: pull/build app images as today, then start with `--tls`. TLS mode is
  additive; return to HTTP with `down all --tls` then `start all` (documented). Existing
  `backend/.env` HTTPS overrides must be removed when returning to direct HTTP.
- Recovery: losing Caddy data regenerates the CA and requires re-trust; ACME re-issues.
  Caddy data is not part of the backend backup archive; document a manual copy.
- Version: MINOR (`frontend/package.json` `3.6.0`) because this is a new user-visible
  deployment capability.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/FR-08/AC-01/02/11 | `docker-compose.tls.yml`, `deploy/caddy/*`, `scripts/manage-stack.sh` | Compose/manager tests: overlay renders, caddy service/ports/mounts, `--tls` up/build/stop/status/logs, `tls-ca` success/failure/dry-run; local smoke exports the real CA | PASS: compose/manager suites green; `tls-ca` wrote a valid PEM and removed partial files on failure |
| FR-02/AC-03/12 | `docker-compose.tls.yml` | Compose test asserts `FRONTEND_BASE_URL`, allowed origins, callback and `AUTH_COOKIE_SECURE`; base-model test has no Caddy/override | PASS: TLS overlay values rendered; local sign-in set a `Secure; HttpOnly` session cookie |
| FR-03/NFR-03/AC-03/09 | `frontend/.env.production`, `frontend/src/utils/env.utils.ts`, `frontend/src/store/modules/ws/index.ts`, `frontend/src/__tests__/utils/env.utils.test.ts`, `frontend/src/__tests__/store/modules/ws/index.test.ts` | Jest: explicit URL wins; `https`→`wss`; `http`→`ws`; store derives `wss`; production build contains same-origin `/api` | PASS: helper + ws-store suites and full Jest (183 suites/1267 tests) green; store test derives `wss` from `https` |
| FR-04/AC-05/06/10 | `deploy/caddy/Caddyfile.*.caddy`, `frontend/config/nginx.conf` | Static config test: `/api/mcp/events` flush, `/api/*`+`/ws` direct to backend, fallback nginx, headers parity, compression; local smoke opens WS and requests the SSE route; spoofed-header check | PASS: static test green; local WS `101`, headers present, SSE reached backend (503 MCP stopped, buffering unrun); reviewer echo check showed spoofed `X-Real-IP`/`X-Forwarded-For` replaced by the real peer |
| FR-05/AC-07/14 | `deploy/caddy/Caddyfile.acme.caddy`, `Caddyfile.internal.caddy` | Static test: HSTS only in ACME; local internal smoke checks no HSTS | PASS: static test green; internal HTTPS responses had no HSTS. Live ACME issuance unrun (no public DNS) |
| FR-06/AC-08/15 | `deploy/caddy/entrypoint.sh`, `scripts/manage-stack.sh` | `sh -n`; tests for malformed/uppercase/trailing-dot hostnames, bad labels, ACME IP/.local/missing/invalid email, port conflicts; container failure is non-zero | PASS: manager/entrypoint cases green; `caddy validate` accepted both configs; the manager preflights hostname/mode/ACME email/port before Docker and normalises names before Compose renders origins |
| FR-07/AC-04/13 | `docker-compose.tls.yml`, docs | Compose test asserts `DATA_ROOT/caddy` mounts; local restart smoke reuses the CA | PASS: mount test green; restart kept the same CA SHA-256 fingerprint |
| FR-09/AC-09/12 | `compose.yml`, `scripts/manage-stack.sh` | Existing Compose suite (no overlay) stays green; manager test without `--tls` has no overlay/caddy and port 80 unchanged | PASS: base-model assertions unchanged; rollback documented as `down --tls` then `start` |
| FR-10/AC-02/07/12 | `docs/setup.md`, `docs/operations.md`, `docs/upgrade.md`, `.env.example`, `docs/service/README.md` | Review links/commands; documented rollback and trust steps | PASS (review): setup/operations/upgrade/native notes and env example updated |
| NFR-01 | `deploy/caddy/Caddyfile.*` | Caddy defaults TLS 1.2+ and automatic renewal; ACME smoke or documented unrun reason | PASS (design): Caddy defaults TLS 1.2+ and renews ACME certificates; live ACME unrun |
| NFR-02 | overlay, manager, `.gitignore` | No secrets; bounded Caddy logging; diff review confirms no key material | PASS: overlay uses bounded logging; no keys/certs committed; CA export ignores repo path |
| SC-01 | full stack | Local Compose smoke with built app images and an isolated project/ports: HTTPS app, HTTP redirect, Secure cookie, WS open | PASS (re-run after review fixes): HTTPS `200 text/html` over HTTP/2, HTTP `308`, local mode `200`, `Secure; HttpOnly` cookie, WS `101`, gzip on a large API response, no duplicate security headers, frontend loopback-only |

Commands run (2026-12-10):

- `node --test scripts/manage-stack.test.cjs` — 91 pass.
- `NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs` — 24 pass.
- `bash -n scripts/manage-stack.sh`, `sh -n deploy/caddy/entrypoint.sh` — pass.
- `caddy validate` for both Caddyfiles — valid.
- Frontend (Node 24 container): Jest 183 suites/1267 tests, lint 0 errors (115 existing
  warnings), build, `type-check:e2e` — pass.
- Local TLS smoke: built images, isolated Compose project with a dummy broker and empty
  app data, Caddy internal CA for `localhost`. HTTPS app `200` (HTTP/2), HTTP `308`
  redirect, API `200 {"mode":"local"}`, `Secure; HttpOnly` session cookie, WS `101`,
  gzip on a large API response, no duplicate security headers, loopback-only frontend
  port, and `tls-ca` export. No household devices or data used.

## Debt, risks, exceptions

- ACME DNS-01 is excluded; operators with DNS-only certificates need an external proxy.
  Recorded as a limitation, not a pending exception. Live ACME issuance was not run
  because there is no public DNS/host in this environment.
- Internal CA trust is manual per device; iOS requires installing and explicitly trusting
  the profile. Firefox may use its own trust store. Docs must be precise.
- Caddy data is outside the backend backup archive; losing it forces re-trust. Document
  the copy and recovery; a future backup integration could include it.
- Ports 80/443 must be free; Caddy cannot start if another proxy owns them. The manager
  reports the Compose failure.
- Manual Compose users need Compose 2.24+ for the overlay's `!override` port merge; the
  overlay binds the frontend to loopback itself and defaults to port 8080.
- No backend change is expected. If a real-client-address defect appears in the smoke, a
  focused backend/nginx real-IP fix becomes a new task rather than widening this spec.
- No exceptions requested; no maintainer approval claimed. Full browser suites and a
  physical tablet trust check remain maintainer/manual evidence.

## Completion

Implemented locally on 2026-12-10; MINOR version 3.6.0. Manager (91) and Compose (24)
tests, shellcheck, Caddy validation, frontend Jest/lint/build/type-check and a local
internal-CA TLS smoke pass. Post-review corrections: hostname normalisation/validation,
overlay-owned loopback frontend port (IPv6 HTTP unchanged), atomic `tls-ca` output with
PEM validation, numeric port guards, leftover-Caddy warning, Caddy compression and
deduplicated conditional headers, and corrected troubleshooting/proxy documentation.
Unrun: live ACME issuance (no public DNS), physical tablet trust, SSE streaming with
MCP running, the full desktop/mobile browser suites and CI lanes. Backend source is
unchanged; full `go test ./...` is blocked by the pre-existing unreadable
`backend/data/device-providers` directory. Maintainer review remains.
