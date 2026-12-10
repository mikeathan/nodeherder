# Tasks: Orphaned automation recovery and re-targeting

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs; mark done only with evidence.

## Preparation

- [ ] T001 — Review spec questions Q-01…Q-05 and ADR-001 with the maintainer; IDs: FR-01, FR-04, FR-05; done: decisions recorded 2026-12-10; maintainer review pending.
- [x] T002 — Confirm `Device.GetExpose` is the correct validity check for every device-trigger and expose-condition name (Q-04); IDs: FR-04/AC-09; done: test evidence or a narrowed validation rule in `plan.md`.
- [x] T003 — Re-read the spec-068 guard and spec-075 disabled retirement; confirm no execution/selection change; IDs: NFR-02/AC-02/04; done: plan check updated with evidence.

## Coverage and implementation

- [x] T004 — Regression test: a stored recipe with a missing host is absent from `GetAllTriggers` but present in `GetInventory` with `missing-device` and a bounded issue; IDs: FR-01/AC-01; depends: T003; paths: `backend/internal/automations/engine_test.go` (new `inventory_test.go` only if a new source file owns it); done: failing-before/pass-after output recorded.
- [x] T005 — Implement `AutomationStatus`, inventory item JSON, `rejected` snapshot, `GetInventory`, and reload/add/delete status updates; IDs: FR-01/FR-03; depends: T004; paths: `backend/internal/automations/inventory.go`, `engine.go`; done: T004 passes; active-generation-preservation test passes.
- [x] T006 — Add `ErrAutomationSourceMissing` and wrap `FindBridgeInfo`; test missing vs disabled classification; IDs: FR-01/AC-01/04; paths: `backend/internal/automations/device.go`, `device_test.go`; done: classification tests pass.
- [x] T007 — Regression tests for execution refusal: device event, manual run and sun timer against an orphan publish no command; IDs: FR-02/AC-02; depends: T005/T006; paths: `engine_test.go`, `sun_handler_test.go`; done: device/manual tests observe no MQTT calls; unready ids have no sun registration.
- [x] T008 — Regression tests for `Retarget`: valid move, forced disabled, target already has a recipe, target missing/disabled, missing trigger/condition property (including sun conditions), invalid action, delete/rollback failure, retired source, ready target without a file, target history clear, concurrent update, restart persistence; IDs: FR-04/FR-05/AC-07…14; depends: T005/T006; paths: `engine_test.go`, `device_test.go`; done: table tests + `-race` pass.
- [x] T009 — Implement `AutomationEngine.Retarget` with `updateMu`, validation, new-before-old file order, rollback and rejection/history cleanup; IDs: FR-04/FR-05; depends: T008; paths: `engine.go`, `inventory.go`; done: T008 passes.
- [x] T010 — Add WS `retargetAutomation`, load/delete inventory responses and controller wiring; IDs: FR-04/FR-06/AC-17; depends: T009; paths: `backend/internal/ws/eventhub.go`, `backend/internal/controllers/hub-controller.go`, `hub-controller_test.go`, `eventhub_test.go`; done: event-hub routing/broadcast tests and desktop/mobile browser cases pass; controller parsing is exercised by the Go browser fixture.
- [x] T011 — Frontend types/contracts/store: optional status/issue, `retarget` action, WS reply mapping; IDs: FR-06/FR-07/AC-17; paths: `frontend/src/types/automation.type.ts`, `frontend/src/contracts/automations.ts`, `frontend/src/store/modules/automation/index.ts`, `frontend/tools/server/ws.mjs`, `frontend/src/__tests__/store/modules/automation/index.test.ts`; done: Jest tests for optimistic move and failure path.
- [x] T012 — Domain validation regression tests and implementation for a missing source and missing host properties; IDs: FR-04/FR-07/AC-08/09; paths: `frontend/src/domain/automation.ts`, `frontend/src/__tests__/domain/automation.test.ts`; done: field-path tests pass; healthy-recipe validation unchanged.
- [x] T013 — Editor/list UI: status card/banner, source picker (no existing recipe), blocked save without source, retarget path, hide Run/enable for unready rows, keep export/delete; IDs: FR-06/FR-07/AC-01/05…11; paths: `frontend/src/components/automations/AutomationList.vue`, `frontend/src/components/automations/editor/AutomationEditor.vue`, `frontend/src/components/automations/editor/options.ts`, `frontend/src/composables/useAutomationDraft.ts`, `frontend/src/composables/useAutomations.ts`; done: store/domain Jest tests and desktop/mobile browser cases pass; the picker is the shared native UiSelect.
- [x] T014 — Go fixture: seed/clear an orphan recipe and a replacement device through a test-only control route; IDs: FR-01/FR-04/AC-01/07…11; depends: T010; paths: `backend/internal/hub_test.go`; done: reset removes seeded recipes and clears their history; the existing Test light is the replacement device.
- [x] T015 — Browser spec: orphan visible with status, no Run/toggle, editor loads, save blocked, invalid property error, valid move survives reload, delete removes it; IDs: AC-01…11/16/17; depends: T013/T014; paths: `frontend/e2e/automations.spec.ts`; done: desktop and relevant mobile cases pass; missing-property errors are covered by domain/engine tests.
- [x] T016 — Documentation: spec/plan/tasks results, `specs/README.md` 107 row, `docs/improvement-plans/09-features.md` note, architecture note for the inventory/re-target rule; gates: NH-01/NH-04; done: links and wording verified, no stale `configs/automations` path.
- [x] T017 — Run the planned checks and record exact commands/results; IDs: SC-01; depends: T005–T015; done: passed/failed/unrun evidence in `plan.md`; any unrun browser lane named with reason.

## Handoff

- [x] T018 — Review the final diff against NH-02/NH-06/BE-02/FE-04, confirm no execution-path widening, and record unresolved findings; gates: NH-02, NH-06, BE-02, FE-04; done: review notes in `plan.md` or PR body.
