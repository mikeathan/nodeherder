# Spec: HTTPS out of the box (TLS profile)

ID: 108 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 | Components: both

## Problem, scope, exclusions

The Compose deployment serves the UI and every `/api`, `/ws` and MCP request over
cleartext HTTP on port 80. Session cookies, local sign-in and device commands share the
LAN with no transport protection, and there is no supported TLS path even though the
backend already supports `AUTH_COOKIE_SECURE=true` and cookie/redirect configuration
(spec 075). Operators must add their own reverse proxy, which is undocumented and easy
to misconfigure.

Evidence:

- `compose.yml` publishes `frontend` on `80:80`; `frontend/config/nginx.conf` listens on
  port 80 only. No TLS service or profile exists.
- `backend/internal/auth/tokens.go` sets `Secure` from `r.TLS` or
  `AUTH_COOKIE_SECURE=true`; `docs/setup.md` documents the override but no deployment
  uses it.
- `frontend/.env.production` embeds `http://nodeherder.local/api` and
  `ws://nodeherder.local/ws`, so an HTTPS deployment would need a rebuild with edited
  URLs and would be blocked as mixed content otherwise.
- `docs/improvement-plans/09-features.md` FEAT-09 and
  `docs/improvement-plans/01-security.md` SEC-08 describe the remaining gap; specs
  083/084 deliberately excluded it.

In scope:

- An optional Compose TLS overlay with a pinned Caddy edge, selected by
  `scripts/manage-stack.sh --tls`.
- Internal CA by default for LAN hostnames; optional public ACME (HTTP-01/TLS-ALPN) with
  HSTS. DNS-01 is excluded because stock Caddy has no provider modules.
- Hostname, mode and email configuration, certificate persistence under `DATA_ROOT`, and
  a supported way to export the internal root certificate for device trust.
- HTTPS origins for `FRONTEND_BASE_URL`, `FRONTEND_ALLOWED_ORIGINS` and
  `OAUTH_CALLBACK_URL`, and entirely Secure session cookies.
- Same-origin frontend defaults so one built image works over HTTP and HTTPS at any
  hostname; explicit `VITE_*` values still win.
- API/WebSocket/MCP routing through Caddy that preserves the real client address, plus
  static-file delivery through the existing nginx.
- Documentation, tests and a version bump.

Exclusions:

- Narrowing or encrypting the MQTT broker and Zigbee2MQTT UI ports (SEC-07).
- Native systemd/nginx TLS automation; native operators keep their own terminator (the
  Compose profile is the supported path).
- Client certificates/mTLS, HSTS preload, DNS-01, and a custom Caddy build with DNS
  provider plugins.
- Authentication or role changes; changing the backend's proxy-trust algorithm.
- Automatic port-firewall changes on the host.

## Scenarios and acceptance

### US-01 — Enable trusted LAN HTTPS (priority P1)

Independent verification: Compose configuration tests, Caddy config validation, and a
documented local TLS smoke against the Compose stack.

- AC-01: Given a free hostname and ports 80/443, when the operator starts the stack with
  `--tls`, then `https://<hostname>/` serves the application, `http://<hostname>/`
  redirects to HTTPS, and the frontend is no longer published on `0.0.0.0:80`.
- AC-02: Given internal-CA mode and a device that has not trusted the CA, when it opens
  the site, then the certificate warning is expected; after installing the root
  certificate exported by the manager, the same site loads without a certificate warning.
- AC-03: Given TLS is active, when a user signs in, then the session cookie has `Secure`,
  the browser connects to `/ws` with `wss`, and the login redirect/CORS origins use the
  HTTPS hostname.
- AC-04: Given the stack restarts or is rebuilt, when Caddy starts again, then it reuses
  the persisted CA and certificate; devices do not need to trust a new CA.
- AC-05: Given a client forges `X-Forwarded-For` while connecting through Caddy, when it
  requests a local-only or rate-limited endpoint, then the backend resolves the real
  socket client and does not treat a non-local client as local.
- AC-06: Given an MCP event-stream subscriber over HTTPS, when events are produced, then
  they arrive incrementally without proxy buffering or a premature timeout.
- AC-07: Given `TLS_MODE=acme`, a public hostname, `TLS_EMAIL` and reachable ports 80/443,
  when the stack starts, then Caddy obtains a publicly trusted certificate and sends HSTS
  on HTTPS responses.
- AC-08: Given an unknown `TLS_MODE`, an uppercase or malformed hostname, an IP literal
  in ACME mode, or ACME without a valid `TLS_EMAIL`, when the operator starts the stack,
  then it fails with a bounded error before serving traffic.
- AC-09: Given `--tls` is omitted, when the stack starts, then behaviour is unchanged:
  nginx publishes port 80, no Caddy container runs, and no Secure-cookie override is
  applied.
- AC-10: Given HTTPS is active, when the browser requests an API, a WebSocket or a static
  asset, then the existing `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: same-origin` headers are still present.
- AC-11: Given internal-CA mode, when the operator runs the manager's certificate export,
  then a PEM root certificate is written to the requested file and no CA private key or
  certificate is committed to the repository.
- AC-12: Given the operator returns to HTTP, when the stack restarts without `--tls`,
  then the site is served on port 80 again with non-Secure cookies and Caddy's persisted
  data remains available for a later re-enable.

### US-02 — Safe defaults and operability (priority P2)

Independent verification: unit/static tests and runbook review.

- AC-13: Given the TLS overlay, when Compose renders it, then it contains exactly the
  pinned Caddy image, a bounded log configuration, the edge network, the `caddy` data
  mounts under `DATA_ROOT`, and only ports 80/443 are newly published.
- AC-14: Given ACME mode is active, when an HTTPS response is returned, then HSTS is
  present; given internal-CA mode, then HSTS is absent.
- AC-15: Given `TLS_MODE`/`TLS_EMAIL`/hostname are invalid, when the Caddy container
  starts, then the failure is reported in its logs and the process exits non-zero rather
  than falling back to cleartext.

## Requirements and success

- FR-01: MUST provide an opt-in TLS overlay and a `--tls` manager flag; internal CA is
  the default; acceptance: AC-01, AC-09, AC-13.
- FR-02: MUST override the backend's frontend base URL, allowed origins and OAuth
  callback with the HTTPS hostname and set `AUTH_COOKIE_SECURE=true`; acceptance: AC-03,
  AC-12.
- FR-03: MUST make production frontend URLs same-origin by default and derive the
  WebSocket URL (`ws`/`wss`) at runtime, while explicit `VITE_*` values still take
  precedence; acceptance: AC-03, AC-09.
- FR-04: MUST route `/api/*` and `/ws` directly to the backend and other paths to the
  existing nginx, so real client addresses and existing cache/security behaviour are
  preserved; acceptance: AC-05, AC-06, AC-10.
- FR-05: MUST add HSTS only in ACME mode; acceptance: AC-07, AC-14.
- FR-06: MUST normalise and validate the hostname (lowercase DNS labels, no trailing
  dot, no IP literal for ACME) and validate mode/email before serving; acceptance:
  AC-08, AC-15.
- FR-07: MUST persist CA/certificate material under `DATA_ROOT` and document recovery
  when it is lost; acceptance: AC-04, AC-13.
- FR-08: MUST provide a manager command that exports the internal root certificate
  without exposing the CA key; acceptance: AC-02, AC-11.
- FR-09: MUST keep the no-TLS path unchanged and allow deleting/restarting the TLS
  overlay without changing backend data; acceptance: AC-09, AC-12.
- FR-10: MUST document hostname/DNS, internal-CA trust on desktop and mobile, ACME
  prerequisites and limitations, OAuth/CORS consequences, rollback and certificate
  persistence; acceptance: AC-02, AC-07, AC-12.
- NFR-01: TLS MUST negotiate TLS 1.2 or newer (Caddy default 1.2+) and support HTTP/2;
  certificate renewal MUST be automatic in ACME mode.
- NFR-02: No private key, CA key, session token or household value may be committed,
  logged, or baked into the frontend bundle; Caddy logs use the Compose bounded logging
  options.
- NFR-03: The frontend image MUST remain hostname- and scheme-independent; switching
  between HTTP and HTTPS MUST NOT require rebuilding the image.
- SC-01: On a clean local Compose smoke, `https://<hostname>` returns the app with a
  certificate for that hostname, HTTP redirects, a local sign-in sets a Secure cookie,
  and the WebSocket reaches `open`; results recorded in `plan.md`.

## Entities and external interfaces

- Root `.env`: `NODEHERDER_HOSTNAME` (default `nodeherder.local`), `TLS_MODE`
  (`internal` default, `acme`), `TLS_EMAIL` (required for ACME).
- `scripts/manage-stack.sh`: new `--tls` flag for lifecycle actions and a `tls-ca`
  action that prints the internal root certificate.
- Compose: new `docker-compose.tls.yml` overlay adding `caddy` (ports 80/443, edge
  network, `DATA_ROOT/caddy`) and overriding backend HTTPS URL/cookie variables; the
  overlay also replaces the frontend publish with a loopback debug port.
- Backend environment: existing `FRONTEND_BASE_URL`, `FRONTEND_ALLOWED_ORIGINS`,
  `OAUTH_CALLBACK_URL`, `AUTH_COOKIE_SECURE`; no new backend API or WS contract.
- Frontend: `VITE_API_BASE_URL`/`VITE_WS_BASE_URL` remain the build-time interface;
  production defaults become `/api` and runtime-derived `wss://.../ws`.
- Caddy certificates: internal root at
  `/data/caddy/pki/authorities/local/root.crt` inside the container, persisted to
  `${DATA_ROOT}/caddy/data`.
- Compatibility: additive optional deployment. Existing HTTP installs and explicit
  `VITE_*` builds are unaffected. MINOR version bump.

## Questions and assumptions

- Q1: Which terminator? Resolution: Caddy, because it provides internal CA and ACME
  without hand-managed certificates; the existing nginx remains the static server.
  Rationale and alternatives in `adr-001-tls-edge.md`.
- Q2: Internal CA or ACME by default? Resolution: internal CA default (works offline on
  a LAN); ACME is opt-in for public hostnames.
- Q3: DNS-01 challenge? Resolution: excluded from v1; stock Caddy cannot use provider
  DNS plugins. ACME mode uses HTTP-01/TLS-ALPN and requires public DNS plus ports 80/443.
- Q4: How to preserve real client identity? Resolution: Caddy proxies `/api/*` and `/ws`
  straight to the backend and sets forwarding headers; nginx only serves static files,
  so it cannot overwrite the forwarded client address. Assumption validated by the
  topology test and the local smoke.
- Q5: How to avoid rebuilds for HTTPS? Resolution: same-origin defaults plus runtime
  `ws`/`wss` selection. Assumption: all production API calls already go through
  `apiUrl`/`getEnv`; verified in `frontend/src/contracts/api.ts` and the automation
  trigger service.
- Q6: Is the `nodeherder.local` default acceptable? Resolution: yes for the internal-CA
  default; operators with a different DNS name set `NODEHERDER_HOSTNAME`. ACME requires
  a public FQDN and explicit `TLS_EMAIL`.
