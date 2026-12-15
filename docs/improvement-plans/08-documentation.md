# Plan: Documentation

Status: Implemented (docs; local checks; maintainer review pending) | Updated: 2026-12-14
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Documentation (DOC)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Accurate, discoverable documentation with no personal data, and the missing references that users
and contributors need. Mostly NH-01 lightweight-path work.

## Current state (verified)

- `TODO.md` was stale: "Deploy to Docker" and Auth0 items, a curl example against a LAN IP and a route
  that is now protected.
- [docs/sdd/repository-map.md:22](../sdd/repository-map.md) listed ApexCharts; the app uses
  chart.js (fixed 2026-12-09).
- [docs/ci.md](../ci.md) already describes the current `fullyParallel: true` test-level
  sharding ([frontend/playwright.config.ts](../../frontend/playwright.config.ts)); the older
  file-level wording was corrected before this change.
- Stray/personal files: `binary-chart-review.html` (root, 50 KB), `docs/notes`, `docs/auth/jwt`,
  `docs/mqtt/info`, `docs/*.json` device dumps (see SEC-01);
  `docs/archive/external-integrations-investigation.md` (54 KB research note).
- Native service/nginx examples out of date (DEP-08; resolved locally by [spec 098](../../specs/098-native-deployment-templates/spec.md), review pending).
- Missing before this change: HTTP API reference, WS event catalogue, a full operations runbook beyond upgrade/backup/health, `SECURITY.md`, `CONTRIBUTING.md`,
  `CHANGELOG.md`, spec index (99 specs, no status overview).
- backend/frontend READMEs: "Project Structure"/"API Endpoints" sections likely predate integrations,
  ESPHome and spatial work (*needs check*).

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| DOC-01 | Remove personal/stray files; replace dumps with synthetic fixtures | H | S | SEC-01 |
| DOC-02 | Fix drift: repository map, ci.md E2E section, TODO.md → issues | M | S | — |
| DOC-03 | Operations runbook (install, upgrade, backup/restore, logs, health, troubleshooting) | M | M | DEP-02, DEP-07 |
| DOC-04 | `SECURITY.md` with exposure matrix (ports, public routes, auth modes) and reporting | M | S | SEC-02 |
| DOC-05 | `CHANGELOG.md` generated from releases; `CONTRIBUTING.md` linking SDD/AGENTS | L | S | CI-07 |
| DOC-06 | API reference: OpenAPI 3.1 for HTTP routes; WS event catalogue (types, direction, payload, auth) | M | M | PERF-01 |
| DOC-07 | Spec index `specs/README.md` (id, title, status, superseded-by) | L | S | — |
| DOC-08 | README refresh for backend/frontend (structure, endpoints → link DOC-06) | L | S | DOC-06 |
| DOC-09 | Archive research notes under `docs/archive/` | L | S | — |

## Design notes

- DOC-06: start hand-written (`docs/api/openapi.yaml`) validated in CI with an OpenAPI linter; later
  consider generating TS types into `frontend/src/contracts` (cross-stack rule: code generation only when
  the maintenance cost is justified — ADR). WS catalogue generated from the `const` event names in
  `internal/ws/eventhub.go` and `frontend/src/store/modules/ws/index.ts` maps, checked by a unit test that
  both sides list the same events.
- DOC-02: TODO items still valid become GitHub issues; `TODO.md` then points to issues.
- Keep one authoritative home per rule (SDD guide); runbook links to setup.md rather than copying.

## Constitution check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Lightweight path (documentation) | PASS (plan) | pending |
| NH-03 | DOC-01 removes household data/secrets from docs | PASS (design) | pending |
| NH-04 | DOC-06 documents contracts and consumers | PASS (design) | pending |
| NH-05 | Link check (`lychee` or markdown-link-check) in CI; OpenAPI lint | PASS (design) | pending |
| NH-02/NH-06 | N/A — documentation | N/A | N/A |

## Verification

Link checker: a local relative-link/anchor check passed; a full automated checker is
UNRUN. Reviewers confirm accuracy against code (README examples may lag — verify contracts
in code, per AGENTS.md).

Actual results (2026-12-09, local):

- Added `SECURITY.md`, `CONTRIBUTING.md`, `CHANGELOG.md`, `specs/README.md`,
  `docs/api/{README.md,openapi.yaml,websocket-events.md}` and `docs/operations.md`.
- Refreshed the root, backend and frontend READMEs; fixed the repository-map chart/drift
  and rewrote `TODO.md` as a backlog pointer without personal data.
- Archived the external-integrations research note under `docs/archive/` and updated
  every reference.
- `docs/api/openapi.yaml` parses as YAML (56 paths, 70 operations, 31 schemas) and every
  internal `$ref` resolves. `npx @redocly/cli@2.92.0 lint docs/api/openapi.yaml` reports a
  valid description with warnings only (mostly missing `operationId`/4xx responses);
  the pinned linter is wired into the CI deployment-tooling job (spec 120).
- A local relative-link/anchor check passed. No automated link checker is configured in
  CI; a full `lychee`/`markdown-link-check` run is UNRUN.
- `git diff --check` is clean.
- Maintainer accuracy/review of the API and security matrices is pending; this record
  does not claim approval.

## Completion

| Workstream | Result |
| --- | --- |
| DOC-01 | Moved to spec 109: unused dumps removed, the two live fixtures and mock/test IDs syntheticised, and `binary-chart-review.html` relocated beside spec 032. SEC-01 credential rotation and git-history purge remain maintainer actions. |
| DOC-02 | Repository map fixed (Chart.js, docs paths, MCP access); `TODO.md` rewritten as a backlog pointer; `ci.md` already matched the current E2E config. Opening the remaining valid TODO items as GitHub issues is a maintainer action (no `gh` CLI in this environment). |
| DOC-03 | `docs/operations.md` added and linked from setup/upgrade/service docs. |
| DOC-04 | `SECURITY.md` added with exposure matrix, auth modes, reporting and hardening checklist. |
| DOC-05 | `CONTRIBUTING.md` added; `CHANGELOG.md` points to GitHub Releases (the release job remains authoritative). |
| DOC-06 | `docs/api/openapi.yaml`, `docs/api/README.md` and `docs/api/websocket-events.md` added. Spec 120 wires pinned Redocly lint into the CI deployment-tooling job and records local lint results. |
| DOC-07 | `specs/README.md` generated for 99 spec directories, including duplicate/missing-ID notes. |
| DOC-08 | Backend/frontend READMEs refreshed and linked to the API reference. |
| DOC-09 | Research note moved to `docs/archive/` with an index; links updated. |
