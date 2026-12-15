# Spec: Verification, CI contract gate and rollout readiness

ID: 120 | Status: Implemented (local checks; external rollout/review gates pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

The four feature/fix bundles on this PR (specs 114–119) add storage maintenance,
Prometheus metrics, persistent automation history, cleanup/accessibility improvements,
encrypted database compaction and ESPHome transport hardening. Before review/merge, the
branch needs the remaining rollout checks recorded honestly: wire OpenAPI lint into CI,
prove `/metrics` works through the real protected router with a service bearer token,
run the full local browser matrix rather than only per-bundle specs, and reconcile plan
statuses so unrun external/reviewer-only gates are explicit.

In scope:

- Add a pinned Redocly OpenAPI lint step to the existing deployment-tooling CI job and
  document it; validate the current OpenAPI file locally.
- Add an integration test that obtains a service token from `POST /api/auth/token` and
  scrapes `GET /metrics` through the real router (content type/no-store/body) while the
  unauthenticated path remains rejected.
- Add mock-server coverage for the spec 117 clear-all route, and run the deployment
  tooling/mock tests plus full frontend desktop/mobile Playwright suites and final
  backend Go/race/vet/build checks; fix any failures found.
- Update improvement-plan/README/spec-index statuses for implemented local work and list
  rollout items that require maintainers/CI/live environments.

Out of scope:

- Maintainer approval of proposed constitutions/designs/ADRs, GitHub Actions execution on
  a remote runner, live Compose/Prometheus/arm64 environment operation, physical ESPHome
  firmware checks or restore-drill execution on household data (recorded as unrun).
- New feature behavior beyond test/CI/documentation wiring and fixes for discovered
  failures.

## Scenarios and acceptance

### US-01 — Contract and mock checks are enforced in CI (P1)

Independent verification: CI workflow diff + local command runs.

- AC-01: Given `docs/api/openapi.yaml` changes in a PR, the CI workflow runs pinned
  `@redocly/cli` lint and fails on invalid OpenAPI/schema errors; docs state the command
  and that it is wired into CI.
- AC-02: Given the Node mock server tests, the clear-all automation history route is
  covered (counts, broadcast event, subsequent summary/history state) alongside existing
  route tests.

### US-02 — Protected metrics scrape and full local matrix are verified (P1)

Independent verification: Go hub test, Playwright desktop+mobile runs, final Go checks.

- AC-03: Given configured service credentials, a POST to `/api/auth/token` yields a bearer
  token accepted by `GET /metrics` through the real router; response is Prometheus text
  with `Cache-Control: no-store`, contains `nodeherder_info` and exposes no household
  device names/values; anonymous scraping remains 401.
- AC-04: Given the built frontend, the full desktop Playwright project passes locally
  (excluding slow/quarantine as configured), and the mobile project passes for its
  `@responsive`/`@smoke` selection; any regression found in prior bundles is fixed and
  recorded.
- AC-05: Given backend final state, the explicit Go package test set, affected `-race`
  suites (including nested ESPHome module), `go vet`, targeted builds and frontend
  Jest/lint/type-check/build/mock/nginx tests pass; unrun checks are recorded with cause.

## Requirements and success

- FR-01: Add pinned OpenAPI lint CI step and docs/plan status updates. Acceptance: AC-01.
- FR-02: Add protected `/metrics` service-token scrape test and mock clear-all coverage.
  Acceptance: AC-02,03.
- FR-03: Run full local browser and final backend/frontend checks; fix failures; record
  actual commands/results and residual unrun external gates. Acceptance: AC-04,05.
- NFR-01: No new application runtime behavior except added tests/CI/docs; no new version
  bump (PR already MINOR 3.8.0); no new dependencies beyond pinned npx CI CLI usage.
- SC-01: Local OpenAPI lint exits 0; all named checks recorded pass or explicitly UNRUN
  with owner/cause.

## Questions and assumptions

- Q-01 (resolved): Pin Redocly CLI `@redocly/cli@2.92.0` in the existing
  `stack-tools` job (Node from `.nvmrc`) rather than adding a runtime dependency.
- Q-02 (resolved): "Live scrape" verification in this environment uses the authenticated
  router test; a real Compose deployment/Prometheus scrape remains an external rollout
  check recorded as UNRUN.
- Q-03: Maintainer review/approval, GitHub Actions remote execution, live release/arm64
  smoke, restore drill and physical ESPHome interop are external gates and must remain
  unclaimed unless actually run.
