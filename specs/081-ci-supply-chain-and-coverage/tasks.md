# Tasks: CI supply chain and coverage

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Confirm remaining CI workstreams and blockers; IDs: FR-01…FR-06; done: plan 06 reviewed.
- [x] T002 — Check applicable rules in `plan.md`; IDs: gate; done: PASS.

## Coverage and implementation

- [x] T003 — Add Renovate config; IDs: AC-01…AC-03; paths: `renovate.json`; done: JSON validated.
- [x] T004 — Pin every third-party Action by SHA; IDs: AC-03; paths: `.github/workflows/ci.yml`; done: actionlint.
- [x] T005 — Add gitleaks config and range-scan job; IDs: AC-04…AC-06; paths: `.gitleaks.toml`, `ci.yml`; done: local range scan.
- [x] T006 — Add backend coverage profile/summary/artifact; IDs: AC-07, AC-09; paths: `ci.yml`; done: local `go test -coverprofile`.
- [x] T007 — Add frontend Jest coverage/artifact; IDs: AC-08; paths: `ci.yml`; done: local `jest --coverage`.
- [x] T008 — Move/remove frontend dependencies and legacy ESLint block; IDs: AC-10, AC-11; paths: `frontend/package.json`, `package-lock.json`; done: `npm ci` and build.
- [x] T009 — Clean the commented assistant secret placeholder; IDs: AC-04; paths: `scripts/assistant.sh`; done: placeholder text.
- [x] T010 — Update `docs/ci.md`, plan 06 and the improvement-plan index; IDs: NH-04; done: references updated.

## Handoff

- [x] T011 — `actionlint`; IDs: AC-03; done: clean (v1.7.12).
- [x] T012 — `npm ci`, lint, Jest, build, `npm audit --omit=dev`; IDs: AC-11; done: 0 lint errors, 171 suites/1162 tests, build clean, shipped audit clean.
- [x] T013 — Secret scan of the branch range; IDs: AC-04; done: no findings.
- [x] T014 — Record blocked CI-06/CI-07 dependencies; gates: NH-01/05; done: spec/plan note DEP-02/DEP-06.
