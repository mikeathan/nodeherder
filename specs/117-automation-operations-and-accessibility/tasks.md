# Tasks: Automation operations polish, cleanup truth and accessibility

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Implementation

- [x] T001 — Add bounded run summary and all-clear result/generations to `RunHistory`; attach
  additive `run` to inventory/engine; tests; IDs: FR-01/AC-01; depends: spec/plan.
  Evidence: `TestRunHistorySummaryAndClearAllSnapshot`, `TestEngineInventoryIncludesBoundedRunSummary`.
- [x] T002 — Add controller broadcast, protected rate-limited clear-all route and hub wiring;
  tests; IDs: FR-02/AC-04,05.
  Evidence: `POST /api/automations/history/clear`, `GET /api/automations/history/summary`, `AutomationHistoryCleared` broadcast; handler/route/controller tests PASS (including hidden/omitted-recipe totals).
- [x] T003 — Update frontend types/domain/contracts/store for summaries and clear-all event;
  Jest tests; IDs: FR-02/AC-01..03.
  Evidence: `domain/automation-history.ts`, automation store (bounded/deduped/fenced summaries, real-entry compact outcome ring, stale-inventory reconciliation, reconnect epoch reset, malformed-clear ignore, live generation fencing, open-clear ring/watermark preservation, closed-view clears, zero/nonzero watermark reconciliation and clear-all generations); Jest 187 suites/1300 tests PASS.
- [x] T004 — Add polished row run/failure indicator opening history; extend Go browser fixture;
  IDs: FR-02/AC-02.
  Evidence: `AutomationList.vue`, `/__test/record-failure`; Playwright failure-row flow PASS.
- [x] T005 — Update CleanupSection with accurate hub maintenance card/count/confirm/links;
  Node mock parity; browser coverage desktop/mobile; IDs: FR-03/AC-06,08.
  Evidence: `CleanupSection.vue` uses authoritative `GET /api/automations/history/summary`, refreshes on live runs/before confirm, invalidates requests on unmount; Node mock route/state; `routes.test.mjs` hidden-recipe totals/watermark PASS; Playwright cleanup flow desktop+mobile PASS.
- [x] T006 — Add axe dependency and desktop main-route axe check; triage/fix findings;
  IDs: FR-04/AC-07.
  Evidence: `@axe-core/playwright` 4.14.1; `layout.spec.ts` scan clean for serious/critical across all 10 settings sections after contrast-token and accessible-name fixes.

## Documentation and verification

- [x] T007 — Update OpenAPI/API docs/WS catalogue/spec index/improvement plans.
  Evidence: `docs/api/{openapi.yaml,README.md,websocket-events.md}`, `docs/improvement-plans/04-frontend-ui.md`, `specs/README.md`.
- [x] T008 — Run Go tests/race/vet/build, Jest, lint/type-check/build, Playwright; update
  plan/tasks actuals; gates: NH-05.
  Evidence: plan.md traceability; full browser matrix and OpenAPI CI lint deferred to spec 120.

## Results

- Backend tests, affected race suites, vet and build: PASS.
- Frontend Node 24: Jest 187/1300 PASS; lint 0 errors; type-check:e2e/build/build:e2e PASS.
- Post-review affected desktop 25 / mobile 12 Playwright and all-section axe scan PASS; full matrix and OpenAPI lint recorded in spec 120.
