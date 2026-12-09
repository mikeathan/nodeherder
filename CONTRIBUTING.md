# Contributing

Thanks for improving NodeHerder. This repository is a self-hosted Go/Vue smart-home hub;
changes must protect physical-device behaviour and private household data.

## Read first

| Document | Why |
| --- | --- |
| [Project constitution](.specify/memory/constitution.md) | Mandatory principles, governance and gates |
| [Backend constitution](backend/CONSTITUTION.md) / [frontend constitution](frontend/CONSTITUTION.md) | Scoped rules; both apply to cross-stack changes |
| [AGENTS.md](AGENTS.md) | Agent/contributor workflow, commands, test ownership and PR checks |
| [SDD workflow](docs/sdd/README.md) | Spec → plan → tasks; branch scope and lightweight path |
| [Repository map](docs/sdd/repository-map.md) | Where code and tests live |
| [Setup](docs/setup.md) | Local development and deployment |

Constitutions are proposed for adoption. Do not claim ratification, approval or an
exception that a maintainer has not recorded.

## Workflow

1. For behaviour changes, create or update the current branch's single
   `specs/<id>-<name>/` set (`spec.md`, `plan.md`, `tasks.md`) before production-code
   edits. Use the templates in `.specify/templates/`.
2. Documentation, formatting and mechanical changes may use the lightweight path: record
   scope and verification in the PR description. Small security, persistence, protocol or
   device-control changes still need the relevant analysis.
3. Implement against the spec, update artifacts when scope changes, and run the checks
   below.
4. Review the final diff against the applicable rules; report passed, failed and unrun
   checks truthfully.

Follow the [branch scope rule](docs/sdd/README.md#branch-scope): one spec/plan/tasks set
for the current branch or PR. New work after a completed earlier change gets a new spec;
do not reopen an unrelated completed spec.

## Test file ownership

Tests belong to an identifiable production source file and use that file's name:

- Go: `auth.go` → `auth_test.go` in the same package.
- Frontend unit tests: `src/store/modules/auth/index.ts` →
  `src/__tests__/store/modules/auth/index.test.ts`.

Add regressions to the existing companion test file. Do not create feature-, issue- or
regression-named test files.

## Commands

Backend (`backend/`):

```bash
go test ./...
go build ./...
go vet ./...
golangci-lint run
govulncheck ./...
```

Frontend (`frontend/`, Node from `.nvmrc`):

```bash
npm ci
npm test -- --runInBand
npm run lint
npm run build
npm run type-check:e2e
npm run test:e2e:desktop
```

Add `npm run test:e2e:mobile` for layout, touch or viewport work. Cross-page changes need
the desktop PR suite; the mobile project filters to `@responsive`/`@smoke`. Report the
commands and results, including checks you could not run.

Never run routine tests against household devices. Browser tests use isolated mocks and
in-memory MQTT; see [docs/ci.md](docs/ci.md).

## Pull requests

- Keep one logical change per PR and describe the user-visible effect.
- Record the version bump once per PR at the highest precedence it contains: MAJOR for a
  removed/renamed HTTP/WS/MQTT/MCP contract, unreadable storage format or required
  configuration change; MINOR for a new capability or additive contract (`X.Y.0` in
  `frontend/package.json`); PATCH for fixes/refactors/docs (leave the version to CI).
- Include the spec/plan/tasks links, verification results and any unrun checks.
- Do not commit secrets, household dumps, LAN addresses or real credentials. Use
  synthetic fixtures.
- Security reports follow [SECURITY.md](SECURITY.md), not a public issue.

## Documentation

- Keep one authoritative home per rule; link instead of copying.
- Update the [API reference](docs/api/README.md) when an HTTP route, WebSocket event or
  auth contract changes.
- Update the [operations runbook](docs/operations.md) or [setup](docs/setup.md) when
  deployment, health, backup or troubleshooting behaviour changes.
- Add new specs to the [spec index](specs/README.md) if you add a directory.

## Conduct and licensing

No separate code of conduct or contributor licence agreement is recorded in this
repository, and no project-level `LICENSE` file is present in this checkout. The vendored
ESPHome API code carries its own license at
[`backend/third_party/esphome_api/LICENSE`](backend/third_party/esphome_api/LICENSE).
Ask the repository owner before redistributing. Be respectful, keep discussions technical,
and do not publish another person's household data or credentials.
