# Research: AI vision integration — repository findings, low-spec options, and validation plan

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Draft — research inputs, not commitments | Updated: 2026-12-20

This document records the investigation behind spec 135. It distinguishes
**verified repository facts** from **external research** and **assumptions to
validate**. No tool, model, provider, or camera named here is a mandatory
dependency unless the plan/spec later adopts it after the Phase 0 gates.

## 1. Repository investigation (verified)

### 1.1 Backend architecture

- Go module `node-herder`, Go 1.26.12, built with `CGO_ENABLED=0` into a
  non-root distroless static image; backend port `:4110` is internal in Compose.
  Evidence: [backend/Dockerfile](../../backend/Dockerfile), [backend/go.mod](../../backend/go.mod),
  [compose.yml](../../compose.yml).
- Composition root is [backend/main.go](../../backend/main.go) and
  [backend/internal/hub.go](../../backend/internal/hub.go): MQTT, WebSocket,
  controllers, automations, notifications, integrations, device providers,
  system health, backup, compaction, and HTTP routes. Optional services are
  injected with options and owned shutdown hooks.
- Domain/transport separation: `backend/models/`, `backend/repository/`,
  `backend/store/`, `backend/internal/{api,services,controllers,ws,mqtt}/`.
- Device updates run on ordered lanes (`backend/internal/lanes/`,
  `internal/services/device_lifetime.go`, `internal/controllers/hub-controller.go`);
  accepted state precedes debounce/metrics/UI filtering. Vision must not block
  these lanes.
- Modern HTTP/WS conventions: custom protected/public router with 1 MiB body
  cap and 15 s read timeout (`internal/api/{routes.go,server.go,middleware.go}`);
  JSON WS envelope with correlation IDs and bounded queues (`internal/ws/`);
  OpenAPI and WS catalogues in `docs/api/`.
- Auth: Google OAuth or eligible local sign-in; 24 h HS256 session JWTs;
  service bearer tokens from `SERVICE_CLIENTS`/`SERVICE_SECRET_*`; `MCP_ACCESS`
  for context/MCP. Roles/scopes were descoped (spec 075), so service tokens
  currently have user-equivalent access. CSRF `X-NodeHerder-Request`/Origin is
  enforced on Home/ESPHome/Integrations mutations, not universally.
  Evidence: `backend/internal/auth/`, `docs/api/README.md`, `SECURITY.md`.

### 1.2 Storage and reusable infrastructure

- bbolt databases under `DATA_DIR`: settings, devices, metrics, assistant,
  spatial history, observation summaries, automation run history, integrations,
  and device-providers. Storage helpers provide snapshots, batched writes,
  range views, pruning, compaction (`backend/utils/storage/`).
- Encrypted integration/device-provider records use AES-GCM and separate
  keyrings (`backend/repository/{integrations.go,integration_keyring.go}`,
  `internal/integrations/bootstrap.go`, `internal/deviceproviders/`). These are
  the existing custody pattern for secrets; other DBs are not app-encrypted.
- Backup archives snapshot bbolt sources + configurations, exclude managed
  keyrings by default, and have staged/offline restore semantics
  (`backend/internal/backup/`, `backend/internal/hub.go`, `docs/operations.md`).
- System health is a fixed read-only snapshot with authenticated HTTP,
  change-driven WS broadcast, and Prometheus exposition; it excludes household
  values (`backend/internal/systemhealth/`, `internal/api/system_health.go`).
- Notifications use a shared ntfy dispatcher with dedupe/rate bounds and
  transition watchers (`backend/internal/notify/`).
- Automation engine has device, sun, and integration trigger precedents; the
  integration publication observer (`internal/automations/integration.go`,
  `internal/controllers/hub-controller.go`) is the closest pattern for a new
  external event source. Spec 068 forbids widening execution: only a trigger's
  primary property or a manual run may start actions.
- Read-only derived devices are established by the spatial presence projection
  (`internal/spatial/entities.go`, `internal/services/spatial_emitter.go`) and
  device-provider registration (`internal/services/device_processor.go`).
- Existing Assistant is only a raw JSON proxy to one configured URL
  (`internal/api/routes.go`, `models/settings/config.go`,
  `frontend/src/services/assistant.service.ts`); it has no provider/model/
  vision/structured-output/key abstraction. `SERVICE_CLIENTS=llm-proxy` in the
  docs is a NodeHerder service-token example, not an inference gateway.
- Integration HTTP policy intentionally permits only public HTTPS on port 443
  (`internal/integrations/transport/httpclient/{client.go,policy.go}`); it
  cannot be reused unchanged for LAN cameras or local/self-hosted AI endpoints.

### 1.3 Frontend

- Vue 3.5, Vuex 4, Vue Router 4, PrimeVue 4, PrimeFlex, Vite 6, TypeScript
  5.6, Chart.js 4.5.1 (`frontend/package.json`).
- Shell/routes/navigation: `frontend/src/components/shell/AppShell.vue`,
  `NavSidebar.vue`, `components/shell/navigation.ts`, `router/index.ts`.
- Settings sections registry and shared UI controls:
  `components/hub/settings/{Settings.vue,sections.ts}`, `components/ui/`.
- State/contracts/domains/services: `store/modules/{hub-state,ws,notifications}/`,
  `src/contracts/`, `src/domain/`, `src/services/`; runtime validation before
  state mutation.
- Charts/history: `components/chart/history/` and `domain/history/`.
- Tests/fixtures: mirrored Jest tests under `src/__tests__/`, Playwright
  desktop/mobile in `frontend/e2e/`, mock server in `frontend/tools/server/`.
- Proxy configs: `frontend/config/nginx.conf` and `deploy/caddy/*.caddy`
  currently route `/api/`, `/metrics`, `/ws`, and `/api/mcp/events`; new
  streaming paths need explicit buffering/timeout/proxy tests.

### 1.4 Current gaps

No camera records, RTSP/ONVIF ingestion, video/frame/media storage, CV models,
pose/exercise domain, person/biometric registry, vision event storage,
provider/model/API-key configuration for direct AI calls, or scoped access for
vision media exist today.

## 2. Deployment baseline and low-spec implications

Observed during investigation on the current machine (deployment-dependent;
measure again on the actual target):

| Resource | Observed | Implication |
| --- | --- | --- |
| CPU | 4 cores, Intel i5-6500T @ 2.5 GHz | Shared with Go backend, Mosquitto, Z2M, nginx; avoid continuous heavy decode/inference |
| RAM | 7.6 GiB total | Avoid GPU/VLM stacks and heavy Python/NVR defaults; enforce sidecar memory limit |
| GPU | Intel HD Graphics 530 iGPU only, no dedicated GPU | Do not plan CUDA/ROCm; treat Intel iGPU acceleration as an optional experiment |
| Disk | ~116 GiB total, ~69 GiB free | Event snapshots only by default; strict media quota/TTL; no continuous multi-camera recording |
| Compose | No GPU mappings, no resource limits, backend internal-only | Add isolated optional service, explicit limits/profiles, internal network, no published sidecar port |
| Native unit | `MemoryDenyWriteExecute=true` | A native CV/JIT worker needs a separate hardened service/container |

**Consequence:** the best low-spec design is not "smaller model" alone; it is
**event-gated vision** — no neural inference at idle, camera-native/sensor wake
signals, low-resolution snapshots/substreams, on-demand pose only during
exercise sessions, and optional cloud AI only for selected interpretation jobs.

## 3. Camera integration options

### 3.1 Requirements and low-cost validation camera

The camera should be mains/DC powered (battery cameras generally sleep and do
not provide continuous local RTSP/ONVIF), expose H.264 main + low-resolution
substream, RTSP, ONVIF Profile S, and preferably a local camera account and
snapshot/motion-event endpoint. Wi-Fi-only means dual-band 5 GHz is preferable,
but budget Tapo indoor models are 2.4 GHz only.

Research snapshot (prices/availability vary; verify exact revision/firmware):

| Candidate | Local features | Fit / caveat |
| --- | --- | --- |
| Tapo C210 (2K/3MP) | H.264, RTSP `stream1`/`stream2` (~640×360 sub), ONVIF Profile S, local camera account; 2.4 GHz only; 9 V DC | Cheapest useful validation unit; check Third-Party Compatibility toggle; cloud/microSD/local mode restrictions |
| Tapo C220 (2K/4MP) | H.264, RTSP/ONVIF, 2.4 GHz only, non-starlight sensor | Marginal over C210; more on-device AI labels but not required for local CV |
| Tapo C230 (3K/5MP) | H.264, RTSP/ONVIF, 2.4 GHz only, starlight sensor | Better low light; higher main-stream bandwidth, similar access quirks |
| Reolink E1 Pro | Dual-band 2.4/5 GHz Wi-Fi, RTSP/ONVIF, mains power, substream (~640×360) | Better Wi-Fi flexibility; plug-in; worth considering if 5 GHz matters |
| Reolink RLC-510WA | Outdoor 5MP, dual-band Wi-Fi, RTSP/ONVIF, mains | Prefer 5MP over higher-res models that may be H.265-heavy on main stream |

**Research conclusion:** a Tapo C210-class camera is sufficient to validate
the low-spec pipeline (use `stream2` for detection and `stream1` for on-demand
live view), but **no camera is required to start repository work**: synthetic
video/RTSP fixtures cover development, and a real camera is needed before
accepting camera-specific Phase 1/2 behaviour. See [spec.md](spec.md) A2/Q2.

### 3.2 Ingestion/live-view/media options

- **go2rtc** (small Go streaming proxy; WebRTC/MSE/HLS/RTSP, avoids transcoding
  when source/destination codecs match; optional FFmpeg only when needed).
  Community reports show it is lightweight, but some versions/configurations
  have had memory-growth reports; pin versions and monitor RSS.
- **MediaMTX** (Go RTSP/WebRTC/HLS server) is an alternative restreamer.
- **FFmpeg** remains the common decoder/snapshot/sampling tool, invoked by the
  sidecar rather than embedded in the Go backend. Avoid per-frame process spawn;
  do not transcode unless benchmarked.
- **Camera-native ONVIF events / snapshot endpoints** can trigger work with
  near-zero server CV cost. Exact motion/person event exposure varies by model
  and firmware; generic motion is more likely than rich semantic events.
- **Existing NodeHerder Zigbee/presence sensors** can gate camera snapshots
  (e.g. only inspect a room when a PIR/occupancy sensor fires).
- **Frigate** is a capable optional external NVR (RTSP, recording, zones,
  detect/restream), but is a heavy separate stack for a 4-core/8 GiB host and
  must not be mandatory. Treat as a future adapter, not the MVP.

## 4. Local CV and inference runtime options

### 4.1 Runtime comparison (candidates, not commitments)

| Runtime | Strengths | Costs / concerns | Research verdict |
| --- | --- | --- | --- |
| **NCNN** (Tencent, BSD-3-Clause) | Small native C++ runtime optimized for CPU/ARM/x86; no Python required; supports many exported detectors/pose models; strong CPU benchmark results | Model conversion tooling; fewer model formats than ONNX; needs build/packaging in sidecar | **Primary CPU benchmark candidate** |
| ONNX Runtime | Broad model compatibility, CPU execution provider, easy model exchange | Larger dependency footprint; often slower than NCNN on small CPUs; some builds heavy | Portability fallback / second benchmark |
| TFLite / LiteRT + XNNPACK | Good for MoveNet/PoseTrackerNet-style `.tflite` models | x86 optimization can vary; Android-oriented tooling; quantization pitfalls | Candidate for lightweight pose models |
| MediaPipe Tasks (Pose Landmarker) | 33 landmarks, lite/full/heavy variants, easy Python/JS API; lite model ~5.5 MiB | Python/TFLite stack footprint; x86 CPU performance must be measured; not a Go-native path | Candidate pose pipeline, not assumed winner |
| OpenVINO | Intel CPU optimization possible | Extra runtime/driver complexity; old Intel HD 530 iGPU support is uncertain; not needed for baseline | Optional experiment, not baseline |
| PyTorch / MMDeploy / OpenMMLab | Reference implementations (RTMPose/MMPose), flexible | Heavy runtime/memory; not ideal for low-spec production image | Training/evaluation/reference use; export to NCNN/ONNX for runtime |

External evidence is directional and must be reproduced on the target host:

- A CPU-only Raspberry Pi 5 pose study found NCNN consistently faster and
  lower-energy than PyTorch/ONNX Runtime (up to ~2.1–4.3× over PyTorch; e.g.
  YOLOv8-pose nano at 320×256: ~20 ms NCNN vs ~45 ms ONNX vs ~71 ms PyTorch).
  <https://pmc.ncbi.nlm.nih.gov/articles/PMC13517955/>
- RTMPose reports high CPU throughput on desktop-class CPUs (for example
  RTMPose-t/s at 256×192; RTMPose-m ~90+ FPS on an i7-11700).
  <https://github.com/open-mmlab/mmpose/tree/main/projects/rtmpose>
- MoveNet TFLite benchmarks show Lightning INT8 ~2.9 MB / ~52 ms on a Pixel 5
  CPU and ~95 ms on a Raspberry Pi 4 CPU; TFLite x86 performance can differ.
  <https://blog.tensorflow.org/2021/08/pose-estimation-and-classification-on-edge-devices-with-movenet-and-tensorflow-lite.html>
- MediaPipe Pose Landmarker model-card lineage reports lite/full variants with
  different accuracy/speed trade-offs; verify current Tasks runtime on target
  x86 CPU.
- go2rtc is lightweight and passthrough-oriented; community guides report low
  CPU/RAM for direct remux/restream paths, but memory behavior must be observed
  with a pinned version. <https://github.com/AlexxIT/go2rtc>

### 4.2 Model/licence candidates

Use permissive models and verify both **code and weight** licences before
bundling:

- Detection: NanoDet-Plus, PP-PicoDet, YOLOX-Nano/Tiny (Apache-2.0 lineage;
  confirm checkpoint licence), YOLO-Fastest/FastestDet (verify); **avoid
  Ultralytics YOLOv8/YOLO11 in the default bundle unless AGPL-3.0 is accepted
  or a commercial licence is obtained**.
- Pose: RTMPose-t/s (MMPose ecosystem, Apache-2.0; ONNX/NCNN export), MoveNet
  Lightning/Thunder (TensorFlow model ecosystem; verify terms), MediaPipe Pose
  Landmarker (Apache-2.0; candidate), PoseTrackerNet Lite (verify model
  licence), YOLO-pose variants only with acceptable licence.
- Face (deferred): OpenCV Zoo YuNet (MIT) + SFace (Apache-2.0) is a
  commercially friendly lightweight option; avoid InsightFace “buffalo”
  weights that are documented as non-commercial research only.

### 4.3 What conventional CV vs. LLM should do

- Deterministic/local CV: face/person detection, tracking, zone/direction and
  presence state, pose landmarks, joint-angle math, rep/set/session counting,
  posture/activity/inactivity state machines, ROI/motion gating.
- Optional vision-language model: natural-language explanation of a completed
  event/session, advisory technique commentary from structured summaries plus
  a few selected keyframes. Never count reps/sets, track people, or command
  devices directly from LLM output.
- Single-camera 2D pose limitations (occlusion, depth ambiguity, placement,
  clothing/lighting) must be visible in UI wording and acceptance criteria;
  measurements are approximate, not medical/3D ground truth.

## 5. AI provider/VLM assessment

- Existing assistant proxy is insufficient: it does not store API keys, choose
  models/providers, validate structured output, handle images, bound retries/
  cost, or expose usage. A new provider layer is required; do not depend on
  `llmproxy`, OpenCode, or a coding-agent subscription.
- **Coding-agent subscriptions are not application API access.** NodeHerder
  needs explicit provider API keys/billing (or an explicitly configured
  self-hosted endpoint). Provider API access must be provisioned separately.
- Candidate direct adapters:
  - OpenAI API: vision + strong structured-output/JSON schema support; image
    cost depends on resolution/detail; retention terms vary by plan.
  - Google Gemini API: strong multimodal/video capabilities and JSON schema;
    video/file uploads increase cost/privacy scope; retention varies.
  - Anthropic Claude API: strong image/scene reasoning; direct image blocks,
    no raw video; tool/structured output requires local validation.
  - OpenRouter: optional multi-model fallback/price comparison; introduces an
    extra data-path party and variable provider policies; not default.
  - Self-hosted OpenAI-compatible (Ollama/vLLM/llama.cpp): desirable future
    privacy option, but **not practical on a 7.6 GiB/no-GPU host** for useful
    VLMs; support via configurable endpoint later.
- Prices, rate limits, context windows, and model names are volatile. Do not
  hard-code them; use configurable provider/model/task mappings, cost/usage
  accounting, budgets, and Phase 6 provider verification. Input should be a
  bounded event/session summary + a few downscaled keyframes, not raw video or
  every frame. All outputs are untrusted input and must pass schema/range
  validation and never feed devices directly.

## 6. Storage/event design research

- Prefer a dedicated `vision.db` bbolt database (new buckets + secondary time/
  camera/person/session indexes) to match existing storage/compaction/backup
  tooling. Media lives separately in `DATA_DIR/vision-media/` with TTL and
  quota; never inline images in event rows or WS frames.
- Consider embedded SQLite only if relational reporting/timeline joins become
  too complex for bbolt; that adds a new storage driver and backup/compaction
  pattern, so defer until measured need.
- Event envelope includes `schemaVersion`, ID, type, occurred/ingested UTC
  timestamps, camera/zone/track/person refs, confidence, source/model/version,
  correlation/idempotency keys, bounded payload, media references.
- Dedupe by idempotency key plus track/type/time window; cross-camera identity
  correlation is deferred/explicit-policy; retention is tiered (events vs media
  vs summaries vs biometrics).
- High-frequency pose landmarks are not stored; per-rep/per-set/session
  summaries and selected measurements only. Do not overload `metrics.db`.

## 7. Security/privacy research inputs

- Camera RTSP credentials and provider API keys must use encrypted storage
  (existing AES-GCM/keyring pattern or extracted shared helper), never settings
  JSON, logs, `VITE_*`, browser storage, or default backup archives.
- Live/stream endpoints require authenticated session/token authorization,
  CSRF/Origin for mutations, no published sidecar port, short-lived stream
  grants/URLs, proxy buffering/timeout configuration, and TLS in non-trusted
  networks. Service tokens currently share user-equivalent access; decide
  access control before exposing faces/recordings.
- DPIA/consent is required for face recognition/biometrics and may apply to
  video recording; default local-only, no face processing, no recording, no
  cloud calls, no MQTT publication. Unknown people are not auto-enrolled.
- Sidecar image parsing/model runtime is an attack surface: non-root, read-only
  filesystem, dropped capabilities, resource limits, pinned images, CI scans,
  no host GPU/device exposure by default. Logs use sanitized categories only.
- Deletion/retention must be bounded and explicit; bbolt/ordinary filesystem
  deletion is not secure erase; full-disk encryption and compaction/backup
  policy should be documented.

## 8. Research gates and open questions

These are intentionally open; **Phase 0 must answer or explicitly defer them**
before the dependent implementation phase is authorized:

| ID | Research/validation question | Method | Blocks |
| --- | --- | --- | --- |
| R-01 | What CPU/RSS/latency does the target host sustain for 1/2 cameras at substream with event-gated detection? | Benchmark sidecar prototypes (NCNN/ONNX/TFLite candidates; go2rtc/MediaMTX/FFmpeg vs camera snapshots) with synthetic RTSP and reference clips | NFR-01 thresholds, runtime/model choice, camera count defaults |
| R-02 | Does the chosen camera/firmware expose reliable RTSP substream, ONVIF events, snapshot endpoint, and local operation with internet blocked? | Isolated lab validation with one real camera after purchase (manual, not routine tests) | Trigger strategy, camera onboarding docs, Phase 2 acceptance |
| R-03 | Which pose model/runtime meets exercise accuracy and latency on this CPU? | Reference clips for selected exercises; NCNN/ONNX/LiteRT/MediaPipe comparison; measure ms/frame, RSS, joint/rep error | Phase 3 model/runtime and acceptance tolerances |
| R-04 | What live-view transport works through nginx/Caddy/auth on desktop/mobile with least CPU? | Compare go2rtc WebRTC/MSE/HLS vs MediaMTX vs snapshot/short clip; proxy buffering/timeouts, codecs H.264/H.265 | Phase 1 live-view choice, proxy config |
| R-05 | Which detection/face model weights are licence-compatible and accurate enough? | Licence review of code + weights; small reference evaluation | Model bundle, Phase 2/3 (face deferred) |
| R-06 | Which camera placement/exercise set yields usable 2D pose measurements, and how should uncertainty be presented? | Manual placement trials with reference clips/sessions; document limits | Phase 3 UX/acceptance wording |
| R-07 | What are approved AI providers/models, data-retention/zero-training settings, budgets, and allowed keyframe policy? | Maintainer/operator decision plus provider API synthetic smoke test | Phase 6 cloud AI enablement |
| R-08 | What access-control policy protects cameras/media/vision/face data given current service-token model? | Security review against auth/CSRF/trust-boundary rules; decide session-only vs roles/scopes follow-up | Any face/recording exposure beyond conservative MVP |
| R-09 | What retention/quota/backup/recovery policy applies to events, media, and exercise summaries? | Operator decision + backup/restore/low-disk tests | Phase 2 storage defaults and Phase 1 media policy |
| R-10 | Can the selected sidecar run under Docker/native deployment without regressing startup/health/backups? | Compose profile/resource-limit tests, native service template test, shutdown/upgrade/rollback drill | Deployment docs and release gate |

## 9. External source list

- NCNN: <https://github.com/Tencent/ncnn> (BSD-3-Clause)
- CPU pose/export benchmark: <https://pmc.ncbi.nlm.nih.gov/articles/PMC13517955/>
- RTMPose benchmarks: <https://github.com/open-mmlab/mmpose/tree/main/projects/rtmpose>
- MoveNet TFLite benchmarks: <https://blog.tensorflow.org/2021/08/pose-estimation-and-classification-on-edge-devices-with-movenet-and-tensorflow-lite.html>
- go2rtc: <https://github.com/AlexxIT/go2rtc>
- OpenCV Zoo model licences (YuNet/SFace and others): <https://github.com/opencv/opencv_zoo>
- Tapo ONVIF/RTSP FAQ: <https://www.tapo.com/us/faqs/tapo-camera-onvif-and-rtsp-common-questions-answered>

External benchmarks and community reports are directional only; the target
host and target firmware results supersede them. Re-check prices, model
availability, and licences at implementation time.
