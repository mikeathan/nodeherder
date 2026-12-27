# Tasks: Integrations list/card views and reusable inventory entries

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local checks; maintainer review pending)

## Preparation

- [x] T001 — Record spec/plan/tasks for approved List/Card redesign (IDs: all); done: spec 151 created.
- [x] T002 — Read frontend constitution, Vue rules, clean-code skill and existing board tests; done.

## Coverage and implementation

- [x] T003 — Add domain tests and helpers for integration view persistence, identity, ordering/grouping (IDs: AC-01–07, NFR-01); files: `src/__tests__/domain/integrations/{integration-view,connection-board}.test.ts`, `src/domain/integrations/{integration-view,connection-board}.ts`; done: unit tests pass (existing date-format assertion pre-existing).
- [x] T004 — Add shared view preference composable + tests (IDs: AC-05–07); files: `src/composables/integrations/useIntegrationView.ts`, `src/__tests__/composables/integrations/useIntegrationView.test.ts`; done: 3 tests pass.
- [x] T005 — Extend `UiSegmented` with optional icons (IDs: AC-10); file: `src/components/ui/UiSegmented.vue`; done: existing callers unchanged, lint/build pass.
- [x] T006 — Extract shared entry composable/status/actions/result/type chip and add `IntegrationCard`, refactor `IntegrationEntry` (IDs: AC-01–04, AC-08–09, AC-12); files: `src/composables/integrations/useIntegrationEntry.ts`, `src/components/integrations/entries/{IntegrationEntry,IntegrationCard,IntegrationStatusPill,IntegrationEntryActions,IntegrationEntryResult,IntegrationTypeChip}.vue`; done: shared presentation wired in both views.
- [x] T007 — Flatten `ConnectionBoard` and add List/Card rendering; wire persisted toggle in `ConnectionsPage` (IDs: AC-01–08, AC-11–12); files: `ConnectionBoard.vue`, `ConnectionsPage.vue`; done: toggle default List, persisted Card, flat rows/cards.
- [x] T008 — Update affected browser specs and add List/Card + two-weather/responsive coverage (IDs: AC-02–08, AC-11–12); files: `e2e/ConnectionsPage.spec.ts`, `e2e/home.spec.ts`; done: new test passes desktop + mobile.

## Handoff

- [x] T009 — Run Jest, lint, build, type-check:e2e and affected Playwright specs (IDs: SC-01, NH-05); done: recorded actual results in plan (full Jest pre-existing unrelated failures noted).
- [x] T010 — Review diff against FE/NH rules, update spec/plan/tasks/specs README and version bump (MINOR); done: `3.29.0`, evidence recorded, maintainer review pending.
