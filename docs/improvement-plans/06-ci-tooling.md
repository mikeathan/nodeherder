# Plan: CI and tooling

Status: Draft (programme plan); CI-01/02 implemented by
[spec 078](../../specs/078-ci-static-analysis-and-vuln-scan/spec.md); CI-03/04/08 implemented by
[spec 081](../../specs/081-ci-supply-chain-and-coverage/spec.md); CI-05 and CI-09 already covered
by the workflow; CI-06 implemented by spec 084; CI-07 image publishing by spec 090 and GitHub
Release notes by [spec 099](../../specs/099-release-notes/spec.md) | Updated: 2026-12-08
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: CI/tooling (CI)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Catch more defect classes before merge (static analysis, vulnerabilities, secrets, shell), keep
dependencies current, and produce releases, without lengthening the critical path (E2E remains the
longest job; see [plan 10](10-e2e-speed-and-reliability.md)).

## Current behaviour (before spec 078, verified 2026-12-03)

From [.github/workflows/ci.yml](../../.github/workflows/ci.yml) and [docs/ci.md](../ci.md):
- Go: `go vet`, tests, race tests; no golangci-lint/staticcheck/gosec.
- No govulncheck, `npm audit`/osv-scanner, image scanning, secret scanning, Dependabot/Renovate.
- Actions referenced by tag (`actions/checkout@v4` etc.), not commit SHA.
- Shellcheck runs only on `scripts/manage-stack.sh` (ci.yml:41); `backend/scripts/setup-backend.sh`,
  `scripts/tag_build.sh`, `scripts/assistant.sh` are only `bash -n` checked.
- No coverage reporting. Container smoke = `-h` and `nginx -t`; no stack-level smoke.
- Tag job creates a tag; no GitHub Release, notes or changelog.
- Latest main run (46924368614): non-E2E jobs finish in ≤2.5 min; E2E jobs 2m40s–5m (critical path).

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| CI-01 | golangci-lint (staticcheck, errcheck, gosec, bodyclose, ineffassign) with a baseline | M | S–M | — |
| CI-02 | govulncheck + osv-scanner/`npm audit --omit=dev` + Trivy image scan | M | S | — |
| CI-03 | Renovate (or Dependabot) for gomod, npm, docker, actions; SHA-pinned actions | M | S | — |
| CI-04 | Secret scanning (gitleaks) on PRs and full history once | H | S | SEC-01 |
| CI-05 | Shellcheck all tracked `*.sh` | L | S | BEC-07 |
| CI-06 | Real-stack smoke job (Compose up, health, auth mode, WS, MQTT round-trip) | M | M | DEP-02 |
| CI-07 | Release workflow: GitHub Release, notes, image publish (DEP-06) | M | M | DEP-06 |
| CI-08 | Coverage reports (Go + Jest) as artifacts with trend, no hard gate initially | L | S | — |
| CI-09 | Frontend ESLint coverage for Vue/TS rules (docs/ci.md notes it covers JS/config only) | L | M | — |

## Design

- **CI-01.** `.golangci.yml` with `new-from-rev` baseline so existing findings do not block; fix
  baseline incrementally (tracked in tasks). Runs in the backend job after tests.
- **CI-02.** `govulncheck ./...` (fails on called vulnerable symbols only); `osv-scanner --lockfile
  frontend/package-lock.json`; Trivy on the built images with `--severity HIGH,CRITICAL --ignore-unfixed`.
  First run results recorded in the spec; known issues triaged, not suppressed silently.
- **CI-03.** Renovate config grouping minor/patch, separate majors; pin actions by digest with
  version comments; keeps the Playwright image tag and `@playwright/test` in one group (the existing
  guard step stays).
- **CI-04.** gitleaks action on PR diff; one-off full-history scan after SEC-01; allowlist test fixtures.
- **CI-05.** `git ls-files -z '*.sh' | xargs -0 shellcheck`.
- **CI-06.** Job builds both images, writes dummy env/secrets (no production values), `docker compose up
  --wait` with mosquitto + backend + frontend (no Z2M/serial), then: `/healthz`, `/api/auth/mode` through
  nginx, WS upgrade through nginx, publish a synthetic `zigbee2mqtt/bridge/devices` and see it in
  `/api/hubstate` with a service token. Never real devices (NH-05).
- **CI-07.** On `main` pushes after `tag` and `publish`: create a GitHub Release for the
  pushed `vX.Y.Z` using GitHub-generated notes and the tag as the title. Reuse the
  short-lived `GITHUB_TOKEN` with `contents: write` only on that job; `--verify-tag`
  prevents the job from creating or moving a tag. Reruns refresh an existing release's
  title instead of failing. Multi-arch image publishing is in specs 090/091.
  A generated `CHANGELOG.md` (DOC-05) is not maintained by this job.
- **CI-08.** `go test -coverprofile`, `jest --coverage`; upload; summary in job output.
- **CI-09.** Enable `eslint-plugin-vue` recommended + `typescript-eslint` for `src/**/*.{ts,vue}` with a
  warning baseline; promote rules to error over time.

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Tooling-only: lightweight path except CI-06/07 (new jobs, publish permissions) | PASS (plan) | pending |
| NH-02 | No device effect; smoke uses synthetic MQTT only | PASS (design) | pending |
| NH-03 | Secret scanning; publish job least-privilege (`packages: write` only there) | PASS (design) | pending |
| NH-04 | New dependencies are CI-only; Renovate documented | PASS (design) | pending |
| NH-05 | Adds reproducible checks; failures reported, not suppressed | PASS (design) | pending |
| NH-06 | N/A — no persistence change | N/A | N/A |

## Traceability and verification

| IDs | Paths | Procedure | Actual result |
| --- | --- | --- | --- |
| CI-01…09 | .github/workflows/ci.yml, new config files | Each job observed green on a PR (no first-run on merge, per AGENTS.md); `actionlint` passes; docs/ci.md updated | CI-01/02 done in spec 078: golangci-lint with new-issues baseline, govulncheck, npm audit and Trivy; 31 reachable Go and 4 npm advisories fixed. CI-03 (Renovate, SHA-pinned Actions), CI-04 (gitleaks range scan) and CI-08 (coverage artifacts) done in spec 081. CI-05 already checks every tracked project script; CI-09 already lints TS/Vue. CI-06 is covered by spec 084 real-stack smoke, extended with the spec 089 restore drill. CI-07 image publishing is covered by spec 090/091. CI-07 GitHub Release notes are implemented by spec 099: a `release` job after `tag`/`publish`, generated notes, job-scoped `contents: write`, `--verify-tag` tag safety, an idempotent rerun, and inspect/rerun steps in docs/ci.md. Local `actionlint`/`git diff --check` pass; the live release run is UNRUN until the next main merge. |
