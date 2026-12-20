# Plan: AI vision integration — camera platform, event-gated CV, exercise analysis, selective AI

Spec: [spec.md](spec.md) | Research: [research.md](research.md) | Contracts: [vision-events.md](contracts/vision-events.md)
ADRs: [001 runtime boundary](adr-001-vision-runtime-boundary.md), [002 low-spec baseline](adr-002-low-spec-event-gated-baseline.md), [003 storage/secrets](adr-003-vision-storage-retention-secrets.md), [004 AI providers](adr-004-direct-ai-provider-abstraction.md), [005 privacy/automation](adr-005-privacy-biometrics-automation.md)
Status: Draft — planning and research gates only; no implementation authorized | Author: agent draft for maintainer review | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Observed facts and constraints

- NodeHerder currently has no camera, RTSP/ONVIF, frame/media, CV/pose,
  biometric/person, or direct AI-provider integration. The existing Assistant
  is only a URL-forwarding chat proxy (`backend/internal/api/routes.go`,
  `frontend/src/services/assistant.service.ts`).
- Backend is a static non-root distroless Go binary (`CGO_ENABLED=0`) with no
  shell, FFmpeg, Python, or native ML runtime (`backend/Dockerfile`). Native
  unit uses `MemoryDenyWriteExecute=true` (docs/service). Backend port `:4110`
  is internal in Compose; server read timeout is 15 s and body cap 1 MiB for
  ordinary routes (`internal/api/{server.go,middleware.go}`).
- Compose has no GPU device passthrough or CPU/memory limits (`compose.yml`).
  nginx/Caddy proxy configured `/api/`, `/metrics`, `/ws`, MCP SSE paths only
  (`frontend/config/nginx.conf`, `deploy/caddy/`).
- Target deployment observed for planning is low-spec: 4 x86-64 cores,
  ~7.6 GiB shared RAM, integrated Intel HD 530 only (no dependable compute
  GPU), ~69 GiB free disk. Treat as an assumption to confirm; design must also
  work when a future host has more CPU/GPU.
- Existing bbolt stores, encrypted AES-GCM integration/device-provider records
  and keyrings, bounded queues/worker lifecycle, system health/Prometheus,
  notification dispatcher, derived read-only spatial devices, and Vue shell/
  settings/contracts/charts are reusable patterns (see
  [research.md](research.md#1-repository-investigation-verified)).
- Integration HTTP client is deliberately public-HTTPS/443-only and cannot be
  reused for LAN cameras or self-hosted endpoints without a separate policy.
- No new code, dependency, camera purchase, or provider choice is made by this
  planning PR. Candidate tooling/models/cameras are research options only.

### Architecture overview

```mermaid
flowchart TD
    Cams["Wi-Fi IP cameras\nRTSP / optional ONVIF / snapshot"] -->|"substream or snapshot"| Worker["Optional vision worker/sidecar\nCPU-first, replaceable runtime\nstream supervision, sampling, motion gate, local CV/pose"]
    Sensors["Existing NodeHerder sensors\nZigbee presence/PIR etc."] --> Gate
    Cams -->|"camera-native ONVIF events"| Gate["Trigger/policy gate\nevent-gated: no continuous inference by default"]
    User["User starts live view or exercise session"] --> Gate
    Gate --> Worker
    Worker -->|"bounded canonical events + media refs\ninternal authenticated versioned contract"| Backend["Go backend vision domain\nvalidate / dedupe / correlate / persist / retention"]
    Backend --> DB["vision.db (bbolt)\n+ separate quota/TTL media store"]
    Backend --> Derived["Read-only derived vision device\n(debounced summary)"]
    Backend -->|"optional async job, budgeted, opt-in"| Providers["Direct AI provider adapters\nOpenAI / Gemini / Anthropic / compatible local"]
    Providers --> Backend
    Backend --> Existing["Existing WS / health / notifications / automations"]
    Worker -->|"authenticated live stream proxy\ngo2rtc/MediaMTX/etc. candidate"| UI["Vue UI\nCameras, live view, timeline, exercise, AI settings"]
    Backend --> UI
    Optional["Optional future adapters\nFrigate / remote inference worker"] -.-> Backend
```

```mermaid
sequenceDiagram
    participant C as Camera or sensor trigger
    participant W as Vision worker
    participant B as Go vision domain
    participant D as vision.db/media
    participant A as Direct AI provider (optional)
    participant U as UI/WS
    C->>W: motion/zone/ONVIF/sensor wake or session start
    W->>W: sample low-res snapshot/burst; local CV or pose
    W->>B: canonical event(s) + bounded media reference
    B->>B: auth, bounds, schema, camera/zone, dedupe, correlation
    B->>D: transactional event/index/session write
    B-->>U: cameraStatus / visionEvent / session updates
    opt Explicitly enabled and budget allows
        B->>A: structured summary + selected minimized keyframes
        A-->>B: untrusted JSON/text
        B->>B: schema/range validation, sanitize, provenance/usage record
        B->>D: AI interpretation result/status
        B-->>U: aiInterpretation
    end
```

### Responsibility split and planned boundaries

| Responsibility | Owner (planned) | Proposed paths (not implemented) |
| --- | --- | --- |
| Camera metadata/zones/config/retention/policy; validation/dedupe/correlation; derived projection; provider orchestration | Go backend | `backend/internal/vision/`, `internal/vision/store/`, `internal/vision/providers/`, `internal/vision/ingest/`; routes in `internal/api/vision.go`; composition in `internal/hub.go` |
| RTSP/ONVIF/snapshot supervision, decode/sampling/motion gate, local detection/tracking/pose, live restream | Replaceable sidecar/worker (runtime chosen by Phase 0) | Proposed separate service directory outside backend binary (e.g. `vision/` or `services/vision/`; final layout in implementation spec) |
| Encrypted camera/provider secrets | Backend storage boundary reusing/extracting AES-GCM/keyring pattern | `repository/` shared helper or dedicated encrypted store; never `settings.db`/browser |
| Live/snapshot media delivery | Sidecar restreamer + authenticated backend/proxy path | `frontend/config/nginx.conf`, `deploy/caddy/*.caddy`, backend stream-session auth; no sidecar public port |
| Event/WS/system-health surfaces | Backend additive contracts | `internal/ws/eventhub.go`, `internal/systemhealth/`, `docs/api/*`, frontend contracts/store |
| UI | Vue frontend using existing shell/settings/domain patterns | New route/pages/components; settings section registered in `components/hub/settings/sections.ts` |

### Design details

#### Camera platform and profiles

- Camera records store stable ID, friendly name, stream/endpoint refs, a
  keyring entry identifier, zone/privacy masks, enabled features, sampling/
  retention profiles and health metadata. Credentials are write-only and never returned.
- Runtime profiles are explicit, e.g.:
  - `minimal` (default): event-gated presence/detection, no continuous
    inference, no recording, short snapshot TTL.
  - `exercise`: short on-demand pose burst after explicit session start;
    stops on end/timeout/camera loss.
  - future `remote` / `frigate`: alternate source/inference adapter without
    changing domain/UI.
- Live view is on demand, authenticated, not video over WS; prefer copy/
  passthrough H.264; H.265-only/transcoding is a benchmarked unsupported or
  degraded case. Camera registration includes a bounded capability/connection
  test rather than assuming ONVIF events exist.

#### Event gating and local CV

- Trigger priorities: camera-native events or existing NodeHerder sensors
  first; explicit user session/live view; fallback cheap low-res frame-diff/
  low-rate snapshot. Idle neural inference is off.
- Runtime/model/stream tooling is **benchmark-chosen**. Leading candidates to
  evaluate in Phase 0: NCNN/ONNX Runtime/TFLite-LiteRT/MediaPipe/OpenVINO CPU
  for inference; go2rtc/MediaMTX/FFmpeg/camera snapshot for stream-adjacent
  extraction. No candidate is a committed dependency.
- Deterministic CV/state machines own detection/tracking/presence/zone/pose/
  angles/rep counting/activity/inactivity timers. LLM never performs real-time
  counting/tracking or device control.
- Detection uses low-res substream/snapshot; bounding boxes/tracks are bounded
  and ephemeral. Pose only during exercise session; store per-rep/set/session
  summaries, not dense landmark frames.

#### Storage, events, retention, and automation projection

- New dedicated `DATA_DIR/vision.db` bbolt store for events, people (future),
  exercise sessions/sets/reps, AI interpretations, indexes and retention;
  media in `DATA_DIR/vision-media/` with quota/TTL, never inline in events/WS.
  Exact bucket/index schema is finalized in implementation spec with
  compatibility/migration/restore tests.
- Canonical event envelope/allowlist is sketched in
  [contracts/vision-events.md](contracts/vision-events.md). Validation rejects
  unknown camera/zone, malformed/oversized values, unsupported versions; dedupe
  by idempotency key/track+type+time window; UTC occurred/ingested timestamps;
  confidence/source/model/version retained.
- Retention is tiered and configurable (events vs media vs exercise summaries;
  future biometrics separately); defaults short/quota-bounded and
  no continuous recording. Registration with backup/restore, compaction,
  storage usage, low-disk guard, and system health is explicit work.
- MVP automation surface: debounced read-only derived device entities (like
  spatial derived devices) for presence/last-activity/last-exercise summary,
  consumed by existing device/automation UI. First-class `vision` triggers are
  deferred to a separate spec/ADR reviewed against spec 068; no MQTT event
  publication by default.

#### Direct AI provider layer

- Provider-agnostic Go request/response contract + adapters (candidates:
  OpenAI, Google Gemini, Anthropic; optional OpenRouter or OpenAI-compatible
  self-hosted endpoint). No `llmproxy`, OpenCode, or coding-agent subscription
  dependency. API keys/accounts are baseline; coding-agent subscriptions are
  not application inference access.
- Task→provider/model configuration, encrypted key custody, write-only
  settings UI/API, explicit per-camera/feature cloud opt-in, budgets/rate/retry/
  timeout/circuit controls, async jobs and usage/cost/provenance recording.
- Inputs are minimized structured summaries + 2–4 downscaled keyframes, not
  frame loops/raw video. Outputs are schema/range validated, untrusted text,
  escaped presentation, advisory only; never direct device commands. Local CV
  and automations remain functional offline/provider-disabled.

#### Frontend plan

- Add a Vision area/navigation entry and routes for: camera list/config/health,
  live/snapshot view, event timeline with filters/empty/offline/gap states,
  exercise sessions/dashboard/measurements (reuse Chart.js/history patterns),
  and Settings → Vision/AI provider & retention/privacy configuration.
- Reuse `AppShell`, navigation registry, shared UI components, `hub-state`/`ws`
  stores, contracts/runtime parsers, domain pure logic, responsive/mobile
  patterns, Jest and Playwright fixtures. Likely new library only if needed for
  chosen live transport (e.g. small HLS player); exact choice is Phase 0/1 work.
- All external/AI payloads parsed at ingress; no `v-html` on AI text; sensitive
  operations use confirmation; secrets never enter `VITE_*`/browser storage;
  desktop+mobile/accessibility verification required.

#### Security, privacy, and deployment

- Protected auth routes, explicit CSRF/Origin for browser mutations, no
  published sidecar port, short-lived stream authorization, no secrets in logs/
  errors/backups, sanitized health categories and bounded rate/spend limits.
- Local-first defaults: vision/cloud/face/recording/MQTT publication off by
  default; face/biometrics deferred to a separate opt-in phase with consent/
  encrypted storage/deletion and legal/privacy review. Sidecar runs non-root,
  read-only filesystem where possible, dropped capabilities, pinned image,
  resource limits, no GPU device access by default.
- Deployment: optional Compose profile/service on internal network plus native
  service template updates; startup/shutdown ordering; disabled/degraded
  behaviour without breaking readiness/device paths. No port publication.
- Live streams require a dedicated proxy path review (buffering off/timeouts,
  auth, CORS/CSP, ICE/WebRTC or HLS needs) and tests on desktop/mobile.

### Alternatives considered

| Alternative | Why not chosen now |
| --- | --- |
| Put FFmpeg/OpenCV/ML inside existing Go binary | Distroless/CGO-free backend, native deps, crash/resource isolation, would risk device pipeline; see ADR-001 |
| Require Frigate + NVR | Heavy for 4-core/8 GiB host; adds second model/config/DB/MQTT stack; violates optional-tooling requirement; retain as future adapter |
| Mandate MediaPipe/Python/FFmpeg/NCNN/ONNX | No candidate measured on target host; different tasks may need different runtimes; keep replaceable behind canonical contract (ADR-002) |
| Continuous detection/inference on every frame | Wastes CPU/RAM, unnecessary on low-spec host; event-gated architecture is core requirement |
| Continuous recording by default | Disk/privacy/backup cost; event snapshots/clips with TTL/quota instead (ADR-003) |
| Reuse `metrics.db`/settings JSON for vision or secrets | Wrong retention/query model; secrets unsafe in settings; dedicated store + encrypted custody (ADR-003) |
| Extend existing Assistant URL proxy for vision | No provider/key/image/schema/budget model; new direct abstraction (ADR-004) |
| Immediate face recognition/multi-camera identity/vision triggers/MQTT output | Privacy, access-control, spec 068, and data-model risks; deferred separate phases/specs (ADR-005) |
| SQLite/PostgreSQL immediately | New storage/dependency/backup pattern; bbolt fits current stack until measured query need proves otherwise |

### Research gates and benchmark protocol

Phase 0 is a **mandatory research/benchmark phase**, not a formality.
Implementation must not start on a dependent phase until its gate evidence is
recorded and unresolved spec questions are accepted in `spec.md`.

- Use synthetic RTSP/video fixtures and public/reference exercise clips;
  never routine household-device data in CI. Manual real-camera validation is
  separately scoped and recorded.
- Candidate benchmark set:
  1. Stream/source: camera substream + snapshot vs go2rtc vs MediaMTX vs
     FFmpeg; 1 vs 2 synthetic cameras; reconnect after kill.
  2. Inference: NCNN vs ONNX Runtime vs TFLite/LiteRT vs MediaPipe (CPU-only,
     no GPU); tiny person detector and pose candidates; measure p50/p95
     latency, CPU cores/%, RSS, model load time, accuracy on reference clips.
  3. Exercise: rep/angle accuracy and fps for chosen pose candidate; identify
     camera placement and supported exercise set/limitations.
  4. Live view: direct passthrough browser playback through proxy; H.264/H.265
     behavior, mobile support, concurrent viewer cap.
  5. AI providers: synthetic image + structured-schema smoke tests against
     approved provider APIs (mock servers for CI); latency, image/token cost,
     schema validity, rate limits, retention terms.
  6. Storage/retention: event rate, DB growth, prune/compaction, backup size,
     restore/recovery, low-disk refusal.
  7. Deployment: resource limits, shutdown/restart, sidecar absent/degraded,
     native unit constraints, upgrade/rollback.
- Pass thresholds (CPU/RAM/disk/latency/accuracy) are **not fixed here**; they
  will be recorded in this plan/spec after Phase 0 and before dependent
  implementation. Benchmark evidence and chosen baseline/profiles go in the
  implementation PR/task evidence. If a candidate fails, select/test another
  rather than forcing the original tool list.
- Leave room for later research: optional face models/consent, multi-camera
  correlation, first-class vision triggers, Frigate/remote worker, self-hosted
  VLM/MQTT output each require a new/updated spec or ADR and are not blocked by
  this plan but cannot silently enter MVP scope.

## Constitution Check

Planning artifacts only; results below describe design status, not execution
approval. Component rules refine and do not weaken parent rules. No exceptions
are requested. Maintainer review/ratification is not claimed.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec outcomes/ACs, assumptions A1–A6, questions Q1–Q8; plan/research/ADRs distinguish facts from proposals | PASS (planning artifacts); open questions must resolve before dependent work | Pending PR review; no implementation in this PR |
| NH-02 | Existing device lanes untouched; vision derived entity is read-only/debounced; LLM cannot command devices; no feedback-loop trigger added in MVP; spec 068 referenced | PASS (design); no physical-device regression plan | Pending tests when implementation occurs |
| NH-03 | Auth/CSRF, encrypted write-only secrets, no published sidecar port, local-first/cloud-off defaults, sanitized logs/health, untrusted AI output, privacy/consent gates | PASS (design); security/privacy review of Q3–Q5 required | Pending security/acceptance evidence |
| NH-04 | Boundaries explicit (Go domain vs replaceable sidecar, adapters, storage, provider); ADRs 001–005; additive contracts sketched with compatibility rules | PASS (design); exact API/schema finalized in implementation spec | Pending contract tests/docs when implemented |
| NH-05 | Acceptance IDs traceable; planned unit/race/contract/e2e/benchmark/security checks; synthetic fixtures; no app tests required for planning-only PR | PENDING planned checks; Phase 0 evidence required | Planning PR verified via docs checks only |
| NH-06 | Bounded queues/resources, retention/prune/quota/low-disk, recovery/rollback, secret custody and restore semantics, graceful degradation when disabled/failed | PASS (design); benchmark/recovery tests pending | Pending implementation evidence |
| BE-01 | Transports validate/adapt; domain/service/store boundaries preserve device tests without live brokers/cameras/providers | PASS (design) | Pending code tests |
| BE-02 | No changes to `DeviceLifetimeService`/device semantics; vision projection separate; event ordering/automations must preserve accepted-state rules | PASS (design) | Pending regression/race tests |
| BE-03 | Worker/sidecar ownership, context cancellation, bounded queues/timeouts/retries, cleanup, race-test plan | PASS (design) | Pending lifecycle/race evidence |
| BE-04 | New bbolt store/indexes/retention defined with fixtures, migration/restore/recovery/low-disk plan; no silent failed writes | PASS (design) | Pending persistence/migration tests |
| BE-05 | New protected routes/errors documented; provider failures bounded/no secrets; target/ambiguity/LLM safety; public exposure requires NH-03 review | PASS (design) | Pending OpenAPI/WS auth/error tests |
| FE-01 | Uses existing Vuex/router/shared components; no new state framework; domain logic separated | PASS (design) | Pending UI implementation tests |
| FE-02 | Contracts/runtime validation for camera/event/AI data; mocks/fixtures and producers/consumers verified | PASS (design) | Pending contract/consumer tests |
| FE-03 | Honest loading/empty/offline/error/unknown/approximate states; no optimistic device confirmation from AI | PASS (design) | Pending UI/e2e verification |
| FE-04 | Accessible names/keyboard/focus/status not color-only; desktop+mobile layouts; destructive purge confirmation | PASS (design) | Pending Playwright/a11y checks |
| FE-05 | Secrets never in `VITE_*`/browser; AI text untrusted/no `v-html`/no direct device commands; household data not persisted without need/review | PASS (design) | Pending security/UI evidence |

## Contracts, data, and rollout

### Proposed contracts (draft; see [vision-events.md](contracts/vision-events.md))

- **Internal sidecar boundary:** authenticated bounded HTTP/Unix-socket event/
  media/control contract; heartbeat/health; no browser access; no direct
  settings/device mutation; schema version checked.
- **Canonical event envelope/allowlist:** bounded JSON with schemaVersion,
  type, occurredAt/ingestedAt, camera/zone/track/person refs, confidence,
  source/model/version, correlation/idempotency, payload, media refs.
- **Public HTTP (additive, protected):** camera CRUD/test/stream-session;
  events/timeline/detail; exercise session start/end/list/summary; AI provider
  settings/test; interpretation job/status/retention purge. Browser mutations
  use existing auth + explicit CSRF/Origin protection; streaming paths are
  dedicated and proxy-reviewed.
- **WebSocket (additive, existing envelope/correlation):** camera status,
  vision event/timeline delta, exercise session/measurement updates, AI job
  result/status. No video/images in WS.
- **OpenAPI/WS docs:** updated in implementation PRs before release; exact
  status codes/field names finalized in implementation spec and contract tests.

### Data, settings, compatibility, and rollback

- New `vision.db` + separate media directory; encrypted credential store/
  keyring; additive settings section for vision defaults/retention/profile and
  provider metadata references (no keys in settings JSON). Exact settings shape
  and bucket/key schemas finalized in implementation spec with fixture tests.
- Feature disabled by default; additive API/WS/storage/settings preserve old
  clients/records; legacy config loads with safe defaults; no existing data
  rewritten. Old binary/downgrade ignores new optional data; rollback keeps
  device/MQTT/automation behavior. Backup/compaction/storage-usage/system
  health/Prometheus registration updated and tested; default archives exclude
  media unless a future explicit policy includes it.
- Deployment order: backend/store/routes first (vision disabled), then frontend
  contracts/pages, then optional sidecar profile/enablement; provider config
  remains disabled until explicit admin action. Rollback: disable vision/
  sidecar and restore prior backend/frontend; no destructive migration needed.

### Planned implementation phases

Complexity is relative (Low/Medium/High); no calendar dates are promised.
Every phase adds/updates specs/contracts/docs and tests for its scope. **Tasks
(`tasks.md`) will be created after Phase 0 evidence and spec review**, not in
this planning-only PR.

#### Phase 0 — Research, benchmark shootout, and decision gates

- **Objectives:** answer R-01…R-10, measure the low-spec target, select the
  baseline streaming/inference/model/camera configuration or document
  unsupported cases, update ADR/plan thresholds before implementation.
- **Technical changes:** synthetic RTSP/video fixtures, benchmark harness/
  prototypes in an isolated experimental location, measurements; no committed
  production architecture/model dependency.
- **Relevant existing files:** `backend/Dockerfile`, `compose.yml`,
  `docs/service/nodeherder-backend.service`, `frontend/config/nginx.conf`,
  `deploy/caddy/`, `backend/internal/integrations/transport/httpclient/`
  (destination-policy comparison), `docs/ci.md`.
- **New components/services:** disposable benchmark harness/scripts; research
  notes/results; no production service yet.
- **Dependencies:** target-host access; synthetic/reference clips; optionally a
  camera for capability validation (not required for harness).
- **Complexity:** Medium.
- **Risks:** inconclusive benchmarks; host differs from assumed; licence
  restrictions; camera event quirks.
- **Acceptance criteria:** recorded benchmark report covering stream/decode,
  inference CPU/RSS/latency, pose accuracy, live view, provider schema/cost
  smoke test, storage/retention, and deployment lifecycle; explicit choice/
  rejection of candidates and updated spec thresholds/questions; no secret or
  household data in reports.
- **Depends on:** none.

#### Phase 1 — Camera platform, secure credentials, health, and authenticated live view

- **Objectives:** deliver useful camera management/live viewing/health with
  encrypted credentials and no CV dependency; establish sidecar boundary and
  proxy/deployment shape.
- **Technical changes:** additive settings/camera store; encrypted credential
  custody; camera CRUD/test/status routes + CSRF/rate limits; sidecar process
  skeleton with RTSP/snapshot supervision/reconnect/health; authenticated stream
  session/proxy path; WS camera status/health; system health/Prometheus/storage
  entries; proxy configs (nginx/Caddy) and resource limits; frontend camera
  pages/settings/live view with offline/error/loading states.
- **Relevant existing files:** `internal/api/routes.go`, `middleware.go`,
  `auth/`, `models/settings/{config.go,cache.go}`, `internal/systemhealth/`,
  `internal/ws/eventhub.go`, `internal/hub.go`, `backend/store/`, `compose.yml`,
  `frontend/src/components/shell/`, `components/hub/settings/sections.ts`,
  `frontend/src/contracts/`, `services/`, `store/`, `frontend/config/nginx.conf`,
  `deploy/caddy/`.
- **New components/services:** optional vision sidecar/media runtime;
  `internal/vision/` camera/domain/service/store skeleton; encrypted camera
  secret store; camera/live UI pages; fixtures/mocks.
- **Dependencies:** Phase 0 transport/camera decision; Q5/Q8 for exposure.
- **Complexity:** High.
- **Risks:** credential leakage; stream auth bypass; RTSP/codec/network
  incompatibility; proxy/WebRTC/HLS complexity; sidecar resource use.
- **Acceptance criteria:** AC-01…AC-05, AC-28 pass with fake/isolated camera;
  credentials absent from API/log/browser; no published sidecar port; live/
  snapshot works through authenticated proxy on desktop/mobile; reconnect and
  degraded/no-sidecar behavior bounded; device/MQTT/health regression tests
  pass; no vision code required to start hub.
- **Depends on:** Phase 0.

#### Phase 2 — Event-gated person presence, zones, timeline, storage, and derived device

- **Objectives:** produce privacy-preserving local presence/zone events on
  demand with bounded resources; persist/query/retain; expose debounced
  read-only derived state.
- **Technical changes:** canonical event ingest/validation/dedupe; `vision.db`
  repository/indexes + media registry/quota/TTL; prune/compact/backup/storage
  health/system health integration; event-gated detector/tracker/zone state
  machine and trigger integration (camera ONVIF/sensors/user); timeline API/WS
  and UI filters/empty/offline/gap states; derived `vision` device projection;
  optional notification wiring through existing dispatcher; retention config.
- **Relevant existing files:** `internal/spatial/entities.go` (projection
  precedent), `internal/automations/`, `internal/notify/`, `internal/backup/`,
  `internal/storage/compaction/`, `internal/ws/eventhub.go`, frontend timeline/
  chart/domain patterns, `frontend/tools/server/`, `frontend/e2e/`.
- **New components/services:** `internal/vision/store/`, ingest/sidecar event
  client, local detector/tracker module, timeline UI, derived device provider,
  retention worker.
- **Dependencies:** Phase 1; Q6 retention/backup decision; R-01/R-02/R-09.
- **Complexity:** High.
- **Risks:** false detections/track loss, event storms/DB write pressure,
  step boundary/ordering bugs, privacy leaks via alerts/names/logs, media disk
  fill, automation feedback loops.
- **Acceptance criteria:** AC-06…AC-11, AC-21, AC-23…AC-25, AC-28 pass with
  synthetic cameras/events; idle no neural inference; bounded queues and drop
  metrics; invalid/replayed events rejected/deduped; retention/prune/compact/
  backup/restore/low-disk tests pass; derived state debounced/read-only; timeline
  filters/timezone/empty/error states and desktop/mobile e2e pass.
- **Depends on:** Phase 1.

#### Phase 3 — On-demand pose and exercise sessions

- **Objectives:** validate local pose on the selected CPU budget and deliver
  opt-in exercise sessions with rep/set/summary measurements.
- **Technical changes:** pose runtime/model adapter in sidecar; session start/
  end/timeout/camera-loss lifecycle; full-body/placement checks; rep/ROM/tempo
  state machines with confidence/quality flags; session/set/rep persistence;
  exercise dashboard/history charts; camera-placement/limitations UI; deletion.
- **Relevant existing files:** `frontend/src/components/chart/history/`,
  `domain/history/`, `domain/exposes`/units/formatting, vision DB/projection
  schema, settings/UI sections.
- **New components/services:** pose worker module + selected model bundle;
  exercise domain/state machines; exercise API/WS; exercise UI pages.
- **Dependencies:** Phase 2 persistence/trigger; R-03/R-05/R-06; benchmark
  accuracy thresholds frozen.
- **Complexity:** High.
- **Risks:** 2D pose/ROM inaccuracy, camera placement, false reps, CPU
  saturation, user over-trust in measurements/medical misinterpretation.
- **Acceptance criteria:** AC-12…AC-15, AC-23 pass; pose runs only during an
  active session and stops on timeout/loss; per-rep/set/session summaries and
  measurements persisted without dense landmarks; benchmark accuracy/CPU
  thresholds met on reference clips; UI labels approximate/limitations, supports
  deletion/confirmation, desktop/mobile accessible; no device commands.
- **Depends on:** Phase 2.

#### Phase 4 — Optional activity, posture, and inactivity states

- **Objectives:** add useful derived activity/inactivity context from existing
  presence/pose signals without cloud or continuous heavy inference.
- **Technical changes:** debounced temporal state machines for
  standing/sitting/walking/lying/inactivity; bounded events/summaries; UI
  filters; derived read-only expansion; optional notification hooks; no LLM.
- **Relevant files:** vision domain/state machines, derived device projection,
  timeline/notification UI, settings thresholds/labels.
- **New components/services:** activity classifier/state-machine module
  (reusing pose/presence where available), activity rendering.
- **Dependencies:** Phase 2 (presence); Phase 3 helpful but not required for
  posture from pose; Phase 0 model budget.
- **Complexity:** Medium.
- **Risks:** posture ambiguity/occlusion, “no person” vs inactive distinction,
  alert fatigue/threshold tuning, missing camera coverage.
- **Acceptance criteria:** AC-06/AC-07/AC-10/AC-28 generalization for activity
  events; synthetic/reference clip acceptance thresholds; transitions are
  debounced/no per-frame duplicates; inactivity requires visible person;
  low-confidence/unavailable states fail honestly; tests for transitions,
  camera loss, disabled camera; no cloud calls.
- **Depends on:** Phase 2 (Phase 3 optional).

#### Phase 5 — Direct AI provider layer and selective interpretation

- **Objectives:** allow explicitly opted-in, budgeted, schema-validated AI
  explanation of selected events/exercise sessions through pluggable direct
  providers; keep local vision fully functional offline.
- **Technical changes:** normalized request/response contract; adapters for
  chosen providers + OpenAI-compatible optional endpoint; encrypted API-key
  storage/rotation; task/model/budget/rate/timeout config; async job queue and
  status; keyframe selection/minimization; schema/range validation; usage/cost/
  prompt-version provenance; provider health/circuit breaker; AI settings and
  interpretation cards/UI; mock-provider contract tests.
- **Relevant existing files:** `internal/api/routes.go`, `models/settings/`,
  `internal/systemhealth/`, `internal/ws/eventhub.go`, `internal/notify/`,
  encrypted repository/keyring pattern, frontend settings/contracts/report UI.
- **New components/services:** `internal/vision/providers/` adapters,
  prompt/template versions, interpretation job service, key references,
  provider settings/AI report UI.
- **Dependencies:** Phase 0 provider/privacy research (R-07); Phase 2 events
  (and Phase 3 summaries for exercise reports); Q3/Q5 resolved; media store.
- **Complexity:** Medium-High.
- **Risks:** cloud data/privacy leak, cost/rate overrun, provider schema/API
  drift, prompt injection/unsafe output, key leakage, outage blocking UX.
- **Acceptance criteria:** AC-16…AC-20, AC-21, AC-23…AC-25 pass with mock
  providers; no call when disabled/over budget/unqualified; inputs are bounded
  summaries + minimized keyframes only; inputs/outputs validated and text
  escaped; keys write-only/encrypted/never logged; timeouts/retries/backoff/
  circuit/budget enforced; provider failure leaves local features working;
  usage/cost/health visible; no llmproxy/OpenCode/coding-subscription
  dependency; no direct device action.
- **Depends on:** Phase 2 and Phase 3 (for exercise interpretation); R-07,
  Q3, Q5.

#### Phase 6 — Deferred/extensible capabilities (separate opt-in specs required)

- **Objectives:** leave clear extension seams; implement only after separate
  spec/ADR and user demand/privacy/performance approval.
- **Candidates (each separate):** opt-in face recognition/person registry
  (consent/encrypted biometrics/access control; YuNet+SFace or benchmark-chosen
  model); multi-camera correlation; first-class `vision` automation triggers/
  conditions/placeholders with spec 068 review; optional Frigate/NVR adapter;
  remote inference worker/GPU/optional hardware acceleration; self-hosted
  OpenAI-compatible VLM; opt-in sanitized MQTT event output; continuous
  recording/exports/analytics.
- **Dependencies:** prior phases, measured need, security/privacy review,
  benchmark if hardware changes.
- **Complexity:** High / varies.
- **Acceptance criteria:** defined in each separate spec; must preserve
  ADR-001/004/005 boundaries and not become mandatory for core operation.
- **Depends on:** prior relevant phases and explicit authorization.

## Traceability and verification

All implementation results below are **pending**; this planning PR changes only
Markdown artifacts and does not run application/device/provider tests.

| Requirement/acceptance IDs | Planned paths | Planned test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, FR-02, AC-01…AC-05, NFR-02/03 | camera settings/store, vision routes, sidecar, proxy configs | Go unit/race handler/store tests; fake RTSP/sidecar fixtures; Jest contracts; Playwright Settings/Camera desktop+mobile; manual isolated camera check | Pending — phases 1+ |
| FR-03, FR-04, FR-05, AC-06…AC-11, NFR-01/04 | event ingest/domain/store, worker queues, timeline UI, derived device | Schema/bounds/dedupe tests; fake event fixtures; race/lifecycle tests; retention/backup/restore/low-disk tests; timeline e2e; benchmark R-01 | Pending — phases 0/2 |
| FR-06, NFR-03/05/06 | vision store/media/retention/backup/compaction, encrypted secrets | Fixture migration/round-trip/restore tests; purge/delete tests; low-disk tests; storage health checks; audit grep/secret tests | Pending — phases 1/2 |
| FR-07, AC-12…AC-15 | pose worker, exercise domain/store, exercise UI/charts | Reference clip benchmark R-03/R-06; spot-check unit tests; exercise e2e desktop/mobile; approximate/unknown UI checks | Pending — phase 3 |
| FR-08, AC-16…AC-20 | provider adapters/jobs/settings/UI | Mock API server contract tests; schema-invalid/oversize tests; timeout/retry/budget/circuit tests; key write-only/encryption tests; provider UI e2e | Pending — phase 5 |
| FR-09/FR-10, AC-26…AC-28, NFR-05 | additive routes/WS/docs, adapter seams, settings compatibility | OpenAPI/WS catalogue tests; old-config compatibility fixtures; fake alternate source adapter tests; disabled-sidecar startup tests; link/schema checks | Pending — phases 1+ |
| FR-11, NFR-02/06 | system health/Prometheus, sanitized errors, accessible UI | Health snapshot/Prometheus tests with no household values; failure-path tests; Playwright keyboard/axe/mobile checks | Pending — phases 1+ |
| US-05, AC-21…AC-25 | privacy/retention/backup/auth/access | Privacy/security review; purge/consent/deletion tests; backup/restore drills; CSRF/auth negative tests | Pending — implementation |

### Planned verification commands (for implementation PRs, not run here)

Backend (`backend/`): `go test ./...`, `go build ./...`, `go vet ./...`,
`golangci-lint run`, `govulncheck ./...`; targeted `go test -race` on new/
affected packages; relevant package tests with fake camera/provider services.
Frontend (`frontend/`): `npm test -- --runInBand`, `npm run lint`,
`npm run build`, `npm run type-check:e2e`, `npm run test:e2e:desktop` plus
`npm run test:e2e:mobile` for responsive/layout changes; contract/mock tests.
Deployment: `manage-stack`/Compose tooling tests, sidecar profile/resource/
health/shutdown/upgrade/rollback checks; no routine tests against household
devices/providers. Synthetic fixtures only in CI.

### Planning-only verification

No application or device test suites are required or run for this docs-only
PR. Executed before opening the PR on 2026-12-20: `git diff --check` (clean)
and a relative-link check across the 10 changed/new Markdown files (180
relative links; no missing targets). Results are also recorded in the PR
description.

## Debt, risks, exceptions

- **Approval/status:** Constitutions remain proposed; this plan, spec, research
  notes, contracts, and ADRs are draft for maintainer review. No ratification,
  exception, or implementation authorization is claimed.
- **Open decisions:** Q1–Q8/R-01–R-10 above. Implementation is blocked where a
  question affects safety/security/privacy/contract/acceptance; non-blocking
  research can proceed in Phase 0.
- **Principal risks:** low-spec CPU/RAM budget; camera/Firmware/ONVIF event
  variability; 2.4 GHz-only Wi-Fi/camera availability; 2D pose accuracy and
  placement limits; cloud privacy/cost; model weight licences; live-stream
  auth/proxy/WebRTC complexity; service-token access model; media disk growth;
  backup/restore/deletion expectations; scope creep into NVR/face/LLM control.
  Mitigations and validation are assigned in Phases 0–5 and ADRs.
- **Debt/follow-ups:** roles/scopes for media/face access; first-class vision
  automation triggers (spec 068 review); optional Frigate/remote worker/
  self-hosted VLM/MQTT; SQLite reconsideration only if measured need; face
  privacy/legal process. Record new discovered work here/issue rather than
  silently widening scope.
- No exceptions requested. Any future exception must follow constitution
  requirements with named maintainer approval, scope/rationale/risk/mitigation/
  expiry/remediation; agents cannot self-approve.

## Completion

This planning PR delivers the investigation/planning set:

- [spec.md](spec.md) — draft outcomes, scenarios, requirements, assumptions,
  blocking questions.
- [research.md](research.md) — verified repository findings, host constraints,
  low-spec camera/media/runtime/model/provider options, external evidence and
  research gates R-01–R-10.
- [plan.md](plan.md) — architecture, boundaries, alternatives, data/contracts/
  rollout, constitution check, phased roadmap with exit criteria, traceability
  and planned verification.
- [contracts/vision-events.md](contracts/vision-events.md) — draft canonical
  event/sidecar/public interface sketches.
- [ADR-001](adr-001-vision-runtime-boundary.md) through
  [ADR-005](adr-005-privacy-biometrics-automation.md) — proposed decisions and
  alternatives.
- [specs/README.md](../README.md) index entry.

Not complete / next gates:

1. Maintainer review of the draft spec/plan/ADRs and resolution of blocking
   questions (at minimum Q1–Q6 before dependent implementation).
2. Phase 0 benchmark/research evidence on the target host; freeze thresholds/
   selected profiles and record decisions.
3. Create `tasks.md` for the authorized first implementation phase, with
   paths/dependencies/evidence per task; implement only after authorization.
4. Update OpenAPI/WS docs/contracts and user docs with each implementation PR.
