# Plan: CI supply chain and coverage

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); components N/A (CI/tooling)
Programme source: [plan 06](../../docs/improvement-plans/06-ci-tooling.md), [plan 04 FEUI-04](../../docs/improvement-plans/04-frontend-ui.md)

## Context and design

Observed: `.github/workflows/ci.yml` referenced checkout/setup/cache/artifact/docker actions by tag;
no Renovate/Dependabot config existed; no secret scanner; no coverage artifact. The frontend
`dependencies` still contained the mock server and moment, while `@popperjs/core`,
`@vue/babel-plugin-jsx`, `vue-class-component`, `@types/vue` and `eslint-plugin-import` had no
imports. A legacy `eslintConfig` block sat beside `eslint.config.js`.

### CI-03 dependency automation

`renovate.json` extends `config:recommended`, groups minor/patch, separates majors, groups
Playwright package + container, pins GitHub Actions digests, and groups Docker images and the Go
toolchain. All Actions are pinned by SHA with readable version comments. Renovate needs the hosted
app installed by a maintainer; the config is inert until then.

### CI-04 secret scanning

A new `Secret Scan` job checks out full history for a base commit, installs gitleaks v8.30.1 with
`go install`, and runs `gitleaks detect --log-opts=<base>..<head>`. Range scanning means historical
values already removed by spec 075 do not fail unrelated PRs; the maintainer still owns rotation.
`.gitleaks.toml` extends the default rules and allowlists only test paths plus the known
`idempotency key, pending` false positive. The job is part of `Run Tests`.

### CI-08 coverage

The backend test step writes `coverage.out`; a summary line goes to the job summary and the profile
is uploaded. The frontend Jest step adds `--coverage` and uploads `frontend/coverage`. No threshold
is applied, matching the plan's "visibility first" decision.

### FEUI-04 dependency hygiene

Move `express`, `express-ws`, `cors`, `moment`, `moment-timezone` to `devDependencies`; remove
`@popperjs/core`, `@vue/babel-plugin-jsx`, `vue-class-component`, `@types/vue` and
`eslint-plugin-import`; delete the legacy `eslintConfig` block. `npm ci`, lint, Jest, production
build and `npm audit --omit=dev` verify the result.

### CI-05 and CI-09 disposition

CI-05 is already implemented by the `Shellcheck project scripts` step, which enumerates every
tracked `*.sh` except vendored `backend/third_party/**`. CI-09 is already implemented by
`frontend/eslint.config.js`, which lints `**/*.{ts,tsx}` and `**/*.vue` with TypeScript and Vue
parsers. Neither needs new work; `docs/ci.md` no longer claims otherwise.

### Blocked work

- CI-06 needs health/readiness endpoints (DEP-02/FEAT-01) and a Compose topology that can start
  without a real broker. Not started.
- CI-07 needs multi-arch publishing (DEP-06) and release permissions. Not started.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 081, plan and tasks; tooling-only | PASS | PASS |
| NH-02 | No device or test semantics change | PASS | PASS |
| NH-03 | Secret scanning added; publish permissions unchanged | PASS | PASS |
| NH-04 | CI-only dependencies and configs documented in `docs/ci.md` | PASS | PASS |
| NH-05 | Each check observed locally where possible; CI first run noted | PASS | PASS |
| NH-06 | N/A — no persistence or recovery change | N/A | N/A |
| FE-05 | No secrets added to `VITE_*` or the bundle | PASS | PASS |

## Contracts, data, rollout

- Adds `renovate.json`, `.gitleaks.toml`, pinned SHAs and coverage artifacts. No HTTP/WS/MQTT/MCP
  schema, persistence or configuration contract changes.
- Renovate is inert until the app is installed. Rollback: revert the config/workflow changes.
- gitleaks scans the change range, not the whole history; a maintainer can run a full scan after
  credential rotation (SEC-01 follow-up).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-03 | renovate.json, ci.yml | config review; `actionlint` | PASS: all Actions pinned; lint run |
| AC-04…AC-06 | .gitleaks.toml, ci.yml | gitleaks on a branch range; review allowlists | PASS: local range scan clean |
| AC-07…AC-09 | ci.yml | workflow review; `go test -coverprofile` and `jest --coverage` locally | PASS: both produce profiles/reports |
| AC-10, AC-11 | frontend/package.json | `npm ci`, lint, Jest, build, `npm audit --omit=dev` | PASS: see task table |
| CI-05/CI-09 | ci.yml, eslint.config.js | read the existing steps | PASS: already covered |

Selected commands: `actionlint`, `npm ci`, `npm run lint`, `npm test -- --ci --runInBand`,
`npm run build`, `npm audit --omit=dev --audit-level=high`, `gitleaks detect --log-opts=...`.

## Debt, risks, exceptions

- Renovate groups can create noisy PRs until maintainers tune the schedule. The schedule is weekly.
- gitleaks allowlists test paths by design; a real credential committed under a fixture path would
  not be caught. Reviewers still own secret hygiene.
- CI-06/CI-07 remain blocked on DEP-02/DEP-06; this spec does not claim them.
- No exceptions requested.
