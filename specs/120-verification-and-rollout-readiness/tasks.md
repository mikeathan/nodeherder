# Tasks: Verification, CI contract gate and rollout readiness

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Implementation and verification

- [x] T001 — Wire pinned Redocly OpenAPI lint into CI stack-tools job; update docs/plan
  status; IDs: FR-01/AC-01.
  Evidence: `.github/workflows/ci.yml`, `docs/api/README.md`, `docs/ci.md`, `docs/improvement-plans/08-documentation.md`; local lint exit 0.
- [x] T002 — Add authenticated `/metrics` service-token scrape router test; IDs: FR-02/AC-03.
  Evidence: `TestPrometheusMetricsScrapeUsesProtectedServiceToken` PASS.
- [x] T003 — Add mock clear-all automation history route test; IDs: FR-02/AC-02.
  Evidence: `frontend/tools/server/routes.test.mjs` clear-all case PASS.
- [x] T004 — Run local OpenAPI lint, full frontend Jest/lint/type-check/build/mock/nginx
  and full Playwright desktop+mobile projects; fix failures; IDs: FR-03/AC-04.
  Evidence: desktop 279 passed/9 skipped; mobile 109 passed; mock/deployment tests 106 passed.
- [x] T005 — Run final backend explicit tests, affected race suites, nested ESPHome module
  race/vet/fuzz, Go vet/build, deployment tooling tests; IDs: FR-03/AC-05.
  Evidence: plan.md command list; all PASS.
- [x] T006 — Reconcile specs/improvement-plan statuses and record passed/UNRUN gates;
  update spec index; IDs: SC-01.
  Evidence: `specs/README.md`, `specs/116-*`, improvement-plans README/plans; external UNRUN gates recorded in plan.md.
