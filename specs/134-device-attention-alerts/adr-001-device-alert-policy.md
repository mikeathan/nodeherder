# ADR-001: In-memory transition device alerts over the existing dispatcher

Status: Proposed | Date: 2026-12-20 | Spec: [spec.md](spec.md)

## Context

Spec 105 built ntfy delivery, dedupe, bounded telemetry and transition-based
health alerts. Spec 133 made Zigbee2MQTT availability authoritative and exposed
device online/offline transitions through existing device callbacks. The UI
already labels offline devices and low batteries (`<20%`) in Home attention
views, but no backend signal or alert policy exists for devices.

Device processing runs on ordered per-device lanes and must not wait on network
I/O; notification sends are synchronous and bounded at 10 seconds. Device
availability and battery reports are accepted state; UI publication filters
and debounce must not hide transitions that operators need to know about.

## Decision

1. **Default-off opt-in settings.** Extend `hub.notify` with
   `deviceOfflineAlerts` and `deviceBatteryAlerts` booleans defaulting to false
   and preserved additively through the existing config cache, backup and API.
   Existing channels keep sending only what they sent before until an operator
   opts in.
2. **Fixed shared threshold.** Low battery means `<20%` and recovery means
   `>=20%`, matching the frontend's `LOW_BATTERY = 20` policy. No threshold
   setting is added in v1.
3. **Transition state in memory only.** A device-alert watcher keeps per-device
   baselines and episode flags in memory. The first valid observation of each
   hazard and a fixed 5-second startup settle window are silent baselines so
   retained state and availability replay cannot create a false offline alert;
   offline/all-clear recovery alerts send only when the corresponding onset
   alert was queued. Disabling, removing, turning an alert option off, or saving
   notification settings clears state, drops matching pending alerts and
   cancels an in-flight delivery for that scope; hub restart re-baselines. No
   new persistence, migration or replay semantics are introduced.
4. **Observe accepted device snapshots outside delivery.** The controller feeds
   full snapshots from new/updated/accepted-state/availability callbacks plus
   disable/remove resets to the watcher. Observation reads config under the
   watcher lock, updates bounded state and enqueues a message; one hub-owned
   worker drains a bounded queue serially through the existing
   `notify.Dispatcher`, using per-send cancellation and a synchronous hub
   shutdown hook that stops intake and joins the worker.
5. **Reuse existing delivery and UI surfaces.** No new channel, inbox, WS event
   or automation integration. Messages carry sanitized device name and, for
   battery, percentage only. Settings keeps the existing Notifications section
   and presents channel and alert types with shared design-system controls.

## Alternatives

- **Poll device inventory on a timer like the health watcher:** rejected;
  polling misses short transitions, needs access to device internals, and
  cannot distinguish a startup baseline from a real transition cleanly.
- **Evaluate and send synchronously in device callbacks:** rejected; a slow
  ntfy server would stall that device's ordered lane and delay state,
  automations and metrics for up to 10 seconds.
- **Persist alert episode state in a new database/settings field:** rejected;
  device alerts are notification transitions, not device state. Persistence
  adds migration and stale-episode recovery without proven need; startup
  silence is the desired default.
- **Derive alerts in the frontend or add a browser inbox:** rejected; the
  purpose is notification while nobody has the UI open. The browser inbox is
  browser-local and cannot be the source of truth for hub delivery.
- **Make the battery threshold user-configurable now:** rejected for v1;
  the frontend attention labels use a fixed 20% rule. Introducing a backend
  setting without updating every UI surface would make the product contradict
  itself; change the shared policy later if needed.
- **Alert on restored/startup offline devices:** rejected; restarts would spam
  operators with every already-offline device and recovery would be inverted.

## Consequences

- Operators explicitly opt into device alerts; a normal upgrade sends nothing
  new.
- Alert delivery is decoupled from device lanes and bounded. A failed or
  throttled send is visible through existing dispatcher status/counters, and
  the next real transition tries again; no retry queue is added.
- A hub restart forgets alert episodes, so an outage or low battery that
  started before the restart does not re-alert until it recovers and occurs
  again. The 5-second settle window also makes a genuine transition during
  initial startup baseline-only; this is documented in help copy/tests and is
  an accepted trade-off for avoiding retained-replay false alerts.
- A bridge-wide outage remains a system-health alert; per-device offline alerts
  are independent and may also fire when individual devices report offline.
  Batching/coalescing can be added later if real installs show noise.
- No storage schema, export/import format, MQTT contract, automation rule or
  device-control behavior changes.
