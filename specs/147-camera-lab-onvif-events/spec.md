# Spec: Camera lab ONVIF events and PTZ support

ID: 147 | Status: Implemented in the lab, fake-camera tests only; live checks pending | Owner: agent draft for maintainer review | Updated: 2026-12-24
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
- ONVIF **PullPoint does not work** on this firmware (subscription accepts, but
  `PullMessages` closes connections, also with WS-Addressing headers;
  unauthenticated requests return `NotAuthorized`). Push with a local callback works.
- A second capture showed `false` for motion, alarm and people, but one was missing,
  and line crossing sent only `true` (see the plan).
- **PTZ is advertised and readable** (pan/tilt only, absolute/relative/continuous
  moves, up to 8 presets and preset tours; no zoom, no presets configured
  initially). No move or preset change was issued, so control is unproven.
  The camera's "Smart Motion Tracking" auto-tracking is a Tapo app feature, not
  an ONVIF capability observed in the service.
- **Privacy shutter and privacy masks are not exposed through ONVIF** (Imaging
  exposes only brightness/saturation/contrast/sharpness; Media2/privacy-mask
  operations are unsupported). No vendor service is advertised.
- A push callback requires a lab-host endpoint reachable from the camera,
  which the current loopback-only lab server does not provide.

Two facts from outside the probe shape the scope:

- The camera is sold with on-device motion, person, pet, vehicle, line-crossing
  and tamper detection, and in some regions baby-cry/abnormal-sound detection
  ([C250 specs](https://tapo.com/uk/product/tapo-c250-security-camera/specs/)).
  The lab repeats part of that work with YOLOX on the host.
- Home Assistant already parses Tapo ONVIF events and identifies them by the
  **data item name**: `IsPeople`, `IsPet`, `IsVehicle`, `IsLineCross`,
  `IsTamper`, `IsIntrusion`
  ([2025.6.0 parsers](https://github.com/home-assistant/core/blob/2025.6.0/homeassistant/components/onvif/parsers.py)).
  This is evidence from other Tapo models, not from this C250. For the C520WS,
  TP-Link is reported to say that pets and vehicles arrive only as plain motion
  ([forum thread](https://community.tp-link.com/en/home/forum/topic/853010)).

The lab therefore needs an opt-in path that lets the camera do the detection it
already does, keeps local processing for what the camera cannot do, offers PTZ
controls, and behaves safely if the user later enables Tapo auto-tracking.

### Outcome

- Work the camera already does is not repeated on the host: camera motion replaces
  continuous frame comparison and, for labels the operator chooses to trust, camera
  person/pet/vehicle results replace local object detection. The saving is measured,
  not assumed.
- Local processing remains for what the camera does not report: boxes, cat versus
  dog, named zones, posture, gestures, rest and exercise.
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

- Add optional ONVIF event subscription/client state with, if push is used, a
  bounded callback endpoint, credential-redacted diagnostics, renewal/backoff and fallback.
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
  (not C250-hardcoded), and consume person/pet/vehicle/tamper/line/
  intrusion signals with provenance and safe diagnostics for unknown events.
- Staged offload: compare camera and local results side by side (shadow mode),
  then let the operator trust individual camera labels so that no local object
  detection runs for them.
- Keep privacy masks, zones and posture calibration correct when the view moves.

Exclusions:

- No NodeHerder backend/frontend integration and no spec 135 implementation.
- No Tapo cloud/vendor API, account login or notification changes.
- No ONVIF privacy shutter/privacy-mask controls (not supported on the tested
  firmware); no Media2 implementation.
- No device automation/actions from native events; line-crossing, intrusion,
  pets, vehicles and other smart events must be observed on this camera before
  they influence lab state. Advertised-but-unconfigured topics remain
  diagnostics-only until verified.
- No automatic control of Tapo Smart Motion Tracking (not exposed via ONVIF);
  auto-tracking support means tolerating/suppressing its effects, not toggling
  it.
- No camera sound events (baby cry, abnormal sound), SD-card recordings or clips:
  no ONVIF route to them was found on this firmware.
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
- AC-02: Given a native person signal arrives, when it is used, then it is stored
  and shown as "reported by camera", separate from local results, and is never
  shown as a local box or confidence. Whether a local check also runs follows
  US-06.
- AC-03: Given a native pet or vehicle signal has been observed on this camera,
  when it arrives, then the same rule applies; a pet stays "pet" and is never
  shown as cat or dog without local detection. An unknown item name is counted in
  a bounded diagnostic and otherwise ignored.
- AC-04: Given tamper, line-crossing, intrusion or other verified smart events
  are configured on the camera, when they arrive, then they are recorded as
  camera-reported native signals with source/topic/rule provenance and can
  trigger local snapshot/detection or pause view-dependent insights
  appropriately; they never directly actuate devices.
- AC-05: Given a camera lacks a feature or sends no notifications for it, when
  the lab UI/diagnostics shows capability status, then unsupported or
  unverified signals are shown as unavailable/diagnostics-only and local
  detection remains the authoritative source.

### US-06 — Let the camera replace local detection (priority P1)

Independent verification: Go tests with fake signals and a counting fake detector;
an authorized side-by-side measurement on the lab camera.

- AC-01: Given shadow mode, when the camera and the pixel path both observe the
  scene, then events and insights behave exactly as in pixel mode, and the lab
  reports per label how often both, only the camera, or only the lab saw it, plus
  the delay between them.
- AC-02: Given native mode and a label that is not trusted (the default), when the
  camera reports it, then local detection verifies it and both results are kept.
- AC-03: Given a trusted label, when the camera reports it, then the event shows
  the camera's label and no object detection starts for that event afterwards; none
  runs at all if the label arrives within the short wait after motion. An untrusted
  signal in the same event still gets its check. Settings state the tradeoff: such
  an event has no boxes and does not say whether a cat or dog was also there.
- AC-04: Given person is trusted and presence is enabled, when the camera reports a
  person, then presence becomes `Present` without a local check. Camera silence
  alone MUST NOT set `Absent`, because a person sitting still may produce no
  notification; a local check decides that. While zones are configured or the
  detector looks for pets, the shared local check keeps its normal pace, because the
  camera gives neither zone names nor cat/dog results; the saving then applies to
  events only.
- AC-05: Given native mode is delivering and nothing moves, when presence, pets or
  pose insights are enabled, then they stay in their quiet pace. Pausing the pixel
  sampler MUST NOT make them run more often than in pixel mode.
- AC-06: Given native mode falls back to pixel, when a trusted label is involved,
  then local detection covers it again until native delivery recovers.
- AC-07: Given any mode, when the operator opens the status, then object-detection
  and pose inferences are counted per consumer, so modes can be compared over the
  same period.

### US-07 — Same lab, different cameras (priority P1)

Independent verification: Go tests with fake cameras of three levels: full signals,
motion only, no ONVIF events.

- AC-01: Given any camera, when the lab decides who does a job, then it decides per
  feature (motion, person, pet, vehicle, line crossing, intrusion, tamper), from what
  that camera has actually sent, never from its model name.
- AC-02: Given a feature set to `auto` (the default), when the camera's signal has been
  received and trusted, then the camera does it; otherwise the lab does it locally if it
  can; otherwise the feature is shown as not available on this camera.
- AC-03: Given a camera that sends motion only, when native mode is on, then its motion
  starts events and local detection still finds people and pets.
- AC-04: Given a camera without usable ONVIF events, when the lab runs, then everything
  works as in pixel mode, without errors or missing local features.
- AC-05: Given the camera address changes or the device information shows another camera,
  when the lab connects, then received and trusted signals are learned again.
- AC-06: Given the operator sets a feature to `local`, when the camera also reports it,
  then the local result is used.
- AC-07: Given any feature, when the operator opens the status, then it shows who does it
  now (camera, local or unavailable) and why.

### US-08 — Exercise results that can be trusted (priority P2)

Added on 2026-12-24 at the user's request, from the
[exercise research](research-face-exercise.md). Independent verification: Go tests with a
calculated person; no camera.

- AC-01: Given squat, lunge or deadlift, when the page explains the position, then it asks
  for a side view, because the joint angle is measured in the flat picture.
- AC-02: Given a running session of an exercise with a required view, when the person stands
  otherwise, then the page says how to turn. Counting is not blocked.
- AC-03: Given a counted repetition, when it is stored, then its duration runs from leaving
  the start position to being back in it, not only from the lowest point.
- AC-04: Given a movement that goes most of the way and returns, when it is not counted,
  then the page says so.
- AC-05: Given stored workouts, when event retention changes or expires events, then the
  workouts stay. They have their own retention, one year by default.
- AC-06: Given workouts of several weeks, when the history is open, then it shows repetitions
  or best hold per week for the chosen exercise.

### US-01 — Opt-in native ONVIF event subscription and diagnostics (priority P1)

Independent verification: Go unit tests with fake callback/event fixtures and
an authorized manual C250 check; routine tests use no household device.

- AC-01: Given ONVIF events are disabled (default), when the lab starts, then
  no callback port is opened and pixel motion behaviour is unchanged.
- AC-02: Given ONVIF events are enabled and the camera and lab can reach each other
  as the chosen transport needs, when the subscription is created, then the lab reports `subscribed` with subscription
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
- AC-07: Given an accepted subscription without any notification yet, when motion
  occurs, then pixel sampling is still running and records it. Pixel sampling
  pauses only after delivery is proven.
- AC-08: Given delivery was proven earlier, when the picture repeatedly changes
  while the camera stays silent, then the lab reports missing notifications and
  returns to pixel sampling.
- AC-09: Given the lab stops, changes mode or resubscribes, when it ends a
  subscription, then it unsubscribes at the camera (best effort, bounded time);
  after a crash the leftover subscription expires by itself within its short lease.
- AC-10: Given a message marked `PropertyOperation="Initialized"`, when its value is
  active, then it counts as a detection, but after a resubscription it continues an
  event that is still open rather than creating another; when inactive it only updates
  state. Either way it proves delivery.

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
- AC-03: Given an active event, when the camera reports inactive for the settle
  delay, **or** sends no further active message for the hold time, then the event
  ends. Ending never depends on receiving `false`; `UtcTime` from the camera is
  never used to order or close it.
- AC-04: Given a person signal arrives, when an event is open, then it is attached
  to that event without creating another; when no event is open, it opens one.
  Messages in one `Notify` are applied together, so motion plus person is one
  event with at most one detection burst.
- AC-05: Given native mode is selected but the subscription is not healthy,
  when motion occurs, then the lab falls back to the existing pixel sampler and
  clearly reports degraded/fallback status.
- AC-06: Given a native event is open, when it needs a picture, burst frames or a
  repeat check, then the lab opens the JPEG stream for the event only and closes it
  afterwards; the cooldown, five-minute split and repeat-check pacing match pixel
  events.
- AC-07: Given privacy masks are set, when the camera reports motion that may lie
  only inside a masked area, then the event is recorded without claiming a
  location, stored pictures stay masked, and the UI/README explain that camera
  activity zones, set in the Tapo app, are the way to exclude that area.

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
- AC-06: Given any continuous move, when it is sent, then it carries an explicit
  short timeout (at most 2 s, renewed while the control is held); releasing the
  control, losing the page or stopping the lab sends Stop. The camera's own default
  of 180 s MUST NOT be relied on.
- AC-07: Given camera control or the auto-tracking flag is enabled and masks, zones
  or posture calibration were made for a reference view, when the camera is known to be away from it or its position is unknown after a
  move, then no picture is stored while masks are set, zone names are withheld and
  posture is reported as not calibrated for this view. Returning to the reference
  view restores them. This covers event pictures, manual captures and snapshot
  downloads, in pixel mode too.
- AC-08: Given masks, zones or calibration exist without a saved reference view, when
  the operator enables camera control, then the lab asks them to confirm that the
  current view is the right one and offers no movement until they do. After a
  restart the view counts as unknown until the position is read.

### US-04 — Auto-tracking safety when enabled later (priority P2)

Independent verification: unit tests for movement/settle guard; manual check
with Tapo auto-tracking enabled is pending and separately authorized.

- AC-01: Given Tapo auto-tracking is enabled and the camera changes view, when
  camera position or scene-change evidence indicates movement, then the lab
  marks the view moving/unsettled and motion alone creates no event until stable.
  A camera person/pet/vehicle signal still does, marked "view moving": tracking
  moves the camera because it is following a subject.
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
- FR-02: Create and renew an ONVIF event subscription (push, since PullPoint does
  not work on this firmware) using the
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
  US-02 AC-01 through AC-07.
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
- FR-10: Store native person/pet/vehicle/tamper/line/intrusion signals with
  explicit provenance, separate from local results. An untrusted label is verified
  locally; a trusted one replaces local object detection. No direct device
  actuation. Acceptance: US-02 AC-04, US-05 AC-02 through AC-05, US-06 AC-02,
  AC-03, AC-06.
- FR-11: Provide a shadow mode that compares camera and local results without
  changing behaviour. Acceptance: US-06 AC-01.
- FR-12: Feed camera activity to the shared scene-activity signal that paces
  presence and pose, and use a trusted person signal for presence. Acceptance:
  US-06 AC-04, AC-05.
- FR-13: Prove and keep checking delivery before relying on it. Acceptance: US-01
  AC-07, AC-08, AC-10.
- FR-14: Release camera subscriptions. Acceptance: US-01 AC-09.
- FR-15: Tie masks, zones and posture calibration to a reference view and fail
  closed for stored pictures. Acceptance: US-03 AC-07, AC-08, US-04 AC-03.
- FR-16: Bound every continuous camera movement in time. Acceptance: US-03 AC-06.
- FR-18: Choose camera, local or unavailable per feature from observed capability, and
  show the choice. Acceptance: US-07 AC-01 through AC-07.
- FR-17: Count object-detection and pose inferences per consumer. Acceptance:
  US-06 AC-07.
- FR-19: Ask for, and check, the view an exercise can be measured from. Acceptance: US-08
  AC-01, AC-02.
- FR-20: Time whole repetitions and explain movements that were not counted. Acceptance:
  US-08 AC-03, AC-04.
- FR-21: Keep workouts independently of events and summarize them per week. Acceptance:
  US-08 AC-05, AC-06.
- NFR-01: While native delivery is proven, the lab MUST NOT compare frames
  continuously (the slow delivery check excepted) and MUST NOT run more
  object-detection or pose inferences than pixel mode does for the same scene. The
  JPEG stream may stay open only while an event, a viewer or an enabled insight
  needs it, plus one short single-frame session per delivery check. No new third-party Go dependency. Fallback must preserve current pixel
  behaviour.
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
  identifies advertised versus configured versus observed signals; unknown or
  unobserved signals stay diagnostics-only.
- SC-05: Pixel and native mode are each measured on the lab camera for a quiet
  period and for a scripted walk-through of equal length. The record gives lab and
  detector-container CPU (`/api/metrics`), inferences per consumer and JPEG stream
  open time. Pass: native uses no more inferences than pixel in either period and,
  with person trusted, no event detection starts after the person label arrives. The measured
  saving is reported as found; no figure is promised here.
- SC-06: Shadow mode has recorded at least 30 person events before the README
  recommends trusting the person label, with the agreement counts shown.

## Entities and external interfaces

- **ONVIF event subscription state**: enabled/configured, callback URL (host
  facing; token not logged), subscription reference/expiry, state, last
  receipt/event time, last sanitized error; exposed in lab status only.
- **Allowlisted notification**: known topics such as
  `CellMotionDetector/Motion`, `VideoSource/MotionAlarm`,
  `PeopleDetector/People`, tamper/line-cross/intrusion/Tapo smart events. The kind
  is decided by the data item name (`IsMotion`, `State`, `IsPeople`, `IsPet`,
  `IsVehicle`, `IsTamper`, `IsLineCross`, `IsIntrusion`) under an allowlisted
  topic family, because Tapo firmwares publish the same signal under different
  topics; source rule/source tokens, typed data value (boolean/string), local
  received timestamp; camera `UtcTime` is diagnostic-only. Unknown topics or
  unverified smart values are recorded only as bounded diagnostics.
- **Native signal/provenance**: a native signal attached to an event or
  status (topic, rule/source, mapped label/value, local received time) is kept
  distinct from local detector boxes/confidence and pose measurements; event
  files tolerate the extra fields and old files load unchanged.
- **Native motion state**: active/inactive state machine with settle delay,
  last-seen; feeds existing event creation whose `source` is `onvif` (the
  lab event schema already reserves a future `onvif` source and must preserve
  existing `motion`/`manual` files).
- **Trusted labels**: the operator's list of camera labels accepted without a local
  check; empty by default, editable in Settings, stored in `settings.json`.
- **Reference view**: the pan/tilt position (and preset, if one is saved) for which
  masks, zones and posture calibration are valid.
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

Q1, Q6, Q7 and Q8 are settled; the rest have a default to proceed with.

- Q1 (**accepted** by the maintainer in chat, 2026-12-24): Is the opt-in callback listener acceptable on the lab host LAN (camera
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
  or remain a detection hint until accuracy is measured? **Proposed, for maintainer
  review:** it is stored on the motion event as a camera-reported label and may
  replace local detection once trusted (US-06). No separate people-event category.
- Q4: Are presets/tours expected, or only manual pan/tilt? Observed device
  reports preset/preset-tour support; assumption: implement presets and
  pan/tilt/stop first, preset tours deferred. **Owner:** maintainer/lab user.
- Q5: Which Tapo per-feature settings (Person, Pet, Vehicle, Line-crossing,
  Intrusion, Tamper, baby cry/abnormal sound, TPSmartEvent) emit which ONVIF
  notification topic/source/data values on this firmware? Only motion,
  MotionAlarm and People were observed in the initial test. Home Assistant's
  parsers give expected item names for all but the sound events, so fixtures and
  parsing can be built now; the capture confirms which ones this camera sends. **Owner:**
  implementer/authorized live discovery capture; **blocks:** final smart-event
  value mapping, not generic capability diagnostics or motion/person support.
- Q6 (**answered** by the capture: yes, but not always, so the hold time stays and is
  10 s): Does this camera send `false` when motion or a person ends, and how often does
  it repeat `true`? Assumption: it may not send `false`, so events also end after a
  hold time (US-02 AC-03). **Owner:** T018; **blocks:** the default hold time only.
- Q7 (**accepted** by the maintainer in chat, 2026-12-24): May a camera label replace local detection (US-06)? This changes the earlier
  draft, in which every native signal triggered a local check and therefore saved
  little. Assumption: yes, per label, off by default, after shadow results.
  **Owner:** maintainer; **blocks:** T022.
- Q8 (**answered** by the capture: no): Would PullPoint work with WS-Addressing headers? The lab's SOAP helper sends
  none, the failed probe probably did the same (it used a copy of the lab code), and some cameras need them on `PullMessages`.
  If it works, no listener is needed and Q1 disappears. **Owner:** T018;
  **blocks:** the listener part of T004.
- Q9: Does the camera's own movement trigger its motion event, and does `GetStatus`
  change position while it moves? **Owner:** T018; **blocks:** native mode while
  auto-tracking is on, where pixel sampling stays on until this is answered.
