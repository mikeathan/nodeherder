# ADR-002: CPU-first, event-gated low-spec vision baseline

Status: Proposed | Date: 2026-12-20
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: agent draft for maintainer review | Rules: NH-04, NH-05, NH-06, BE-03

## Context and options

The investigation host has 4 x86-64 CPU cores, ~7.6 GiB shared RAM, an
integrated Intel HD Graphics 530 iGPU and ~69 GiB free disk; the full
NodeHerder/MQTT/Z2M/nginx stack shares those resources. No GPU compute
acceleration is dependable. Continuous decoding/multi-camera inference,
continuous recording, or local VLMs are poor fits.

The task also explicitly avoids locking in Frigate, MediaPipe, FFmpeg, Python,
or any single model/provider. Options considered:

1. Continuous full-resolution processing with one assumed framework (heavy,
   slow on this host, framework lock-in).
2. Require a GPU or dedicated NVR (violates deployment reality and flexibility).
3. CPU-first **event-gated** vision with candidate runtime/model/stream
   implementations selected by a host benchmark and replaceable through
   configuration/profile.

## Decision

Adopt **option 3** with the following baseline:

- **Trigger before inference.** Default processing is initiated by
  camera-native events (ONVIF motion/smart events where available), existing
  NodeHerder sensors (e.g. Zigbee occupancy/PIR), or explicit user actions
  (live view / exercise session). Fallback is a low-cost small ROI/resolution
  frame-difference or low-rate snapshot check. No continuous neural inference
  at idle by default.
- **Low-resolution data path.** Use a camera substream (target ~640×360/480p)
  or snapshot for detection; reserve main stream for on-demand live view.
  Avoid transcoding; prefer H.264 camera output. H.265-only sources are an
  explicit degraded/unsupported case unless measured otherwise.
- **Runtime neutrality.** Benchmark candidates (e.g. NCNN, ONNX Runtime, TFLite/
  LiteRT, MediaPipe, OpenVINO CPU) and streaming proxies (go2rtc, MediaMTX,
  FFmpeg) on the actual host. NCNN-class CPU inference is the leading research
  candidate, not a requirement. Runtime/model metadata is configuration; the
  backend/UI remain runtime-agnostic.
- **On-demand pose/exercise.** Pose models run only for an active session/
  window, one camera/person where possible, at bounded fps/resolution. Store
  summaries, not dense landmarks. MediaPipe/RTMPose/MoveNet/PoseTrackerNet are
  candidates requiring accuracy and CPU benchmarking.
- **Profiles and degradation.** Provide named profiles (`minimal` default,
  `exercise`, future `remote`/`frigate`) plus automatic degradation under queue/
  CPU/disk pressure (pause pose/cloud first, lower detection rate, refuse new
  media). Resource limits and bounded queues are mandatory.
- **No continuous recording default.** Event snapshots/short clips only with
  short TTL and quota; continuous recording/NVR is optional external/later work.
- **No mandatory Frigate/MediaPipe/Python.** Frigate is an optional external
  adapter; self-hosted VLMs are documented as requiring separate hardware.
- **Model/licence gate.** Only benchmarked, licence-reviewed models are bundled;
  AGPL/non-commercial weights require explicit approval or exclusion.

## Consequences

- Idle CPU can be near zero; triggered latency may be somewhat higher than a
  continuously warm detector, which is acceptable for presence/exercise flows
  and must be shown in UI states.
- Accuracy/coverage depends on camera placement, event availability, and light;
  acceptance tolerances are benchmark-defined and UI must show uncertainty.
- Hardware upgrades (GPU/remote worker) can later be added as new profiles/
  adapters without changing backend domain or UI.
- Reconsider defaults when Phase 0/actual-host benchmarks show different
  thresholds or when the target deployment hardware changes.
