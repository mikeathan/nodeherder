# Plan: Camera lab detection quality follow-up

Spec: [spec.md](spec.md)

## Design

- Presence asks the existing signal route before relying on a camera report (AC-01).
- `posture_auto.go` seeds from a steady, plausible window, adapts ratios towards its
  median within a gate and a cap around the seed, and re-seeds upwards (AC-02, AC-03).
- A wake schedules from the last sample using `posePace.wakeInterval` (AC-04).
- References are scoped by stream and normal-view revision (AC-05).

## Verification

- `gofmt`, `go vet`, `go build`, `go test -race ./...`: passed 2026-12-31.
- A second review found, and tests now cover: parts first seen after seeding were clamped
  to zero; side views and single misread frames blocked learning.
- `app_test.py` in the detector image: 4 passed.
- Pose mode, offline, on one sample portrait pasted at 80–340 px on a 640×360 frame:
  cropped video mode matched cropped image mode (median error 1.3–2.2 % of the person's
  height, all detected). No mode change. One case had a worse tail (80 px, fast movement:
  95th percentile 11.7 % against 2.6 %). Cropping costs about 26 ms per frame against 8 ms,
  and at 80 px with movement found more frames than the full picture (100 % against 78 %).
- Unrun: real camera, full-body and seated pictures, hips and legs.
