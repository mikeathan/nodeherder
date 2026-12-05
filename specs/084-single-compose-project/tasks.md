# Tasks: Single Compose project and real-stack smoke

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

## Decisions and contract

- [x] T001 — Confirm the fixed edge subnet default/override and the backend-port removal;
  IDs: AC-05/06, Q1/Q2; done: spec/plan updated before code if changed.
- [x] T002 — Confirm MQTT/Z2M credentials, keys, config patching and service hostnames
  stay unchanged; IDs: AC-03, Q5; done: no edits to `setup-backend.sh` beyond checks.

## Compose and nginx

- [x] T003 — Create `compose.yml` with `core`/`ui` profiles, `core`/`edge` networks,
  existing services/data/env, pins, logging, TZ, nonroot user and healthchecks; remove
  backend published port; IDs: FR-01/02, AC-01/04/06.
- [x] T004 — Point nginx `/api/`, `/api/mcp/events` and `/ws` at `backend:4110`; remove
  `host.docker.internal`; IDs: FR-02, AC-04/06.
- [x] T005 — Delete the old backend/frontend Compose files and update the connections
  override reference; IDs: AC-01.
- [x] T006 — Add `TRUSTED_PROXY_CIDRS` default from the edge subnet; keep explicit env
  override; IDs: FR-03, AC-05.

## Manager

- [x] T007 — Update `manage-stack.sh` to one compose file + profile flags; remove proxy
  discovery/`.generated`; keep storage/build/version/scope behavior; IDs: FR-01/03,
  AC-02/05.
- [x] T008 — Update manager usage text and validation/profile arguments; IDs: AC-02.
- [x] T009 — Update `manage-stack.test.cjs` fixtures/tests for profiles, no proxy
  discovery, backend storage checks and all lifecycle actions; IDs: AC-02/05.
- [x] T010 — Update `manage-stack.compose.test.cjs` for profiles, networks, ports,
  mounts/env, trust default, pins/logging/TZ/user/healthchecks and no
  `host.docker.internal`; IDs: SC-01.
- [x] T011 — Update nginx config test for `backend:4110`; IDs: AC-04.

## CI smoke

- [x] T012 — Add the `smoke` job: build tagged images, dummy env/config/data, start
  mqtt+backend+frontend, wait for backend health, assert `/`, auth challenge and auth
  mode through the proxy; IDs: FR-05, AC-08–10.
- [x] T013 — Add teardown and aggregate `needs`; update `docs/ci.md`; IDs: AC-10.

## Docs and release

- [x] T014 — Update `docs/setup.md`, `docs/runtime-reliability.md`,
  `docs/connections.md`, `README` and `.env.example` for one compose file/profiles,
  backend port removal, edge subnet, migration/rollback and unchanged MQTT/Z2M setup;
  IDs: FR-06, AC-03/11–13.
- [x] T015 — Keep `2.0.0` and update the PR/release note for the Compose/port break;
  IDs: AC-13.
- [ ] T016 — After merge, update plan 05/06 status for DEP-03/CI-06; IDs: FR-06.

## Verification

- [x] T017 — `node --test` nginx/manager suites and Compose model with a real Compose
  binary; `actionlint`, `shellcheck`.
- [x] T018 — Backend `go test ./...`, build, vet; frontend tests/lint/build/type-check
  and targeted desktop E2E.
- [x] T019 — Run the real Compose smoke locally (no Z2M/device), including teardown and
  the auth/proxy checks; record results.
- [x] T020 — Record actual commands/results, unrun items and limitations in the plan;
  mark the spec Implemented only when acceptance evidence exists.
