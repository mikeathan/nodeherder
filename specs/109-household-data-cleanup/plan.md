# Plan: Remove committed household data and syntheticise test fixtures

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

The two live fixtures contain 15 unique Zigbee device identifiers; recipe/action IDs
and pre-existing synthetic test values bring the mapped set to 22 distinct 16-hex
values. Legacy household automation recipes were also present. The change is data
hygiene, not a product feature.

Observed facts (verified in the current tree):

- `docs/device_bridge.json` (14 devices) is read by `backend/testing/utils.go` and
  four test files via `filepath.Join("../../../docs", "device_bridge.json")`.
- `docs/hub_state.json` is imported by eight frontend unit-test files and read by the
  mock hub through `frontend/tools/server/config.mjs` (`hubState`).
- `docs/device_context.json`, `docs/hue_dial.json`, `docs/dashboard-groups.json` have
  no code consumers. `dashboard-groups.json` is linked from one completed spec
  investigation; `device_context.json` and the invalid `hue_dial.json` are unused.
- `binary-chart-review.html` is referenced only by `specs/032-binary-state-history/`
  (`spec.md`, `plan.md`) and plan 08's DOC-01 note; it contains no device IDs or
  credentials.
- `backend/configs/automations/*.json` are read by
  `backend/internal/automations/{device_test.go,scenarios/dial_test.go,scenarios/presence_test.go}`
  and are also the spec-106 legacy migration source mounted into the container.
- `frontend/tools/server/state.mjs` embeds an automation map with real device IDs and
  a recipe name; `metrics-mock.mjs` and `frontend/tools/metrics/*.json` embed device
  IDs; `frontend/e2e/support/mock.ts` centralises three IDs and labels.
- `docs/design/mocks/*.html` contain fixture IDs in static mockups.

Design:

1. **One deterministic mapping.** Collect every identifier from the two fixture files
   (13 `hub_state` ids + 14 `device_bridge` `ieee_address`es + network addresses,
   union 15 ids; recipe/action values raise the mapped set to 22), sort them, and map
   to `0x0000000000000001`… in order. Map Zigbee
   network addresses to `0x0001`… separately. Record the mapping in ADR-001; never
   reuse the original values.
2. **Rewrite fixtures in place** at `docs/device_bridge.json` and
   `docs/hub_state.json`. Keep the schema, device count and expose keys; replace
   identifiers, short network addresses, device/automation labels and `last_seen`
   timestamps. Room labels are synthetic in fixtures/mocks/tests; generic production
   UI copy remains. This keeps relative imports and
   mock configuration unchanged.
3. **Rewrite consumers** with the same exact-match mapping: backend tests/testing
   helpers, frontend unit tests, `frontend/tools/server/*.mjs`,
   `frontend/tools/metrics/*.json`, `frontend/e2e/**`, `docs/design/mocks/*.html` and
   the illustrative IDs/names in completed specs. The mapping is applied only to the
   recorded identifier/name sets, so it cannot rewrite unrelated hex constants or UI
   copy (for example `backend/third_party/**`).
4. **Move automation recipes.** Copy the three recipe files used by tests into
   `backend/internal/automations/scenarios/testdata/` with synthetic IDs, update the
   scenario/device tests, then delete `backend/configs/automations/*.json`. Keep the
   `./backend/configs` mount: migration simply finds no legacy recipes on a fresh
   checkout. Existing deployments already have recipes under `DATA_DIR/automations`.
5. **Remove/regenerate unused data.** Delete `docs/device_context.json`,
   `docs/hue_dial.json`, `docs/dashboard-groups.json` and the unused
   `frontend/tools/metrics/_presence.json`; regenerate the remaining metric series
   with synthetic timestamps/values. Move `binary-chart-review.html` to
   `specs/032-binary-state-history/binary-chart-review.html` and update the two spec
   links and plan 08's note.
6. **Document ownership.** Add a short note to `docs/sdd/repository-map.md` (or the
   nearest test-data guidance) that fixture JSON must be synthetic, and list the
   remaining fixture locations. Keep `docs/` paths for minimal churn.

Alternatives considered:

- Rename production UI copy examples. Rejected: fixture/mock/test room labels are
  sanitised to Test Area values, but generic copy examples in components are not
  household fixtures and a global rename would churn unrelated UI text.
- Delete both live fixtures and generate data in code. Rejected: larger change to
  eight imports and the mock server with no security benefit over synthetic files.
- Keep the legacy recipes with synthetic IDs. Rejected: fresh deployments would still
  install sample automations that are not the user's; removal is the safer default.

Significant decision recorded in [adr-001-synthetic-fixtures.md](adr-001-synthetic-fixtures.md).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec defines scope, exclusions, resolved Q1–Q4 and AC-01…AC-11 | PASS (design) | pending |
| NH-02 | No device command, state, event or automation semantics change; only fixture identifiers and legacy sample files change | PASS (design) | pending |
| NH-03 | Removes household network identifiers and recipes from the tracked tree; records that history purge/rotation remain maintainer actions | PASS (design) | pending |
| NH-04 | No API/WS/MQTT/MCP/storage contract change; fixture ownership and the removal of the migration source are recorded in the ADR | PASS (design) | pending |
| NH-05 | Traceability below maps every acceptance ID to a grep/test command; no household device is used | PASS (design) | pending |
| NH-06 | No persistence or metrics semantics change; deployed `DATA_DIR/automations` is untouched; migration remains a safe no-op on fresh checkouts | PASS (design) | pending |
| BE-01…05 | Test-only/backend fixture change; no domain, transport or API change | N/A (no production code) | pending |
| FE-01…05 | Test-only/mock change; no store ownership, UI contract or bundle data change | N/A (no production code) | pending |

## Contracts, data, rollout

- No HTTP/WS/MQTT/MCP schema changes.
- No persistence format change. Spec-106 migration is unchanged; it simply has no
  legacy files to copy from a fresh checkout. The container mount stays.
- Rollout: merge in one PR; existing deployments keep recipes already under
  `DATA_DIR/automations`. Rollback is a revert (the legacy recipes would return, which
  is a code-only rollback, not a data recovery step).
- Residual risk (must be stated in the PR): git history still contains the original
  values until the maintainer rotates credentials and purges history (SEC-01). The
  change reduces forward exposure only.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01 / AC-02 | `docs/device_bridge.json`, `docs/hub_state.json`, all consumers | Scripted search for the 15 fixture identifiers (and recipe/action IDs) over tracked code/fixtures/specs; inspect fixture shape/count | PASS: 0 old identifier/name matches; JSON shape/count preserved |
| FR-02 / AC-03 | `docs/device_context.json`, `docs/hue_dial.json`, `docs/dashboard-groups.json`, `frontend/tools/metrics/_presence.json` | `git ls-files` check; `grep -r` for the filenames | PASS: files removed; no live references |
| FR-02 / AC-05 | `binary-chart-review.html`, `specs/032-binary-state-history/*` | File exists at the new path; both spec links resolve | PASS: relocated; links updated |
| FR-03 / AC-04 / AC-09 | `backend/configs/automations/`, `backend/internal/automations/scenarios/testdata/`, scenario tests | `go test ./internal/automations/...`; confirm no recipe files remain under `configs/automations` | PASS: no recipe files remain; testdata recipes pass |
| FR-04 / AC-06 | `backend/**` | `go test ./...` in `backend/` | PASS: full suite |
| FR-04 / AC-07 | `frontend/src/__tests__/**` | `npm test -- --runInBand` | PASS: 184 suites / 1271 tests |
| FR-04 / AC-08 | `frontend/e2e/**`, `frontend/tools/server/**` | `npm run test:e2e:desktop` (devices, automations, panel, home, layout) | PASS: desktop 250 passed / 9 skipped; mobile 95 passed |
| FR-04 / AC-12 | `frontend/tools/metrics/*.json` | Inspect synthetic timestamps/values; history specs | PASS: synthetic 2026 series; unused `_presence.json` removed |
| FR-04 | `frontend/**` | `npm run lint`, `npm run build`, `npm run type-check:e2e` | PASS: lint 0 errors; build/type-check pass |
| FR-05 / AC-10 / AC-11 | `docs/sdd/repository-map.md` (or chosen guide) | Read-back; link check | PASS: fixture ownership/synthetic rule recorded |
| NFR-01 | whole diff | Diff review for behavior changes; inspect changed non-test files | PASS: no production contract/behavior change |
| NFR-02 / SC-01 | `specs/109-household-data-cleanup/adr-001-*` | Mapping recorded; final grep returns zero matches | PASS: mapping scheme recorded; final search clean |

Run commands from the repository root unless noted. The frontend suite uses the
built-bundle/preview lane already configured for PRs.

Executed 2026-12-10 (Node 24, matching `.nvmrc`): identifier search 0 matches;
`go test ./...` and `go build ./...` pass; Jest 184/1271, lint 0 errors, build and
type-check pass; desktop 250 passed / 9 skipped; mobile 95 passed. Details are in
[tasks.md](tasks.md#results-2026-12-10).

## Debt, risks, exceptions

- **SEC-01 residual:** rotation and history purge are maintainer actions. Until then,
  the old values remain in history and any clone/fork. This is a recorded limitation,
  not a pending exception.
- **Deployment recipes:** a deployment that has never started since spec 106 will no
  longer receive these sample recipes. That is intended; user-authored recipes are in
  `DATA_DIR/automations` after migration.
- **Generic labels:** device/room names remain. If the maintainer wants them renamed,
  open a follow-up with a separate acceptance review; do not widen this branch.
- **Vendored/incidental hex:** `backend/third_party/**` and unrelated hex constants
  are out of scope; the mapping is exact-match over the recorded identifier set.
- No constitutional exception is requested or implied.

## Completion

Acceptance evidence is recorded in `tasks.md` and the PR after the checks run. Docs
updated: spec index, repository map/test-data note, plan 08 note and spec 032 links.
The maintainer owns SEC-01 rotation/history purge and the final review recorded here.
