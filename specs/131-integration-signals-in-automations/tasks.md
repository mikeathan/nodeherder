# Tasks: Integration signals in automation triggers, conditions and notifications

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | ADR: [adr-001](adr-001-integration-signal-boundary.md) | Status: complete locally (maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and records paths,
dependencies and completion evidence. No task touched household devices or live providers.

## Preparation

- [x] T001 — Record outcomes, scope, contract shapes, proposed Q1–Q7 resolutions and ADR-001;
  IDs: NH-01, NH-04; done: spec/plan/ADR drafted 2026-12-19 before production edits.
- [x] T002 — Read parent/backend/frontend constitutions, Go/Vue/integration rules and clean-code
  guidance; IDs: NH-01, BE-01, FE-01; done: rule checks recorded in plan.md.
- [x] T003 — Implement capability-owned signal descriptors/extraction and registry dispatch;
  IDs: FR-01, AC-07/08/10; paths: `backend/models/integrations/signal.go`,
  `backend/internal/integrations/capabilities/registry.go`,
  `capabilities/{weather,airquality,alerts,fuel}/signals.go` + companion tests; done:
  `go test ./models/integrations/... ./internal/integrations/capabilities/...` pass.

## Backend runtime and automation engine

- [x] T004 — Add runtime signal catalog/read and post-commit publication observer; IDs: FR-02/03,
  AC-01/04/07/09/10/17; paths: `internal/integrations/runtime/{signals.go,publication_observer.go,
  service.go,publication_result.go,response.go,coordinator.go,service.go}` + companion tests;
  done: `go test` and `-race` runtime package pass; observer tests cover commit/304/failure/
  preview/disabled/cleared/panic isolation.
- [x] T005 — Add automation integration trigger/condition model, validation, dependency/re-target
  exclusion, comparison helpers and run-history origin; IDs: FR-04/05/06, AC-01..AC-08/AC-15/16;
  paths: `internal/automations/{integration.go,trigger.go,condition.go,trigger_dependencies.go,
  engine.go,device.go,context.go,run_history.go}` + `integration_test.go`; done: targeted and full
  automations package tests pass; existing device/sun tests unchanged.
- [x] T006 — Add publication evaluation/baseline and signal binding to engine/controller;
  IDs: FR-03/06, AC-03..AC-06/AC-16/17; paths: `internal/automations/{engine.go,integration.go,
  context.go}`, `internal/controllers/hub-controller.go`; done: baseline/no-replay, overlay,
  manual-run, origin, dependency-index, controller FIFO/bound/shutdown tests pass.
- [x] T007 — Add bounded notify placeholder parsing/resolution and fail-closed sending;
  IDs: FR-07, AC-11..AC-13; paths: `internal/automations/{integration.go,notify_action.go}` +
  `integration_test.go`/`notify_action_test.go`; done: template grammar, overlay/live resolution,
  limit, missing/stale failure and no-send tests pass.
- [x] T008 — Add protected catalog route and hub/controller wiring; IDs: FR-02/08, AC-01/09/17;
  paths: `internal/api/automation_signals.go`, `internal/hub.go`,
  `internal/integrations/service.go` + `automation_signals_test.go`; done: auth/200/sanitization/
  503 handler tests and runtime observer wiring compile/tests pass.

## Frontend contracts, domain and editor

- [x] T009 — Add integration trigger/condition/origin types, catalog contracts, template helpers,
  summaries/validation/matching-condition rules; IDs: FR-08, AC-01/02/11/14/15/16; paths:
  `frontend/src/types/{automation.type.ts,automation-signals.type.ts}`,
  `contracts/{automations.ts,integration-signals.ts}`,
  `domain/{integration-signals.ts,automation.ts,automation-history.ts}` + Jest companions;
  done: targeted Jest 6 suites/69 tests pass (plus new tests total 70+ after additions).
- [x] T010 — Add automation signals service/composable and editor controls (trigger, condition,
  notify placeholders, integration indicator, missing/disabled/stale feedback); IDs: FR-08,
  AC-01/02/11/14/15; paths: `services/automation-signals.service.ts`,
  `composables/{useIntegrationSignals.ts,useAutomationDraft.ts}`,
  `components/automations/{AutomationList.vue,editor/AutomationEditor.vue,
  editor/IntegrationSignalFields.vue,editor/TriggerCard.vue,editor/ConditionRow.vue,
  editor/actions/NotifyAction.vue}`, `components/ui/icons.ts`; done: Jest, lint, build,
  type-check:e2e pass.
- [x] T011 — Update mock server route/fixtures and browser coverage; IDs: FR-08/09,
  AC-01/02/11/14/15/16; paths: `frontend/tools/server/{automation-signals.mjs,routes.mjs,
  routes.test.mjs}`, `e2e/{automations.spec.ts,support/ui.ts}`; done: Playwright automations
  desktop 13/13 passes (including new integration flow) and mobile new case passes.

## Verification and docs

- [x] T012 — Update docs/contracts/version; IDs: FR-09, AC-14..AC-18; paths:
  `docs/api/{openapi.yaml,websocket-events.md}`, `backend/docs/architecture.md`,
  `specs/068-automation-feedback-loop-guard/{spec.md,plan.md}`, `README.md`, `specs/README.md`,
  `frontend/package.json`/lock at 3.16.0 MINOR; done: OpenAPI parses/Redocly valid (existing
  warnings remain), docs links checked, diff-check clean.
- [x] T013 — Run backend/frontend checks, record actual results and remaining gaps; IDs: SC-01,
  NH-05; commands from plan.md; done: results recorded in plan.md; `go test ./...`/`go build ./...`
  package-pattern sweep is blocked by pre-existing `backend/data/device-providers` permission
  denied, so explicit package sweep excluding data ran green; full Jest has 6 pre-existing
  Node-18 locale/File environment failures (186 suites/1362 tests pass); Node mock route test
  unrun on Node 18 due no global WebSocket; browser route exercised by Playwright.
- [x] T014 — Final diff/rules review and docs/handoff; IDs: NH-01/03/04/05, BE/FE rules; done:
  reviewed contracts/ownership/cleanup/GoDoc/JSDoc; residual gaps listed in plan Debt/risks.

## Independent reviewer correction round (2026-12-19)

- [x] T015 — Fix restore of `integration` run-history origin; add restart coverage in
  `run_history_test.go`/`run_history_store_test.go`; IDs: FR-06, AC-16; done: integration origin
  survives restart with trigger name intact.
- [x] T016 — Revalidate queued publication overlays at evaluation time (instance exists/enabled/
  ready/fresh/no publication failure) and reject last-good reads after failed publication; IDs:
  FR-02/03, AC-03/04/10/12/17; done: `runtime/signals.go` + `signals_test.go` delayed TTL,
  disabled/deleted/failure cases pass.
- [x] T017 — Add signal-configuration observer wired through hub/controller/engine so instance
  removal or definition changes demote/recover recipes and clear removed-instance baselines; IDs:
  FR-03/06, AC-15/02; done: runtime/signals_test.go, controllers/hub-controller_internal_test.go,
  and engine_test.go live revalidation/baseline cases pass.
- [x] T018 — Fix pollen unit to `grains/m³`, narrow device dependency index for integration
  conditions, preserve missing enum/signal UI state and selector prop binding, add OpenAPI recipe
  schemas and spec-index count, split tests into source-owner companion files, add composable and
  browser missing-reference coverage; done: `go test` sweep/build/vet/race, lint/build/
  type-check:e2e, Jest 187 suites/1,365 pass (+6 pre-existing env failures), Playwright
  automations desktop+mobile 22/22, OpenAPI lint pass; re-review loop completed clear.

## Handoff evidence

- Backend: explicit package sweep (`go test . ./internal/... ./models/... ./repository/... ./store/...
  ./utils/... ./configs/... ./testing/...`) pass; build and vet pass; race pass on
  `./internal/automations/... ./internal/integrations/... ./internal/controllers/... ./internal/api/...`
  after reviewer corrections.
- Frontend: targeted Jest 7 suites/72 tests pass; full Jest 187 suites/1,365 tests pass with the
  same 6 pre-existing Node-18/locale/File environment failures in unrelated suites; lint 0 errors
  (112 pre-existing warnings); build pass; `type-check:e2e` pass; Playwright automations desktop+
  mobile 22/22 pass.
- Documentation: OpenAPI valid via Redocly (127 warnings, 0 errors); OpenAPI recipe schemas and
  spec index count updated; mock route exercised by Playwright; full
  `tools/server/routes.test.mjs` requires Node 24's global WebSocket (unrun on local Node 18).
- No approved exceptions requested; maintainer review of proposed Q1–Q7 remains pending.
