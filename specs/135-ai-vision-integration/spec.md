# Spec: AI vision integration for cameras, presence, exercise, and selective AI interpretation

ID: 135 | Status: Draft — investigation and planning only; research gates open | Owner: agent draft for maintainer review | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: both (backend + frontend)

## Problem, scope, exclusions

### Problem

NodeHerder has no camera, video-stream, computer-vision, pose, or
vision-language integration. Households on low-spec Linux hardware cannot
assume a discrete GPU, and the backend is intentionally a static, non-root,
CGO-free distroless image (`backend/Dockerfile`). Adding native media decoding
or ML runtimes directly to that binary would compromise its deployment and
resource model. At the same time, existing building blocks — protected
HTTP/WS routes, encrypted credential storage/keyrings, bounded background
workers, event-driven WS snapshots, system health, notifications, derived
read-only devices, and Vue settings/dashboard patterns — are reusable.

The requested outcome is a **flexible, CPU-capable, local-first vision
capability** that can ingest one or more Wi-Fi/RTSP cameras, turn streams into
useful household events, optionally analyse exercise sessions, and call
AI providers selectively when enabled. No camera vendor, NVR, media server,
CV framework, model, or AI provider is mandated by this spec.

### Outcome

- An operator can register cameras, keep credentials write-only, see camera
  health, and view live/snapshot video through an authenticated NodeHerder
  boundary without exposing camera or sidecar ports.
- Vision processing is **event-gated**: by default the hub does no continuous
  neural inference. Camera-native events, existing NodeHerder sensors, or a
  user-started session trigger a snapshot or short low-resolution burst.
- Lightweight local CV produces validated, deduplicated, bounded presence,
  zone-entry/exit, and (when enabled) activity/exercise events with confidence,
  timestamps, source/model provenance, and retention controls.
- Exercise sessions can store per-rep/set/session summaries (angles, range of
  motion, tempo, confidence) without persisting dense per-frame landmarks.
- An operator can opt into AI interpretation through direct, configured
  provider adapters with encrypted keys, task/model selection, budgets,
  schema validation, and explicit cloud-data consent. AI is advisory and never
  directly commands devices or replaces deterministic CV measurements.
- Privacy and security are defaults: local processing, no continuous
  recording, no face recognition in the MVP, no audio retention/upload,
  sanitized logs, scoped deletion, and documented retention/recovery.
- The design is deliberately extensible: a canonical versioned event contract
  and replaceable source adapters allow a local sidecar, camera-native source,
  remote inference worker, or external NVR adapter later without rewriting
  backend domain logic or frontend pages.
- Existing device, MQTT ordering, metrics, automation, and dashboard behaviour
  remains unchanged; any future automation triggers must pass the spec 068
  feedback-loop guard.

### In scope

1. Camera configuration/metadata/health and encrypted camera-credential
   custody.
2. One replaceable vision worker/sidecar boundary and an internal, versioned
   event/media contract; optional adapter seams for external sources such as
   Frigate or a remote worker.
3. Authenticated live/snapshot viewing path through the existing proxy/auth
   model, with explicit streaming path handling.
4. Event-gated lightweight person detection/tracking, zones, presence,
   entry/leave events, persistence, timeline, retention, and derived read-only
   device projection.
5. Opt-in local pose/exercise analysis with session/set/rep summaries and
   measurement history UI.
6. Direct AI provider abstraction and selected keyframe/summary interpretation
   jobs, with operator configuration and usage/health visibility.
7. Additive settings, storage, backup/compaction/retention integration,
   system health/Prometheus fields, API/WS contracts, and Vue pages/settings.
8. A testing strategy that uses synthetic fixtures and isolated servers by
   default, plus a documented Phase 0 benchmark/research protocol for the
   target host and camera.

### Exclusions

- Mandating Frigate, MediaPipe, FFmpeg, Python, NCNN, ONNX, OpenRouter, or any
  specific model/provider. Candidates are evaluated in
  [research.md](research.md); final selection is benchmark-gated.
- Cloud dependency for core camera/presence/automation behaviour, or continuous
  LLM calls for every frame.
- Face recognition or biometric registration in the MVP. This is a separate
  opt-in phase requiring a privacy/consent decision and access-control review.
- Continuous recording/NVR, long-term video archive, multi-household tenancy,
  audio capture/transcription, or two-way audio.
- Video over the existing JSON WebSocket or MQTT broker; those remain control
  and event channels, not media transports.
- Direct LLM-to-device control, autonomous device actuation, or interpretation
  presented as medical/safety truth.
- Replacing MCP, existing automations, Zigbee2MQTT/ESPHome device semantics, or
  the existing optional Assistant proxy (which remains a separate feature).

### Current-code evidence (observed during investigation)

- `backend/main.go`, `internal/hub.go`, `internal/controllers/hub-controller.go`,
  `internal/services/device_lifetime.go`: composition root, ordered per-device
  lanes, lifecycle/shutdown hooks, and worker ownership patterns.
- `backend/internal/api/{routes.go,server.go,middleware.go}`: protected HTTP
  routes, CSRF pattern on selected mutation groups, 1 MiB body cap, and 15 s
  server read timeout. Long-lived streams need a deliberate streaming path.
- `backend/internal/ws/{eventhub.go,websocket.go}`: JSON event envelopes,
  correlation IDs, bounded fan-out queues, 8 MiB outbound broadcast bound.
- `backend/utils/storage/`, `backend/internal/metrics/storage/`,
  `backend/internal/spatialhistory/`, `backend/internal/observations/summaries/`:
  bbolt embedding, retention, background recorder/flush/rollup workers, storage
  health and compaction patterns.
- `backend/repository/{integrations.go,integration_keyring.go}`:
  AES-GCM encrypted records and separate keyring conventions for sensitive
  data; not used for camera/provider secrets yet.
- `backend/internal/notify/`, `backend/internal/systemhealth/`,
  `backend/internal/automations/`: shared notification dispatcher, bounded
  health snapshots/Prometheus counters, and publication-observer pattern.
- `backend/internal/spatial/entities.go` and `internal/services/spatial_emitter.go`:
  read-only derived device projection and debounced state emission precedent.
- `backend/internal/integrations/transport/httpclient/{client.go,policy.go}`:
  public-HTTPS-only, port-443 SSRF policy; therefore it must not be reused
  unchanged for LAN cameras or local/self-hosted AI endpoints.
- `frontend/src/router/index.ts`, `components/shell/`, `components/hub/settings/sections.ts`,
  `store/modules/{hub-state,ws}/`, `contracts/`, `services/`, `domain/`,
  `components/chart/history/`, `e2e/`, `tools/server/`: existing routes, state,
  runtime validation, charts, and test fixtures.
- `backend/Dockerfile`, `compose.yml`, `docs/service/nodeherder-backend.service`,
  `frontend/config/nginx.conf`, `deploy/caddy/`: distroless/non-root static
  backend, no GPU or resource limits in Compose, hardened native unit, and
  reverse-proxy routing that must be explicitly extended for streams.
- Investigation host observation (deployment-dependent assumption, not a
  portable requirement): 4 x86-64 cores, ~7.6 GiB RAM, integrated Intel HD
  Graphics 530 with no dependable compute acceleration, ~69 GiB free disk.
  Final test budgets must be measured on the actual deployment host.

### Assumptions to validate

- A1: The target deployment is CPU-only or has no dependable GPU compute
  acceleration; CPU budget is shared with the existing Go backend, MQTT,
  Zigbee2MQTT, and nginx.
- A2: At least one Wi-Fi camera can expose local RTSP/ONVIF and, preferably,
  a low-resolution H.264 substream and/or snapshot/ONVIF event support. The
  Tapo C210-class camera is a candidate validation unit only, not a product
  requirement. See [research.md](research.md).
- A3: Camera-native motion/smart events and existing Zigbee/presence sensors
  are sufficient for event gating on many deployments; fallback low-cost
  local frame-difference/sampling is needed where they are absent/unreliable.
- A4: Household operators will explicitly opt in to cloud AI and any future
  biometric feature; no household data is used in automated fixtures.
- A5: A lightweight sidecar/worker can be deployed as an optional service
  without breaking the single binary/Compose core when vision is disabled.
- A6: No exhaustive list of providers/models/prices can be frozen in this
  document; provider/model IDs and costs remain configuration and are verified
  during implementation.

Unresolved questions and research items are tracked in
[research.md](research.md#research-gates-and-open-questions); implementation-
blocking questions are listed in the spec Questions section below.

## Scenarios and acceptance

Thresholds marked **[benchmark-defined]** are intentionally left open until
Phase 0 measures the target host; they must be frozen in the spec/plan before
dependent implementation is authorized.

### US-01 — Secure camera registration, health, and live view (priority P1)

Independent verification: backend handler/store tests with fake sidecar and
credentials, frontend Jest contract tests, Playwright desktop/mobile camera
page tests, and a manual/isolated real-camera check.

- AC-01: Given a camera with an unreachable or invalid stream, when it is
  saved, then the UI shows a bounded status (`connecting`, `offline`,
  `auth_failed`, `unsupported_codec`, or `degraded`) and never displays/logs
  the stream URL credentials.
- AC-02: Given camera credentials are saved, when configuration is read
  through any API, WS event, error, log, or browser persistence, then the
  credential is absent or masked; secrets are stored through an encrypted
  store/keyring or equivalent protected custody.
- AC-03: Given an authenticated session, when a user opens live view, then
  the stream is authorized through the backend/proxy and the sidecar port is
  not published; unauthenticated and cross-origin unauthorized requests fail
  closed. Mutations require the established CSRF/Origin protection.
- AC-04: Given a camera disconnects and reconnects, then the worker retries
  with bounded backoff/jitter, exposes health without raw credentials, and
  resumes without blocking device lanes or leaking goroutines.
- AC-05: Given vision is disabled or no camera is configured, then existing
  hub readiness, `/healthz`, `/readyz`, device updates, MQTT and automations
  are unaffected and no vision container/work is required for startup.

### US-02 — Event-gated presence, zones, timeline, and derived state (priority P1)

Independent verification: fake-camera/sidecar event fixtures, Go
service/store tests, race tests on workers, system-health tests, and browser
timeline tests.

- AC-06: Given a configured camera and trigger source, when a person/zone
  transition occurs, then a validated canonical event (for example
  `person.detected`, `person.entered`, `person.left`) is stored with source,
  confidence, UTC event/ingest times, camera/zone IDs, and schema version.
- AC-07: Given malformed, oversized, unconfigured-camera, out-of-range, or
  replayed events, when they reach the ingest boundary, then they are rejected
  or ignored with bounded diagnostics and no state corruption. Duplicate
  idempotency keys/track transitions do not duplicate records or alerts.
- AC-08: Given no trigger, live viewer, or active exercise session, then the
  default profile performs no continuous neural inference; idle CPU/model
  invocation budget meets **[benchmark-defined]** and is visible in health
  diagnostics.
- AC-09: Given events arrive faster than processing, then queues are bounded,
  newest-wins/drop counters are visible, and camera/device lanes and the UI
  remain responsive.
- AC-10: Given an event enters the timeline, then it is queryable/filterable
  by camera/type/time, gaps/empty results are distinct from measured zero, and
  a debounced read-only derived device (provider `vision`) reflects bounded
  presence/activity summary state without issuing device commands.
- AC-11: Given retention expires or an authorized purge is confirmed, then
  expired events/media/indexes are removed in bounded chunks without blocking
  ingestion/UI; the operation and failures are reported.

### US-03 — On-demand exercise analysis (priority P2)

Independent verification: reference exercise clips, sidecar unit/benchmark
tests, Go state-machine/session tests, and frontend exercise dashboard tests.

- AC-12: Given an operator starts an exercise session, when the session is
  active, then pose inference runs only for the selected camera/person/window
  and stops/degrades on timeout, camera loss, or explicit end.
- AC-13: Given pose frames during an active session, then the system stores
  per-rep/set/session summaries (exercise type when available, joint-angle/ROM
  approximations, tempo, confidence) and does not persist dense per-frame
  landmarks by default.
- AC-14: Given representative reference clips and camera placement, then rep
  counting and angle estimates meet **[benchmark-defined]** tolerances on the
  supported exercise set; unsupported/uncertain results are labelled and
  cannot be presented as precise medical/3D measurements.
- AC-15: Given the session dashboard, then measurements use explicit units and
  missing-data semantics, work at desktop/mobile widths, and allow session
  deletion with confirmation.

### US-04 — Selective AI interpretation through direct provider adapters (priority P2)

Independent verification: mock provider HTTP servers, contract/schema tests,
encrypted credential tests, budget/rate/timeout/circuit tests, and frontend
AI-settings/report tests.

- AC-16: Given AI is disabled (default) or no eligible event/session exists,
  then no provider network call occurs and local vision/automations continue
  normally.
- AC-17: Given AI interpretation is explicitly enabled for the feature/camera
  and budget permits, then an asynchronous job sends a bounded structured
  summary plus selected minimized keyframes (not a frame loop) to the
  configured provider/model and stores status/usage/provenance.
- AC-18: Given a provider returns non-JSON, schema-invalid, oversized, or
  unsafe content, then it is rejected or downgraded to a bounded error; model
  text is rendered as untrusted plain text and never directly triggers device
  commands or HTML execution.
- AC-19: Given provider failure, rate limit, timeout, or budget exhaustion,
  then retries are bounded/backed off, the failure is visible in sanitized
  health, and pending work/degraded status cannot block camera/event
  processing.
- AC-20: Given provider configuration is saved, then API keys are write-only,
  encrypted at rest, never returned by GET, never written to `VITE_*`, logs,
  or browser storage; provider/model/endpoint and task policy are configurable
  without code changes.

### US-05 — Privacy, retention, backup, and access controls (priority P1)

Independent verification: auth/CSRF tests, deletion/purge tests, backup/restore
tests, low-disk behavior tests, and a documented threat/privacy review.

- AC-21: Given default configuration, then cloud AI, audio handling, face
  recognition, continuous recording, MQTT event publication, and media backup
  are disabled; media retention defaults are short and quota-bounded.
- AC-22: Given a person/face capability is enabled later, then it requires an
  explicit opt-in/consent flow, separate encrypted biometric storage, and
  documented removal semantics; unknown people are not automatically enrolled.
- AC-23: Given a deletion/purge request, then its scope and consequences are
  confirmed and recorded; media/events/biometric artifacts are removed
  according to documented semantics (with honest secure-erasure limitations).
- AC-24: Given disk space falls below the configured safety threshold, then
  new media/recording is refused/degraded before exhausting the disk while
  event metadata and existing device services continue safely.
- AC-25: Given the backend is upgraded/downgraded, then new settings/storage
  are additive and old data remains readable; backup/restore includes or
  excludes vision data as explicitly documented and tested.

### US-06 — Replaceable runtime and future extension (priority P1)

Independent verification: adapter contract tests with fake local sidecar and
a fake external-source adapter; composition tests with vision disabled.

- AC-26: Given a canonical event source adapter (local sidecar, fake remote
  worker, or future Frigate adapter), then the same validated events, storage,
  timeline, and derived state work without frontend changes.
- AC-27: Given a different inference runtime/model or optional hardware
  (GPU/remote worker) is introduced later, then backend/UI code does not
  import or depend on that runtime/model; events carry source/model/version
  metadata and configuration selects the adapter/profile.
- AC-28: Given vision is optional, then disabling/failing the sidecar leaves
  camera metadata readable, shows a bounded degraded status, and does not
  break hub readiness or existing automations/devices.

### Future/deferred scenario (not MVP acceptance)

- US-07 (P3, separate spec/ADR): opt-in face recognition/known-person
  registry, multi-camera correlation, first-class `vision` automation
  triggers/conditions, optional Frigate/NVR integration, and self-hosted VLM
  support. Each requires its own privacy/security decision and acceptance
  criteria before implementation.

## Requirements and success

### Functional requirements

- FR-01: The system MUST support registering, updating, disabling, and deleting
  cameras with stable IDs, zones, feature flags, sampling/retention profiles,
  and health state; camera credentials MUST be write-only and encrypted or
  protected equivalently.
- FR-02: The system MUST connect to RTSP cameras (and optionally ONVIF/snapshot
  endpoints), supervise reconnection/backoff, and support live/snapshot viewing
  through an authenticated NodeHerder boundary.
- FR-03: The system MUST ingest camera events through a versioned, validated,
  bounded canonical contract from a replaceable source adapter and MUST reject
  untrusted/invalid/out-of-scope data before domain state changes.
- FR-04: The default low-spec profile MUST be event-gated: camera-native
  events, existing sensors, or explicit user sessions trigger image sampling;
  default idle must not perform continuous neural inference.
- FR-05: The system MUST support lightweight local person detection/tracking,
  zone/direction presence state, and derived presence summary usable by the UI
  and existing automation surfaces without physical-device writes.
- FR-06: The system MUST persist events/session summaries with time/camera/
  session indexes, dedupe/correlation, retention/pruning, compaction, and
  documented backup/restore behavior; media MUST be separately retained and
  quota-bounded.
- FR-07: The system MUST support opt-in on-demand pose/exercise sessions with
  rep/set/session summaries and approximate joint-angle/ROM data; dense frame
  landmarks are not persisted by default.
- FR-08: The system MUST support direct AI provider configuration and
  asynchronous interpretation jobs for events/sessions, with configurable
  task→provider/model mapping, code/schema/range validation, usage/cost
  accounting, and bounded retries/timeouts.
- FR-09: The system MUST expose additive authenticated HTTP/WS contracts for
  cameras, status, events/timeline, exercise sessions/measurements, privacy/
  retention controls, and provider configuration; streaming paths MUST be
  authorized and proxy-safe.
- FR-10: The system SHOULD support pluggable source/inference profiles and
  optional external adapters without backend/frontend rewrites; no optional
  adapter may be required for core operation.
- FR-11: The system MUST surface bounded camera/worker/provider health and
  failure categories in existing system health/Prometheus without household
  values, URLs, credentials, or raw model output.

### Non-functional requirements

- NFR-01: **Resource bounds:** idle/triggered/active-session CPU, memory, and
  disk budgets are measured and enforced on the target host; sidecar has
  bounded queues and resource limits. **[benchmark-defined]**
- NFR-02: **Privacy:** local-first defaults; no cloud call, face processing,
  audio persistence, or recording without explicit opt-in; sanitized
  logs/errors; data minimization/retention enforced.
- NFR-03: **Security:** protected routes/session or token auth, CSRF/Origin
  protection for browser mutations, encrypted secret storage, no published
  sidecar port, destination allowlists for cameras/local AI, and isolated
  media parsing runtime.
- NFR-04: **Reliability/lifecycle:** context-owned workers, bounded retries,
  graceful shutdown, no unbounded goroutines/timers, recovery after camera/
  provider/disk failures, and no blocking of existing device lanes.
- NFR-05: **Compatibility:** additive settings/routes/WS events/database;
  existing installs upgraded with vision disabled by default and no data
  rewrite; rollback leaves old behaviour usable.
- NFR-06: **Usability/accessibility:** camera/timeline/exercise/provider UI
  uses shared design/controls, keyboard/accessibility, honest empty/loading/
  offline/error/unknown states, and desktop+mobile layouts.
- NFR-07: **Verification:** automated tests use synthetic fixtures and
  isolated fakes; model/provider/real-camera validation is separately scoped
  and never routine household-device testing.

### Success criteria

- SC-01: On the target host, a documented benchmark confirms that the chosen
  baseline supports at least one camera's event-gated presence flow and one
  active exercise session within the frozen CPU/RAM/disk budget
  **[thresholds benchmark-defined]**.
- SC-02: With vision disabled, existing backend/frontend tests and hub
  readiness remain unchanged; with vision enabled, all new acceptance tests
  pass and no existing device/MQTT ordering/automation regression is observed.
- SC-03: Credential/privacy/retention audits and destructive-action tests show
  no secrets in API/log/browser/backup artifacts and correct bounded deletion.
- SC-04: At least two source/provider implementations can satisfy the same
  internal contract in tests (for example local sidecar plus fake external
  source; at least one real AI adapter plus mock provider), demonstrating
  extensibility.
- SC-05: Operator documentation clearly states supported camera capabilities,
  benchmark limits, privacy/consent requirements, retention/backup semantics,
  and known limitations.

## Entities and external interfaces

Proposed entities (names and exact schemas finalized in implementation spec):

- **Camera**: ID, name, stream/endpoint references, keyring entry identifier,
  zones/privacy masks, enabled features, sampling/retention profile, status,
  last-frame/error metadata.
- **Zone**: camera-scoped polygon/direction/threshold configuration used by
  presence state machines.
- **VisionEvent**: canonical versioned envelope with type, occurredAt,
  ingestedAt, camera/zone/track/person references where applicable,
  confidence, source/model/version, correlation/idempotency keys, bounded
  payload, and optional media references.
- **Person**: opt-in identity/consent record (deferred face phase for biometric
  data; opaque person reference only where needed earlier).
- **ExerciseSession / ExerciseSet / ExerciseRep**: camera/person/session
  measurements, exercise type, counts, summaries, confidence/quality flags.
- **AIInterpretation**: target event/session, provider/model/prompt version,
  bounded input references, structured validated result, usage/cost/status.
- **ProviderConfig**: provider type, base URL/endpoint, model/task mapping,
  keyring entry identifier, budgets/limits/opt-in policy (no plaintext key in
  responses).
- **MediaAsset**: bounded snapshot/clip reference with camera/time/TTL/quota,
  never an inline image in event rows or WS payloads.

External interfaces are additive and documented during implementation:

- Protected HTTP routes for camera/config/health, timelines, sessions,
  provider settings, and interpretation jobs; CSRF/Origin for browser
  mutations; dedicated streaming/proxy path for live/snapshot media.
- Additive WS events/requests for camera status, vision events, exercise
  updates, and AI job results using the existing envelope/correlation rules.
- Internal authenticated sidecar→backend event/media contract (versioned),
  with no browser direct access to sidecar internals.
- Existing MQTT remains device/automation transport; vision events are internal
  HTTP/WS by default. Optional sanitized MQTT output, if ever added, requires
  a separate spec/privacy decision.

## Questions and assumptions

Implementation-blocking questions are resolved only after Phase 0 research and
maintainer review. They are recorded with proposed experiments in
[research.md](research.md) and [plan.md](plan.md).

- Q1: Which CPU-only runtime/model combination meets the frozen budget for
  one camera's event-gated detection and one on-demand exercise session on
  the target host? **Owner:** implementer benchmark; **blocks:** runtime/model
  selection, NFR-01 thresholds, Phase 1/2 implementation.
- Q2: Which camera capabilities (substream, ONVIF events, snapshot endpoint)
  are reliably exposed by the selected validation camera/firmware? **Owner:**
  validation with chosen camera; **blocks:** default trigger strategy and
  camera onboarding UI copy.
- Q3: What are the approved provider(s), model IDs, retention/zero-training
  requirements, budget caps, and allowed image resolution/keyframe policy for
  cloud AI? **Owner:** maintainer/operator; **blocks:** Phase 6 cloud adapter
  enablement (not local MVP).
- Q4: Are face recognition/biometrics in scope at all, and what consent/
  retention/access-control requirements apply? **Owner:** maintainer/operator
  and privacy review; **blocks:** Phase 3+ face work only.
- Q5: What access-control model should protect cameras/media/vision events
  given service tokens currently share user-equivalent access? **Owner:**
  maintainer/security review; **blocks:** exposing camera/face features beyond
  trusted-LAN/interactive sessions; may require roles/scopes follow-up.
- Q6: What retention/backup policy applies to vision events vs media vs
  exercise summaries, and is media included in archives? **Owner:**
  maintainer/operator; **blocks:** defaults finalized before Phase 2 storage.
- Q7: Should derived read-only vision devices be the initial automation
  surface, and when should first-class `vision` triggers be specified? **Owner:**
  maintainer; **blocks:** only later automation phases.
- Q8: Does the deployment keep cameras on an isolated VLAN and what traffic
  paths (RTSP/ONVIF/WebRTC, multicast, local AI endpoints) are approved?
  **Owner:** operator/network review; **blocks:** live-view transport choice
  and camera destination allowlist defaults.
