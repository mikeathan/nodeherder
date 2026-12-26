# Plan: Camera lab ONVIF events and PTZ support

Spec: [spec.md](spec.md) | Status: Implemented in the lab, fake-camera tests only; live checks pending | Author: agent draft for maintainer review | Updated: 2026-12-24
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed, applied to the Go lab); frontend N/A (no `frontend/` changes)

## Context and design

### Observed facts and constraints

- Lab code lives in `experiments/camera-lab/` and is embedded in the standalone
  Go server. It already has encrypted credentials/key security
  (`credentials.go`, `security.go`), lab auth + `X-Camera-Lab: 1` mutation
  guard (`security.go`), motion/event storage (`motion.go`, `event_store.go`),
  logs redaction (`logging.go`), and a browser UI (`index.html`).
- `onvif.go` currently probes device/profiles/stream/snapshot URIs and event
  topics but does not subscribe or parse notifications. `main.go` dispatches
  all HTTP routes through `requireAuth`; the default listen address is
  loopback, so a camera cannot reach a push callback there.
- `motion.go` runs continuous `/stream8` JPEG sampling and creates event rows
  with `source` (`motion`/`manual`); `docs`/README reserve future `onvif`.
- Live validation on the Tapo C250 firmware recorded in the spec showed:
  push WS-BaseNotification works with motion/people enabled without phone
  notifications; a `Notify` can batch multiple messages; `UtcTime` was stale;
  repeated true notifications occur; PullPoint failed as tested; PTZ pan/tilt and
  presets are advertised but were not exercised; privacy shutter/masks are not ONVIF-supported; auto-tracking is
  a vendor app feature and cannot be toggled via ONVIF.
- Existing camera-lab tests pass (`go test ./...` run during investigation);
  implementation checks are recorded in the tasks, not assumed passed.

### Investigation evidence (2026-12-24, manually authorized live probe)

Collected from the validation Tapo C250 (`1.2.3 Build 260518 Rel.23495n`)
using a temporary copy of the lab code and existing encrypted credentials; no
credentials, callback tokens or household LAN addresses are recorded here and
all temporary probe files were removed.

- **Device/services:** ONVIF device endpoint reachable and authenticated;
  `GetServices` advertises device, Media v10, Events, Analytics v20, Imaging
  v20, PTZ v20 and DeviceIO. Media2 is unsupported.
- **Profiles** (as ONVIF Media v10 reports them; that version cannot express H.265,
  and RTSP `DESCRIBE` reports H.265 for `/stream1`):
  `profile_1` mainStream H.264 3840x2160 15 fps;
  `profile_2` minorStream H.264 1280x720 15 fps; `profile_3` jpegStream JPEG
  640x360 1 fps. `GetSnapshotUri` faults on all profiles (existing lab falls
  back to JPEG `/stream8`).
- **Event service capabilities:** `WSPullPointSupport=true`,
  `WSSubscriptionPolicySupport=true`, `MaxPullPoints=10`,
  `MaxNotificationProducers=10`, `PersistentNotificationStorage=false`,
  `WSPausableSubscriptionManagerInterfaceSupport=false`.
- **Advertised topics (GetEventProperties):** `CellMotionDetector/Motion`
  (`IsMotion` bool), `TamperDetector/Tamper` (`IsTamper` bool),
  `IntrusionDetector/Intrusion` (`IsIntrusion` bool),
  `LineCrossDetector/LineCross` (`IsLineCross` bool),
  `PeopleDetector/People` (`IsPeople` bool), `TPSmartEventDetector/TPSmartEvent`
  (`IsTPSmartEvent` bool). Also `VideoSource/MotionAlarm` (`State` bool) was
  received in notifications even though not listed in the probe topic extract.
- **Configured analytics (GetAnalyticsModules/GetRules):** initial capture had
  `MyCellMotionModule` (`CellMotionEngine`, sensitivity 60, 18x22 cells),
  `MyTamperDetecModule` (`TamperEngine`, sensitivity 0, full-frame polygon),
  and `MyMotionDetectorRule` (`CellMotionDetector`: ActiveCells, MinCount 5,
  AlarmOnDelay 1000 ms, AlarmOffDelay 1000 ms). With person detection enabled
  in the Tapo app, `MyPeopleDetectorRule` (`PeopleDetector`) became active and
  emitted notifications. `GetSupportedAnalyticsModules` and
  `GetSupportedRules` returned empty lists; line-crossing/intrusion/TPSmartEvent
  remained advertised but unconfigured.
- **Push delivery:** WS-BaseNotification `Subscribe` with a temporary local
  callback listener returns HTTP 200 and a subscription reference. Movement
  tests delivered notifications with **Tapo phone notifications off** after
  detection (motion/person) was enabled in the app; initial no-event listens
  occurred while detection was not yet enabled. One `Notify` contained multiple
  `NotificationMessage` entries (motion + MotionAlarm + people). Observed
  message fields:
  - `RuleEngine/CellMotionDetector/Motion`: source `vsconf` /
    `VideoAnalyticsToken` / rule `MyMotionDetectorRule`, data
    `IsMotion=true`.
  - `VideoSource/MotionAlarm`: source `raw_vs1`, data `State=true`.
  - `RuleEngine/PeopleDetector/People`: source `vsconf` /
    `VideoAnalyticsToken` / rule `MyPeopleDetectorRule`, data
    `IsPeople=true` (repeated true messages arrived while moving).
  - Event `UtcTime` was frozen at the first motion timestamp across later
    received notifications, so receipt time is required for ordering.
- **PullPoint failure:** `CreatePullPointSubscription` returns 200 with a
  per-session address on port 1024/1025; TCP opens, but `PullMessages` with
  WS-Security closes the connection with no HTTP response (EOF). Requests
  without WS-Security or with Basic auth return HTTP 400
  `ter:NotAuthorized`. PullPoint failed as tested. The
  probe used a copy of the lab code, whose SOAP helper sends no WS-Addressing headers,
  so the probe probably sent none (its files are gone). The capture below repeated it with them.
- **Not established by the probe:** any `false` value, the granted lease time, Renew,
  Unsubscribe or `SetSynchronizationPoint`, the repeat interval, and any PTZ move.
- **External evidence (not from this camera):** Home Assistant 2025.6.0
  [parsers](https://github.com/home-assistant/core/blob/2025.6.0/homeassistant/components/onvif/parsers.py)
  and [tests](https://github.com/home-assistant/core/blob/2025.6.0/tests/components/onvif/test_parsers.py)
  handle `IsPeople`, `IsPet`, `IsVehicle`, `IsLineCross`, `IsTamper` and
  `IsIntrusion` from Tapo cameras under both `CellMotionDetector/*` and dedicated
  topics, with the same source tokens as this C250. Its
  [subscription code](https://github.com/home-assistant/core/blob/2025.6.0/homeassistant/components/onvif/event.py)
  uses a 10 minute lease renewed every 8, because leaked subscriptions cannot be
  listed or removed.
- **PTZ:** `GetServiceCapabilities`: `Reverse=true`, `EFlip=true`,
  `GetCompatibleConfigurations=false`. Node supports absolute, relative and
  continuous PanTilt spaces `[-1,1]` with speed `[0,1]`; no zoom space.
  `MaximumNumberOfPresets=8`; preset tours max 8 with Start/Stop/Pause;
  `HomeSupported=false`. Configuration `PTZTOKEN`: default PanTilt speed
  `x=1, y=0.89`, timeout `PT180S`, EFlip/Reverse `OFF`. `GetPresets` empty for
  all three profiles. `GetStatus`: PanTilt `x=0.109731, y=-0.575758`,
  `MoveStatus=UNKNOWN`, error `0`. No move/preset mutation was issued in the
  read-only probe.
- **Imaging/privacy:** Imaging capabilities empty; `GetImagingSettings`/Options
  expose only brightness, color saturation, contrast and sharpness (0..100,
  all 50). Media2 `GetServiceCapabilities` and Media
  `GetPrivacyMasks`/`GetPrivacyMaskOptions` return `ter:ActionNotSupported`.
  DeviceIO reports 1 video source, 1 audio source, 1 audio output and no
  relays/digital inputs/serial ports; no vendor service is advertised. No
  ONVIF privacy-shutter or privacy-mask control was found.
- **Auto-tracking:** Tapo Smart Motion Tracking is an app/vendor feature; no
  ONVIF operation to read or toggle it was found. It is currently disabled by
  the user, who wants support if it is re-enabled later.
- **Current lab baseline/gaps (from code/README):** existing standalone Go lab
  with encrypted camera login/lab-password auth/CSRF mutation header, Docker
  loopback sidecar (go2rtc + Python ONNX/MediaPipe), pixel motion events with
  optional snapshots/retention, YOLOX person/cat/dog detection, MediaPipe
  insights (presence/pets/posture/gesture/rest) and 11 exercise + 3 hold
  sessions, system metrics/logs/settings. Known gaps relevant here: no ONVIF
  subscription/event parsing, single camera, zones/masks only via
  `settings.json` (editor removed), insights mostly ephemeral/no notifications
  or device actions, no AI interpretation, no clips, and no browser e2e harness
  for the embedded lab page.
- **Verification already performed:** `go test ./...` in
  `experiments/camera-lab` passed during the investigation; live ONVIF probes
  were manual/read-only with the temporary files removed and repo clean before
  this planning change.

### Live capture, part 1 (2026-12-24, authorized; no camera movement)

A temporary tool outside the repository subscribed for one walk-through with phone
notifications off. It resolves most of T018:

- **PullPoint is ruled out.** With WS-Addressing headers and digest login
  `PullMessages` still ends in EOF; without login it returns `ter:NotAuthorized`. Push
  is the transport.
- **Lifecycle works.** Ten minutes requested and granted; Renew and Unsubscribe succeed.
  `SetSynchronizationPoint` is accepted but nothing followed it, so it does not prove
  delivery on this firmware.
- **`false` is sent** for motion, alarm and person, but not reliably: one of the nine
  motion periods got none, and motion stayed "active" for 61 s until the next
  `false`. `IsLineCross` was sent only as `true`.
- **Repeats** arrive about once a second while active. The longest gap inside a period,
  apart from the missing `false`, was 4.2 s.
- **Person and motion start together**: in six starts, person came first by 0.2 to
  0.5 s four times, together once, and 0.6 s after motion once, so a 1 s wait is enough.
- **A person who stops moving goes silent.** Person ended after about 4 s and nothing
  arrived for about 55 s while the user confirmed sitting still in view.
- **The first message carried `PropertyOperation="Initialized"` and was a real person**
  (30 s after subscribing), so `Initialized` cannot be treated as status only.
- **`GetRules` is not a reliable list.** It showed only the motion rule while person and
  line-crossing signals arrived. Tamper sensitivity did change from 0 to 50.
- **Line crossing arrives as `LineCrossDetector/LineCross` `IsLineCross`**, during the
  walk meant for intrusion; the app's default line or area was
  left unchanged. No `IsIntrusion` was received.
- **Still open:** intrusion, tamper (the lens could not be covered), pet, vehicle,
  whether a raised hand alone gives a signal, and everything about camera movement.

### What the camera can take over

| Work | Today on the host | Camera route | State on this C250 | Plan |
| --- | --- | --- | --- | --- |
| Motion | 64x36 grid compare, 1 frame/s | `IsMotion`, `MotionAlarm State` | Received | Native trigger |
| Person seen | YOLOX per event; presence up to 1/s while moving | `IsPeople` | Received | Trustable label; presence uses it |
| Pet | YOLOX (cat, dog) | `IsPet` | Not observed; only a generic `IsTPSmartEvent` is advertised; known from other Tapo models | Capture, then trustable as "pet" |
| Vehicle | Not in default classes | `IsVehicle` | Not observed; as above | Capture; new information at no host cost |
| Line crossing | None | `IsLineCross` | Received | Native signal; new information |
| Intrusion | None | `IsIntrusion` | Advertised, not received | Capture; new information |
| Lens covered | None | `IsTamper` | Module present, sensitivity 50; not received | Capture; pauses view-dependent insights |
| Excluding areas | `ignoreRegions` | Activity zones in the Tapo app | Not visible through ONVIF | Document; masks still apply to pictures |
| JPEG scaling | None needed | `profile_3`, 640x360 JPEG | In use | Keep |
| Moving the view | None | ONVIF PTZ | Readable, never moved | Manual control and presets |
| Boxes, cat or dog, named zones | YOLOX | None found | - | Stays local |
| Posture, gestures, rest, exercise | MediaPipe | None | - | Stays local, paced by camera signals |
| Baby cry, abnormal sound, privacy shutter, tracking switch, SD recordings | None | None found through ONVIF | - | Out of scope |

Where the saving comes from: comparing a small grid once a second is expected to be
cheap, and `/stream8` stays open anyway while presence or pose insights subscribe to
it. The larger gain should be fewer YOLOX and pose runs. That is an expectation; T019
and SC-05 measure it.

### Choosing who does each job

A small `featureRouter` (new `experiments/camera-lab/feature_router.go`, no transport code)
answers one question per feature: camera, local or unavailable. Events, presence and the
page ask it instead of checking camera details themselves.

| Feature | Camera signal received and trusted | Otherwise |
| --- | --- | --- |
| Motion | Camera (trust not needed; delivery check applies) | Pixel comparison |
| Person, pet, vehicle | Camera | YOLOX; vehicle only if its classes are enabled |
| Line crossing, intrusion, tamper | Camera | Unavailable; no local version is planned here |
| Present or absent | Camera says present, a local check says absent | Local check |
| Boxes, zones, cat or dog, posture, gestures, exercise | Always local | Always local |

- Setting per feature: `auto` (default) or `local`. Trusted labels record the operator's
  confirmation, so `auto` never skips local detection for an unconfirmed label.
- What was received and trusted is stored per camera, keyed by manufacturer, model,
  firmware and address. A change starts learning again; a firmware update can change
  signals too.
- The transport sits behind one interface. Push is built now. PullPoint, which needs no
  listener, is added when there is a camera to test it on; it is not needed for this C250.

### Problems in the existing code that shape the design

1. `motionSampler.sample` is the only caller of `sceneActivity.Observe`. When it
   stops, `Quiet()` turns false once `validUntil` passes, so presence checks every
   second and the empty-room pose check speeds up. Pausing the sampler without a
   replacement **increases** inference.
2. Opening, extending, repeating and splitting an event all happen inside
   `motionSampler`, driven by frames. Native events have no frames until the stream
   is opened, and no motion box for the zoomed second detection pass.
3. `recordEventWithSource` starts the cooldown only for source `motion`.
4. `schedulePersonDetection` needs an event ID, and `detectQueue` holds one job, so
   two triggers from one `Notify` would drop the second.
5. `handleSettings` decodes a full settings object. New fields the page does not send
   would be reset; `ignoreRegions`, `zones` and the calibration already have special
   handling for this.
6. `detectorInferences` counts event detection only, not presence, overlay or pose.
7. `onvifClient.call` takes no context, so shutdown cannot cancel it.
   `soapFaultSummary` looks for `<Text`, so a prefixed fault (`<env:Text`) is reported
   only as "SOAP fault".
8. The events page's source filter lists only Motion and Manual.

### Design decisions

1. **Event manager and transport.** `onvifEventManager` in a new
   `experiments/camera-lab/onvif_events.go` owns subscription, listener, parsing and
   status. The capture ruled out PullPoint, so push is used as described in
   [ADR-001](adr-001-camera-callback-listener.md):
   - Separate listener, off by default, bound to the one local address that routes to
     the camera (derived automatically; override for unusual networks), never to all
     interfaces. The host firewall must allow it; the status says so when nothing
     arrives.
   - `POST /<token>` with a random 128-bit token made at each subscription start. The
     path is short because some cameras limit the URL length. The token is passed to
     the log redactor (`registerSecrets` or a sibling for single values).
   - Source address must be the camera's, body at most 256 KiB, header/read timeouts,
     a small concurrency limit, XML content type. Accepted requests are answered
     before any detection work.

2. **Subscription lifecycle.** Ask for 10 minutes and renew at 80% of the time granted,
   computed from the difference between the camera's own `CurrentTime` and
   `TerminationTime`, so its clock does not matter. If Renew fails: unsubscribe, then
   subscribe again with backoff from 5 s to 5 min. Unsubscribe on stop, mode change
   and shutdown. The camera allows 10 producers and ONVIF has no way to list leftovers,
   which is why the lease is short. `SetSynchronizationPoint` is not used: this camera accepts it
   but sends nothing, so only a real notification proves delivery. The
   subscription address returned by the camera must be on the camera's host before
   signed requests are sent to it. `onvifClient.call` gets a context.

3. **Signals.** Parse every `NotificationMessage` into
   `{kind, active, property, topic, rule, receivedAt}`. The kind comes from the data item
   name under an allowlisted topic family (`RuleEngine/CellMotionDetector/*`,
   `PeopleDetector/People`, `TPSmartEventDetector/TPSmartEvent`,
   `TamperDetector/Tamper`, `LineCrossDetector/LineCross`,
   `IntrusionDetector/Intrusion`, `VideoSource/MotionAlarm`). This C250 advertises
   `TPSmartEvent` with the item `IsTPSmartEvent`, which does not say what was seen; if
   that is all it sends, it stays a diagnostic and pets and vehicles remain local.
   `Initialized` with an active value counts as a detection, but after a resubscription it
   continues an event that is still open instead of starting another; an inactive value only
   updates state. Each kind keeps its own active state, which ends on `false` plus a settle
   delay or when the hold time passes without a repeat. Defaults are 3 s and
   10 s: repeats come about every second, with one gap of 4.2 s. The
   whole `Notify` is applied before anything acts on it.

4. **Modes** (`ONVIF_EVENT_SOURCE`):
   - `pixel` (default): today's behaviour; no subscription or listener.
   - `shadow`: pixel behaviour plus a subscription. Only counters change: per label
     both, camera only, local only, and delay.
   - `onvif`: native signals drive events once delivery is proven.

   States shown: `disabled`, `waiting for first notification` (pixel still running),
   `native active`, `pixel fallback` with the reason.

5. **Delivery check.** Silence can mean a quiet room or broken delivery. While native is
   active, the lab compares one frame every 30 s with the previous one, using the
   existing `gridComparer` (light changes and whole-scene changes are already ignored).
   A change with no native signal in that interval is a miss. Each check opens a short single-frame session unless the stream is
   already open. Three misses within 30
   minutes switch to pixel fallback, and native is tried again after 15 minutes. This
   finds dead delivery, not a single missed event. The numbers are provisional.

6. **One event session for both sources.** Extract open/extend/burst/repeat/split/finish
   from `motionSampler` into an `eventSession` owned by the `motionDetector.run`
   goroutine. Pixel diffs and native signals both feed it, so there is still one writer.
   In native mode it subscribes to `/stream8` when an event opens and releases it when
   the event ends. The first frames also give the motion box for the zoomed pass.
   Cooldown applies to every automatic source. If no frame arrives, the event is kept
   with a picture error. This step changes no behaviour and is done first.

7. **Trusted labels** (`ONVIF_TRUSTED_LABELS`, also in Settings; empty by default).
   `motionEvent` gains an optional `native` list (label, topic, rule, first/last
   received). It is separate from `Person`, whose `Detected` keeps meaning "found by the
   local detector". `Person.Status` gains `skipped` for events where the camera label was
   enough.

   | Open event contains | Local object detection |
   | --- | --- |
   | Motion only | Yes: burst and repeat checks as today |
   | An untrusted label | Yes: verify, keep both results |
   | Only trusted labels, with or without motion | None starts after the label arrives |
   | Any label during pixel fallback | Yes |

   If motion arrives before the label, the first detection waits up to 1 s for one
   (the capture showed at most 0.6 s). A later label stops the remaining burst and
   repeat checks. Tradeoff, stated in Settings: such an event has no box and does not say
   whether a cat or dog was also there.

8. **Pacing presence and pose.** The manager calls `sceneActivity.Observe` with
   `moving=true` on active signals and with `moving=false` as a heartbeat only while
   delivery is proven. On fallback the heartbeat stops and the pixel sampler takes over,
   so consumers never wait on a dead signal. With person trusted, an active person signal
   sets `Present`. It replaces the once-a-second checks during movement only if no zones
   are configured and the detector does not look for pets: `runPresence` answers person,
   pets and zone from one inference, so skipping it would lose the other two. The default
   classes include cat and dog, so by default the saving is in events, not presence. The existing slow
   local check (10 s present, 30 s absent) stays, because a still person may be silent.
   Pets are treated the same but shown as "Pet" until a local check says cat or dog.
   Gestures need smaller motion than the camera may report, so T018 also checks that
   raising a hand wakes the pose pipeline.

9. **PTZ.** `ptz.go` reads `GetNodes`, `GetConfigurations`, `GetStatus` and `GetPresets` and
   offers `ContinuousMove`, `Stop`, `SetPreset`, `GotoPreset` and `RemovePreset`.
   - Every continuous move carries `Timeout` of at most 2 s. The page renews it while the
     button is held; the server sends Stop when renewals end, and on shutdown.
     `GotoPreset` ends by itself.
   - One move at a time; speed limited to the advertised range. A failed Stop is retried
     and shown. A sent command is shown as "sent", not as the reached position.
   - Routes use `requireAuth` and `requireMutation`.
   - Presets are the useful part: named views, a reference view, and a "look away" view
     facing a wall. The last one is a convenience, **not** a privacy shutter: the camera
     keeps streaming.

10. **View guard.** Works in every event mode but only when `PTZ_ENABLED` or the
    auto-tracking flag is on; otherwise no position is read and today's behaviour stays.
    It ships before the movement controls. If masks, zones or calibration exist without a
    saved reference, enabling PTZ asks the operator to confirm the current view first. After
    a restart the view is unknown until `GetStatus` answers. It applies to event pictures
    and to `handleEventManual` and `handleSnapshot`, which mask pictures on their own path:
    while masks are set and the view is wrong, a manual event is saved without a picture and
    a snapshot is refused with the reason. The lab stores the reference position with masks, zones and posture
    calibration. A lab move, or a `GetStatus` position change outside a tolerance, marks the
    view `moving`, then `away` or `reference`. Position is read every 2 s during an event or
    move and every 30 s otherwise. While away or unknown after a move: no stored pictures if
    masks are set, no zone names, posture "not calibrated for this view". Live preview is not
    masked today and that does not change. While moving, motion alone opens no event; a
    person, pet or vehicle signal does. Until T018 shows that position or motion signals are
    reliable during tracking, pixel sampling stays on whenever the operator says auto-tracking
    is enabled, for its whole-scene-change evidence.

11. **Diagnostics.** The status shows mode, trigger state, last signal and time, lease expiry,
    misses, shadow counters, inferences per consumer (event, presence, overlay, pose, hand),
    PTZ and view state. The capability matrix has `unavailable`, `advertised`, `configured`
    and `observed`. A received signal always wins, because this camera's rule list omits
    rules that are active. Unknown items are counted by name, at most 50 names. Tokens and
    credentials never appear.

### Alternatives considered

| Alternative | Why not chosen |
| --- | --- |
| PullPoint as the event transport | Would need no listener, but `PullMessages` fails on this firmware with and without WS-Addressing. |
| Always verify camera labels locally (earlier draft) | Every signal would start a YOLOX run, so the camera's work saves almost nothing. Kept as the default per label until shadow results justify trust. |
| Trust all camera labels at once | Accuracy on this camera is unmeasured and pet/vehicle delivery is unconfirmed. |
| Treat camera silence as an empty, quiet room | Indistinguishable from failed delivery, and a still person may be silent. |
| Replace the existing pixel sampler unconditionally | Breaks the default/offline camera path and risks missed events when push fails; opt-in native mode with automatic fallback preserves behaviour. |
| Put callback endpoint on the existing browser listener | Default is loopback, and browser auth/CSRF is inappropriate for camera-initiated SOAP POSTs; a separate explicit listener is easier to restrict and disable. |
| Use camera analytics rules to create line-crossing/people rules via ONVIF | C250 has rules configured only through its app (configured motion/people observed; LineCross/Intrusion/TPSmartEvent advertised but not configured), and supported-rule lists are empty. Keep rule creation unsupported; discover/use only configured, verified signals and keep unknown ones diagnostics-only. |
| Control Tapo auto-tracking via ONVIF | No ONVIF operation for it was found; support means tolerant motion handling and stale-view reporting, not a tracking toggle. |
| Tapo cloud or unofficial local API (for example pytapo) | It may expose the privacy and tracking switches ONVIF lacks, but it needs wider credentials, is undocumented and is reported to break with firmware updates. Would need its own spec. |

## Constitution Check

Implemented on 2026-12-24 with fake-camera tests; see [Implementation record](#implementation-record). The
"before merge" column still needs maintainer review and the live checks.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec outcomes, exclusions, ACs and open questions above; default-off/fallback defined | Pending review; Q1 and Q7 accepted in chat; Q9 blocks native mode with auto-tracking | Pending implementation/spec review |
| NH-02 | Repeated ONVIF values extend state rather than being dropped; camera labels kept distinct from local results; PTZ user-initiated, time-bounded, shown as sent rather than confirmed, and guarded against motion feedback; no device actions added | Pending fake event/state tests | Pending race/device-semantics tests |
| NH-03 | Callback opt-in and recorded in ADR-001 (needs review), one interface, source-IP/token/content/body bounds; masks fail closed when the view moves; credentials stay encrypted and redacted; PTZ mutations behind existing auth/CSRF; no cloud/vendor call | Pending security review of callback config/path token | Pending callback rejection/redaction tests |
| NH-04 | Parser/state/client separated from HTTP handlers; one shared event session; no new Go dependencies; ADR-001 for the listener; config/docs and event `source`/`native` compatibility explicit; no persistence rewrite | Pending design review | Pending handler/parser boundary tests and docs |
| NH-05 | Every FR/AC mapped to fake tests/manual C250 checks; routine tests use fake ONVIF/callback fixtures; manual household-device check separately authorized | Pending test plan in tasks | Pending actual `go test`, `go vet`, race results |
| NH-06 | Subscription/listener/worker ownership, renewal/backoff, shutdown, fallback, bounded bodies/timeouts, status of failures and stale-view marker; event receipt-time policy defined | Pending lifecycle design confirmation | Pending lifecycle/race/fallback tests |
| BE-01 | `onvif_events.go` and `ptz.go` own external calls/validation; handlers delegate; fake server tests avoid live camera/broker | Pending test boundary setup | Pending unit tests with fakes |
| BE-02 | No `DeviceLifetimeService`/automation changes; repeated notifications explicitly handled with edge state; existing pixel event semantics preserved | Pending state tests | Pending regression tests for repeated/active/off transitions |
| BE-03 | Context-owned manager, cancelable subscription/renewal/listener, timeout/retry bounds; controlled-clock tests and race checks planned | Pending lifecycle implementation | Pending `go test -race` on affected lab package |
| BE-04 | Event timestamps use receipt time; camera `UtcTime` diagnostic only; additive optional `native` field and `skipped` status; old files load and an older build ignores the field | Pending old-file and rollback fixtures | Pending fixture/compat tests |
| BE-05 | New routes documented with auth/mutation guard; callback endpoint explicitly not browser API; errors sanitized | Pending route docs | Pending auth/CSRF/error tests |
| Frontend rules | N/A — no `frontend/` source changes; embedded lab HTML only | N/A | N/A |

## Contracts, data, rollout

- **Config/env**: `ONVIF_EVENT_SOURCE` (`pixel`), `ONVIF_TRUSTED_LABELS` (empty),
  `ONVIF_CALLBACK_ADDR` (automatic), `PTZ_ENABLED` (`false`), hold/settle times, and
  an auto-tracking flag;
  document in `.env.example` and README. Final names may change in implementation.
  Fields saved in `settings.json` keep their current value when a settings request
  omits them; an explicit empty list clears trusted labels. Do not put real camera credentials or callback
  tokens in examples.
- **Lab internal event contract**: existing event metadata keeps `source`
  values `motion`/`manual`, adds `onvif` for native-triggered events, an optional
  `native` list and the `Person.Status` value `skipped`. Old event files load
  unchanged; an older build ignores the new field. The page's source and object
  filters, event cards and details are the consumers to update.
- **HTTP routes**: PTZ mutation routes require existing lab session and
  `X-Camera-Lab: 1`; status/diagnostics are read-only behind auth. Callback
  listener is a separate LAN-only opt-in endpoint with no browser route.
- **Compatibility/rollback**: default-off means no listener/subscription or PTZ
  UI side effects; rolling back to the previous lab build leaves current event
  files and settings readable. Failed subscription/PTZ service returns bounded
  errors and leaves pixel motion/UI usable.
- **Deployment**: no Docker stack changes required; if push is used, the
  callback address is derived automatically, can be overridden, and must be reachable
  from the camera on the LAN.
  No new external dependency; Go stdlib only.

## Traceability and verification

| Requirement/acceptance IDs | Planned paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, US-01 AC-01, AC-06, US-04 AC-04 | `config.go`, `settings.go`, `main.go`, `onvif_events.go`, `index.html` | Config default tests; listener disabled test; UI state transition tests/manual check | See [Implementation record](#implementation-record) |
| FR-02, US-01 AC-02, AC-05 | `onvif_events.go`, `onvif.go` (if shared helpers needed) | Fake SOAP subscribe/renew/expiry/failure tests; authorized C250 renewal check | See [Implementation record](#implementation-record) |
| FR-03, FR-04, US-01 AC-03, AC-04, US-02 AC-02, AC-03 | `onvif_events.go`, `onvif_events_test.go` | XML fixture table tests: multi-message, duplicates, wrong source/content/size/topic, stale UtcTime | See [Implementation record](#implementation-record) |
| FR-05, US-02 AC-01, AC-04, AC-05 | `motion.go`, `motion_test.go`, `event_store.go`/tests, `onvif_events.go` | Fake source state transitions; source compatibility fixture; fallback test | See [Implementation record](#implementation-record) |
| FR-06, US-03 AC-01..AC-04 | `ptz.go`, `ptz_test.go`, `main.go`, `index.html`, `security.go` tests | Fake SOAP PTZ capabilities/move/preset/error tests; auth/CSRF route tests; UI manual check | See [Implementation record](#implementation-record) |
| FR-07, US-03 AC-05, US-04 AC-01..AC-03 | `onvif_events.go`, `ptz.go`, `motion.go`, `index.html` | Controlled-clock suppression tests; auto-tracking manual check only when user enables it | See [Implementation record](#implementation-record) |
| FR-08, FR-09, NFR-01..NFR-04, SC-03 | `README.md`, `.env.example`, `onvif_events.go`, `onvif.go`, `logging.go`, `security.go`, `index.html` | Fake capability-profile tests; docs review, redaction tests, UI trigger-state/capability checks, `gofmt`, `go test ./...`, `go vet ./...`, targeted `go test -race` | See [Implementation record](#implementation-record) |
| FR-10, US-05 AC-01..AC-05, US-06 AC-02, AC-03, AC-06, SC-04 | `onvif_events.go`, `detection.go`, `motion.go`, `insights.go`, `event_store.go` and tests, `index.html` | Fixtures per item name; counting fake detector: trusted label runs none, untrusted verifies, fallback verifies; authorized capture | See [Implementation record](#implementation-record) |
| FR-05, US-02 AC-06, AC-07 | `motion.go`, `motion_test.go`, `index.html`, `README.md` | Existing motion tests unchanged after the extraction; fake stream opened/released per event; masked picture test | See [Implementation record](#implementation-record) |
| FR-18, US-07 AC-01..AC-07 | `feature_router.go`, `feature_router_test.go`, `settings.go`, `index.html` | Table tests for three fake camera levels, camera change, `local` override and fallback | See [Implementation record](#implementation-record) |
| FR-19, FR-20, US-08 AC-01..AC-04 | `exercise.go`, `exercise_test.go`, `index.html` | Calculated person through the real session, from several sides and camera heights | See [Exercise follow-up](#exercise-follow-up) |
| FR-21, US-08 AC-05, AC-06 | `exercise.go`, `config.go`, `settings.go`, `index.html` | Retention tests; headless browser | See [Exercise follow-up](#exercise-follow-up) |
| FR-11, US-06 AC-01, SC-06 | `onvif_events.go`, `motion.go` | Shadow run gives the same events as pixel; agreement counter tests; shadow period on the lab camera | See [Implementation record](#implementation-record) |
| FR-12, US-06 AC-04, AC-05 | `activity.go`, `insights.go` and tests | Controlled clock: quiet pace kept while native is proven, ungated after heartbeat loss; silence never gives `Absent` | See [Implementation record](#implementation-record) |
| FR-13, FR-14, US-01 AC-07..AC-10 | `onvif_events.go`, `motion.go` and tests | Fake camera: accepted but silent, dead after success, Renew fault, `Initialized`, unsubscribe on stop | See [Implementation record](#implementation-record) |
| FR-15, US-03 AC-07, AC-08 | `ptz.go`, `main.go`, `motion.go`, `insights.go`, `settings.go` and tests | View-state tests: no stored picture, manual capture or snapshot with masks while away/unknown; no movement before the reference is confirmed; restore on return | See [Implementation record](#implementation-record) |
| FR-16, US-03 AC-06 | `ptz.go`, `ptz_test.go` | Every move has a timeout of at most 2 s; Stop on lost renewals and shutdown | See [Implementation record](#implementation-record) |
| FR-17, US-06 AC-07, SC-05 | `detection.go`, `pose_pipeline.go`, `metrics.go` and tests | Counter tests; measured pixel/native comparison | See [Implementation record](#implementation-record) |
| SC-01, SC-02, SC-04 | Lab on authorized C250 | Manual checklist: motion/people trigger, renewal, fallback, capability matrix, camera labels, reversible PTZ/preset, no event during settle | Pending authorization/implementation |

## Debt, risks, exceptions

- **Callback reachability/security**: push requires a listener the camera can
  reach; opt-in configuration and source-IP/token restrictions are
  required. If the deployment cannot expose one, native events are unavailable
  on this firmware and pixel mode remains the fallback.
- **Trusting the camera**: a false or missed camera label is not corrected locally once
  trusted. Mitigation: off by default, per label, shadow counts first, and the camera
  origin is always shown.
- **Camera settings live in the Tapo app**: detection switches, sensitivity and activity
  zones must be on there, and turning one off silently ends that signal. The delivery
  check covers motion only; a trusted label can go missing unnoticed, so the last time
  each label was received is shown.
- **UtcTime/stale/repeated notifications**: observed behavior means timestamps
  are receipt-time based and repeated active messages are deduped; unknown
  camera quirks need regression fixtures.
- **Auto-tracking validation gap**: auto-tracking is user-disabled; the guard
  must be conservative and marked unvalidated until enabled for a manual test.
  No claim of tracking control through ONVIF.
- **Unsupported/unverified device features**: privacy shutter/masks remain
  unsupported, and PullPoint does not work; line-crossing/intrusion/TPSmartEvent and pet
  smart values are consumed only after their configured/delivered payload is
  verified by an authorized discovery capture. Advertised-only topics remain
  diagnostics.
- **Existing lab scope**: production NodeHerder integration remains governed by
  spec 135 and its open research/deployment decisions; this spec only enables
  the experiment.
- No exceptions requested or approved.

## Implementation record

2026-12-24, branch `feat/camera-lab-onvif-events`. The household camera was not contacted
in this phase.

| Check | Result |
| --- | --- |
| `gofmt -l .`, `go vet ./...` | clean |
| `go test ./...`, `go test -race ./...` | pass |
| `go build` to a temporary folder | pass; no new dependency |
| Page in a headless browser against the fake camera | mode, trust, normal view, hold-to-move then Stop, event label, source filter; no script errors, no overflow at 390 px |
| Deliberately broken behaviour, 10 cases | all noticed by the tests (one only after a test was added) |

Main code: `event_session.go`, `camera_signals.go`, `feature_router.go`,
`camera_agreement.go`, `onvif_events.go`, `camera_view.go`, `ptz.go`, `inference_stats.go`,
with tests beside each.

Different from the design above:

- Mode, trusted labels, local overrides and the tracking flag are in their own file
  (`CAMERA_SIGNALS_FILE`) and page panel, not in `settings.json`. `ONVIF_TRUSTED_LABELS` was
  dropped: a label can be trusted only after this camera has sent it.
- Hold time (10 s), label wait (1 s) and view settle (3 s) are constants. An event ends after
  the existing cooldown gap.
- The matrix shows `unavailable`, `advertised` and `observed`, not `configured`, because the
  camera's own rule list was wrong.
- `GetConfigurations` is not read; limits come from `GetNodes`.
- A move must be followed by a changed position, or the arrival position of the chosen
  preset. Otherwise the view stays unknown until confirmed again.
- While auto-tracking is ticked, movement is found by the lab, and only person, pet and vehicle
  signals start events during a turn.

Not done or not proven:

- Tamper does not pause insights; it is only recorded (US-05 AC-04 allows it).
- Presence keeps the picture stream open, so the stream saving applies when presence, pose
  and live view are off. The saving in model runs does not depend on that.
- Default settings look for cats and dogs, so a trusted person does not replace presence
  checks (US-06 AC-04).
- Manual capture away from the normal view shares the tested code but has no test of its
  own, because it needs a picture stream.
- Between two position reads (2 s) a camera that turns by itself can still yield one picture
  with misplaced masks.
- Live checks T013, the rest of T018, and SC-01, SC-02, SC-04, SC-05, SC-06.

### Exercise follow-up

US-08, 2026-12-24. `go vet`, `go test -race ./...` pass; eight deliberate breaks were all
noticed; the page was checked in a headless browser at 390 px with made-up workouts.

- The view comes from the existing `viewTracker`, read only between repetitions. It gives
  advice and does not block counting. Push-up, row, curl, triceps extension, shoulder
  press and holds have no check: it is unproven for a horizontal body, or no side is clearly better.
- A 3 s repetition is stored as about 2.3 to 2.5 s: the first and last part is still within
  the start position. Without a seen start position, time runs from the peak as before.
- The 600 ms minimum now covers the whole movement, so it is less strict. The old rule
  rejected jumping jacks faster than about 1.2 s.
- The squat lean limit went from 45° to 60°. It hardly mattered from the front; from the side
  and a 2.2 m camera a normal 45° lean is measured as 48° to 51°.
- Side view advice rests on geometry. A real workout has not been tried.
- Someone who rests with slightly bent knees is outside the start position; that pause is added
  to the time of the next repetition. Counting is not affected.
- Repetitions still merge when the start position is never fully reached again.

Follow-up investigation: [facial features and exercise positions](research-face-exercise.md).
