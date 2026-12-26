# Spec: Lightweight unchanged-report last-seen refresh

ID: 148 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-24
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

`DeviceLifetimeService.Update` currently calls the observation publisher and spatial
publisher for every accepted report, even when an already-online device reports only
unchanged read-only values. The publisher suppresses the empty state update, but the
extra processing still runs. The device's in-memory `last_seen` already advances through
`devices.LastSeenFrom` when the MQTT payload omits the property.

The requested outcome is deliberately narrow: when there is no state or availability
work to do, refresh `last_seen` in memory and return immediately. Do not add heartbeat
broadcasts, persistence, timers or cadence policies in this change.

In scope:

- Already-online MQTT/provider device reports where every recognized expose is unchanged
  and no writable command echo needs publication.
- Refreshing the existing in-memory `last_seen` fallback without downstream callbacks.

Out of scope:

- Broadcasting or persisting liveness-only heartbeats.
- Timestamp validation, monotonicity or clock-injection changes.
- Automation, metrics, observation filtering, spatial or availability semantics.
- Frontend, API, WebSocket, MQTT or storage schema changes.

## Scenarios and acceptance

### US-01 — Unchanged reports stay cheap (priority P1)

Independent verification: deterministic lifetime unit tests with fake callbacks and a
controlled clock where existing helpers permit; no broker or household device.

- AC-01: Given an online device with unchanged read-only exposes, when it reports without
  `last_seen`, then `last_seen` advances to receipt time and no automation, metrics,
  accepted-state, live-update or spatial callback runs.
- AC-02: Given an unknown or offline device, when it reports an unchanged value, then
  the normal restore-to-online path still runs and emits the availability-bearing update.
- AC-03: Given a changed value, an identical physical event, or a writable same-value
  command echo, when it is reported, then the normal update path still runs.
- AC-04: Given a disabled, stopped or cancelled lifetime, when a report arrives, then it
  remains ignored and does not refresh `last_seen`.

## Requirements and success

- FR-01: After collecting an update, an online device with no delta and no publishable
  live data MUST refresh `last_seen` and return before automation, metrics, observation
  publication or spatial publication; acceptance: AC-01.
- FR-02: The early return MUST NOT bypass availability restoration, changed/event values
  or writable echoes; acceptance: AC-02, AC-03.
- NFR-01: The unchanged-report path MUST NOT add timers, goroutines, broadcasts, disk
  writes or dependencies; acceptance: AC-01 and code review.
- SC-01: Focused lifetime regressions and the existing services suite pass, including
  event, command-echo, availability and disabled/cancelled coverage.

## Entities and external interfaces

No external contract changes. `Device.last_seen` keeps its existing meaning and fallback.
Unchanged reports remain memory-only; this spec intentionally does not promise that the
new timestamp reaches WebSocket clients or disk.

## Questions and assumptions

None. The maintainer explicitly requested the minimal in-memory refresh with no extra
processing. Timestamp validation and liveness persistence remain separate follow-ups.
