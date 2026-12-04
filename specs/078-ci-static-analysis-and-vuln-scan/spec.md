# Spec: CI static analysis and vulnerability scanning

ID: 078 | Status: Implemented | Owner: engineering | Updated: 2026-12-04
Constitution: 1.0.0 (proposed) | Components: CI/tooling, backend, frontend dependencies

## Problem, scope, exclusions

CI catches only `go vet` for Go static analysis, and nothing scans dependencies, lockfiles or
container images for known vulnerabilities ([plan 06, current behaviour](../../docs/improvement-plans/06-ci-tooling.md#current-behaviour-before-spec-078-verified-2026-12-03)).
The review recorded this as CI-01 and CI-02.

This spec implements:

- **CI-01** — `golangci-lint` in the backend job with a committed configuration covering
  staticcheck, errcheck, govet, ineffassign, unused, gosec and bodyclose. The tree has 499
  existing findings; they are banked behind a new-issues baseline and burned down in later work,
  while every PR is gated on the findings it adds.
- **CI-02** — vulnerability scanning: `govulncheck` for Go in the backend job, `npm audit
  --omit=dev` for shipped frontend dependencies, and a Trivy image scan for fixed HIGH/CRITICAL
  findings in the containers job. Initial findings are fixed (31 reachable Go vulnerabilities,
  4 npm advisories) so the gates start green; nothing is suppressed silently.

Exclusions (kept for later workstreams): CI-03 dependency automation/Renovate, CI-04 secret
scanning (blocked on SEC-01 credential rotation), CI-05 shellcheck expansion, CI-06 stack smoke,
CI-07 releases, CI-08 coverage, CI-09 ESLint Vue coverage.

## Scenarios and acceptance

### US-01 — Go static analysis catches defect classes before merge (P1)

- AC-01: Given the backend job, when it runs, then it executes `golangci-lint run` with the
  committed config and the job passes on the change itself.
- AC-02: Given a new errcheck/staticcheck/gosec/bodyclose/ineffassign/unused finding in a PR,
  when the backend job runs, then `Run Tests` fails and the finding is reported in the job log.
- AC-03: Given the repository, when a developer runs `golangci-lint run` from `backend/`, then it
  uses the same config and reports the same result as CI.

### US-02 — Known vulnerabilities are surfaced and gated (P1)

- AC-04: Given the backend module, when `govulncheck ./...` runs, then CI fails if a vulnerability
  reachable through called symbols is reported.
- AC-05: Given `frontend/package-lock.json`, when the production dependency audit runs, then CI
  fails on a HIGH/CRITICAL advisory in a shipped (non-dev) dependency.
- AC-06: Given the built backend and frontend images, when Trivy scans them, then CI fails on
  fixed HIGH/CRITICAL image findings.
- AC-07: Given any finding from AC-04…06, then the change fixes it or records the finding,
  rationale and follow-up in the plan; no unfixed finding is suppressed in config.

### US-03 — The new checks are documented and gate merges (P2)

- AC-08: Given the workflow, when all jobs succeed, then the existing `Run Tests` aggregate
  includes the new checks; a failing scan does not produce a green gate.
- AC-09: Given `docs/ci.md`, then it lists the new checks, their failure conditions and the local
  commands, and the improvement-plan index marks CI-01/CI-02 implemented.
- AC-10: Given the changed workflow, when `actionlint` runs, then it reports no error.

## Requirements and success

- FR-01: The backend job MUST run golangci-lint from a committed config; it MUST include
  staticcheck, errcheck, govet, ineffassign, unused, gosec and bodyclose.
- FR-02: The backend job MUST run govulncheck against `./...` and fail on called vulnerabilities.
- FR-03: The frontend job MUST run a production-dependency audit and fail on HIGH/CRITICAL.
- FR-04: The containers job MUST scan each built image with Trivy and fail on fixed
  HIGH/CRITICAL findings.
- FR-05: CI-only tool versions MUST be pinned; no scanner runs unpinned `latest`.
- FR-06: No product HTTP/WS/MQTT/MCP or persistence behaviour may change.
- NFR-01: The added checks SHOULD add no more than ~2 minutes to the existing critical path;
  scanners run inside existing jobs, not as serialized prerequisites.
- SC-01: A PR that introduces an errcheck or a HIGH npm advisory fails the gate; a clean main
  run stays green.

## Entities and external interfaces

- New files: `.golangci.yml` (backend scope), CI scanner configuration as needed.
- Workflow: steps added to `backend`, `frontend` and `containers`; no new required job name;
  `test` continues to aggregate the existing job names.
- Tooling: golangci-lint, govulncheck, npm audit (built into npm), Trivy action.
- No product code interface change.

## Questions and assumptions

- Q-01 Baseline: the review proposed `new-from-rev` so existing findings do not block. The tree
  has 499 findings dominated by errcheck/gosec in untouched packages; fixing them is a separate
  burn-down, so CI-01 uses golangci-lint's new-issues comparison (PR patch, push range, merge-group
  base). The baseline is visible in this spec and `docs/ci.md`, not hidden. CI-02 does not use a
  baseline: reachable vulnerabilities were fixed.
- Q-02 npm audit instead of osv-scanner: npm's built-in audit needs no new binary and reads the
  same lockfile; it is scoped with `--omit=dev` because mock-server packages are still in
  `dependencies` (FEUI-04 moves them later). Revisit when osv-scanner is adopted.
- Q-03 Trivy scope: `--severity HIGH,CRITICAL --ignore-unfixed` keeps OS findings without an
  available fix from blocking; fixed findings still gate.
- Q-04 Local verification: Docker is not available in every development environment, so the image
  scan's first real result is recorded from a PR run and called out as an unrun local check.
