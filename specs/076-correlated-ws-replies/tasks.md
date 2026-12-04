# Tasks: Correlated WebSocket request replies

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Confirm current behaviour, consumers and mock paths; IDs: FR-01..05; done: plan
  context and [plan 03, PERF-01](../../docs/improvement-plans/03-performance.md).
- [x] T002 — Check NH/BE/FE rules in `plan.md`; IDs: gate; done: constitution table PASS.

## Coverage and implementation

- [x] T003 — Go regression tests: correlated metrics only to requester; uncorrelated broadcast;
  correlated failure; state result broadcast; invalid id; settings result targeting.
  IDs: AC-01..05; paths: `backend/internal/ws/eventhub_test.go`, `eventhub_internal_test.go`;
  done: failing before implementation, passing after.
- [x] T004 — Envelope fields + session-aware dispatch + delivery rule + request validation.
  IDs: FR-01..05; paths: `backend/internal/ws/eventhub.go`; done: T003.
- [x] T005 — `WebSocket.Reply` and shared frame encoding; `Start` session parameter.
  IDs: AC-06, FR-05; paths: `backend/internal/ws/websocket.go`; done: transport tests.
- [x] T006 — Jest tests: id on frames, replyTo releases, legacy fallback, timeout, disconnect,
  eviction. IDs: AC-07..11, NFR-02; paths:
  `frontend/src/__tests__/store/modules/ws/index.test.ts`; done: passing.
- [x] T007 — Browser pending registry and id attachment. IDs: AC-07..11; paths:
  `frontend/src/store/modules/ws/index.ts`, `frontend/src/contracts/ws.ts`; done: T006.
- [x] T008 — Mock parity: `replyTo` on request replies, none on state frames.
  IDs: AC-12; paths: `frontend/tools/server/ws.mjs`, `utils.mjs`; done: e2e.
- [x] T009 — Docs: WS correlation contract and plan status; IDs: NH-04/BE-05; paths:
  `docs/integrations.md`, `docs/improvement-plans/03-performance.md`; done: review.

## Handoff

- [x] T010 — Backend checks: build, vet, `go test ./...`, `-race ./internal/ws/...`; IDs: NH-05;
  done: all pass 2026-12-04.
- [x] T011 — Frontend checks: Jest, lint, build, type-check:e2e; IDs: NH-05;
  done: 170 suites/1160 tests pass, lint 0 errors, build ok, type-check:e2e ok 2026-12-04.
- [x] T012 — Browser checks: full desktop Playwright suite; IDs: AC-13, SC-01;
  done: 226 passed, 9 pre-existing skips (5.1 min) after the local dev stack was stopped.
- [x] T013 — Final rule review of the diff, record results, MINOR bump in
  `frontend/package.json`; gate: NH-01/04/05; done: PR report.
- [x] T014 — Review follow-up: answer `loadMetrics` handler errors instead of leaving the
  correlated request silent; IDs: AC-02; paths: `backend/internal/ws/eventhub.go`,
  `backend/internal/ws/eventhub_test.go`; done: `TestCorrelatedMetricsErrorRepliesToRequester`.
- [x] T015 — Review follow-up: release pending timers in tests that never answer the socket,
  make the capture socket closable, and unit-test `parseCorrelationId`; IDs: NFR-02, FE-02;
  paths: `src/__tests__/{store/modules/hub/commands,composables/useDeviceSettings,helpers/ws-capture,contracts/ws}`;
  done: full Jest with `--detectOpenHandles` exits clean.
