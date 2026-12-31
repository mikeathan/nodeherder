# Spec: Camera lab detection quality follow-up

ID: 162 | Status: Implemented in the lab, not checked with the real camera | Owner: mikeathan | Updated: 2026-12-31
Constitution: proposed | Components: experiments/camera-lab only

## Problem, scope, exclusions

A review of commit `5f00af8c` (pose, posture, gesture and motion detection) found the
defects below. Scope: fix them in the lab. No NodeHerder backend or frontend change, no
device commands, no new stored data.

## Scenarios and acceptance

### US-01 — Feedback that can be trusted (priority P1)

- AC-01: In compare mode, or with the person label untrusted or set to local, a camera
  person signal does not change presence.
- AC-02: A learned posture follows small drift only; a sustained slouch, noisy or slowly
  growing, never moves it past the warning thresholds.
- AC-03: Nothing is learned from a leaning, tilted or moving posture, and a clearly more
  upright posture held for 30 s replaces a slouched first one.
- AC-04: Motion never makes pose run faster than the empty-scene or failure limits.
- AC-05: Learned references are not used in another camera view and start over for
  another stream or a newly confirmed normal view.
- AC-06: A hand sign survives one missed frame at 2 fps.

## Requirements and success

- FR-01: MUST meet AC-01..AC-06.

## Entities and external interfaces

One added setting is passed through to the sidecar: `POSE_ROI_HOLD_SECONDS`. No API change.

## Questions and assumptions

- Assumption: a slouch that is steady from the first moment cannot be told from upright by
  angles alone; the user can sit up, press Reset or save a posture.
