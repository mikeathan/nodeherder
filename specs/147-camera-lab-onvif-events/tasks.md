# Tasks: Camera lab ONVIF events and PTZ support

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented in the lab, fake-camera tests only; live checks pending

**Order of work** (IDs are stable, so they are not in sequence):

1. Decide and capture: T001, T002, T018
2. Baseline and refactor without behaviour change: T019, T020
3. Receive and compare: T003, T004, T005, T014, then T021 (shadow mode)
4. Native trigger: T006, T024, T025
5. Offload by trusted label: T026, T015, T016, T022
6. PTZ and view: T007, T023, T008, T009
7. Show, document, verify: T010, T011, T012, T013, T017

Steps 1 to 4 are useful on their own. PTZ (T007, then T023, then T008) needs
only step 1. The view guard T023 comes before the controls T008, so the camera cannot be
moved while privacy masks cover the wrong area. T009 also needs step 4.

Each task maps to requirement/acceptance IDs or a constitutional gate and names
paths, dependencies and completion evidence. Mark done only with evidence.

The steps for the open live checks are in
[LIVE_TESTS.md](../../experiments/camera-lab/LIVE_TESTS.md). Ticked tasks were checked with fake-camera tests; evidence and deviations are in the plan's
[Implementation record](plan.md#implementation-record). Open: T013 and T018 (live), T019 (counters
done, live baseline missing), T016 (label checks done, tamper does not pause insights), T017.

## Preparation

- [x] T001 — (Q1 and Q7 accepted; Q2, Q4, Q5 deferred to T013; written ADR review pending) Confirm Q1/Q2/Q4/Q5/Q7 assumptions and review ADR-001 in `spec.md` with the
  maintainer/lab user: callback listener exposure, auto-tracking movement
  evidence, preset/tour scope, per-feature smart-event payload discovery, and
  whether a camera label may replace local detection;
  IDs: US-01 AC-02, US-03 AC-01, US-04 AC-01..AC-03, US-05 AC-01..AC-05;
  depends: none; done: decisions/owners recorded or explicitly deferred.

- [ ] T018 — (partly done: results in `plan.md`; intrusion, tamper, pet, vehicle, raised
  hand and camera movement remain, paused by the user on 2026-12-24) Authorized live capture on the C250 (records payloads without
  credentials, tokens or addresses; removes temporary files); IDs: US-05 AC-01,
  AC-03, AC-04, Q5, Q6, Q8, Q9; depends: T001 and maintainer authorization for camera
  movement; done: the plan records an answer for each:
  - PullPoint with WS-Addressing headers: works or not.
  - Is `false` sent; repeat interval of `true`; granted lease; Renew, Unsubscribe and
    `SetSynchronizationPoint` behaviour.
  - Item name and topic for person, pet, vehicle, line crossing, intrusion and tamper,
    each switched on in the Tapo app in turn; in particular whether `TPSmartEvent`
    carries `IsPet`/`IsVehicle` or only the advertised `IsTPSmartEvent`.
  - Delay between motion and the person label.
  - Does a still person, or a raised hand, produce a signal?
  - Does `GetStatus` position change during a move, and does the move fire `IsMotion`?

- [x] T002 — Re-check applicable rules and branch scope in `plan.md`; IDs:
  NH-01..NH-06, BE-01..BE-05; depends: T001; done: rule status recorded.

## Coverage and implementation

- [ ] T019 — Count inferences per consumer (event, presence, overlay, pose, hand) and
  JPEG stream open time in `detection.go`, `pose_pipeline.go`, `live.go`,
  `metrics.go` and tests, then record a pixel-mode baseline; IDs: FR-17, US-06 AC-07,
  SC-05; depends: T002; done: counter tests pass and the baseline is in the plan.

- [x] T020 — Extract `eventSession` from `motionSampler` in `motion.go` without
  behaviour change; IDs: FR-05, NH-04; depends: T002; done: existing
  `motion_test.go` expectations pass unchanged.

- [x] T003 — Add fake ONVIF/callback fixture tests for parsing/validation in
  `experiments/camera-lab/onvif_events_test.go`; IDs: FR-03, FR-04, US-01
  AC-03, AC-04, US-02 AC-02, AC-03; depends: T002; done: table tests cover
  every known item name, both topic styles, `Initialized`, multiple messages, duplicates, unknown topics, malformed/oversized/wrong
  content, source checks and stale `UtcTime`; initially failing where applicable.

- [x] T004 — Implement opt-in ONVIF event configuration and, if T018 still needs push
  (ADR-001 reviewed), the callback listener
  in `experiments/camera-lab/onvif_events.go`, `config.go`, `settings.go`,
  `logging.go`/`security.go` as needed; IDs: FR-01, FR-03, NFR-02, US-01
  AC-01, AC-04, US-04 AC-04; depends: T003, T018; done: default-off test passes,
  no secret/callback token leak, bounded shutdown.

- [x] T005 — Implement the subscription for the transport chosen in T018: renewal,
  unsubscribe, synchronization point, address check, cancellable SOAP calls,
  readable fault text, backoff/degraded state and fake SOAP tests in `onvif_events.go`/`onvif.go`,
  `onvif_events_test.go`; IDs: FR-02, FR-14, US-01 AC-02, AC-05, AC-09, AC-10; depends: T004;
  done: fake server tests pass; live renewal remains pending manual check.

- [x] T006 — Add native trigger state machine and pixel fallback integration in
  `experiments/camera-lab/motion.go`, `motion_test.go`, `event_store.go` and
  `event_store_test.go`; IDs: FR-04, FR-05, NFR-01, US-02 AC-01, AC-02, AC-03,
  AC-04, AC-05, AC-06, AC-07; depends: T005, T020, T021; done: controlled-clock fake tests pass, event
  source `onvif` compatibility and fallback verified, pixel default unchanged; the
  pixel sampler keeps running until T024 and T025 are done, so inference cannot rise.

- [x] T007 — Add PTZ client and fake SOAP tests in
  `experiments/camera-lab/ptz.go`, `ptz_test.go`, with a timeout of at most 2 s on
  every continuous move and Stop on lost renewals and shutdown; IDs: FR-06, FR-16,
  US-03 AC-01, AC-02, AC-03, AC-06; depends: T002; done: capabilities/status/move/stop/preset
  round-trip and unsupported/error paths tested, preset limit enforced, no
  zoom UI when unsupported.

- [x] T008 — Add authenticated PTZ API routes and UI panel in
  `experiments/camera-lab/main.go`, `index.html`, `security.go`/tests; IDs:
  FR-06, FR-08, US-03 AC-01..AC-04; depends: T007, T023; done: auth/CSRF rejection
  tests and manual/desktop UI check recorded.

- [x] T009 — Implement PTZ/auto-tracking movement guard and stale-view signal in
  `onvif_events.go`, `ptz.go`, `motion.go`, `index.html`; IDs: FR-07, US-03
  AC-05, US-04 AC-01..AC-03; depends: T006, T007; done: controlled-clock
  suppression/settle tests pass; auto-tracking manual check remains pending
  until user enables it.

- [x] T010 — Wire ONVIF trigger states (`disabled`, waiting for first
  notification, native active with last receipt/time/topic, pixel fallback with
  reason), capability/signal matrix, callback/PTZ status and sanitized
  diagnostics/logs into the lab UI in `main.go`, `index.html`,
  `onvif_events.go`; IDs: FR-08, FR-09, US-01 AC-05, AC-06, US-05 AC-01, AC-05,
  NFR-02; depends: T004, T005, T008, T014, T021, T022, T023; done: source filter and event
  details show ONVIF events and camera labels; status/redaction/UI state
  checks pass; unproven subscription is not labelled native active.

- [x] T011 — Update `experiments/camera-lab/README.md`, `.env.example` and
  security notes for opt-in config, callback exposure, PTZ and auto-tracking
  limits; IDs: FR-08, NFR-02, SC-02; depends: T004, T008, T009, T022, T023; done: docs
  match implementation and contain no real credentials/tokens.

## Handoff and verification

- [x] T012 — Run lab checks: `gofmt -w .`, `go test ./...`, `go vet ./...`,
  targeted `go test -race ./...` (or affected package), and build to `/tmp` to
  avoid a repo binary; IDs: NFR-03, NFR-04, SC-03; depends: T003..T011, T014..T016, T019..T026; done:
  actual results recorded with failures/unrun reasons.

- [ ] T013 — Authorized manual C250 validation: subscribe/renew, motion/people
  trigger, event end, fallback when delivery fails, pixel/native measurement (SC-05),
  shadow agreement (SC-06), reversible
  pan/tilt and preset, own-move suppression, and auto-tracking only if enabled;
  IDs: SC-01, SC-02, SC-04, SC-05, SC-06, US-04 AC-01..AC-03, US-05 AC-01..AC-05;
  depends: T012 and maintainer authorization; done: results
  recorded in plan; no routine household-device tests.

- [x] T014 — Add capability/signal discovery and per-feature notification
  capture fixtures: inspect event topics/rules/observed values in
  `onvif_events.go`/`onvif.go`, `onvif_events_test.go`; IDs: FR-09, US-05
  AC-01, AC-03, AC-04, AC-05; depends: T003, T018; done: fake profiles show
  unavailable/advertised/configured/observed states; T018 payloads added as fixtures.

- [x] T015 — Store native signals with provenance: attach the optional `native` list
  (label, topic, rule, first/last received) to events and status, separate from
  `Person`; IDs: FR-10, US-05
  AC-02..AC-05, US-02 AC-04; depends: T006, T014; done: fake signal tests pass,
  camera labels never appear as local boxes or confidence, old event files load.

- [ ] T016 — Add local verification for untrusted labels in
  `detection.go`/`sharedDetector`, `motion.go`, `insights.go` and
  `event_store.go` tests; person triggers one local check;
  pet triggers cat/dog verification; tamper can pause
  view-dependent insights; unknown values are diagnostics only; IDs: FR-10,
  US-05 AC-02..AC-04, US-06 AC-02; depends: T015; done: repeated/conflicting native-vs-
  local tests recorded, no device actions.

- [x] T021 — Shadow mode with per-label agreement counters and delay in
  `onvif_events.go`, `motion.go` and tests; IDs: FR-11, US-06 AC-01; depends: T005,
  T014; done: the same fake scene gives identical events in pixel and shadow mode.

- [x] T022 — Trusted labels in `settings.go`, `motion.go`, `detection.go`,
  `insights.go`, `index.html` and tests; IDs: FR-10, FR-12, US-06 AC-03, AC-04, AC-06;
  depends: T006, T016, T025, T026; done: the counting fake detector sees no call
  for trusted-only events and one after fallback; silence never sets `Absent`; a
  settings request without the field keeps it.

- [x] T023 — Reference view and masks, in every event mode, in `ptz.go`, `main.go`
  (`handleEventManual`, `handleSnapshot`), `motion.go`, `insights.go`, `settings.go` and
  tests; IDs: FR-15, US-03 AC-07, AC-08, US-04 AC-03; depends: T007; done: with masks
  set, no event picture, manual capture or snapshot is produced while the view is away
  or unknown, and movement needs a confirmed reference.

- [x] T024 — Delivery proof and check in `onvif_events.go`, `motion.go` and tests;
  IDs: FR-13, US-01 AC-07, AC-08, AC-10; depends: T006; done: with a controlled clock,
  a silent subscription never pauses pixel sampling and a dead one falls back.

- [x] T025 — Feed native activity and the quiet heartbeat to `sceneActivity` in
  `onvif_events.go`, `activity.go` and tests; IDs: FR-12, NFR-01, US-06 AC-05; depends:
  T006, T024; done: presence and pose keep the quiet pace while native is proven and
  run ungated after the heartbeat stops.

- [x] T026 — Per-feature routing in `feature_router.go`, `feature_router_test.go`,
  `settings.go` and `index.html`; IDs: FR-18, US-07 AC-01..AC-07; depends: T014, T021;
  done: fake cameras with full signals, motion only and no events each give the expected
  route, and a changed camera is learned again.

- [ ] T017 — Final traceability and rule review in `plan.md`/`tasks.md`; IDs:
  NH-01..NH-06, BE-01..BE-05; depends: T012, T013; done:
  every AC/FR mapped to passed, failed or unrun evidence; open risks/debt
  retained; no unapproved exception.

## Exercise follow-up

- [x] T027 — View advice and check in `exercise.go`, `index.html` and tests; IDs: FR-19,
  US-08 AC-01, AC-02; done: a calculated squat from the front asks to turn, from the side
  counts 5 of 5.
- [x] T028 — Whole-repetition time and partial feedback in `exercise.go` and tests; IDs:
  FR-20, US-08 AC-03, AC-04; done: waiting is left out of the time, a shallow squat is
  explained.
- [x] T029 — Own retention and weekly summary in `exercise.go`, `config.go`, `settings.go`,
  `index.html` and tests; IDs: FR-21, US-08 AC-05, AC-06; done: a 29-day-old workout stays
  with 1 h event retention.
- [ ] T030 — Real workout: squat, curl and lateral raise, 10 repetitions each, counted by hand,
  in the recommended view; IDs: US-08; done: at least 9 of 10 counted, false counts noted.
