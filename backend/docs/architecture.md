# Backend Architecture: Device Update Flow

This document describes the lifecycle of an incoming device update payload and how it routes through the system.

## Overview

When a device payload arrives, `DeviceLifetimeService` first updates raw state and
builds a changed-field delta. UI observations, command confirmations, automation input
selection and metric sampling have distinct policies ([spec 012](../../specs/012-sensor-reporting/spec.md),
[category reporting](../../specs/014-category-reporting/spec.md)).

### Ordering (spec 005)

MQTT/HTTP messages enter the ingress lane, then a lane per device, in arrival order.
Different devices may run concurrently. A device's accepted state is visible before
its automation callback. Raw state is authoritative; observation filtering never changes
what a condition or action reads. See `internal/controllers/hub-controller.go` and
`internal/services/device_lifetime.go` for the current contract.

```mermaid
flowchart TD
    A[Device report] --> B[Accept raw state; deduplicate ordinary state]
    B --> C[Changed fields]
    C --> D{Relevant configured automation input?}
    D -->|Yes| E[Evaluate with fresh raw state]
    C --> F[Existing metrics interval sampling]
    F --> G[Eligible measurement history, when enabled]
    B --> H[Minimum change and per-field live interval]
    H --> K[Immediate output or latest-value pending window]
    K --> I[Broadcast UI update and persist device snapshot]
    B --> J[Actual report for pending writable command]
    J --> I
```

### Observations and noisy numeric sensors

`models/settings/reporting_policy.go` resolves output policy from saved configuration.
The same ordered lookup supports live and history intervals: device field, global
field, device category, global category, then immediate. Missing fields inherit; explicit zero means
every change. `liveIntervalByCategory` and `liveIntervalOverrides` control live
output; existing `defaultDebounceByCategory` and `debounceOverrides` control history.
Device category overrides affect only that device; removing an override resumes
inheritance. Individual sensor rules remain more specific than category rules.
There are no sensor-name-specific timing rules. The shared declarative bootstrap
JSON provides 30 seconds for numeric diagnostics and zero for measurements.
The backend file is canonical; `scripts/sync-reporting-defaults.mjs --write` generates
a checked-in frontend-local copy for browser/mock consumers. CI rejects missing or
stale artifacts with `--check`. Frontend builds never import outside their build
context; see the [frontend guide](../../frontend/README.md#shared-reporting-defaults). Missing
live category settings in older configurations are hydrated; explicit empty maps
and zero survive reload. Existing history intervals retain their meaning.

`internal/services/observation_publisher.go` composes numeric delta checks and live
intervals. Within an interval it retains the latest qualifying value per field and
flushes at the original deadline even if reports stop. New reports never postpone
the deadline. A field returning within its minimum-change tolerance cancels its
pending observation, rather than publishing an intermediate spike. Multiple fields
due together share one update. Unknown/invalid values, recovery, binary/enums,
physical events and writable reports bypass interval filtering. Availability changes
remain independent. A delayed update carries the current raw last-seen timestamp.

`models/devices/observation_filter.go` compares with the last published numeric
baseline, so small changes accumulate. Optional `reportingThresholds` resolve device
field then global field; absent means zero. Values use each sensor's native unit.
A link threshold of 10 suppresses 131/134/138 oscillation; 144 is significant relative
to 134 and becomes the baseline when published. There is no automatic unit conversion
or noise learning. Device exceptions cover different units for the same property.

The publisher owns a mutex, one baseline/timestamp per known field, one latest pending
value per delayed field and at most one timer per device. It creates no per-report
workers or timers. Generation tokens reject stale timer callbacks. Output callbacks
run under that mutex and must not re-enter the publisher; they do not run automations
or change raw values. Hub context cancellation closes publication; disable and offline
clear pending output. Configuration edits re-evaluate retained readings with current
policy, preserving the publication-time anchor so unrelated edits cannot lose the
final live value. Existing history sampling is separate and still has no trailing flush.

Cached unchanged writable configuration settings do not force broadcasts. Actuator
measurement echoes retain their existing confirmation behavior. The UI command handler
marks one nonserialized confirmation interest on the requested entity before publishing
a command. Its duration comes from `commandConfirmationTimeoutMs`, resolved from device
override, hub default, then the shared declarative compatibility bootstrap JSON. Only an actual next report consumes it. It neither updates state
optimistically nor retriggers automation for an unchanged value. Expired interests are
inert and own no timers/resources. The frontend reads the same setting for its pending command timer, clears pending
work on a hub reset, and does not retry commands automatically. Settings forms can edit
or remove device timeout overrides without changing source code.

### Device retirement

Successful bridge removal runs on the same friendly-name lane as device reports.
The processor supplies the active name even before a first snapshot reaches storage,
so removal cannot bypass an in-flight Seed. Delayed live callbacks run outside that
lane; the publisher's output mutex fences storage deletion behind any snapshot write.
Only a successful deletion closes publication. Failure preserves the existing service,
monitoring and pending reading and is reported through the existing bridge response.

A lifetime owns a child context. Retirement cancels it, unregisters publisher shutdown
callbacks, stops and joins all availability workers (including previously disabled
workers still exiting), and evicts that exact processor entry and pending creation
queue. Old references cannot be re-enabled or accept reports. Hub cancellation also
cancels the child/monitor contexts. Registry locks never surround persistence or output.
Close/Retire run outside lifetime callbacks; the controller supplies lane ordering.

Repeated removal is safe with existing repositories. Later accepted rediscovery uses
a fresh service, preserving existing device discovery semantics; no permanent blacklist
or tombstone map is retained. Tests use isolated stores, channels and fake clocks;
see [retirement spec](../../specs/016-device-service-cleanup/spec.md).

### Automation routing

Each configured device recipe has an immutable, derived set of primary and condition
input names. The current published generation owns its set; replacement/reload builds a
new one. Unrelated telemetry is rejected before a run context or condition evaluation.
Unknown custom trigger/condition implementations conservatively retain full routing.
`Trigger.AffectedBy` remains authoritative for *selection*: state conditions can re-evaluate on
relevant numeric changes; cached physical events cannot replay on unrelated updates. It reads the
primary name through `Trigger.GetName()`, matching `Device.Evaluate`; selection semantics are
unchanged. Manual runs bypass selection through `Device.EvaluateTrigger`. Filtering UI
observations never filters automation inputs.

Selection is not execution. `Device.Evaluate` starts actions only when the trigger's own primary
property changed. A condition-dependency-only update evaluates conditions (through the first
condition that fails or reports no change) and cancels pending actions on a failing condition,
but never commands a device; allowing it to execute would let a light's own darkening re-trigger
a presence+dark rule and relight it. Only a trigger's primary property (or a manual run) may
start actions — do not widen execution, change `AffectedBy`, or add selection state/caches
without updating [spec 068](../../specs/068-automation-feedback-loop-guard/spec.md) and its
plan. One known exception: the first `Seed` report after a device lane is created forwards the
whole snapshot, so its primary keys read as changed; this is pre-existing restart behaviour,
not a live update path. The deferred manual-override option (Option B) needs its own spec.

Sun triggers (spec 104) are the timer-primary analogue, not an exception to widen by
analogy: `SunTrigger.AffectedBy` is always false, so no device payload can select one; only
the sun handler's computed timer (or a manual run) executes it, through the same condition
gate. Automation recipes persist under `$DATA_DIR/automations` (spec 106), inside the single
deployment-gated writable root.

Integration triggers (spec 131) are the publication-primary analogue, not a widening:
`IntegrationTrigger.AffectedBy` is always false and its composite `<instanceId>/<signal>`
name is excluded from the device dependency index, so no device payload can select or execute
one. A capability-owned signal catalog resolves scalar values (number or enum) from validated
projected resources; missing, stale, disabled, failed and local-read values are ineligible.
After a successful non-local snapshot commit the integration runtime invokes its publication
observer; the controller queues the event onto a bounded FIFO lane keyed by instance and the
engine evaluates enabled matching triggers in order. Each trigger seeds a memory-only baseline
on its first fresh observation without firing, fires once when the typed signal changes and
its conditions pass, and never replays across restart. Conditions and notify placeholders
resolve the triggering instance through the event snapshot overlay and other instances through
current fresh runtime reads; unavailable values fail closed. Integration runs record the
`integration` history origin; manual runs remain `manual`. Device-trigger and sun-trigger
execution paths above are unchanged.

`AutomationEngine.ready` remains the only executable read model. The inventory
(`GetInventory`, spec 107) additionally exposes stored recipes that failed to configure:
a missing host is `missing-device`, another rejection is `unavailable`, and an explicitly
disabled host stays retired and omitted (spec 075). Unready recipes never execute. A
re-target is a guarded move of the same recipe to a replacement host id: it validates every
device-trigger and expose-condition name, forces the moved recipe disabled, writes the new
file before deleting the old one, and rolls back the new generation if the old file cannot
be removed. It does not change the one-recipe-per-device identity model.

Run history (spec 071) is an observational, bounded recorder owned by the engine. When the
controller is given a persistent store, `data/automation-history.db` keeps the newest 100
records per automation (1,000 globally) across restarts using write-behind persistence
(spec 115); recording still never feeds selection, conditions or device state and performs
no disk I/O on the device lane. `Device` records device, manual and sun trigger outcomes
after execution returns. Dependency-only updates record nothing. A success record means the
trigger completed without an execution error, not that a command was published (conditions
may intentionally block actions). Failure frames also feed a deduplicated browser inbox
notification.

### WebSocket fan-out

`ws.WebSocket.Broadcast` is the single fan-out owner. It marshals once, enforces
`maxBroadcastBytes` (larger than the inbound `maxMessageSize`, because a server-generated
metrics result can exceed any client request), snapshots its own session registry and writes
to each valid session's bounded per-client queue. The registry is populated in the connect
callback, before melody starts `writePump`/`readPump`, and removed on disconnect. It is
deliberate: melody sends on its unbuffered register channel and only then runs the connect
callback, so the hub goroutine may not have added the session to its own set yet — a
`melody.Sessions()` snapshot there omitted the session in 2996/3000 probes and dropped the
response to a client's first request. An over-bound frame is rejected and, for a result
request, answered with `operationFailed`, so a pending browser request does not hang;
`WebSocket.Diagnostics()` exposes the counted failures. It never
sends on melody's `hub.broadcast` channel, which is unbuffered and owned by a single hub
goroutine that invokes `errorHandler` synchronously while iterating sessions. A remote log
line from that callback would call `Broadcast` again and wedge the hub permanently — every
later register, unregister and broadcast would block, and logrus would stop writing because
hooks fire before the entry is written. All melody callbacks and the WS request handler
therefore use `utils.LogLocal*` (hook-free); session failures are counted in
`BroadcastDiagnostics` with a bounded local warning. See
[spec 069](../../specs/069-websocket-broadcast-resilience/spec.md).

The `observations` event is a complete snapshot, not a delta. Ingest folds batches into a
capacity-bounded pending map keyed by `(source, identity)` (newest metadata, exact packet count and
a bounded RSSI window) and drains on the publish cadence and at shutdown; a full map drops new keys
and exposes per-source accepted/coalesced/dropped counters. Only re-identifiable stable identities
own aggregates, evidence, classification and decisions; rotating advertisers appear only in the
bounded anonymous `unidentified` summary, and legacy `fam:` rows are not applied (spec 127 ADR-001).
The snapshot carries the active validated range calibration so list, detail, filters and sort
apply per-source receiver offsets consistently.

Its change key has two cadences: structural changes (identity membership, decisions, labels,
classes, source IDs, gate, classification progress, calibration, unidentified summary) publish at
`publishGap`; telemetry-only churn (RSSI, signal windows, packet and diagnostic counters) publishes
at the slower `telemetryGap`. Source names/media/facets and identity kind/vendor/stable are
payload-only, as in the original key. Payload values stay exact, so a consumer that misses a
snapshot still reconverges on the next one.

### System health

`internal/systemhealth` owns the aggregate snapshot behind authenticated
`GET /api/system/health` and the `systemHealth` WebSocket event. The collector reads narrow
sources for the MQTT link (including `bridge/state` and the last `bridge/devices` receipt),
metrics prune outcome, lane queue counters, WebSocket fan-out diagnostics and the integration
runtime. A monitor polls every five seconds and broadcasts only when the operator-visible
signature changes; `loadSystemHealth` answers one correlated request. The snapshot contains no
device names, IDs, values, topics, paths or raw broker errors: the MQTT client records bounded
error categories and the metrics repository reports `prune_failed`, `write_failed` and
`migration_failed` plus process-lifetime write/flush/query/prune counters and the migration state.
Counters are process-lifetime and informational; only current conditions (including a failed
migration) degrade the aggregate. The
Settings → System page and the header indicator consume the same validated snapshot, and the
storage route shares its 30-second cached filesystem report.

Public probes are fixed booleans for container healthchecks (spec 083): `GET /healthz` is
`200 {"status":"ok"}` while HTTP is served, and `GET /readyz` is `200 {"status":"ok"}` only
while the MQTT link is connected, otherwise `503` with `degraded` or `unknown`. They never
read cookies, expose component detail or include version/uptime; that remains on the
authenticated snapshot. `nodeherder -healthcheck` probes `/readyz` without starting the
application. Optional integrations deliberately do not affect readiness.

### Metric sampling

Legacy settings named debounce are leading-edge interval sampling, not a wait for a
quiet period. Category defaults are 60 seconds for measurements and 300 seconds for
diagnostics; binary/enums bypass intervals. Schema measurement fields reach metrics storage when enabled, unless explicitly
excluded. The optional `metricOverrides` map can include/exclude any field, including
fields supplied as diagnostic metadata; device entries override global entries.
Target distance is a measurement even when bridge metadata labels it diagnostic.
Stored diagnostic measurements normalize on load using the same measurement taxonomy
as discovery, preserving readings and explicit overrides. Measurements have no default
live interval or minimum-change suppression; history sampling remains separate.
No past records are backfilled or rewritten.

The interval sampler has no trailing flush: a changed value suppressed inside a window,
followed only by identical reports, can remain absent from history. This limitation is
separate from the live publisher, which does flush the latest eligible reading. Retention and metric timestamp
semantics remain unchanged. See `models/settings/cache.go` for actual legacy precedence.

## Automation reload and failures

The engine's runtime registry contains only configured generations. Storage holds
persisted recipes; loading a recipe does not make it executable. Reads, enabled
checks and triggers keep using the last working generation while replacements are
prepared. Load/configuration/handler/save failures retain it and are logged/returned.
First-load failures remain unavailable. A failed disk scan never implies deletion.

Schedules prepare owned replacements and roll back on failure. Matching time/type
sets preserve the current enabled window (including reordered lists), but callbacks
bind the replacement object. Removed/replaced schedules cancel timers and context
watchers; already committed callbacks may finish against their old generation.
Already accepted actions, including delayed commands, may finish after replacement
or deletion. Reload does not join commands, retry them, or confirm physical state.

Management writes are single-owner: overlapping/re-entrant save/delete requests
return an update-in-progress error; callers may retry after completion. Triggers and
reads do not wait for preparation. Immediate execution errors reach manual callers;
physical/asynchronous failures are logged. Later actions still run if one fails.
An existing trigger whose conditions do not match remains a successful no-op.

Recipe saves sync a staged file, then replace atomically in the same directory,
preserving existing permission bits and valid symlink targets. The configuration
directory must be writable (Compose mounts the directory). This is not a multi-file
transaction or a guarantee against power-loss/directory-metadata corruption.

Observed explicit Z2M source disable overrides failure fallback: remove executable
access before retiring schedules. Cleanup failure is reported and retried on reload,
never restores execution. Persisted recipes remain for successful later re-enable;
already accepted commands remain non-joining. Ordinary configuration/save failures
retain working generations. Disable is observed through existing configure/reload
paths, not new polling. See [FR-20](../../specs/003-backend-race-repair/plan.md).

## MCP integrations (spec 085)

`internal/mcp/integrations` maps saved, sanitized integration instances onto a narrow
read model and registers `list_integrations`, `query_integration` and
`nodeherder://integrations`. The package never imports the integration runtime; the
composition root (`internal/integrations/mcp.go`) copies only ID/name/provider/status,
safe sources, validated public resources and a sanitized error. Saved search inputs,
postcodes, credentials, runs, schedules and operation IDs are not exposed. All methods
are read-only: no refresh, setup or provider HTTP is triggered. Missing/degraded
integrations remove only this optional surface; device tools remain available.
