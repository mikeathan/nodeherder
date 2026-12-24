# Tasks: Camera lab ONVIF events and PTZ support

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Draft — planning only; no implementation started

Each task maps to requirement/acceptance IDs or a constitutional gate and names
paths, dependencies and completion evidence. Mark done only with evidence.

## Preparation

- [ ] T001 — Confirm Q1/Q2/Q4/Q5 assumptions in `spec.md` with the
  maintainer/lab user: callback listener exposure, auto-tracking movement
  evidence, preset/tour scope, and per-feature smart-event payload discovery;
  IDs: US-01 AC-02, US-03 AC-01, US-04 AC-01..AC-03, US-05 AC-01..AC-05;
  depends: none; done: decisions/owners recorded or explicitly deferred.

- [ ] T002 — Re-check applicable rules and branch scope in `plan.md`; IDs:
  NH-01..NH-06, BE-01..BE-05; depends: T001; done: rule status recorded.

## Coverage and implementation

- [ ] T003 — Add fake ONVIF/callback fixture tests for parsing/validation in
  `experiments/camera-lab/onvif_events_test.go`; IDs: FR-03, FR-04, US-01
  AC-03, AC-04, US-02 AC-02, AC-03; depends: T002; done: table tests cover
  multiple messages, duplicates, unknown topics, malformed/oversized/wrong
  content, source checks and stale `UtcTime`; initially failing where applicable.

- [ ] T004 — Implement opt-in ONVIF event configuration and callback listener
  in `experiments/camera-lab/onvif_events.go`, `config.go`, `settings.go`,
  `logging.go`/`security.go` as needed; IDs: FR-01, FR-03, NFR-02, US-01
  AC-01, AC-04, US-04 AC-04; depends: T003; done: default-off test passes,
  no secret/callback token leak, bounded shutdown.

- [ ] T005 — Implement WS-BaseNotification push subscription, renewal,
  backoff/degraded state and fake SOAP tests in `onvif_events.go`/`onvif.go`,
  `onvif_events_test.go`; IDs: FR-02, US-01 AC-02, AC-05; depends: T004;
  done: fake server tests pass; live renewal remains pending manual check.

- [ ] T006 — Add native trigger state machine and pixel fallback integration in
  `experiments/camera-lab/motion.go`, `motion_test.go`, `event_store.go` and
  `event_store_test.go`; IDs: FR-04, FR-05, NFR-01, US-02 AC-01, AC-02, AC-03,
  AC-04, AC-05; depends: T005; done: controlled-clock fake tests pass, event
  source `onvif` compatibility and fallback verified, pixel default unchanged.

- [ ] T007 — Add PTZ client and fake SOAP tests in
  `experiments/camera-lab/ptz.go`, `ptz_test.go`; IDs: FR-06, US-03 AC-01,
  AC-02, AC-03; depends: T002; done: capabilities/status/move/stop/preset
  round-trip and unsupported/error paths tested, preset limit enforced, no
  zoom UI when unsupported.

- [ ] T008 — Add authenticated PTZ API routes and UI panel in
  `experiments/camera-lab/main.go`, `index.html`, `security.go`/tests; IDs:
  FR-06, FR-08, US-03 AC-01..AC-04; depends: T007; done: auth/CSRF rejection
  tests and manual/desktop UI check recorded.

- [ ] T009 — Implement PTZ/auto-tracking movement guard and stale-view signal in
  `onvif_events.go`, `ptz.go`, `motion.go`, `index.html`; IDs: FR-07, US-03
  AC-05, US-04 AC-01..AC-03; depends: T006, T007; done: controlled-clock
  suppression/settle tests pass; auto-tracking manual check remains pending
  until user enables it.

- [ ] T010 — Wire ONVIF trigger states (`disabled`, waiting for first
  notification, native active with last receipt/time/topic, pixel fallback with
  reason), capability/signal matrix, callback/PTZ status and sanitized
  diagnostics/logs into the lab UI in `main.go`, `index.html`,
  `onvif_events.go`; IDs: FR-08, FR-09, US-01 AC-05, AC-06, US-05 AC-01, AC-05,
  NFR-02; depends: T004, T005, T008, T014; done: status/redaction/UI state
  checks pass; unproven subscription is not labelled native active.

- [ ] T011 — Update `experiments/camera-lab/README.md`, `.env.example` and
  security notes for opt-in config, callback exposure, PTZ and auto-tracking
  limits; IDs: FR-08, NFR-02, SC-02; depends: T004, T008, T009; done: docs
  match implementation and contain no real credentials/tokens.

## Handoff and verification

- [ ] T012 — Run lab checks: `gofmt -w .`, `go test ./...`, `go vet ./...`,
  targeted `go test -race ./...` (or affected package), and build to `/tmp` to
  avoid a repo binary; IDs: NFR-03, NFR-04, SC-03; depends: T003..T011, T014..T016; done:
  actual results recorded with failures/unrun reasons.

- [ ] T013 — Authorized manual C250 validation: subscribe/renew, motion/people
  trigger, inactive settle, fallback when subscription fails, reversible
  pan/tilt and preset, own-move suppression, and auto-tracking only if enabled;
  IDs: SC-01, SC-02, SC-04, US-04 AC-01..AC-03, US-05 AC-01..AC-05; depends: T012, T014..T016, T001; done: results
  recorded in plan; no routine household-device tests.

- [ ] T014 — Add capability/signal discovery and per-feature notification
  capture fixtures: inspect event topics/rules/observed values in
  `onvif_events.go`/`onvif.go`, `onvif_events_test.go`; IDs: FR-09, US-05
  AC-01, AC-03, AC-04, AC-05; depends: T002; done: fake profiles show
  unavailable/advertised-only/configured/observed states; authorized live
  discovery captures exact person/pet/tamper/other smart payloads for mapping.

- [ ] T015 — Implement verified native hint handling and provenance:
  person/pet/other smart signals trigger/immediately check local detector and
  insight paths without claiming local confirmation; attach optional native
  source/topic/rule/value metadata to events/status; IDs: FR-10, US-05
  AC-02..AC-05, US-02 AC-04; depends: T006, T014; done: fake signal tests pass,
  local boxes/confidence/pose remain authoritative, old event files load.

- [ ] T016 — Add local verification wiring for native hints in
  `detection.go`/`sharedDetector`, `motion.go`, `insights.go` and
  `event_store.go` tests; person hint triggers immediate/local detection;
  mapped pet hint triggers cat/dog verification; tamper can pause
  view-dependent insights; unknown values are diagnostics only; IDs: FR-10,
  US-05 AC-02..AC-04; depends: T015; done: repeated/conflicting native-vs-
  local tests recorded, no device actions.

- [ ] T017 — Final traceability and rule review in `plan.md`/`tasks.md`; IDs:
  NH-01..NH-06, BE-01..BE-05; depends: T012, T013, T014, T015, T016; done:
  every AC/FR mapped to passed, failed or unrun evidence; open risks/debt
  retained; no unapproved exception.
