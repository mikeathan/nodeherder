# Tasks: Wireless operator-label draft survives live snapshots

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete locally (maintainer review pending)

## Preparation

- [x] T001 — Record problem, scope, and acceptance in `spec.md`/`plan.md`; IDs: NH-01; done: spec 129 written before production edits.
- [x] T002 — Check applicable rules; IDs: NH-01/04/05, FE-01/04; done: constitution check table filled.

## Coverage and implementation

- [x] T003 — Add Playwright regression broadcasting an observation snapshot while a label draft is typed in `frontend/e2e/wireless.spec.ts`; IDs: FR-01, AC-01, SC-01; depends: T002; done: pre-fix run failed with value reset to "Hallway tracker".
- [x] T004 — Watch key/label as separate sources in `ObservationFocus.vue` so unchanged snapshot replacements do not reset the draft; IDs: FR-01, AC-01..03; depends: T003; done: regression and existing wireless checks pass.
- [x] T005 — Run frontend checks (Jest, lint, build, type-check:e2e, Playwright wireless) and record actual results; IDs: NH-05, FE-04; depends: T004; done: results recorded in plan.
- [x] T006 — Review final diff against constitutions/rules and update index; IDs: NH-01/03/05; depends: T005; done: diff is watch fix + regression/test docs; no unresolved findings; `specs/README.md` updated.
