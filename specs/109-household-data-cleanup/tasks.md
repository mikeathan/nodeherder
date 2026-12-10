# Tasks: Remove committed household data and syntheticise test fixtures

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate. Mark done only
with recorded evidence.

## Preparation

- [x] T001 — Confirm Q1–Q4 and record the fixture/mapping decision in
  `specs/109-household-data-cleanup/adr-001-synthetic-fixtures.md`; IDs: NH-01,
  FR-01, FR-05; done: decisions recorded 2026-12-10, maintainer review pending.
- [x] T002 — Recheck the Constitution Check rows against the final design; IDs:
  NH-01…NH-06, BE-01…05, FE-01…05; depends: T001; done: plan table updated.

## Coverage and implementation

- [x] T003 — Build and record the deterministic identifier mapping (18 device ids,
  network addresses) from `docs/device_bridge.json` and `docs/hub_state.json`;
  IDs: FR-01, NFR-02; depends: T002; done: mapping recorded in the ADR/PR, no
  original value reused.
- [x] T004 — Rewrite the two live fixtures with synthetic identifiers while keeping
  schema/count/labels; paths: `docs/device_bridge.json`, `docs/hub_state.json`;
  IDs: FR-01, AC-01, AC-02; depends: T003; done: fixture shape check.
- [x] T005 — Apply the mapping to every consumer: backend tests/testing,
  frontend unit tests, mock hub and metrics, e2e constants/specs, design mocks and
  illustrative completed-spec IDs; IDs: FR-01, FR-04, AC-01, AC-06…AC-08;
  depends: T004; done: repository-wide identifier grep is empty.
- [x] T006 — Move the three test-used recipes to
  `backend/internal/automations/scenarios/testdata/` with synthetic IDs, update the
  scenario/device tests, and delete `backend/configs/automations/*.json`; IDs: FR-03,
  AC-04, AC-09; depends: T003; done: automation tests pass and no recipe files remain
  under `configs/automations`.
- [x] T007 — Remove unused dumps and relocate the prototype; paths:
  `docs/device_context.json`, `docs/hue_dial.json`, `docs/dashboard-groups.json`,
  `binary-chart-review.html`, spec 032 links, spec 033 investigation; IDs: FR-02,
  AC-03, AC-05; depends: T002; done: files absent/relocated, links updated.
- [x] T008 — Document fixture ownership and the synthetic-only rule; path:
  `docs/sdd/repository-map.md` or nearest test-data guide; IDs: FR-05, AC-10,
  AC-11; depends: T005; done: locations and rule recorded.

## Handoff

- [x] T009 — Run backend checks: `go test ./...`; IDs: AC-06, NFR-01; done: exact
  result recorded.
- [x] T010 — Run frontend checks: `npm test -- --runInBand`, `npm run lint`,
  `npm run build`, `npm run type-check:e2e`; IDs: AC-07, NFR-01; done: exact results
  recorded.
- [x] T011 — Run the desktop PR browser suite
  (`npm run test:e2e:desktop`) for changed pages/domains; IDs: AC-08; done: exact
  results recorded; mobile lane unrun with reason unless layout/touch changed.
- [x] T012 — Final search and diff review: identifiers absent, no behavior change in
  production files, `git diff --check` clean; IDs: SC-01, NFR-01; gates:
  NH-01/NH-03/NH-05; reopened after the branch review and re-run below.
- [x] T013 — Replace household device/automation/room labels and `last_seen` values in
  fixtures, mocks, recipes, design mocks and affected tests; IDs: FR-01, AC-02;
  done: old-name search returns zero matches.
- [x] T014 — Regenerate mock metric series with synthetic values/timestamps and remove
  the unused `_presence.json`; IDs: FR-01, FR-02, AC-03, AC-12; done: fixtures parse
  and browser history tests pass.
- [x] T015 — Replace misleading historical-spec references to real values with
  redaction notes; IDs: FR-05, AC-10; done: spec 005/007/063 prose reviewed.

## Results (2026-12-10)

- Identifier/name search: 15 original fixture IDs, 6 recipe IDs and 18 household
  device/automation labels plus room categories → 0 matches in the working tree.
- `go test ./...` and `go build ./...` in `backend/`: pass (including the updated
  MCP resolver fixtures/literals).
- Frontend (Node 24, matching `.nvmrc`): `npm test -- --runInBand` 184 suites /
  1271 tests pass; `npm run build` and `npm run type-check:e2e` pass; `npm run lint`
  0 errors (115 pre-existing warnings).
- Browser suites (Node 24): desktop 250 passed / 9 skipped; mobile 95 passed.
- Node 18 local Jest showed only the pre-existing date/File/SubtleCrypto environment
  failures; they disappear under Node 24 (verified on a clean worktree).
- Residual: broker/Z2M credential rotation and git-history purge remain maintainer
  actions (SEC-01); the current tree is clean but history is not. Generic room
  category labels remain by the recorded decision in the spec.
