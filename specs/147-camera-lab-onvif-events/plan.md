# Plan: Camera lab ONVIF events and PTZ support

Spec: [spec.md](spec.md) | Status: Draft — planning only; no implementation authorized | Author: agent draft for maintainer review | Updated: 2026-12-24
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed, applied to the Go lab); frontend N/A (no `frontend/` changes)

## Context and design

### Observed facts and constraints

- Lab code lives in `experiments/camera-lab/` and is embedded in the standalone
  Go server. It already has encrypted credentials/key security
  (`credentials.go`, `security.go`), lab auth + `X-Camera-Lab: 1` mutation
  guard (`security.go`), mesh/event storage (`motion.go`, `event_store.go`),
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
  repeated true notifications occur; PullPoint is broken; PTZ pan/tilt and
  presets work; privacy shutter/masks are not ONVIF-supported; auto-tracking is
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
- **Profiles:** `profile_1` mainStream H.264 3840x2160 15 fps;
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
  `ter:NotAuthorized`. PullPoint is not viable on this firmware.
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

### Design decisions

1. **Separate opt-in callback listener and native event manager.**
   Add an `onvifEventManager` in a new `experiments/camera-lab/onvif_events.go`.
   It owns:
   - subscription lifecycle (Create/Subscribe push via existing SOAP/WS-Security
     helper, renewal before termination, reconnect/backoff on failure);
   - an optional callback HTTP listener only when configured, with explicit
     bind address and reachable callback URL; never opened by default;
   - callback validation (token path/config, camera source IP, POST/XML
     content type, bounded body/rate, response timeout), allowlisted parsing,
     and a small state machine;
   - status snapshot and sanitized logs for UI/diagnostics.
   Browser API routes remain behind `requireAuth`; callback routes are on the
   separate listener and not exposed on the loopback UI surface.

2. **Receipt-time, edge-based event handling.**
   Parse every `NotificationMessage` in a `Notify`. Map
   `RuleEngine/CellMotionDetector/Motion` (`IsMotion`) and
   `VideoSource/MotionAlarm` (`State`) to one shared motion state; map
   `RuleEngine/PeopleDetector/People` (`IsPeople`) to a person hint. Parse
   additional verified smart events through a capability-driven registry
   (topic/rule/data-value mapping) rather than C250-only hardcoding. Ignore
   unknown topics or unverified values safely. Use local receipt time (camera
   `UtcTime` is not trusted). Start on false-to-true, refresh last-seen on
   repeated true, and end after false plus a configurable settle/off delay.
   Keep the parser and state machine independent of transports for unit
   testing.

3. **Native trigger mode with pixel fallback.**
   Add an opt-in config mode (for example `ONVIF_EVENT_SOURCE=pixel|onvif`,
   default `pixel`; exact env names finalized with config tests/docs).
   - `pixel`: unchanged current continuous sampler.
   - `onvif`: while subscription is healthy, pause the continuous sampler and
     let native active transitions create/end existing motion events with
     `source: "onvif"` and schedule the same burst detector/snapshot path.
     Fetch a JPEG snapshot for the event when needed. If the subscription is
     unhealthy/renewing, report degraded status and resume pixel sampling.
   - Preserve existing event files/schema; add `onvif` as an accepted source
     where validation/serialization requires it, without rewriting old events.

4. **PTZ controls through a bounded ONVIF client.**
   Add `experiments/camera-lab/ptz.go` (and `ptz_test.go`) for capability
   discovery (`GetNodes`, `GetConfigurations`, `GetStatus`, `GetPresets`) and
   manual operations (`ContinuousMove`/`RelativeMove` or absolute per chosen
   UI, `Stop`, `SetPreset`, `GotoPreset`, `RemovePreset`). Expose only pan/tilt
   and presets that the device reports; no zoom UI unless a Zoom space exists.
   Mutations use the existing authenticated `requireMutation` guard. UI adds a
   collapsible PTZ panel with status, direction/stop controls and preset list;
   errors are bounded/sanitized.

5. **Movement guard for PTZ and auto-tracking.**
   Lab-issued PTZ operations set a suppression/settle window in the motion
   manager. For camera-initiated movement (including future Tapo auto
   tracking), the event manager combines optional PTZ position sampling, the
   existing large-frame/global-change rejection used for pixel motion, and a
   settle delay; while moving/unsettled it marks view-dependent posture/zone
   calibration as stale and suppresses new trigger creation. Auto-tracking
   itself is not controlled or toggled through ONVIF. Manual validation with
   auto-tracking enabled is a separate, authorized step (currently disabled on
   the test device).

6. **Diagnostics and UI.**
   Extend lab status/diagnostics with subscription state/renewal/fallback and
   PTZ capabilities/status. The Events/motion area must show the actual active
   trigger path, not just the setting: distinct states `disabled`, `waiting for
   first notification` (subscription accepted but unproven), `native active`
   (with last notification receipt time/topic), and `pixel fallback` (with
   sanitized reason). Also show a concise settings block for event source,
   callback URL/listen configuration and PTZ controls. Update README,
   `.env.example` and security notes. Keep credentials and callback tokens out
   of logs, status JSON and browser storage.

7. **Capability discovery and native smart-signal hints.**
   Use existing `GetServices`/`GetCapabilities`/`GetEventProperties` and
   Analytics `GetAnalyticsModules`/`GetRules` plus observed notifications to
   build a per-run capability matrix: advertised topics, configured rules,
   last-seen values, and verification state (`unavailable`, `advertised-only`,
   `configured`, `observed`). A generic `TPSmartEvent` payload parser maps only
   values confirmed by an authorized per-feature discovery capture; unknown
   values remain diagnostics. Verified signals act as **hints/triggers**, not
   authoritative detector output:
   - `PeopleDetector/People`: triggers an immediate local person-detection
     check/presence evaluation and is stored as native provenance; local
     YOLOX boxes/confidence still decide confirmed person results.
   - Pet/animal smart signal (once its exact topic/value is discovered and
     mapped): triggers local cat/dog YOLOX verification; until then local
     detection remains the only pet result.
   - Tamper: native tamper state/hint can pause view-dependent insights and is
     marked camera-reported, not local detection.
   - Line-crossing/intrusion and other smart events: consumed only when the
     camera reports configured/verified rules; recorded with native
     provenance, no device actuation.
   - Native motion remains the primary event trigger; native person/pet/smart
     hints do not create duplicate events, and local detection/posture/
     exercise/gesture logic remains authoritative.

### Alternatives considered

| Alternative | Why not chosen |
| --- | --- |
| Poll PullPoint as the primary event transport | Observed firmware `PullMessages` returns EOF/NotAuthorized; push works. Keep PullPoint out of scope unless a later camera needs it. |
| Replace the existing pixel sampler unconditionally | Breaks the default/offline camera path and risks missed events when push fails; opt-in native mode with automatic fallback preserves behaviour. |
| Put callback endpoint on the existing browser listener | Default is loopback, and browser auth/CSRF is inappropriate for camera-initiated SOAP POSTs; a separate explicit listener is easier to restrict and disable. |
| Use camera analytics rules to create line-crossing/people rules via ONVIF | C250 has rules configured only through its app (configured motion/people observed; LineCross/Intrusion/TPSmartEvent advertised but not configured), and supported-rule lists are empty. Keep rule creation unsupported; discover/use only configured, verified signals and keep unknown ones diagnostics-only. |
| Control Tapo auto-tracking via ONVIF | No ONVIF operation for it was found; support means tolerant motion handling and stale-view reporting, not a tracking toggle. |
| Add a vendor Tapo cloud API | Out of scope for the local lab, privacy/credential expansion, and not needed for ONVIF events/PTZ. |

## Constitution Check

Planning status: design only; no source edits or tests run for this spec.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec outcomes, exclusions, ACs and open questions above; default-off/fallback defined | Pending review; resolve Q1/Q2 assumptions before dependent work | Pending implementation/spec review |
| NH-02 | Repeated ONVIF values edge-debounced without discarding state; device semantics unchanged; PTZ user-initiated and guarded against motion feedback; no device actions added | Pending fake event/state tests | Pending race/device-semantics tests |
| NH-03 | Callback opt-in, source-IP/token/content/body bounds; credentials stay encrypted and redacted; PTZ mutations behind existing auth/CSRF; no cloud/vendor call | Pending security review of callback config/path token | Pending callback rejection/redaction tests |
| NH-04 | Parser/state/client separated from HTTP handlers; no new Go dependencies; config/docs and event `source` compatibility explicit; no persistence schema rewrite | Pending design review | Pending handler/parser boundary tests and docs |
| NH-05 | Every FR/AC mapped to fake tests/manual C250 checks; routine tests use fake ONVIF/callback fixtures; manual household-device check separately authorized | Pending test plan in tasks | Pending actual `go test`, `go vet`, race results |
| NH-06 | Subscription/listener/worker ownership, renewal/backoff, shutdown, fallback, bounded bodies/timeouts, status of failures and stale-view marker; event receipt-time policy defined | Pending lifecycle design confirmation | Pending lifecycle/race/fallback tests |
| BE-01 | `onvif_events.go` and `ptz.go` own external calls/validation; handlers delegate; fake server tests avoid live camera/broker | Pending test boundary setup | Pending unit tests with fakes |
| BE-02 | No `DeviceLifetimeService`/automation changes; repeated notifications explicitly handled with edge state; existing pixel event semantics preserved | Pending state tests | Pending regression tests for repeated/active/off transitions |
| BE-03 | Context-owned manager, cancelable subscription/renewal/listener, timeout/retry bounds; controlled-clock tests and race checks planned | Pending lifecycle implementation | Pending `go test -race` on affected lab package |
| BE-04 | Event timestamps use receipt time; camera `UtcTime` diagnostic only; existing events remain readable; no new storage schema | Pending event compatibility test | Pending fixture/compat tests |
| BE-05 | New routes documented with auth/mutation guard; callback endpoint explicitly not browser API; errors sanitized | Pending route docs | Pending auth/CSRF/error tests |
| Frontend rules | N/A — no `frontend/` source changes; embedded lab HTML only | N/A | N/A |

## Contracts, data, rollout

- **Config/env**: opt-in ONVIF event source/callback/listener and PTZ
  settle/suppression settings, default disabled/pixel; document in
  `.env.example` and README. Do not put real camera credentials or callback
  tokens in examples.
- **Lab internal event contract**: existing event metadata keeps `source`
  values `motion`/`manual`, adds `onvif` for native-triggered events; old event
  JSON files continue loading with defaults.
- **HTTP routes**: PTZ mutation routes require existing lab session and
  `X-Camera-Lab: 1`; status/diagnostics are read-only behind auth. Callback
  listener is a separate LAN-only opt-in endpoint with no browser route.
- **Compatibility/rollback**: default-off means no listener/subscription or PTZ
  UI side effects; rolling back to the previous lab build leaves current event
  files and settings readable. Failed subscription/PTZ service returns bounded
  errors and leaves pixel motion/UI usable.
- **Deployment**: no Docker stack changes required; callback bind/URL is an
  operator configuration and must be reachable from the camera on the LAN.
  No new external dependency; Go stdlib only.

## Traceability and verification

| Requirement/acceptance IDs | Planned paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, US-01 AC-01, AC-06, US-04 AC-04 | `config.go`, `settings.go`, `main.go`, `onvif_events.go`, `index.html` | Config default tests; listener disabled test; UI state transition tests/manual check | Pending — not implemented |
| FR-02, US-01 AC-02, AC-05 | `onvif_events.go`, `onvif.go` (if shared helpers needed) | Fake SOAP subscribe/renew/expiry/failure tests; authorized C250 renewal check | Pending |
| FR-03, FR-04, US-01 AC-03, AC-04, US-02 AC-02, AC-03 | `onvif_events.go`, `onvif_events_test.go` | XML fixture table tests: multi-message, duplicates, wrong source/content/size/topic, stale UtcTime | Pending |
| FR-05, US-02 AC-01, AC-04, AC-05 | `motion.go`, `motion_test.go`, `event_store.go`/tests, `onvif_events.go` | Fake source state transitions; source compatibility fixture; fallback test | Pending |
| FR-06, US-03 AC-01..AC-04 | `ptz.go`, `ptz_test.go`, `main.go`, `index.html`, `security.go` tests | Fake SOAP PTZ capabilities/move/preset/error tests; auth/CSRF route tests; UI manual check | Pending |
| FR-07, US-03 AC-05, US-04 AC-01..AC-03 | `onvif_events.go`, `ptz.go`, `motion.go`, `index.html` | Controlled-clock suppression tests; auto-tracking manual check only when user enables it | Pending |
| FR-08, FR-09, NFR-01..NFR-04, SC-03 | `README.md`, `.env.example`, `onvif_events.go`, `onvif.go`, `logging.go`, `security.go`, `index.html` | Fake capability-profile tests; docs review, redaction tests, UI trigger-state/capability checks, `gofmt`, `go test ./...`, `go vet ./...`, targeted `go test -race` | Pending |
| FR-10, US-05 AC-01..AC-05, SC-04 | `onvif_events.go`, `detection.go`, `motion.go`, `insights.go`, `event_store.go` and tests, `index.html` | Fake native signal fixtures with provenance; local-verification/hint tests; authorized per-feature discovery capture (person, pet, tamper/others) | Pending |
| SC-01, SC-02, SC-04 | Lab on authorized C250 | Manual checklist: motion/people trigger, renewal, fallback, capability matrix, verified smart hints, reversible PTZ/preset, no event during settle | Pending authorization/implementation |

## Debt, risks, exceptions

- **Callback reachability/security**: push requires a LAN-reachable listener
  from the camera; opt-in configuration and source-IP/token restrictions are
  required. If the deployment cannot expose one, native events are unavailable
  on this firmware and pixel mode remains the fallback.
- **UtcTime/stale/repeated notifications**: observed behavior means timestamps
  are receipt-time based and repeated active messages are deduped; unknown
  camera quirks need regression fixtures.
- **Auto-tracking validation gap**: auto-tracking is user-disabled; the guard
  must be conservative and marked unvalidated until enabled for a manual test.
  No claim of tracking control through ONVIF.
- **Unsupported/unverified device features**: privacy shutter/masks and
  PullPoint remain unsupported; line-crossing/intrusion/TPSmartEvent and pet
  smart values are consumed only after their configured/delivered payload is
  verified by an authorized discovery capture. Advertised-only topics remain
  diagnostics.
- **Existing lab scope**: production NodeHerder integration remains governed by
  spec 135 and its open research/deployment decisions; this spec only enables
  the experiment.
- No exceptions requested or approved.

## Completion

Pending implementation. Before completion: record actual Go test/vet/race
results, fake-fixture coverage for every AC, README/config/security updates,
and authorized manual C250 evidence (including auto-tracking validation if/when
enabled). This planning change adds no application code.
