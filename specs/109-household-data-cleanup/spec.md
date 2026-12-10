# Spec: Remove committed household data and syntheticise test fixtures

ID: 109 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 (proposed) | Components: backend, frontend, documentation

## Problem, scope, exclusions

NodeHerder is a public repository. Review found committed household data and
household-derived test data that are no longer needed to develop or test the product:

- `docs/*.json` device dumps: `device_bridge.json`, `device_context.json`,
  `hub_state.json`, `hue_dial.json`, `dashboard-groups.json`. They contain Zigbee
  IEEE addresses, network addresses, device/room names and automation recipes.
- `backend/configs/automations/*.json` are real automation recipes. Spec 106 keeps
  `configs/automations` as a one-time migration source for existing deployments, so
  these files are copied into a fresh deployment's `DATA_DIR/automations`.
- Real device IDs are hard-coded in `frontend/tools/server/state.mjs`,
  `frontend/tools/server/metrics-mock.mjs`, `frontend/tools/metrics/*.json`,
  `frontend/e2e/support/mock.ts`, backend tests and `docs/design/mocks/*.html`.
- `docs/device_context.json`, `docs/hue_dial.json` and `docs/dashboard-groups.json`
  are unused by code. `binary-chart-review.html` is a throwaway root-level prototype
  referenced only by completed specs.

Two files are genuinely needed as test fixtures: `docs/device_bridge.json`
(backend bridge/device tests) and `docs/hub_state.json` (frontend unit tests and the
mock hub). Removing the household values therefore requires replacing them with
synthetic equivalents and updating every consumer.

**Out of scope (maintainer/operations, recorded as required follow-up):**
broker/Z2M credential rotation, git-history rewrite/purge and re-cloning every clone.
Changing the current tree does not remove what is already in history. `SEC-01` and
`DOC-01` remain open until the maintainer performs those steps.

**Out of scope (product behavior):** no HTTP/WS/MQTT/MCP contract, automation,
persistence or UI behavior changes. Tests and the mock must keep passing with the
same semantics.

**Decision — synthetic device labels; generic room categories retained.** Scans found
no credentials, e-mail addresses, IP addresses or phone numbers in the JSON dumps.
Device/automation friendly names, descriptions and last-seen timestamps were still
household-derived and are replaced. Mock metric series are regenerated with synthetic
values and timestamps. Generic room category labels (for example a room type) remain
because they are not unique household identifiers and replacing them would churn UI
copy across unrelated screens; they carry no person, address or network identifier.

## Scenarios and acceptance

### US-01 — The public tree no longer carries household network identifiers (P1)

Independent verification: `git grep` for every known fixture identifier, and the
tests below.

- AC-01: Given the current tree, when searching tracked files for any of the 15
  device IEEE addresses found in the two live `docs/*.json` fixtures, then there are no
  matches in code, fixtures, tests, mock servers, design mocks or specs.
- AC-02: Given `docs/device_bridge.json` and `docs/hub_state.json`, when inspected,
  then every `id`/`ieee_address`/`network_address`, device/automation friendly name,
  description and `last_seen` value is synthetic and deterministic, with the original
  JSON shape and expose semantics preserved.
- AC-03: Given `docs/device_context.json`, `docs/hue_dial.json`,
  `docs/dashboard-groups.json` and `frontend/tools/metrics/_presence.json`, when the
  tree is inspected, then they are removed and no live code or documentation links to
  them.
- AC-04: Given `backend/configs/automations/*.json`, when the repository is inspected,
  then household recipes are gone from the repository; migration behaves as a no-op
  on a fresh checkout (no sample household automations are installed).
- AC-05: Given `binary-chart-review.html`, when the tree is inspected, then the root
  is clean and the prototype remains available as design evidence beside spec 032
  (or is removed with its two spec references updated).

### US-02 — Tests and the mock hub keep their current coverage (P1)

Independent verification: backend and frontend suites plus the focused browser specs.

- AC-06: Given the synthetic fixtures, when `go test ./...` runs in `backend/`, then
  the suite passes with no test reading household identifiers.
- AC-07: Given the synthetic fixtures and mock automation, when the frontend Jest
  suite runs, then the suite passes.
- AC-08: Given the synthetic fixtures, when the desktop browser specs for changed
  pages/domains run, then device, automation, panel and layout scenarios pass using
  the `MOCK` constants.
- AC-09: Given an automation scenario test, when it loads its recipe, then it reads a
  synthetic testdata recipe rather than `backend/configs/automations`.

### US-03 — Future fixtures stay synthetic (P2)

- AC-10: `docs/` and `backend/configs/automations/` are documented as not appropriate
  homes for real device dumps or recipes; new fixtures are synthetic.
- AC-11: The remaining fixture locations are recorded so owners can find them
  (`docs/device_bridge.json`, `docs/hub_state.json`, mock metrics JSON, e2e `MOCK`).
- AC-12: Given `frontend/tools/metrics/*.json`, when inspected, then their series are
  synthetic and no real presence, brightness, temperature or humidity history remains.

## Requirements and success

- FR-01: Replace every real device identifier, household device/automation label,
  last-seen timestamp and mock metric series in tracked text with a synthetic,
  stable equivalent; acceptance: AC-01, AC-02, AC-12.
- FR-02: Remove unused dumps, the unused presence fixture and stray root files;
  acceptance: AC-03, AC-05.
- FR-03: Remove household automation recipes from the repository and move scenario
  coverage to synthetic testdata; acceptance: AC-04, AC-09.
- FR-04: Update every fixture/mock consumer; acceptance: AC-06, AC-07, AC-08.
- FR-05: Document fixture ownership and the synthetic-only rule; acceptance: AC-10,
  AC-11.
- NFR-01: The change must be mechanical for behavior: no API, event, automation or
  storage semantics change; verified by the existing suites and by diff review.
- NFR-02: The synthetic mapping must be deterministic and recorded so future fixture
  edits do not reintroduce real identifiers.
- SC-01: A repository-wide search for the known identifiers returns zero matches and
  all planned checks pass.

## Entities and external interfaces

No external interface changes. Test-only entities:

| Entity | Owner | Change |
| --- | --- | --- |
| `docs/device_bridge.json` | backend device tests | Keep path; replace IDs, network addresses and device labels with synthetic values |
| `docs/hub_state.json` | frontend unit tests + mock hub | Keep path; replace device IDs, labels and `last_seen` with synthetic values |
| `frontend/tools/server/state.mjs`, `metrics-mock.mjs` | mock hub | Replace embedded device/automation IDs, labels and recipes |
| `frontend/tools/metrics/*.json` | mock metrics | Regenerate series/timestamps; remove unused `_presence.json` |
| `frontend/e2e/support/mock.ts` | browser tests | Replace IDs and labels |
| `frontend/e2e/*.spec.ts`, `frontend/src/__tests__/**` | tests | Follow fixture/MOCK changes |
| `backend/configs/automations/*.json` | legacy migration source | Remove from repository |
| `backend/internal/automations/scenarios/testdata/` | automation scenario tests | New synthetic recipes |
| `docs/design/mocks/*.html` | design evidence | Replace identifiers only |

## Questions and assumptions

- Q1 — Are generic room category labels acceptable to keep? Decision: yes; device
  and automation names are sanitised, while generic room categories remain for UI
  copy stability. Consequence: room categories are not treated as identifiers.
  Owner: maintainer.
- Q2 — Keep `binary-chart-review.html` as evidence or delete it? Decision: move it
  under `specs/032-binary-state-history/` so the root is clean without losing the
  reviewed prototype. Owner: maintainer.
- Q3 — Is removing `backend/configs/automations` safe for existing deployments?
  Decision: yes. Spec 106 migration copies recipes once and never deletes or
  resurrects them; deployments that already migrated keep their `DATA_DIR` recipes,
  and fresh checkouts should not install someone else's automations. Owner:
  maintainer.
- Q4 — When do credential rotation and history purge happen? Decision: maintainer
  action after this change merges; tracked as SEC-01/DOC-01 residual risk. Owner:
  maintainer.
