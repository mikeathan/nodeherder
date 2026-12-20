# ADR-001: Replaceable vision runtime boundary and canonical event contract

Status: Proposed | Date: 2026-12-20
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: agent draft for maintainer review | Rules: NH-02, NH-04, NH-06, BE-01, BE-03

## Context and options

NodeHerder's backend is a static, CGO-disabled, non-root distroless Go binary
(`backend/Dockerfile`) on a low-spec host with no dependable GPU compute. It
has no camera/codec/native ML stack. Existing device processing runs on ordered
lanes and must not be blocked by media/network work. The repository already
separates transports, controllers, services, repositories, and optional
integration/device-provider workers.

Options:

1. Add decoding/CV libraries directly to the Go backend.
2. Make Frigate a required component.
3. Put all media/CV/AI in one Python-only service and let it own household
   state/storage.
4. Keep the Go backend as domain/authority and place native media/CV in a
   replaceable sidecar with a versioned internal event/media contract; allow
   alternate source adapters later.

## Decision

Adopt **option 4**.

- The Go backend owns camera metadata/configuration, encrypted credential
  references, validation, dedupe, event/session persistence, retention,
  policies, notifications/projections, and provider orchestration.
- A separate optional CPU-first vision worker/sidecar owns stream supervision,
  frame extraction/sampling, local inference, and live restreaming. It reports
  through one authenticated, versioned internal contract and cannot mutate
  device state or settings directly.
- The internal contract carries bounded canonical events and media references;
  it does not carry credentials or raw unbounded video. Backend/UI code does
  not import or require a particular streaming library, model, or runtime.
- Source seam: local sidecar (default), fake/remote worker, camera-native
  adapter, or future Frigate/external NVR adapter. Optional adapters must fail
  closed and must never be required for core camera/event paths.
- Video does not travel over the JSON WebSocket hub or MQTT broker. Live media
  uses a dedicated authenticated streaming path through the existing proxy
  boundary, with sidecar ports unpublished.
- The worker is optional and disabled by default. Existing device lanes,
  readiness, MQTT and automations must continue when it is absent or degraded.

## Consequences

- One additional deployable (Compose profile/service or native unit) is needed
  for native media/CV; no microservice-per-function split is introduced.
- Runtime language/library choice stays open until the Phase 0 benchmark.
  NCNN/ONNX/LiteRT/MediaPipe/FFmpeg/go2rtc/MediaMTX are candidates, not
  architectural dependencies.
- Adds an internal authentication, contract-versioning, and shutdown/health
  boundary that needs tests and deployment documentation.
- Frigate remains a possible optional adapter, not a prerequisite. Reconsider
  this boundary only if extensibility requirements change or experiments show
  the single sidecar cannot be maintained safely.
