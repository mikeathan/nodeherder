# Tasks: CI static analysis and vulnerability scanning

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: in progress

## Preparation

- [x] T001 — Confirm current CI checks and tool versions; IDs: FR-01..05; done: read `ci.yml`,
  `docs/ci.md`, plan 06; golangci-lint v2.15.0 and govulncheck v1.10.0 selected.
- [x] T002 — Measure initial findings before gating; IDs: AC-01, AC-04, AC-05; done:
  golangci-lint 499 findings, govulncheck 31 reachable, npm audit 4 advisories.

## Coverage and implementation

- [x] T003 — Add `backend/.golangci.yml` with standard linters + bodyclose + gosec; IDs: FR-01;
  done: `golangci-lint config verify`.
- [x] T004 — Add golangci-lint action step with new-issues baseline and merge-group support;
  IDs: AC-01..AC-03, FR-01, FR-05; paths: `.github/workflows/ci.yml`; done: action pinned by
  SHA v9.3.0, permission and fetch-depth reviewed.
- [x] T005 — Add govulncheck step to the backend job; IDs: AC-04, FR-02; done: local run clean.
- [x] T006 — Remediate reachable Go vulnerabilities; IDs: AC-04, AC-07; paths: `backend/go.mod`,
  `backend/go.sum`, `backend/mocks/paho.go`, `backend/Dockerfile`; done: full suite/build pass,
  govulncheck clean.
- [x] T007 — Add production npm audit to the frontend job and fix initial advisories;
  IDs: AC-05, FR-03; paths: `.github/workflows/ci.yml`, `frontend/package-lock.json`; done:
  audit clean.
- [x] T008 — Add Trivy image scan to the containers job; IDs: AC-06, FR-04, FR-05; paths:
  `.github/workflows/ci.yml`; done: action pinned by SHA v0.36.0. First PR run found base-image
  findings.
- [x] T015 — Fix the Trivy findings from the first PR run; IDs: AC-06, FR-04; paths:
  `backend/Dockerfile`, `backend/main.go`, `frontend/Dockerfile`; done: backend runtime moved to
  distroless/static with embedded tzdata, frontend runtime upgrades Alpine packages; local build
  passes, image re-scan pending.
- [x] T009 — Update `docs/ci.md` and stale Go-version notes; IDs: AC-09; paths: `docs/ci.md`,
  `docs/external-integrations-investigation.md`, `backend/third_party/esphome_api/NODEHERDER.md`;
  done: review.
- [x] T010 — Update plan 06 status and the improvement-plan index; IDs: AC-09; paths:
  `docs/improvement-plans/06-ci-tooling.md`, `docs/improvement-plans/README.md`; done: review.

## Handoff

- [x] T011 — Backend checks: `go build ./...`, `go vet ./...`, `go test ./...`,
  `go test -race ./...`, third-party module tests; IDs: FR-01, FR-02, AC-07; done: all pass on
  Go 1.26.11 (ordinary + race full suite, ESPHome module).
- [x] T012 — Frontend checks: `npm ci`, `npm run lint`, `npm test -- --runInBand`,
  `npm run build`; IDs: AC-05; done: 0 lint errors (110 existing warnings), 171 suites/1162 tests
  pass, build passes.
- [x] T013 — `actionlint` on the workflow; IDs: AC-10; done: clean (v1.7.12).
- [x] T014 — Final diff review against backend/frontend rules; record unrun checks; gate:
  NH-03..05; done: only CI/config, lockfile, toolchain and the paho fake changed; GoDoc added;
  auth browser spec 12/12 on the built bundle with the updated mock deps. Unrun: Trivy first
  image scan (needs Docker/CI), CI timing/job results until a PR run.
