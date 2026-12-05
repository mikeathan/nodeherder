# Tasks: System health and status page

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (T024 is post-merge)
Implementation and verification are recorded in the plan; T024 deliberately waits for merge.

## Decisions and contract

- [x] T001 — Confirm the snapshot shape, status rules and WS names in the plan; IDs: FR-01/03,
  AC-01/17; done: any change recorded in spec/plan before code.
- [x] T002 — Validate `zigbee2mqtt/bridge/state` retained online/offline behaviour with the fake
  broker; IDs: AC-07, Q2; done: fallback behaviour test; document if unsupported.

## Backend observability

- [x] T003 — Add `mqtt.Status`/`Status()` tracking: connected, reconnects, sanitized last-error
  category/time, last message, startup attempt; IDs: FR-04, AC-05/06/09; done: fake
  connect/loss/reconnect tests and race check.
- [x] T004 — Subscribe and record `bridge/state` and `bridge/devices` receipt; filter the state
  topic before controller ingestion; IDs: AC-07/08; depends: T002; done: mqtt tests, seven-topic
  helper updated.
- [x] T005 — Add `MaintenanceStatus` to metrics domain/repository, record prune start/finish/error
  in `MetricsRepo.Prune`, delegate through `AppStore`; IDs: FR-05, AC-10/11; done: success/failure
  tests and mock zero value.
- [x] T006 — Add `lanes.Executor.Stats()` (busy/queued/capacity/rejected); IDs: FR-06, AC-13; done:
  unit test proves queued counts and no keys.
- [x] T007 — Add `Diagnostics()` to `EventHub`, delegate to `WebSocket.Diagnostics`, and update
  mock event hubs; IDs: FR-06, AC-14; done: event-hub test plus mock compilation.
- [x] T008 — Add integration runtime `Status()` (available/error/queue/running/capacity); IDs:
  FR-07, AC-15; done: service test.
- [x] T009 — Extract cached storage usage from `system_storage.go` into a reusable provider
  (30-second single-walk cache); IDs: FR-05, NFR-01, AC-10/18; done: existing storage route test
  unchanged plus cache-count test.

## Backend aggregate and transports

- [x] T010 — Create `internal/systemhealth` snapshot, source interfaces, status aggregation and
  signature; IDs: FR-01/11, AC-05–16; done: table tests for every status rule, startup unknown,
  volatility exclusion, payload size and privacy.
- [x] T011 — Add monitor ownership: 5-second timer, change-only broadcast, context shutdown,
  `Wait` for tests; IDs: NFR-02, AC-19, BE-03; done: fake-clock broadcast count and shutdown test.
- [x] T012 — Add protected `GET /api/system/health`; IDs: FR-02, AC-01/02; done: authenticated
  shape, unauthorized rejection and content-type tests.
- [x] T013 — Add WS `loadSystemHealth`/`systemHealth`, `OnLoadSystemHealth` and correlated reply;
  IDs: FR-03, AC-17; done: event-hub targeted-reply test.
- [x] T014 — Wire sources, version (`APP_VERSION` with `dev` fallback), monitor and route in
  `internal/hub.go`/`main.go`; add Dockerfile `ARG`/`ENV`; IDs: FR-10, AC-01/18; depends:
  T003–T013; done: `go build ./...` and wiring test where practical.

## Frontend

- [x] T015 — Add `contracts/system-health.ts` and `types/system-health.ts` runtime parser; IDs:
  FE-02, AC-16; done: valid/invalid payload tests.
- [x] T016 — Add `hub-state` snapshot state/getter/mutation/reset behaviour; IDs: FE-01,
  AC-03/04; done: store tests.
- [x] T017 — Add WS mapping and request-on-connect; IDs: FR-03, AC-17; done: ws store tests for
  reply, push and reconnect request.
- [x] T018 — Add the `system` Settings section and `SystemHealthSection.vue`; IDs: FR-08,
  AC-03/10–15; done: section registry test, page tests for loading/unknown/unavailable/degraded.
- [x] T019 — Add `SystemHealthIndicator.vue` to `AppHeader.vue`; IDs: FR-09, AC-04; done: visible
  only when degraded, labelled link, component test.
- [x] T020 — Update `sections.ts` aliases/tests and any documentation that says `system` means
  storage; IDs: FR-08/12; done: deep-link test.
- [x] T021 — Extend `frontend/tools/server/ws.mjs` and fixtures with `loadSystemHealth`, an
  ok/degraded switch and reset; IDs: FR-03/08, AC-03/04; done: mock parity with the shared shape.

## Documentation and release

- [x] T022 — Document the HTTP/WS contracts and privacy rules in
  `backend/docs/architecture.md`; IDs: FR-12, AC-16; done: review.
- [x] T023 — Bump `frontend/package.json` to the next MINOR (`X.Y.0`) once per PR; IDs: FR-12;
  done: recorded in PR.
- [ ] T024 — After merge, update plan 09/README status for FEAT-01 and record that DEP-02 can
  consume the health source; IDs: FR-12; done: status edit only after implementation.

## Verification

- [x] T025 — Backend: `go test ./...`, `go build ./...`, `go vet ./...`, and race on
  `internal/systemhealth`, `internal/mqtt`, `internal/lanes`, `internal/ws`,
  `internal/metrics`, `store`.
- [x] T026 — Frontend: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`.
- [x] T027 — Browser: new System health spec on desktop and mobile; keyboard/focus check; verify
  degraded indicator appears and clears with the fixture switch.
- [x] T028 — Privacy/size review: enumerate the payload against AC-16, assert <8 KiB, and confirm
  no raw error/path/topic/device value is present.
- [x] T029 — Record actual commands/results, unrun checks and limitations in the plan; leave the
  spec status Implemented only when all acceptance evidence exists.
