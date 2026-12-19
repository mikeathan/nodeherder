# API, MCP, and assistant integrations

[Project overview](../README.md) · [Setup](setup.md) · [HTTP/WebSocket API reference](api/README.md)

## MCP

Enable MCP in Settings → MCP Server. It initializes from saved configuration and
defaults disabled; the current CLI has no `--mcp` or `--mcp-only` option.

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/api/mcp` | POST | JSON-RPC requests |
| `/api/mcp`, `/api/mcp/events` | GET | SSE notifications |

Access follows `MCP_ACCESS` (spec 075):

| `MCP_ACCESS` | Loopback / private (RFC1918/ULA) / IPv6 link-local caller | Other callers |
| --- | --- | --- |
| `local` (default) | No token needed | `Authorization: Bearer <access_token>` required (401 otherwise) |
| `token` | Bearer token required | Bearer token required |
| `public` | Open (previous behaviour) | Open (previous behaviour) |

`MCP_ALLOWED_CIDRS` (comma-separated CIDRs/addresses) adds ranges treated like the LAN, for
example a VPN. Behind Nginx the client address comes from `TRUSTED_PROXY_CIDRS`; forged
`X-Forwarded-For` headers from untrusted peers are ignored. An invalid list is reported at
startup and grants nothing. The same policy covers `/api/context/devices`. A token comes from
`POST /api/auth/token` (below); local services on the LAN need no change.

The examples below use a native backend on `localhost:4110`. In the Docker stack the backend
port is not published; use `http://<host>/api/...` (nginx proxies API, MCP and WebSocket
paths on port 80).

Discover the actual registered resources/tools:

```bash
curl -sS http://localhost:4110/api/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"resources/list"}'

curl -sS http://localhost:4110/api/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
```

The registered resource is `nodeherder://system-prompt`, which includes domain guidance
and device context. Read it before choosing exact metric names:

```bash
curl -sS http://localhost:4110/api/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"nodeherder://system-prompt"}}'
```

`query_device` resolves a device name and queries metrics:

```bash
curl -sS http://localhost:4110/api/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"query_device","arguments":{"target_name":"Test Presence Sensor","metrics":["presence"],"aggregation":"last"}}}'
```

Replace target/metrics with values from your hub. Ambiguous targets return candidates;
do not assume one was selected. Discover current schemas through `tools/list`.

`time_scope` calendar scopes (`today`, `yesterday`) use the saved hub timezone. An explicit
range can be passed instead with `from` and `to` (both required):

```bash
curl -sS http://localhost:4110/api/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"query_device","arguments":{"target_name":"Test Presence Sensor","metrics":["presence"],"from":"2026-07-01T09:00:00+01:00","to":"2026-07-01T11:00:00+01:00","aggregation":"last"}}}'
```

RFC3339 values keep their offset. Values without an offset, and date-only values, are read
in the hub timezone; a date-only `to` covers that whole hub day. Explicit `from`/`to` override
`time_scope`. Response `formatted_time` values remain UTC RFC3339.

For update notifications, keep an SSE connection open:

```bash
curl -N http://localhost:4110/api/mcp/events
# From outside the LAN (MCP_ACCESS=local) or with MCP_ACCESS=token:
curl -N http://<hub>:4110/api/mcp/events -H 'Authorization: Bearer <access_token>'
```

Resource changes publish `notifications/resources/updated` for the system-prompt URI.
The server accepts subscribe/unsubscribe requests; subscriptions are handled by the SSE
connection. The old `nodeherder://devices` examples do not match current registration.
MCP tests: `go test ./internal/mcp/...` from `backend/`.

### Integrations over MCP

When MCP is enabled, configured integrations are available read-only:

- `list_integrations` with optional `type` summarizes saved integrations.
- `query_integration` with `target_name` returns one integration's last validated data;
  exact ID/name wins, fuzzy matches return bounded candidates. Known contracts are
  projected into readable views: waste services with next bin days, weather alerts,
  fuel stations and prices, weather forecasts and air quality.
- `nodeherder://integrations` returns the same summary list as a JSON resource.

These tools never refresh a provider or change a setup. Responses deliberately omit saved
search inputs/postcode, credentials, run history and operation state. Report the
integration `updated_at`/resource revision when presenting saved data.

## Integration values in automations

Configured integrations that install the weather, air-quality, weather-alert or fuel-price
capability expose a bounded set of scalar **signals** to the automation editor (spec 131).
`GET /api/automations/integration-signals` is protected and returns instance descriptors plus
current projected values without credentials, setup inputs or provider I/O. The editor uses it
for integration triggers, integration conditions and notification placeholders
(`{{integration:<instanceId>:<signal>}}`). Only fresh projected data can trigger or satisfy a
condition; missing, stale, disabled or failed values fail closed, and notification placeholders
resolve at send time without partial substitution. Recipe/trigger contracts and run-history
`integration` origin are documented in the [API reference](api/README.md) and
[WebSocket catalogue](api/websocket-events.md).

## Authenticated metrics API

Configure service credentials using the [setup guide](setup.md#backend-environment).
Request a bearer token; placeholders below are not usable credentials:

```bash
curl -sS http://localhost:4110/api/auth/token \
  -H 'Content-Type: application/json' \
  -d '{"client_id":"llm-proxy","client_secret":"<your-service-secret>"}'
```

Use the returned `access_token` in a metrics request:

```bash
curl -sS http://localhost:4110/api/metrics/query \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <access_token>' \
  -d '{"deviceIds":["<device-id>"],"exposes":["temperature"],"time":{"lookback":"1h"},"aggregation":"last"}'
```

Replace the device/expose with your own. Queries also accept explicit time bounds,
filters, limits, and ordering; see the
[request model](../backend/internal/metrics/query/request.go).
Metrics must have been enabled/recorded for historical queries to contain samples.
Device context is also available at `GET /api/context/devices` (same `MCP_ACCESS` policy as MCP;
rate-limited per client).

## Assistant chat

Set the external assistant URL in Settings → Assistant. Browser messages go through
`POST /api/assistant/message`; the backend forwards JSON to that URL and stores
conversation history. The frontend sends `conversation_id`, `context_version`, and
`message`, and expects a response with `reply`.

The external service must implement this contract; a model provider's generic API
URL is not necessarily compatible. Conversation listing/history/deletion use protected
`/api/assistant/conversations` and `/api/assistant/history/:id` routes.

## Browser WebSocket request correlation

The browser hub socket (`/ws`) uses one envelope in both directions:

```json
{ "type": "loadMetrics", "payload": { "id": "<device-id>" }, "id": "<correlation-id>" }
{ "type": "metrics", "payload": { "deviceId": "<device-id>", "exposes": [] }, "replyTo": "<correlation-id>" }
```

`id` is optional on a request. When present, per-request results — metrics, read loads,
success/failure acknowledgements and `deviceConfigSaveResult` — are written only to the
requesting socket and echoed as `replyTo`. Shared state (`deviceUpdated`, `bridgeConfig`,
`observations`, and the mutation snapshots `automations`, `automationUpdated`,
`dashboardGroups`, `mcpStatus`) stays broadcast so every tab converges. A request without
`id` keeps the previous broadcast reply, so older clients and mixed-version deployments keep
working. Correlation ids are opaque, bounded to 128 printable characters, never authorise a
request, and are not echoed when invalid.

The browser releases its pending request on `replyTo`, or on the first frame of the expected
response type when an older hub omits it; an unanswered request raises one alert after 30 s
while the socket still reports connected (spec 076).
