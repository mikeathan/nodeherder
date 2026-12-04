# Plan: CI static analysis and vulnerability scanning

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)
Programme source: [plan 06, CI-01 and CI-02](../../docs/improvement-plans/06-ci-tooling.md)

## Context and design

Observed in [ci.yml](../../.github/workflows/ci.yml): `go vet` is the only Go static analysis;
nothing scans Go modules, npm dependencies or images. A fresh run of the proposed tools found:

- `golangci-lint` v2.15.0 with the standard set + `gosec` + `bodyclose`: **499 findings** on the
  current tree (errcheck 287, gosec 103, staticcheck 62, bodyclose 17, unused 17, ineffassign 10,
  govet 3). Banked as a new-code baseline, not fixed in this change.
- `govulncheck` v1.10.0: **31 reachable vulnerabilities** from 3 modules and the Go standard
  library. Upgrading removed all of them (see below).
- `npm audit --omit=dev`: 4 advisories (1 critical) in the mock-server dependency tree.
- Trivy image scanning was not run locally (Docker daemon unavailable); see Debt.

### Go linters (CI-01)

- New `backend/.golangci.yml` (v2 schema): `default: standard` (errcheck, govet, ineffassign,
  staticcheck, unused) plus `bodyclose` and `gosec`; report every issue (`max-issues-per-linter:
  0`, `max-same-issues: 0`).
- The backend job runs `golangci/golangci-lint-action` pinned by commit SHA to v9.3.0 with
  `version: v2.15.0`, `working-directory: backend`, `only-new-issues: true`. The action supplies
  `--new-from-patch` for PRs/pushes and `--new-from-rev=<merge base>` for merge groups, so
  existing findings do not block and a PR fails only on findings it introduces.
- The job gains `pull-requests: read` (needed by `only-new-issues`) and `fetch-depth: 0` (the
  merge-group base SHA must exist locally). `go vet` stays: it is faster feedback and part of the
  existing job contract.
- Baseline follow-up: burn down the 499 findings by linter in later PRs; removing the baseline is
  not part of this spec.

### Go vulnerability scan (CI-02)

`govulncheck` v1.10.0 is installed with the module's Go toolchain and run as `govulncheck ./...`
in the backend job. It fails on vulnerabilities reachable through called symbols only.

Remediation performed because the gate must start green:

| Module | Before → after | Advisory class |
| --- | --- | --- |
| Go toolchain | 1.24.0/toolchain 1.24.8 → `go 1.26.11` | standard-library fixes (1.26.2–1.26.11) |
| `golang.org/x/net` | v0.34.0 → v0.63.0 | HTTP/2, proxy, HTML parsing |
| `golang.org/x/crypto` | v0.32.0 → v0.59.0 | SSH, TLS |
| `golang.org/x/sys` | v0.29.0 → v0.50.0 | unix syscall wrappers |
| `github.com/buger/jsonparser` | v1.1.1 → v1.6.1 | duplicate-key parsing |
| `github.com/eclipse/paho.mqtt.golang` | v1.5.0 → v1.5.2 | MQTT packet handling |
| `github.com/gorilla/websocket` | v1.5.3 → v1.5.4-0.20240701034025-d67f41855da4 | frame handling (fix is unreleased upstream) |
| `github.com/mark3labs/mcp-go` | v0.43.2 → v1.7.0 | MCP transport/tool parsing |

`go 1.26.11` is required for the standard-library fixes; the backend Docker builder moves from
`golang:1.25` to `golang:1.26` to match. `paho` v1.5.2 adds `DeleteRoute` to its `Client`
interface; the fake client in `mocks/paho.go` gains the no-op method.

Alternative considered: keep the toolchain and bank the 31 findings as a baseline. Rejected —
the standard library and several dependencies are actively patched, and the upgrades compile
and pass the full suite. `mcp-go` jumps a major version; its only consumers are
`internal/mcp/{server,transport/http}`, whose tests pass.

### npm audit (CI-02)

The frontend job runs `npm audit --omit=dev --audit-level=high` after `npm ci`. The initial four
advisories are fixed by lockfile-only bumps (no `package.json` change): `body-parser` 1.20.8 →
1.20.9, `cross-spawn` 7.0.6 → 7.1.2, `fast-uri` 3.1.8 → 3.1.9, `ws` 7.5.13 → 7.5.14.
`--omit=dev` is used because the mock-server packages still sit in `dependencies`; FEUI-04 moves
them later. osv-scanner is deferred with that cleanup (avoids a second npm advisory source now).

### Trivy image scan (CI-02)

The containers job scans each image it just built and loaded, with
`aquasecurity/trivy-action` pinned by commit SHA to v0.36.0:
`severity: HIGH,CRITICAL`, `ignore-unfixed: true`, `vuln-type: os,library`, `exit-code: 1`.
Scanning the loaded image needs no registry push and adds no permissions.

The first PR run found fixed base-image CVEs, so the runtime images changed:

- backend: `distroless/base-debian12` → `distroless/static-debian12`. The Go binary is built with
  `CGO_ENABLED=0`, so it needs no libc/libssl; removing the base's OpenSSL package clears the
  reported `libssl3` finding. `main.go` now embeds `time/tzdata` because the static image has no
  system zoneinfo.
- frontend: the floating `nginx:alpine` tag still carried older OpenSSL, libxml2 and BusyBox
  packages, so the runtime stage runs `apk upgrade --no-cache` before copying the config/assets.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec + plan + tasks; tooling-only change, no product behaviour | PASS | pending |
| NH-02 | No device semantics touched; tests are the gate | N/A | N/A |
| NH-03 | Scans run on source/images with no secrets; actions pinned by SHA; existing read-only permissions | PASS | pending |
| NH-04 | Dependency/toolchain changes documented here with compatibility evidence (build + full tests); no product contract change | PASS | pending |
| NH-05 | Local runs recorded; Trivy's first real result needs a PR run and is declared unrun | PASS (partial) | pending |
| NH-06 | No persistence change; advisory database is CI-only | N/A | N/A |
| BE-01..BE-05 | Dependency upgrades compile and pass `go test ./...`; no API changed | PASS | pending |
| FE-01..FE-05 | Lockfile-only dependency patches; no UI/state change | PASS | pending |

## Contracts, data, rollout

- CI-only plus dependency/toolchain upgrades. No HTTP/WS/MQTT/MCP payload or persistence change.
- `golangci-lint` findings are gated for new code only; the baseline rises if the action is
  removed, so the config and baseline strategy are documented in `docs/ci.md`.
- Rollback: revert the workflow/config changes; dependency and toolchain upgrades are independent
  commits and can be reverted together if a runtime regression appears.
- Local commands: `golangci-lint run` from `backend/`; `govulncheck ./...`; `npm audit --omit=dev`;
  `trivy image <tag>`.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-03, FR-01, FR-05 | backend/.golangci.yml, ci.yml | `golangci-lint config verify`; `golangci-lint run ./mocks/...`; full-run finding count | PASS: config valid; changed package adds no finding; full run reproduces the 499-finding baseline the action filters |
| AC-02 | ci.yml | review of action args/event mapping (PR, push, merge_group) | PASS by inspection: action supplies `--new-from-*`; no manual `--new*` args |
| AC-04, FR-02 | backend/go.mod, go.sum | `govulncheck ./...` | PASS: "No vulnerabilities found." |
| AC-05, FR-03 | frontend/package-lock.json, ci.yml | `npm audit --omit=dev --audit-level=high` | PASS: 0 vulnerabilities |
| AC-06, FR-04 | backend/Dockerfile, frontend/Dockerfile, ci.yml | Trivy scan in the PR containers job | PASS on PR #130 (run 47381609644): backend static distroless and frontend `apk upgrade` cleared the reported base-image CVEs; containers green |
| AC-07 | plan + lockfile diff | review of versions and advisories | PASS: every finding fixed, none suppressed |
| AC-08 | ci.yml | job stays in `test.needs`; job-level checks fail the job | PASS by inspection |
| AC-09 | docs/ci.md, improvement plans | review | PASS |
| AC-10 | ci.yml | `actionlint` | PASS (v1.7.12) |
| FR-06 | diff | no product source touched except the paho fake in tests | PASS |
| NFR-01 | ci.yml | scanner steps run inside existing jobs | PASS by design; job timings pending |
| SC-01 | CI | PR run | pending (post-merge/PR evidence) |

Selected checks: `go build ./...`, `go vet ./...`, `go test -timeout=10m ./...`,
`go test -race`, `golangci-lint run` (config verify), `govulncheck ./...`, `npm audit`,
`npm ci`, `npm run lint`, `npm test`, `npm run build`, `npm run test:e2e -- e2e/auth.spec.ts`
(12/12), `actionlint`.

## Debt, risks, exceptions

- **499 lint findings remain** behind the new-code baseline. Tracked as CI-01's incremental
  burn-down; the config is deliberately strict for new code.
- **Base-image drift:** the first Trivy run caught fixed CVEs in both runtime bases. The backend
  now uses the static distroless image (with embedded tzdata); the frontend upgrades Alpine
  packages at build time. A future base-image regression should be fixed by rebuilding/upgrading,
  not by adding a blanket ignore.
- **`mcp-go` v0.43.2 → v1.7.0** is a major upgrade; the MCP server/transport tests cover the
  used surface, but release notes were not reviewed line by line. Rollback is the dependency
  bump.
- **Go 1.26.11** raises the minimum toolchain (and the Docker builder). Local builds
  auto-download the toolchain through `GOTOOLCHAIN=auto`.
- No exceptions requested.

## Completion

Acceptance evidence above; `docs/ci.md`, plan 06 status and the improvement-plan index updated;
PR reports unrun checks (Trivy first run, CI timings).
