# Contract: Zigbee mesh network map

Spec: [spec.md](../spec.md) | Status: Draft | Updated: 2026-12-20

## MQTT bridge request/response

- Request topic: `<baseTopic>/bridge/request/networkmap`
- Request payload (bounded JSON): `{"type":"raw","routes":false,"transaction":"<uuid>"}`
- Response topic: `<baseTopic>/bridge/response/networkmap`
- Response is untrusted input. Expected successful shape:

```json
{
  "status": "ok",
  "transaction": "optional-correlation-id",
  "data": {
    "type": "raw",
    "value": {
      "nodes": [
        {
          "ieeeAddr": "0x00124b0000000000",
          "networkAddress": 0,
          "type": "Coordinator",
          "friendlyName": "Coordinator",
          "model": "CC1352P_2",
          "manufacturerName": "Texas Instruments"
        }
      ],
      "links": [
        {
          "source": { "ieeeAddr": "0x00124b0000000000" },
          "target": { "ieeeAddr": "0x00124b0000000001" },
          "linkquality": 142
        }
      ]
    }
  }
}
```

- Error envelope: `{"status":"error","error":"...","transaction":"..."}` maps to
  the bounded `zigbee2mqtt_rejected` category; raw `error` text is not returned to
  browsers or written to logs. Extra unknown Z2M fields are ignored.
- Limits: raw payload ≤ 2 MiB; ≤ 500 nodes; ≤ 5,000 links; identifiers must be
  `0x` plus 1–16 hex digits (normalized lowercase); network address 0–65535; LQI
  0–255; duplicate node IDs, empty nodes, malformed JSON and non-raw/missing-type
  values are rejected. Links whose endpoints are unknown, self-referential,
  malformed or have a missing/out-of-range LQI are omitted without failing the
  nodes. Text fields are trimmed, control-character stripped and bounded to 128 runes.

## HTTP API (authenticated)

### `GET /api/zigbee/network-map`

Returns the current in-memory state (no MQTT request is sent). `Cache-Control:
private, no-store`.

```json
{
  "status": "idle | requesting | ready | failed",
  "map": {
    "nodes": [
      {
        "id": "0x00124b0000000001",
        "networkAddress": 1234,
        "type": "coordinator | router | end_device | unknown",
        "friendlyName": "...",
        "model": "...",
        "manufacturer": "..."
      }
    ],
    "links": [
      { "source": "0x00124b0000000000", "target": "0x00124b0000000001", "lqi": 142 }
    ]
  },
  "requestedAt": "2026-12-20T12:00:00Z",
  "updatedAt": "2026-12-20T12:00:05Z",
  "error": "timeout | mqtt_unavailable | invalid_response | response_too_large | zigbee2mqtt_rejected"
}
```

`map` is omitted until a valid snapshot exists and always remains present after a
later failure. `requestedAt` is present only while requesting. `updatedAt` is the
last successful response time. Optional fields are omitted when absent.

### `POST /api/zigbee/network-map/refresh`

- No request body is required. Cookie-authenticated browser mutations require an
  allowed `Origin` and `X-NodeHerder-Request: 1` (403 `csrf_rejected` otherwise).
- Success: `202` with the new `requesting` state; identical body shape to GET.
- Bounded failure categories (`{"error":"<category>"}`):
  - `403 csrf_rejected`
  - `409 request_in_progress`
  - `429 too_many_requests` (1 request per 5 s)
  - `503 mqtt_unavailable`
  - `503 service_unavailable` when the feature is not wired

## WebSocket event

Additive `zigbeeNetworkMap` event with the same state object shape as `GET`.
Broadcast on entering requesting, success, failure and timeout to authenticated
sessions. Clients validate it at ingress; malformed frames leave prior state
unchanged. No map data is sent over MQTT or any public/unauthenticated route.
