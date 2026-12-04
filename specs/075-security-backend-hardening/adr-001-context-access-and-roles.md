# ADR-001: Context/MCP access policy and deferred roles

Spec: [075](spec.md) | Status: Accepted (context access); Rejected (roles) | Date: 2026-12-03

## Context

`/api/mcp`, `/api/mcp/events` and `/api/context/devices` were registered as public routes, so any
client that could reach port 4110 could read household device state and drive MCP tools. Local
assistants and automation services on the household network call these routes without credentials
and must keep working.

## Decision: network-aware access (implemented)

`auth.ContextAccess(policy)` wraps the three routes. The maintainer chose "LAN free, token outside":

- A valid, unrevoked session cookie or bearer token always passes and attaches its identity.
- `MCP_ACCESS=local` (default): loopback, private-network and `MCP_ALLOWED_CIDRS` clients pass
  without a token; other clients get 401 with `WWW-Authenticate: Bearer realm="nodeherder"`.
- `MCP_ACCESS=token`: a token is always required. `MCP_ACCESS=public`: previous behaviour.
- The client address uses the same trusted-proxy rules as local sign-in (`TRUSTED_PROXY_CIDRS`,
  ADR-024), so forged forwarding headers from untrusted peers never make a caller local.
- An invalid token from a local client is ignored rather than rejected, so stale LAN clients keep
  working; an invalid address list fails closed and is reported at startup.

Consequences: no change for LAN clients; remote clients need a service token from
`POST /api/auth/token`. Rollback is `MCP_ACCESS=public`. Docker Desktop peers can appear local.

## Not adopted: roles and scopes (SEC-03)

The maintainer decided roles are not needed (2026-12-03): every signed-in user and service token keeps
full access. Findings recorded in case this is revisited:

1. HTTP routes could be gated centrally on the protected router path.
2. WebSocket identity is reachable at dispatch (`melody.Session.Request` carries the authenticated
   upgrade request), but every event-hub response is a broadcast (`execute` → `Broadcast`). A refused
   event can therefore only be dropped silently or reported to every client; neither is acceptable,
   and a per-session reply needs a protocol change (correlation, PERF-01).
3. Which events a non-admin household member may send (device control versus settings, automations,
   bridge pairing) is a product decision that has not been made.

Enforcing roles on HTTP alone while WebSocket events can still mutate would be false security. If
roles are ever wanted, a new spec could start from: claims gain optional `role`/`scopes`;
`ADMIN_USER_IDS` unset keeps everyone admin; HTTP gating in the protected `POST/PUT/DELETE` registrar
path; WS gating in one place before `handleHubEvents` using an explicit allowlist, with per-session
operation errors once correlated replies exist.
