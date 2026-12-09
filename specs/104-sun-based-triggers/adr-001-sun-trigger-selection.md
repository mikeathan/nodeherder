# ADR-001: Sun triggers select by timer, never by device payload

Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending | Rules: NH-02, NH-04, BE-02, BE-03

## Context

Spec 068 froze the guard: only a trigger's primary property change (or a
manual run) may start actions, and selection must not widen without updating
that spec. A sun trigger has no device property; its primary input is a
computed instant. The handler lifecycle (`AutomationHandler`
Prepare/Activate/Rollback/Complete) already exists for the enable/disable
scheduler and can own timer chains with the same publish/rollback semantics.

## Decision

1. `SunTrigger.AffectedBy` returns `false` for every device payload. Device
   telemetry can never select it — the guard is narrowed, not widened, and
   spec 068 gains an addendum rather than a revision.
2. Execution paths are exactly two: the sun handler's timer (primary,
   index-specific via `EvaluateScheduledTrigger`) and the existing manual
   run. Both evaluate conditions through the normal `Process` contract.
3. Solar times are computed locally (NOAA fractional-year algorithm, pure
   function). No network, no ephemeris dependency, no weather-integration
   coupling; accuracy target ±2 min (SC-01), ample for household actuation
   alongside user offsets.
4. Hub location is a picked place (search endpoint), stored as label +
   coordinates; no numeric entry, no browser geolocation, no IP lookup.

## Alternatives considered

- Selecting sun triggers from a periodic device-style poll payload:
  rejected — invents a fake primary property and pollutes the dependency
  index; the timer handler is the established owner for clock work.
- Reusing the enable/disable `TimeSchedule` machinery with a synthetic
  daily “HH:MM” start: rejected — sun times drift daily; a fixed 24 h
  repeat would accumulate seasonal error. One-shot re-armed timers compute
  each next occurrence fresh (including after location/timezone changes via
  the existing engine reload).
- Deriving times from the weather integration's sunrise/sunset clocks:
  rejected — couples automations to an optional integration's refresh
  cadence and lacks dawn/dusk; local computation is smaller and offline.

## Consequences

- Spec 068 and `backend/docs/architecture.md` (automation routing) gain
  addenda in this change; any future widening still requires updating them.
- Sun triggers remain inside a host-device automation (identity model
  unchanged; spec 071 owns that decision).
- Missed occurrences are never replayed after downtime (AC-08).
