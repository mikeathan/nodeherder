# Spec: CI supply chain and coverage

ID: 081 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: CI/tooling, frontend dependencies

## Problem, scope, exclusions

Plan 06 records the remaining CI gaps after spec 078: dependencies are updated by hand, Actions are
referenced by mutable tags, no secret scanner runs, and no coverage is reported
([plan 06](../../docs/improvement-plans/06-ci-tooling.md#workstreams)). The frontend also carried
tooling packages in `dependencies` and several unused packages, which inflated the shipped audit
surface (FEUI-04).

This spec implements CI-03, CI-04, CI-08 and the dependency-hygiene prerequisite. CI-05 already
runs ShellCheck over every tracked project script (excluding vendored `backend/third_party`), and
CI-09 already lints TypeScript and Vue files; both are recorded as done rather than reimplemented.
CI-06 (real-stack smoke) needs DEP-02 health endpoints, and CI-07 (release publishing) needs DEP-06
multi-arch images; both stay blocked and are out of scope here.

## Scenarios and acceptance

### US-01 — Dependencies and Actions are maintained by automation (P1)

Independent verification: config review and `actionlint`.

- AC-01: Given Renovate runs against the repository, when a dependency has a minor/patch update,
  then one grouped PR is proposed; a major update gets its own PR.
- AC-02: Given the Playwright package and browser container, when either updates, then the grouped
  PR moves both together.
- AC-03: Given a GitHub Actions reference, then it is pinned by commit SHA with a version comment,
  and Renovate keeps the digest current.

### US-02 — Secrets are scanned on every change (P1)

- AC-04: Given a pull request, merge-group run or push to `main`, when CI runs, then gitleaks scans
  only the commits between the base and head, so historical rotated values do not fail unrelated
  PRs.
- AC-05: Given a synthetic credential in test fixtures, then the allowlist covers that exact test
  path; production files are not allowlisted.
- AC-06: Given a new secret in the change, then the job fails and the `Run Tests` aggregate fails.

### US-03 — Coverage is visible, not gated yet (P2)

- AC-07: Given the backend job, then it writes `coverage.out`, appends the total to the job summary
  and uploads the profile.
- AC-08: Given the frontend job, then Jest writes a coverage report and uploads it.
- AC-09: Given existing test failures, then missing coverage files do not add a second failure mode;
  the coverage summary step tolerates a missing profile.

### US-04 — Shipped dependencies are honest (P2)

- AC-10: Given the built application, then the Node mock packages (`express`, `express-ws`, `cors`),
  `moment`, `moment-timezone` and unused Vue/JSX/type packages are not production dependencies.
- AC-11: Given `npm ci`, `npm run lint`, `npm test`, `npm run build`, `npm audit --omit=dev`, then
  they pass after the move.

## Requirements and success

- FR-01: Add `renovate.json` grouping minor/patch, separating majors, grouping Playwright and the
  Go toolchain, and pinning Actions digests.
- FR-02: Pin every third-party Action in `.github/workflows/ci.yml` by SHA with a version comment.
- FR-03: Add a `Secret Scan` job that installs gitleaks v8.30.1 and scans the change range; add it
  to the `Run Tests` aggregate.
- FR-04: Add `.gitleaks.toml` extending the default rules with test/fixture allowlists only.
- FR-05: Add coverage profiles/artifacts to the backend and frontend jobs without thresholds.
- FR-06: Move test-only packages to `devDependencies`, remove unused packages and the legacy
  `eslintConfig` block.
- NFR-01: No new product runtime dependency or contract change.
- NFR-02: Existing CI gates and coverage matrix stay enabled; coverage is informational.
- SC-01: `actionlint` clean; lint/tests/build/audit pass; gitleaks finds no new secret in the branch.

## Entities and external interfaces

`renovate.json` is consumed by the Renovate GitHub app. `.gitleaks.toml` is read by the CLI in the
workflow. Coverage artifacts are named `backend-coverage` and `frontend-coverage` (14-day
retention). Test-only npm packages remain available to `npm run test-server`.

## Questions and assumptions

- Assumption: the repository uses the hosted Renovate app; this PR adds configuration, not an app
  installation. A maintainer installs/authorises Renovate separately.
- Assumption: gitleaks v8.30.1 CLI is installable with the Go toolchain already used by CI, so no
  marketplace action or licence is required.
