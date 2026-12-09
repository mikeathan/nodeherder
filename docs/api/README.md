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
| `/api/mcp*`, `/api/context/devices` | `MCP_ACCESS` (default `local`); token required outside loopback/private LAN |
| Everything else | Session cookie or bearer token |

`MCP_ACCESS=token` requires a token even on the LAN; `public` restores open access.
`MCP_ALLOWED_CIDRS` adds trusted ranges. Behind nginx, the client address comes from
`TRUSTED_PROXY_CIDRS`; forged `X-Forwarded-For` from untrusted peers is ignored.

Roles/scopes were descoped (spec 075 ADR-001): a service token and a signed-in user have
the same access today. Do not treat a service token as read-only.

## CSRF and cookies

Session-cookie mutations in the Home, ESPHome and Integrations handlers require:

```http
Origin: https://your-nodeherder-host
X-NodeHerder-Request: 1
```

Requests with a bearer token are not browser-cookie requests and skip that check. The
OpenAPI operations that enforce it reference the `CsrfHeader` parameter. When in doubt,
send the header on any cookie-authenticated mutation.

## Errors and limits

Most handlers return JSON errors as `{"error": "..."}`. Some streaming or file handlers
use plain text or a binary body; the OpenAPI operation says which. Common statuses:

| Status | Meaning |
| --- | --- |
| `400` | Invalid body, query or media type |
| `401` | Missing/invalid session or token |
| `403` | CSRF/origin refusal, or a policy refusal |
| `409` | Busy (backup/compaction) or stale `If-Match` |
| `412` | A trigger was rejected |
| `415` | `Content-Type` is not JSON |
| `429` | Rate limit exceeded; check `Retry-After` |
| `503` | Dependency unavailable or not ready |

Known limits: metrics queries 4/s per hub; history purge and storage compaction 1/10 s;
manual triggers 1/s per automation; device context 1/s per client; service-token and PIN
failures 5/min per client. Limits are process-local.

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

The YAML is parsed in review; there is no CI linter yet. A local check:

```bash
npx --yes @redocly/cli lint docs/api/openapi.yaml
```

When you change a route, handler or WebSocket event, update this directory and the
[spec index](../../specs/README.md) if the change adds a spec. The integration and
assistant examples in [docs/integrations.md](../integrations.md) remain the narrative
guide.
