# Draft contracts: vision events, sidecar boundary, and public surfaces

Status: Draft contract sketches for review — not implemented wire contracts.
Spec: [spec.md](../spec.md) | Plan: [plan.md](../plan.md) | ADRs: [001](../adr-001-vision-runtime-boundary.md), [003](../adr-003-vision-storage-retention-secrets.md), [004](../adr-004-direct-ai-provider-abstraction.md)

Exact field names, status codes, schemas, and OpenAPI/WS catalogue entries must
be finalized and tested in the implementation spec/tasks. These sketches bound
the shape and compatibility rules so backend, sidecar, and frontend do not
diverge.

## 1. Canonical vision event envelope (internal + persisted)

Required concepts (JSON field names provisional):

| Field | Meaning / validation |
| --- | --- |
| `schemaVersion` | Positive integer; unsupported versions rejected |
| `id` | Unique event ID (server-assigned if source omits; globally unique) |
| `type` | Bounded enum from the allowlist below |
| `occurredAt` | Source/event time, RFC3339 UTC; bounded skew check on ingest |
| `ingestedAt` | Backend receipt time, RFC3339 UTC |
| `cameraId` | Must reference configured camera; unknown rejected |
| `zoneId` | Optional; must belong to camera when present |
| `trackId` | Optional ephemeral per-camera track reference; bounded string |
| `person` | Optional `{id, kind: known\|unknown, confidence}`; no biometrics/template |
| `confidence` | Omitted or finite 0..1; out-of-range rejected/clamped per spec |
| `source` | `{kind: cv\|camera\|external\|llm, model?, version?}`; bounded |
| `correlationId` | Optional bounded grouping/session reference |
| `idempotencyKey` | Bounded key for dedupe; scoped by camera/type/window |
| `payload` | Type-specific bounded JSON object; no arbitrary binaries/blob fields |
| `media` | Optional array of `{kind: snapshot\|clip, ref, ttlSeconds}` references, never inline data |

Payload size, string lengths, list lengths, timestamps and numeric ranges are
bounded at the ingest boundary; unknown fields are rejected or ignored only
under an explicit compatibility rule.

### Event type allowlist (starting set; final list in implementation spec)

- `camera.status.changed` — cameraId, status, bounded reason, lastFrameAt.
- `person.detected` — cameraId, trackId, confidence, optional bounded bbox/zone.
- `person.recognised` — person reference, confidence, model/threshold version.
- `person.unknown` — cameraId, trackId, confidence; never auto-enrolls.
- `person.entered` / `person.left` — zoneId, trackId, direction, dwellMs,
  confidence.
- `activity.detected` — bounded activity enum (standing/sitting/walking/lying),
  confidence, zoneId, duration; debounced temporal state.
- `posture.changed` — posture, confidence, zoneId.
- `inactivity.prolonged` — durationSeconds, zoneId, optional person reference.
- `exercise.started` / `exercise.set.completed` /
  `exercise.rep.completed` / `exercise.session.completed` — session/set/rep
  references, bounded exercise type, summary measurements/confidence.
- `ai.interpretation.completed` — target event/session reference, provider/model/
  prompt version, validated status/result reference, usage summary (no key).

## 2. Sidecar → backend internal boundary (sketch)

- Transport: authenticated internal HTTP (bounded endpoints) or local Unix
  socket; sidecar is not reachable from browser/public hosts; no published port.
- Authentication: dedicated service credential or mutually authenticated local
  channel; never reuse browser session cookies; credentials in env/keyring.
- Proposed operations:
  - Heartbeat/health registration: worker version, camera statuses, queue/
    drop/model counters (sanitized categories only).
  - Event submit: idempotent canonical event(s) or batch with bounded size;
    backend validates camera/zone/schema and returns accepted/duplicate/rejected
    categories.
  - Media upload/reference: bounded image/short clip upload (if backend stores
    media) or signed local fetch contract; backend enforces size/type/TTL/quota
    and returns opaque media ref. No raw video stream through JSON endpoints.
  - Control (disable/config reload/start/stop session) from backend to sidecar:
    authenticated, idempotent, bounded; backend remains source of configuration
    truth. Sidecar never writes NodeHerder settings/devices directly.
- Errors are bounded categories (e.g. `invalid_event`, `unknown_camera`,
  `unsupported_media`, `storage_unavailable`, `rate_limited`) without echoing
  credentials or raw provider/image data.

## 3. Public HTTP routes (proposed; protected by existing auth)

All routes additive `/api/vision/...`; browser mutations require the explicit
CSRF/Origin pattern; sensitive lists are rate-limited and no-store. Names are
provisional until implementation spec/OpenAPI update.

- `GET /api/vision/cameras`, `POST /api/vision/cameras`,
  `PUT /api/vision/cameras/:id`, `DELETE /api/vision/cameras/:id`
  — metadata/config/status; credentials accepted write-only, never returned.
- `POST /api/vision/cameras/:id/test` — bounded connection/capability check.
- `POST /api/vision/cameras/:id/stream-session` — authorize a short-lived
  live/snapshot session; actual media path through a dedicated proxy/stream
  route (documented separately), not `POST /api/vision/events`.
- `GET /api/vision/events` — paginated/filtered by time/camera/type/person/
  session; bounded limit, UTC/display timezone rules, no media bytes inline.
- `GET /api/vision/events/:id` — bounded event detail/AI interpretation refs.
- `POST /api/vision/exercises/sessions` / end/cancel endpoints; `GET` session
  summaries/measurements; deletion with confirmation.
- `GET/PUT /api/vision/ai/providers` — provider/task/model/budget settings;
  key input write-only, responses report configured/not configured only;
  `POST /api/vision/ai/providers/test` performs bounded test.
- `POST /api/vision/events/:id/interpret` or session interpret endpoint —
  explicit async job when enabled/budgeted; `GET` job status/results.
- Retention/privacy/purge actions are protected, confirmed, and report scope.

## 4. WebSocket additions (existing envelope/correlation rules)

Additive events broadcast only when state changes; large/personal payloads are
not dumped on every frame. Exact names provisional:

- `cameraStatus` — bounded camera/worker status snapshot/update.
- `visionEvent` — one validated canonical event or bounded timeline delta.
- `visionSession` — exercise session summary/state/measurement update.
- `aiInterpretation` — async interpretation job status/result reference.
- Requests (e.g. load timelines/session) follow the existing `id`/`replyTo`
  correlation/limits and per-socket reply rules. AI output remains validated
  plain text/structured data, never executable UI content.

## 5. Compatibility and evolution

- New routes/events/fields/settings/storage are additive; MINOR version bump
  for the user-visible capability when implementation ships.
- Unsupported internal `schemaVersion` or unknown event type is rejected/
  bounded rather than guessed. Sidecar/backend version compatibility is
  checked at startup/health.
- Removing/renaming a route/event/field or changing persistence format in an
  incompatible way requires MAJOR policy and a coordinated migration.
- Vision disabled/missing sidecar must not affect readiness or existing
  device/MQTT/automation contracts.
