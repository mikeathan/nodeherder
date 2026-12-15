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
  Evidence: desktop 279 passed/9 skipped; mobile 109 passed; mock/deployment tests 107 passed,
  1 skipped (including `scripts/manage-stack.compose.test.cjs`). After review fixes, affected
  Playwright specs passed desktop 25 / mobile 12.
- [x] T005 — Run final backend explicit tests, affected race suites, nested ESPHome module
  race/vet/fuzz, Go vet/build, deployment tooling tests; IDs: FR-03/AC-05.
  Evidence: plan.md command list; all PASS.
- [x] T006 — Reconcile specs/improvement-plan statuses and record passed/UNRUN gates;
  update spec index; IDs: SC-01.
  Evidence: `specs/README.md`, `specs/116-*`, improvement-plans README/plans; external UNRUN gates recorded in plan.md.
- [x] T007 — Address independent review findings across specs 114–120 with focused regression
  tests and rerun affected checks; IDs: FR-02/FR-03/SC-01.
  Evidence: plan.md "Independent review remediation" list (multiple review rounds); backend
  explicit + race, nested module, Jest 187/1300, lint/type-check/build, mock/deployment 107
  passed/1 skipped, affected desktop/mobile Playwright (25/12 including layout axe), OpenAPI lint valid (124 warnings, exit 0).
