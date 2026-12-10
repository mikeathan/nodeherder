# Tasks: Automation run history and duplication

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs; mark done only with evidence.

## Decisions (resolved 2026-12-10)

- [x] T001 — Decide history durability (in-memory vs persisted) in plan Q-01; IDs: AC-07/NFR-01; done: in-memory chosen, restart loss documented, persistence excluded.
- [x] T002 — Record the WS request/event contract decision in plan Q-02; IDs: FR-03/AC-08; done: `loadAutomationHistory`→`automationHistory`, `clearAutomationHistory`, `automationRun` recorded.
- [x] T003 — Decide duplicate identity model (keep one-per-device vs add `deviceId` routing); IDs: FR-05/AC-10/11; done: one-per-device kept; Duplicate stays absent; orphan re-target is spec 107; no ADR needed for the unchanged model.

## Preparation

- [x] T004 — Re-check the spec-068 guard and spec-104 sun execution path; confirm recording is observational only; IDs: NFR-02/AC-13; done: plan check updated.
- [x] T005 — Confirm retention/error bounds and the history clock injection points; IDs: FR-02/NFR-01/NFR-04; done: limits and clock recorded in `plan.md`.

## Backend

- [x] T006 — `run_history.go` + `run_history_test.go`: `AutomationRun`, `RunHistory`, caps, clear, sanitization, clock, observer; IDs: FR-01/FR-02/NFR-01/NFR-04; depends: T005; done: unit/race tests pass.
- [x] T007 — Bind the recorder to published devices and record device/manual/sun runs, including failure text; IDs: FR-01/AC-01…03/12/13; depends: T006; paths: `backend/internal/automations/device.go`, `engine.go`; done: engine/scenario tests pass.
- [x] T008 — Engine history read/clear API and cleanup on delete/re-target; IDs: FR-02/FR-03; depends: T007; paths: `engine.go`; done: bounded snapshot and clear tests pass.
- [x] T009 — WS events and controller wiring; IDs: FR-03/AC-08; depends: T008; paths: `backend/internal/ws/eventhub.go`, `backend/internal/controllers/hub-controller.go`, `eventhub_test.go`, `hub-controller_test.go`; done: event-hub load/clear/broadcast tests and live browser case pass; controller parsing is exercised by the Go browser fixture.

## Frontend

- [x] T010 — Store/types/contracts: history map, loaded set, live append cap, load/clear actions, WS reply mapping; IDs: FR-03/FR-04/AC-08/09; depends: T009; paths: `frontend/src/store/modules/automation/index.ts`, `frontend/src/types/automation.type.ts`, `frontend/src/contracts/automations.ts`, `frontend/src/store/modules/ws/index.ts`, `frontend/tools/server/ws.mjs`, `frontend/src/__tests__/store/modules/automation/index.test.ts`; done: Jest store tests cover snapshot merge/dedupe, live append, cap, clear snapshot and error state; the browser case exercises the WS reply mapping.
- [x] T011 — `useAutomationHistory` composable: request on open, live store binding, clear, cleanup; IDs: FR-04/AC-08/09; depends: T010; paths: `frontend/src/composables/useAutomationHistory.ts`, companion test; done: composable test covers request-on-open, live binding and clear; the dialog unmounts on close so no subscription remains.
- [x] T012 — `AutomationHistoryDialog.vue` + History row action; accessible empty/loading/error/live states, clear confirmation, mobile sheet; IDs: FR-04/AC-01…09; depends: T011; paths: `frontend/src/components/automations/AutomationHistoryDialog.vue`, `AutomationList.vue`; done: store/domain tests and desktop/mobile browser checks; no Duplicate control.
- [x] T013 — Browser spec: run a manual/sun action, open history, see live record, clear, empty state, close cleanup; IDs: AC-01…09; depends: T012; paths: `frontend/e2e/automations.spec.ts`; done: desktop and relevant mobile cases pass; the live record uses the device origin and the clear flow is inline.
- [x] T014 — Documentation: spec/plan/tasks results, `specs/README.md` 071 row, `docs/improvement-plans/09-features.md`, architecture note (history is observational); gates: NH-01/NH-04; done: links/wording verified; no stale `configs/automations` path.

## Verification

- [x] T015 — Backend unit/race tests for recorder, engine, WS and controllers; gate: NH-05; done: exact commands/results recorded.
- [x] T016 — Frontend Jest/lint/build, browser desktop + mobile for the dialog; gates: FE-03/FE-04/NH-05; done: results recorded, including unrun checks.
- [x] T017 — Final review against NH-02/NH-03/BE-02/FE-01 and the spec-068 guard; gates: NH-02/NH-03; done: review notes in `plan.md` or PR body.
