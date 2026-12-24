# Spec: Camera lab ONVIF events and PTZ support

ID: 147 | Status: Draft — planning only; no implementation authorized | Owner: agent draft for maintainer review | Updated: 2026-12-24
Constitution: parent 1.0.0 (proposed) | Components: `experiments/camera-lab` (standalone Go lab + embedded HTML)

## Problem, scope, exclusions

### Problem

The standalone Camera Lab currently detects motion by continuously sampling the
camera's JPEG RTSP profile (`/stream8`) and comparing grids. That works without
camera cooperation, but it keeps a stream decode/compare loop running and adds
detection latency.

Live probing of the validation Tapo C250 (firmware `1.2.3 Build 260518
Rel.23495n`) on 2026-12-24 established:

- ONVIF **WS-BaseNotification push subscriptions work** when detection is
  enabled. A real movement test delivered `CellMotionDetector/Motion`,
  `VideoSource/MotionAlarm` and `PeopleDetector/People` notifications with
  phone notifications disabled in the Tapo app.
- One HTTP `Notify` body can contain multiple `NotificationMessage` entries,
  repeated true values occur while a person moves, and message `UtcTime` was
  stale/frozen in observed notifications. Receipt time is the reliable clock.
- ONVIF **PullPoint is unusable** on this firmware (subscription accepts, but
  `PullMessages` closes connections; unauthenticated requests return
  `NotAuthorized`). Push with a local callback is the workable mechanism.
- **PTZ is supported** (pan/tilt only, absolute/relative/continuous moves,
  up to 8 presets and preset tours; no zoom, no presets configured initially).
  The camera's "Smart Motion Tracking" auto-tracking is a Tapo app feature, not
  an ONVIF capability observed in the service.
- **Privacy shutter and privacy masks are not exposed through ONVIF** (Imaging
  exposes only brightness/saturation/contrast/sharpness; Media2/privacy-mask
  operations are unsupported). No vendor service is advertised.
- The push callback requires a lab-host endpoint reachable from the camera,
  which the current loopback-only lab server does not provide.

The lab therefore needs an explicit, opt-in native ONVIF trigger path, PTZ
controls for when they are useful, and safe behaviour when the user later
enables Tapo auto-tracking.

### Outcome

- An operator can opt into ONVIF native events instead of continuous JPEG
  motion sampling; when healthy, motion/people notifications trigger the
  existing event/snapshot/detector workflow with edge debouncing and a
  fallback to the existing pixel detector when the subscription fails.
- The lab can show and control supported ONVIF PTZ pan/tilt and presets without
  losing the current default loopback-only, pixel-motion behaviour.
- Camera movement (lab-issued PTZ or camera-initiated auto-tracking) does not
  create false or feedback-loop event storms; the lab surfaces when the view is
  moving/unsettled.
- Existing users who do not enable ONVIF events keep current behaviour and no
  new exposed listener is opened by default.

### Scope

In scope:

- Add optional ONVIF event subscription/client state with bounded callback
  endpoint, credential-redacted diagnostics, renewal/backoff and fallback.
- Parse allowlisted ONVIF event topics, multiple messages per `Notify`, source
  rule/hints and boolean data; ignore unknown topics safely; use receipt time.
- Optional ONVIF primary trigger mode for the lab motion/event pipeline, with
  existing pixel sampling as fallback and default unchanged.
- PTZ capability/status and manual pan/tilt/stop/preset controls (set, go to,
  remove; up to device-reported 8); no zoom controls.
- Motion suppression/stability handling for lab-issued PTZ moves and a defined,
  manually validated handling path for camera-initiated auto-tracking movement.
- Status/diagnostics in the lab page and logs, README/config docs, unit/fake
  tests and a separately scoped live-camera validation procedure.
- Discover camera-advertised/configured native event capabilities at runtime
  (not C250-hardcoded), and consume verified person/pet/tamper/zone/Tapo smart
  event hints when available as triggers/hints for local verification, with
  provenance and safe diagnostics for unsupported/unknown events.

Exclusions:

- No NodeHerder backend/frontend integration and no spec 135 implementation.
- No Tapo cloud/vendor API, account login or notification changes.
- No ONVIF privacy shutter/privacy-mask controls (not supported on the tested
  firmware); no Media2 implementation.
- No device automation/actions from native events; line-crossing, intrusion,
  pets and Tapo smart events must be verified as configured/delivered before
  they influence lab state. Advertised-but-unconfigured topics remain
  diagnostics-only until verified.
- No automatic control of Tapo Smart Motion Tracking (not exposed via ONVIF);
  auto-tracking support means tolerating/suppressing its effects, not toggling
  it.
- No multi-camera supervision, recording clips, audio capture/upload or
  production security model changes in this spec. Consuming camera-reported
  smart-event metadata does not enable audio capture or persistence.

## Scenarios and acceptance

### US-05 — Discover and use available camera-native smart signals (priority P2)

Independent verification: fake SOAP/notification fixtures with multiple
capability profiles; an authorized live discovery capture with the test camera
(each feature toggled explicitly, no routine device test).

- AC-01: Given a camera advertises ONVIF event topics/rules, when the lab
  probes/subscribes, then diagnostics distinguish advertised topics, currently
  configured analytics modules/rules, and actually received notifications; the
  mapping is data-driven rather than assuming the C250 topic set.
- AC-02: Given a verified native `PeopleDetector/People` signal arrives, when
  it is used, then it triggers/immediately checks the existing local person
  detection/presence path as a hint with provenance; it is not presented as a
  local box/confidence until local detection confirms it.
- AC-03: Given a verified native pet/animal smart signal becomes available
  (e.g. through a documented Tapo event payload discovered during the
  authorized capture), when it arrives, then it triggers local pet/object
  verification and is stored as a native hint; if the camera only advertises
  an unknown event value, it is logged as a bounded diagnostic and ignored.
- AC-04: Given tamper, line-crossing, intrusion or other verified smart events
  are configured on the camera, when they arrive, then they are recorded as
  camera-reported native signals with source/topic/rule provenance and can
  trigger local snapshot/detection or pause view-dependent insights
  appropriately; they never directly actuate devices.
- AC-05: Given a camera lacks a feature or sends no notifications for it, when
  the lab UI/diagnostics shows capability status, then unsupported or
  unverified signals are shown as unavailable/diagnostics-only and local
  detection remains the authoritative source.

### US-01 — Opt-in native ONVIF event subscription and diagnostics (priority P1)

Independent verification: Go unit tests with fake callback/event fixtures and
an authorized manual C250 check; routine tests use no household device.

- AC-01: Given ONVIF events are disabled (default), when the lab starts, then
  no callback port is opened and pixel motion behaviour is unchanged.
- AC-02: Given ONVIF events are enabled with a reachable callback URL, when the
  subscription is created, then the lab reports `subscribed` with subscription
  expiry and renews/re-subscribes before expiry with bounded backoff on failure.
- AC-03: Given a valid ONVIF `Notify` containing multiple `NotificationMessage`
  entries, when it arrives, then each allowlisted message is processed and the
  event state reflects the newest receipt; repeated true values do not create
  duplicate triggers.
- AC-04: Given malformed XML, oversized body, wrong content type, unknown
  topic, unknown rule or an unexpected source address, when a callback request
  arrives, then it is rejected/ignored with bounded diagnostics and no state
  change or secret log output.
- AC-05: Given the subscription breaks or expires, when the lab cannot renew,
  then the UI/status shows a bounded degraded/error state, the camera remains
  usable, and pixel motion fallback resumes automatically when native mode is
  configured.
- AC-06: Given native events are enabled, when the lab UI shows the trigger
  status, then it distinguishes `disabled`, `subscribed/waiting for first
  notification`, `native active` (with last notification time), and
  `pixel fallback` with the sanitized reason; a merely accepted subscription
  MUST NOT be shown as proven native delivery before a notification is
  received.

### US-02 — Native motion trigger drives the existing event workflow (priority P1)

Independent verification: Go tests in the lab package with controlled clock,
fake ONVIF client and fake callback; manual C250 procedure is separate.

- AC-01: Given native mode is selected and the subscription is healthy, when
  motion transitions to active (`IsMotion=true` or `MotionAlarm State=true`),
  then one lab event is started with source `onvif`, a snapshot/detection burst
  is scheduled, and continuous JPEG sampling is not required while healthy.
- AC-02: Given repeated active notifications arrive while movement continues,
  when they are processed within the active window, then they refresh last-seen
  state without starting another event or duplicate detector burst.
- AC-03: Given motion transitions to inactive and remains inactive through the
  configured settle/off delay, when the transition is accepted, then the event
  ends; `UtcTime` from the camera is never used to order or close the event.
- AC-04: Given `PeopleDetector/People` active arrives, when it coincides with
  motion, then it records a bounded person hint/diagnostic and does not create
  an extra event; it may trigger a person-detection burst only while no active
  event exists.
- AC-05: Given native mode is selected but the subscription is not healthy,
  when motion occurs, then the lab falls back to the existing pixel sampler and
  clearly reports degraded/fallback status.

### US-03 — Manual PTZ and preset controls (priority P2)

Independent verification: Go fake SOAP PTZ service tests and an authorized
manual C250 check; no routine tests move the household camera.

- AC-01: Given the camera advertises PTZ, when the lab opens the PTZ panel, then
  it shows pan/tilt availability, current position/status when available, and
  existing presets; when PTZ is unsupported it shows a clear disabled state.
- AC-02: Given a PTZ-capable camera, when the operator sends pan/tilt move,
  stop, set preset, go-to preset or remove preset, then the lab sends the
  corresponding bounded ONVIF request and reports success/failure without
  exposing credentials.
- AC-03: Given the camera reports a preset limit, when creating a preset, then
  the limit is enforced (observed C250 limit: 8); no zoom operation is offered
  when no Zoom space is advertised.
- AC-04: Given a mutation comes from an unauthenticated/unauthorized or
  cross-origin request, when it reaches a PTZ or event-control route, then it
  is rejected using the existing lab auth/CSRF mutation guard.
- AC-05: Given the operator moves the camera through the lab, when motion
  notifications or pixel differences arrive during the movement and settle
  window, then camera movement is not treated as a new household motion event.

### US-04 — Auto-tracking safety when enabled later (priority P2)

Independent verification: unit tests for movement/settle guard; manual check
with Tapo auto-tracking enabled is pending and separately authorized.

- AC-01: Given Tapo auto-tracking is enabled and the camera changes view, when
  camera position or scene-change evidence indicates movement, then the lab
  marks the view moving/unsettled and suppresses trigger creation until stable.
- AC-02: Given the camera settles after an auto-tracking move, when new motion
  or person events arrive, then normal trigger behaviour resumes with a bounded
  settle delay.
- AC-03: Given the camera auto-tracks, then the lab does not attempt to disable
  or fight tracking through unsupported ONVIF operations, and saved posture or
  zone calibrations that depend on a fixed view are reported as potentially
  stale rather than silently trusted.
- AC-04: Given auto-tracking remains disabled, when the lab runs, then the
  guard has no effect on ordinary pixel/native events beyond the configured
  settle values.

## Requirements and success

- FR-01: Add opt-in native ONVIF event configuration with safe defaults; no
  callback listener is opened unless explicitly configured. Acceptance: US-01
  AC-01, AC-02, US-04 AC-04.
- FR-02: Create and renew a WS-BaseNotification push subscription using the
  existing encrypted camera credentials and service endpoint discovery; bound
  all network operations and retry with backoff. Acceptance: US-01 AC-02, AC-05.
- FR-03: Validate callback requests and payloads before state changes; reject
  unsupported sources/content/sizes/topics; log sanitized diagnostics only.
  Acceptance: US-01 AC-03, AC-04.
- FR-04: Parse all `NotificationMessage` entries in one `Notify`, allowlist
  motion/person/motion-alarm topics and boolean data, ignore unknown topics,
  and use local receipt time for ordering. Acceptance: US-01 AC-03, US-02
  AC-01, AC-02, AC-03.
- FR-05: Provide native primary trigger mode that starts/ends existing lab
  events and schedules detection without continuous JPEG polling, with
  automatic fallback to pixel motion when native is unhealthy. Acceptance:
  US-02 AC-01 through AC-05.
- FR-06: Expose supported PTZ reading and manual controls behind existing
  authentication/CSRF mutation protection, with preset-limit enforcement and
  no unsupported zoom UI. Acceptance: US-03 AC-01 through AC-04.
- FR-07: Suppress motion-triggered events during lab-issued PTZ movement and
  settle; detect/handle camera-initiated auto-tracking movement conservatively
  and mark view-dependent calibration as stale. Acceptance: US-03 AC-05, US-04
  AC-01 through AC-03.
- FR-08: Show distinct trigger states (`disabled`, waiting for first
  notification, native active with last receipt time/topic, pixel fallback
  with reason), subscription state, capability matrix, native-signal status,
  PTZ state and sanitized diagnostics/logs in the lab UI; update
  README/config examples. Acceptance: US-01 AC-02, AC-05, AC-06, US-03 AC-01,
  US-05 AC-01, AC-05.
- FR-09: Discover available ONVIF event topics, configured analytics
  modules/rules and observed native notification values at runtime; do not
  hardcode one camera model/firmware, and keep unknown/unconfigured entries
  diagnostics-only. Acceptance: US-05 AC-01, AC-03, AC-05.
- FR-10: Use verified native person/pet/other smart signals as bounded hints
  or triggers for local detection/insight paths with explicit provenance,
  preserving local verification authority and existing local fallbacks; no
  direct device actuation. Acceptance: US-02 AC-04, US-05 AC-02 through AC-05.
- NFR-01: Native mode MUST not add continuous neural inference or continuous
  JPEG decoding while the subscription is healthy; no new third-party Go
  dependency is required for XML/SOAP/HTTP. Fallback must preserve current
  pixel behaviour.
- NFR-02: Credentials and callback tokens MUST never be returned by APIs,
  written to logs/events or committed in examples; callback listeners are
  opt-in, source-IP/path-token guarded where feasible and body/timeout bounded.
- NFR-03: All new background workers/subscriptions/listeners MUST have
  context-owned lifecycle, bounded queues/retries, graceful shutdown and race
  tests; optional features MUST NOT break existing lab startup and device
  paths.
- NFR-04: Routine verification MUST use fake ONVIF/callback fixtures; live
  camera tests remain separately authorized manual validation and MUST NOT be
  run against household devices in CI.
- SC-01: On the authorized C250 check, after implementation, a moving person
  produces one lab event from ONVIF motion, the event ends after stillness,
  subscription renewal survives beyond the initial expiry, and disabling the
  subscription restores pixel fallback.
- SC-02: PTZ panel supports a reversible pan/tilt test and one preset round
  trip when authorized, reports no-zoom correctly, and a lab-issued move does
  not create a motion event during its settle window.
- SC-03: Existing `experiments/camera-lab` Go tests, `go vet` and race checks
  pass; no default configuration exposes a callback listener.
- SC-04: Capability discovery with fake profiles and an authorized C250 check
  identifies advertised versus configured signals; verified person and any
  discovered pet smart signal act as hints that trigger local verification
  without replacing local boxes/confidence, while unknown/unconfigured signals
  stay diagnostics-only.

## Entities and external interfaces

- **ONVIF event subscription state**: enabled/configured, callback URL (host
  facing; token not logged), subscription reference/expiry, state, last
  receipt/event time, last sanitized error; exposed in lab status only.
- **Allowlisted notification**: known topics such as
  `CellMotionDetector/Motion`, `VideoSource/MotionAlarm`,
  `PeopleDetector/People`, tamper/line-cross/intrusion/Tapo smart events when
  verified; source rule/source tokens, typed data value (boolean/string), local
  received timestamp; camera `UtcTime` is diagnostic-only. Unknown topics or
  unverified smart values are recorded only as bounded diagnostics.
- **Native signal/provenance**: a native hint attached to an event or
  status (topic, rule/source, mapped label/value, local received time) is kept
  distinct from local detector boxes/confidence and pose measurements; event
  files tolerate the extra fields and old files load unchanged.
- **Native motion state**: active/inactive state machine with settle delay,
  last-seen; feeds existing event creation whose `source` is `onvif` (the
  lab event schema already reserves a future `onvif` source and must preserve
  existing `motion`/`manual` files).
- **PTZ capability/status**: node/config/space support, profile token,
  pan/tilt position, preset token/name list, bound operations; no zoom fields
  unless a future device advertises them.
- **Callback endpoint**: opt-in HTTP listener, unguessable path/config token,
  POST-only XML payloads, source/IP validation, body limit and timeout; not
  part of the authenticated browser API surface.
- **Configuration**: opt-in native event mode/callback/listen settings and PTZ
  settle/suppression settings; defaults keep pixel-only loopback behaviour.
  Exact variable names are finalized in implementation, documented in
  `.env.example`/README and backward-compatible with existing `.env` and
  `settings.json`.

## Questions and assumptions

- Q1: Is the opt-in callback listener acceptable on the lab host LAN (camera
  must reach it), with path token + source-IP restriction? Assumption: yes,
  disabled by default; otherwise native events remain unavailable on firmware
  with broken PullPoint. **Blocks:** callback implementation details, not
  planning.
- Q2: What exact evidence reliably identifies camera-initiated auto-tracking
  movement? Observed PTZ `MoveStatus` is `UNKNOWN` on the C250, so the plan
  assumes a conservative combination of PTZ position sampling (if consistent),
  global-scene-change rejection and settle delay, validated manually while
  auto-tracking is enabled. **Blocks:** enabling auto-tracking trigger mode by
  default; manual-check requirement remains.
- Q3: Should native `PeopleDetector/People` become a persisted event category
  or remain a detection hint until accuracy is measured? Assumption: hint only
  in this increment to avoid duplicate/false events; **blocks:** any future
  people-event schema change, not native motion trigger.
- Q4: Are presets/tours expected, or only manual pan/tilt? Observed device
  reports preset/preset-tour support; assumption: implement presets and
  pan/tilt/stop first, preset tours deferred. **Owner:** maintainer/lab user.
- Q5: Which Tapo per-feature settings (Person, Pet, Vehicle, Line-crossing,
  Intrusion, Tamper, baby cry/abnormal sound, TPSmartEvent) emit which ONVIF
  notification topic/source/data values on this firmware? Only motion,
  MotionAlarm and People were observed in the initial test; TPSmartEvent and
  other topics were advertised without verification. **Owner:**
  implementer/authorized live discovery capture; **blocks:** final smart-event
  value mapping, not generic capability diagnostics or motion/person support.
