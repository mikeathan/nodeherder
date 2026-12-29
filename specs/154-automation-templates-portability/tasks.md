# Tasks: Automation template gallery and portable import/export

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Record spec/plan/tasks for templates and portable import/export (IDs: all).
- [x] T002 — Read frontend constitution, Vue rules, clean-code skill and existing automation tests.

## Coverage and implementation

- [x] T003 — Extend export service/tests for version 2 envelopes, device hints, strict version 1/2 parsing and bounds (IDs: AC-05–06, AC-12, NFR-02); files: `services/automation-export.ts`, `__tests__/services/automation-export.test.ts`.
- [x] T004 — Add portability domain helpers/tests for device references, mapping suggestions, remapping, disabled preparation and validation (IDs: AC-07–11); files: `domain/automation-portability.ts`, `__tests__/domain/automation-portability.test.ts`, `domain/automation.ts`.
- [x] T005 — Add template domain helpers/tests for capability matching, field resolution and five built-in builders (IDs: AC-01–04); files: `domain/automation-templates.ts`, `__tests__/domain/automation-templates.test.ts`.
- [x] T006 — Build template gallery dialog/section and wire into New automation (IDs: AC-01–04, AC-13–14); files: `components/automations/AutomationTemplateGallery.vue`, `AutomationTemplateDialog.vue`, `AutomationCreator.vue`.
- [x] T007 — Build import dialog, wire header Import button and export device hints (IDs: AC-05–12); files: `components/automations/AutomationImportDialog.vue`, `AutomationList.vue`.
- [x] T008 — Add Playwright coverage for template creation, import mapping/remapping, malformed file and responsive behavior; update UI helpers (IDs: AC-01–14); files: `e2e/automations.spec.ts`, `e2e/support/ui.ts`.

## Handoff

- [x] T009 — Run affected Jest, lint, build, type-check:e2e and Playwright specs; record actual results in plan (IDs: SC-01, NH-05).
- [x] T010 — Review diff against FE/NH rules, update spec/plan/tasks status, specs README and MINOR version bump.
