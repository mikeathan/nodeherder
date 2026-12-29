# HTTP and WebSocket API

Reference for the NodeHerder backend contracts. The OpenAPI file is hand-written and
versioned with the code; the Go handlers remain authoritative when they disagree.

| Document | Covers |
| --- | --- |
| [openapi.yaml](openapi.yaml) | HTTP routes, auth, request/response shapes and error codes |
| [websocket-events.md](websocket-events.md) | `/ws` request/response event catalogue and correlation |
| [Integrations](../integrations.md) | MCP, metrics examples, assistant contract |
| [Setup](../setup.md) | Base URLs, deployment and authentication configuration |
| [Security policy](../../SECURITY.md) | Exposure model and reporting |

## Base URLs

| Deployment | HTTP base | WebSocket |
| --- | --- | --- |
| Native backend | `http://localhost:4110` | `ws://localhost:4110/ws` |
| Compose through nginx | `http://<host>` | `ws://<host>/ws` |
| HTTPS reverse proxy | `https://<host>` | `wss://<host>/ws` |

The Compose backend port is not published. Use the nginx entry point, or
`docker compose --profile core exec backend ...` for container-local probes. The frontend
build embeds `VITE_API_BASE_URL` (including `/api`) and `VITE_WS_BASE_URL` (including
`/ws`) at build time.

## Authentication

Protected routes accept either:

- the `session` cookie set by the sign-in flow (24-hour JWT); or
- `Authorization: Bearer <token>` from `POST /api/auth/token` for a configured service
  client.

Public routes are marked `security: []` in the OpenAPI file. They are still rate-limited
or otherwise constrained:

| Route group | Policy |
| --- | --- |
| `/api/auth/mode`, `/login`, `/logout`, `/callback`, `/offline/start`, `/token` | Public by design; token and PIN failures are rate-limited |
| `/healthz`, `/readyz` | Public booleans only; no household data |
| `/api/mcp*`, `/api/context/devices` | `MCP_ACCESS` (default `local`); token required outside loopback/RFC1918/ULA/IPv6 link-local |
| `/metrics` | Session cookie or bearer service token (same protected middleware; no separate scope) |
| Everything else | Session cookie or bearer token |

`MCP_ACCESS=local` admits any loopback, RFC1918/ULA or IPv6 link-local (`fe80::/10`)
client, not only the Compose edge subnet. IPv4 link-local (`169.254.0.0/16`) is not
admitted by this rule. `MCP_ACCESS=token` requires a token even on the LAN; `public`
restores open access. `MCP_ALLOWED_CIDRS` adds trusted ranges. Behind nginx, the client
address comes from `TRUSTED_PROXY_CIDRS`; forged `X-Forwarded-For` from untrusted peers is
ignored. `TRUSTED_PROXY_CIDRS` controls forwarded-header trust, not MCP admission.

Roles/scopes were descoped (spec 075 ADR-001): a service token and a signed-in user have
the same access today. Do not treat a service token as read-only.

## CSRF and cookies

Session-cookie mutations in the Home, ESPHome and Integrations handlers require:

```http
Origin: https://your-nodeherder-host
X-NodeHerder-Request: 1
```

Only the Home, ESPHome, Integrations, Zigbee mesh-map and Zigbee firmware action
handlers enforce the header; other cookie-authenticated mutations rely on the session
cookie's `SameSite=Lax` behaviour. Requests with a bearer token are
not browser-cookie requests and skip the check. The OpenAPI operations that enforce it
reference the `CsrfHeader` parameter.

Conditional updates to the Home layout and Integrations board/instances/definitions/setup
state require `If-Match` with the latest `ETag`; a missing header returns `428`. Use the
`ETag` returned by the matching `GET`. Creating a definition uses `If-None-Match: *`;
creating a setup uses `target_etag` in the body.

## Errors and limits

Most handlers return JSON errors as `{"error": "..."}`. Integrations/ESPHome use
`{"data": ..., "error": {"code", "message", ...}}`. Some handlers use plain text (backup,
history purge, log file) or a binary body; operations declare `text/plain` where known.
Check the handler if an error media type is not listed. Common statuses:

| Status | Meaning |
| --- | --- |
| `200` | Success |
| `201` | Created (ESPHome enrollment, integration setup) |
| `202` | Accepted; poll `Location`, and `Retry-After` where sent (refresh, operation checks) |
| `400` | Invalid body, query or media type |
| `401` | Missing/invalid session or token |
| `403` | CSRF/origin refusal, or a policy refusal |
| `409` | Busy (backup/compaction), stale `If-Match`/`target_etag`, destination review, or an already-configured endpoint |
| `410` | Setup or operation expired |
| `412` | A trigger was rejected |
| `413` | Request body exceeds the route limit (all ESPHome routes: 4 KiB; otherwise 1 MiB) |
| `415` | `Content-Type` is not JSON |
| `428` | Missing `If-Match`, or `target_etag` for a setup bound to an instance |
| `429` | Rate limit or busy operation; check `Retry-After` when present |
| `503` | Dependency unavailable or not ready |

Known limits: metrics queries 4/s per hub; history purge, position-history purge, automation
history clear, storage compaction and compact-all 1/10 s; Zigbee mesh-map refresh 1/5 s;
Zigbee firmware check 1/10 s per device with at most 4 in flight hub-wide and a 60 s response
timeout; firmware install/abort are one update hub-wide with 120 s start confirmation and 60 s
abort timeouts, and battery-powered devices require a reported battery level of at least 70%; manual triggers 1/s per automation;
device context 1/s per client; service-token and PIN failures 5/min per client. Limits are
process-local.

## Prometheus metrics

`GET /metrics` returns Prometheus text exposition (`text/plain; version=0.0.4`). It uses the
same protected auth as `/api/system/health`: send a session cookie or an `Authorization:
Bearer <token>` obtained from `POST /api/auth/token` (roles/scopes are descoped in spec 075,
so a service token has ordinary hub access). The payload contains bounded process, MQTT,
Zigbee2MQTT, storage/maintenance, lane, WebSocket, integration and notification counters; it
never contains device names, values, topics, URLs or raw error text. No household data is
exported. In Compose deployments nginx proxies `/metrics` to the backend; native deployment
nginx templates do the same.

## Versioning and compatibility

- Additive routes, fields and events are MINOR changes.
- Removing or renaming a route, required field, event or auth mode is MAJOR; it needs a
  compatibility window and a spec.
- MCP is a JSON-RPC surface; discover tools/resources with `tools/list` and
  `resources/list` rather than assuming a schema from this page.
- WebSocket requests without `id` keep the legacy broadcast reply. New clients should
  send an `id` and match `replyTo`.

## WebSocket

The browser connects to `/ws` with the session cookie. Every frame uses:

```json
{ "type": "loadMetrics", "payload": { "id": "<device-id>" }, "id": "<correlation-id>" }
{ "type": "metrics", "payload": { "deviceId": "<device-id>" }, "replyTo": "<correlation-id>" }
```

See the [event catalogue](websocket-events.md) for request/response types and payloads.

## Validating this reference

CI runs pinned Redocly lint in the deployment-tooling job and fails on OpenAPI/schema
errors (style warnings remain visible but non-blocking). Run the same check locally:

```bash
npx --yes @redocly/cli@2.92.0 lint docs/api/openapi.yaml
```

When you change a route, handler or WebSocket event, update this directory and the
[spec index](../../specs/README.md) if the change adds a spec. The integration and
assistant examples in [docs/integrations.md](../integrations.md) remain the narrative
guide.
