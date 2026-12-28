# Plan: Automation template gallery and portable import/export

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-28
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/automations/AutomationList.vue` owns the header Export
  actions and calls `services/automation-export.ts`; export serializes
  `automationPayload` in a version 1 envelope with no device hints.
- `frontend/src/components/automations/AutomationCreator.vue` starts a new
  automation only by picking a host device; the editor then loads the blank device
  automation.
- `frontend/src/components/automations/editor/AutomationEditor.vue` and
  `composables/useAutomationDraft.ts` save through the `automations/save` Vuex
  action (WS `saveAutomation`), with validation in `domain/automation.ts`.
- `domain/exposes.ts` exposes capability helpers (`binaryOnValue`,
  `binaryOffValue`, `exposeSemanticName`, `stateExposeOf`,
  `formatExposeValue`) used to match template devices without hard-coded models.
- `AutomationCreator` is lazy-loaded and covered by `e2e/layout.spec.ts`; share
  dialogs through `UiDialog`, `UiSelect`, `UiField`, `UiButton`, `UiChip`.

Design:

1. `domain/automation-templates.ts` defines pure template metadata, capability
   finders, field resolution and builders returning `Automation | null` when a slot
   is incomplete/incompatible. Built-ins: motion-light (motion sensor + light/plug),
   button-light (button/remote + light/plug, action value selected from the device),
   sunset-light (one light/plug as host and target), door-notify (contact sensor +
   notify action), temperature-alert (temperature sensor + numeric threshold +
   notify action). Each template names its host slot; host candidates exclude
   devices that already own an automation and disabled devices.
2. `components/automations/AutomationTemplateGallery.vue` renders template cards on
   Creator; `AutomationTemplateDialog.vue` owns slot/field state, option filtering,
   live preview via `describeTrigger`, validation through `validateAutomation`
   with source/action property checks, creation via `save` and navigation to the
   editor. Templates are created disabled.
3. `services/automation-export.ts` exports version 2 envelopes with a referenced
   device hint list and adds a strict `parseAutomationExport` accepting versions 1
   and 2, bounded size/count, normalized recipes and clear errors. Download callers
   pass the current device list. `domain/automation-portability.ts` owns device
   reference extraction/roles, same-id/unique-name suggestion, remapping host,
   action and step ids, forcing disabled, and validation with `validateAutomation`.
4. `domain/automation.ts` gains opt-in `checkActionProperties` validation for
   action/step/preset expose existence and writability; existing editor callers
   keep the default behavior.
5. `components/automations/AutomationImportDialog.vue` owns file reading, parsed
   bundle state, shared device mapping, per-automation include/replace state,
   collision and error summaries, sequential `save` calls for included valid
   items, and success/error messaging. `AutomationList.vue` adds the Import header
   button and mounts the dialog.
6. Tests: update export service tests; add domain tests for portability and
   templates; add Playwright checks for template creation and import/mapping on
   the isolated Go hub plus malformed import feedback.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec written before implementation | PASS (planned) | PASS — spec/plan/tasks recorded before code edits |
| NH-02 | Templates/import reuse existing save path; imported/template recipes saved disabled; no engine or feedback-loop changes | PASS (planned) | PASS — no backend/engine files touched; Playwright asserts `enabled: false` on saved payloads |
| NH-03 | Local file only; bounded strict parsing; no new network endpoint or secret handling; recipe payloads validated before save | PASS (planned) | PASS — 2 MB/200-item bounds and strict shape checks in `parseAutomationExport`; no backend files or secrets |
| NH-04 | Pure domain helpers, existing service/contracts/components; additive envelope version with v1 import compatibility; no backend/schema change | PASS (planned) | PASS — version 1 import tested; existing editor validation default unchanged |
| NH-05 | Jest domain/service + Playwright; lint, build, type-check e2e; mapping to AC IDs in traceability | PASS (planned) | PASS — affected Jest 4 suites/64 tests, Playwright automations 17 + layout 3 pass; full Jest failures pre-existing/unrelated |
| NH-06 | Import errors are visible; replacement is explicit and default off; valid/invalid items separated; no destructive change without mapping/conflict review | PASS (planned) | PASS — mapping conflicts block import until explicit replace checkbox; imported recipes start off |
| FE-01 | Components own presentation; pure domain owns templates/mapping; store save owns transport | PASS (planned) | PASS — domain/services own logic; dialogs emit close; save uses Vuex action |
| FE-02 | File input validated at ingress before store mutation; Automation/Device types reused; no backend contract change | PASS (planned) | PASS — parser rejects malformed input before items/mappings state; no API/WS contract change |
| FE-03 | Save failure reports offline error and leaves items retryable; no optimistic device commands | PASS (planned) | PASS — offline send errors surfaced; saved items only deselected after successful send |
| FE-04 | Labelled selects/inputs/checkboxes, focusable controls, text+icon errors, responsive grids/dialogs | PASS (planned) | PASS — axe desktop sweep and mobile/desktop overflow pass; 390px dialog checks in e2e |
| FE-05 | No raw HTML, no secrets, no household data persistence beyond existing dialog memory | PASS (planned) | PASS — no v-html/storage/secrets; export user-initiated; import file stays in component memory |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP or backend storage change. Export envelope version becomes 2;
readers accept version 1 and 2. Imported and template-created recipes are saved
through existing `saveAutomation` with `enabled: false`. Rollback is the frontend
source/tests/spec diff and version bump.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01–04 | `domain/automation-templates.ts`, templates components, `AutomationCreator.vue` | Jest template tests; Playwright gallery/setup/create | PASS — template tests pass; Go-hub Playwright creates disabled sunset automation and opens editor |
| FR-02/AC-05–06 | `services/automation-export.ts`, `AutomationList.vue` | Jest export/parse tests | PASS — v2 hints, v1 compatibility and malformed input covered in service tests |
| FR-03/AC-07–12 | `domain/automation-portability.ts`, `domain/automation.ts`, `AutomationImportDialog.vue` | Jest mapping/validation tests; Playwright import on Go hub + malformed file | PASS — mapping/remap/validation tests pass; Playwright maps hints, rejects malformed JSON, blocks conflict then replaces explicitly |
| FR-04/AC-13–14 | template/import components, `AutomationCreator.vue`, `AutomationList.vue` | lint/build/type-check; Playwright responsive/keyboard checks + layout spec | PASS — lint 0 errors, build/type-check pass; layout overflow desktop+mobile and axe desktop pass; 390px dialog checks pass |
| NFR-01–02/SC-01 | all touched paths | affected Jest, full or targeted lint/build, e2e type-check, Playwright | PASS — affected Jest 4 suites/64 tests; full Jest 211/217 suites pass with 6 pre-existing environment failures (date locale/File/crypto); see commands below |

Commands/results (2026-12-28, `frontend/`):

- `npx jest src/__tests__/services/automation-export.test.ts src/__tests__/domain/automation-portability.test.ts src/__tests__/domain/automation-templates.test.ts src/__tests__/domain/automation.test.ts --runInBand` — 4 suites, 64 tests pass.
- `npm test -- --runInBand` — 211/217 suites, 1557/1562 tests pass; 6 suites/5 tests fail on pre-existing locale date formatting, `File is not defined`, and `crypto.randomUUID` environment assertions unrelated to this diff.
- `npm run lint` — 0 errors (113 pre-existing warnings).
- `npm run build` — passed (existing chunk-size warning only).
- `npm run type-check:e2e` — passed.
- `npx playwright test e2e/automations.spec.ts --project=desktop` — 17 passed (includes new template and import cases).
- `npx playwright test e2e/layout.spec.ts --project=desktop --project=mobile --grep "no horizontal overflow|main routes have no serious"` — 3 passed (desktop+mobile overflow, desktop axe).
- Backend checks not run: no backend files changed.

## Debt, risks, exceptions

- Cross-install recipes that rely on integration instances/signals cannot remap
  those references here; validation cites them and the editor remains the fix path.
- Expose-name differences require manual editing after import; this change does not
  guess property semantics beyond template capability matching.
- No exceptions claimed; component constitutions remain proposals.

## Completion

Implemented locally with version bump to `3.32.0` (MINOR: new user-visible
templates and portable import/export). Maintainer review remains pending.
