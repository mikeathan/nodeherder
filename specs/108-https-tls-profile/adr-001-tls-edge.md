# ADR-001: Caddy as the optional TLS edge

Status: proposed | Date: 2026-12-10
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering, maintainer review pending | Rules: NH-03, NH-04, NH-06

## Context and options

The Compose deployment is HTTP-only. The backend already supports Secure cookies and
explicit HTTPS origins, but an operator must supply a reverse proxy, certificates and
proxy headers. The TLS edge must work on a LAN with no public DNS (internal CA), support
public ACME for operators who expose the host, preserve the real client address for local
sign-in and rate limiting, and keep the existing nginx static/cache behaviour.

Options:

1. **Terminate TLS in the existing nginx image.** Requires mounting certificates,
   renewal hooks and a second server block; internal CA issuance/rotation is manual.
   Cheapest dependency-wise, highest operational burden.
2. **Add Caddy as an optional edge.** Caddy issues and renews certificates, including an
   internal CA, with a small declarative config and a pinned image. Static files can stay
   on nginx or move to Caddy.
3. **Traefik or cert-manager.** More moving parts or Kubernetes assumptions than a
   single-host Compose deployment needs.
4. **Document an external reverse proxy only.** No new dependency, but repeats the
   undocumented setup that caused this gap and cannot test the trusted-proxy path.

A second decision is proxy topology. Sending all traffic through nginx to the backend
would make nginx overwrite `X-Forwarded-For` with Caddy's address, so every client would
look like the edge container and local sign-in/rate limits would be wrong. Routing
`/api/*` and `/ws` directly from Caddy to the backend keeps Caddy as the immediate
trusted peer and preserves the real client address; nginx keeps serving the SPA.

## Decision and consequences

Use Caddy (`caddy:2.10.2-alpine`, pinned like other runtime images) as an opt-in TLS edge
behind `scripts/manage-stack.sh --tls`:

- Internal CA is the default (`TLS_MODE=internal`) for `NODEHERDER_HOSTNAME`, default
  `nodeherder.local`. The root certificate is exported with `manage-stack.sh tls-ca` and
  trusted manually on devices; it persists in `${DATA_ROOT}/caddy/data`.
- ACME mode (`TLS_MODE=acme` with `TLS_EMAIL`) uses standard HTTP-01/TLS-ALPN with a
  public FQDN and enables HSTS. DNS-01 is not supported because stock Caddy has no DNS
  provider modules; a custom build would add supply-chain and upgrade cost.
- Caddy routes `/api/*` and `/ws` to `backend:4110` and everything else to
  `frontend:80`. It adds the nginx security headers to proxied responses, disables
  buffering for `/api/mcp/events`, and binds ports 80/443. In TLS mode the frontend is
  bound to loopback for debugging instead of `0.0.0.0:80`.
- Backend HTTPS origins and Secure cookies are supplied by the overlay; the frontend
  build becomes scheme/host independent (same-origin API, runtime `ws`/`wss`).

Costs and limits: one more container and image to patch; manual CA trust on each device;
ACME requires public DNS and inbound 80/443; losing `${DATA_ROOT}/caddy/data` requires
re-trusting the internal CA; HTTP remains a redirect on port 80, not a separate disabled
listener. Rolling back is removing `--tls` and restarting; Caddy data can stay for a later
re-enable. Reconsider if native TLS is requested, DNS-01 becomes a requirement, or Caddy
stops being maintained; a different terminator can replace the overlay without changing
the backend contract.
