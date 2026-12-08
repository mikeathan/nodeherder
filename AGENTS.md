# NodeHerder agent guide

Go smart-home backend (`backend/`); Vue/TypeScript UI (`frontend/`); MQTT/Zigbee2MQTT,
metrics, automations, and assistant/MCP integrations.

## Before editing

Read the [project constitution](.specify/memory/constitution.md) and applicable
[backend](backend/CONSTITUTION.md)/[frontend](frontend/CONSTITUTION.md) rules; both for
cross-stack changes. Use the [SDD workflow](docs/sdd/README.md) for behavior changes
and its [map](docs/sdd/repository-map.md) to locate code/tests. Constitutions are
proposed; do not invent ratification or exception approval.

Classify implementation/refactoring/review before loading rules:

- Backend → [Go](.agents/rules/go-engineer.md).
- Frontend → [Vue/TypeScript](.agents/rules/vue-engineer.md).
- Cross-stack → both plus [integration](.agents/rules/fullstack-engineer.md).

These links do not automatically load rules: read the relevant files when needed.
Reuse instructions already in context; reread if they may have changed or were lost
after compaction. Constitutions retain policy authority. See the
[agent configuration guide](docs/sdd/agent-configuration.md) for discovery and setup.

For code implementation, refactoring, or review, activate `clean-code` (Claude Code:
`/clean-code`; Codex: `$clean-code`) or read its
[instructions](.agents/skills/clean-code/SKILL.md) if skill discovery is unavailable.
This complements, and does not replace, the applicable engineering rules.

## Planning requests

For new, updated, or reviewed implementation plans, activate `sdd-plan` (Claude
Code: `/sdd-plan`; Codex: `$sdd-plan`) or read its
[instructions](.agents/skills/sdd-plan/SKILL.md) if skill discovery is unavailable. Follow the
[branch scope rule](docs/sdd/README.md#branch-scope): update the current branch's one
spec/plan/tasks set for follow-up changes; new work after completed earlier work gets
a new spec. Planning-only requests stop at the requested artifacts; do not start
implementation.

## Reusable workflows

When work reveals a demonstrated, recurring repository workflow that benefits from
reusable instructions, capture it in an existing skill or create a focused project
skill. Check for an existing owner first; use ordinary documentation for facts or
one-off findings. Respect the requested scope, including review-only and planning-only
work. Follow the [agent configuration guide](docs/sdd/agent-configuration.md) for
skill discovery and verification.

## Automation feedback-loop guard

See [architecture.md](backend/docs/architecture.md#automation-routing) for the invariant,
rationale and `Seed` exception, and [spec 068](specs/068-automation-feedback-loop-guard/spec.md)
for its decisions. Only a trigger's primary property (or a manual run) may start actions;
do not widen execution, change `AffectedBy`, or add selection state/caches without updating
spec 068 and its plan. Option B (manual-override latch) needs its own spec.

## Commands

- Backend (`backend/`): `go test ./...`; `go build ./...` for implementation changes.
- Frontend (`frontend/`): `npm ci` when needed; `npm test -- --runInBand`;
  `npm run lint`, `npm run build` and `npm run type-check:e2e` for source changes;
  `npm run dev` for local UI.
- Toolchains: `backend/go.mod`, `.nvmrc`. Additional checks: component constitutions.

## Versioning

Releases follow [Semantic Versioning](https://semver.org/). The single version source is
`frontend/package.json`; the build reads it (Git tag first, then package.json), and the
post-merge workflow auto-increments the patch and tags `vX.Y.Z` on `main`. Do not create
or move tags from a PR, and do not hand-edit the patch for a routine merge.

Bump once per PR at the highest precedence it contains:

- **MAJOR** — incompatible change: removed or renamed HTTP/WS/MQTT/MCP contract, a storage
  format that cannot be read without migration, or a required configuration change.
- **MINOR** — new user-visible capability, new integration/surface, or additive contract.
  Set `X.Y.0` in `frontend/package.json` and report the bump in the PR.
- **PATCH** — fixes, refactors, docs and internal changes. Leave the version alone; CI
  increments it on merge.

A fix bundled with a feature takes the feature's MINOR bump. Record the chosen bump and its
reason in the PR description; if a change could plausibly be breaking, treat it as MAJOR
until reviewed.

## Pull request verification

CI runs the full matrix; a PR must not be a check's first run. Before opening one, run
the checks above plus the browser specs for every changed page, component and domain
module. Shared modules are often covered from another page: `domain/history/entities.ts`
→ `e2e/DeviceMetrics.spec.ts` + `e2e/EntityViewDialog.spec.ts`. Cross-page changes need
the desktop PR suite (`npm run test:e2e:desktop`), adding `npm run test:e2e:mobile` for
layout/touch/viewport work (the mobile project filters to `@responsive`/`@smoke`; soak
`@slow` cases run nightly — see [docs/ci.md](docs/ci.md)). The desktop script excludes `@slow`/`@quarantine`. Report commands and results, including unrun checks.

## Test file ownership

Test files MUST belong to an identifiable production source file and use that source
file's name. Add regressions to its existing companion test file; do not create separate
feature-, issue-, or regression-named test files (for example, `session_reliability_test.go`
or `auth-session.test.ts`).

- Go: `auth.go` → `auth_test.go` in the same package directory.
- Frontend unit tests: mirror the source path under `src/__tests__/`, for example
  `src/store/modules/auth/index.ts` → `src/__tests__/store/modules/auth/index.test.ts`.

Before adding a test file, identify its source owner and check for an existing companion.

## Done

Behavior changes need spec → plan → tasks before implementation; templates:
`.specify/templates/`. Documentation/mechanical changes use NH-01's lightweight path.
Verify acceptance/rules; report actual checks, failures, and unrun checks.
For code changes and reviews, inspect the relevant diff and check it against the
applicable engineering rules before finishing; report unresolved findings.
Never run routine tests against household devices. Verify contracts in code; README
examples may lag. Keep guidance concise; link to existing rules rather than repeat them.
