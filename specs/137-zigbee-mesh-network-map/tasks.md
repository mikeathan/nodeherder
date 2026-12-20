# Tasks: Zigbee mesh network map and diagnostics

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Contract: [zigbee-network-map.md](contracts/zigbee-network-map.md)
Status: Implemented (local checks; maintainer review pending)

## Preparation

- [x] T001 — Confirm contract/wire shapes and resolved Q1–Q4 against spec/plan; IDs: FR-01–05, AC-01–18; done: contract created at `contracts/zigbee-network-map.md`.
- [x] T002 — Read constitution/component rules and map touched ownership; IDs: NH-01–06, BE-01–05, FE-01–05; done: rule checks recorded in plan.

## Backend core

- [x] T003 — Implement bounded raw Z2M parser/types in `backend/internal/meshmap/types.go` and `parser.go`; IDs: FR-02/NFR-01, AC-03/AC-08; done: `go test ./internal/meshmap/...` parser table tests pass.
- [x] T004 — Implement request state machine in `backend/internal/meshmap/service.go` with injected clock/send/broadcast, single-flight, transaction/generation, timeout, retained map and `Close`; IDs: FR-01/FR-03/AC-02/04–10; done: service/fake-clock/race tests pass.
- [x] T005 — Wire MQTT allow-list and bridge response handler in `backend/internal/mqtt/mqtt.go`, `backend/internal/controllers/hub-controller.go` and `hub.go`; IDs: FR-01/FR-03/AC-02/AC-08/AC-10; done: controller/mqtt tests, hub build and shutdown hook verified.
- [x] T006 — Add protected HTTP handler/routes/CORS for GET and POST refresh in `backend/internal/api/zigbee_network_map.go`, `middleware.go`, `hub.go`; IDs: FR-03/AC-02/05/06/16; done: auth/CSRF/rate-limit/error/body tests pass.
- [x] T007 — Add `zigbeeNetworkMap` WS event and broadcast coverage; IDs: FR-03/FE-02/AC-03; done: constant and broadcast/ws tests pass, API docs updated.

## Frontend

- [x] T008 — Add types/contracts/service for map state in `frontend/src/types/zigbee-network-map.ts`, `contracts/zigbee-network-map.ts`, `services/zigbee-network-map.service.ts`; IDs: FE-02/FE-05/AC-03/AC-04; done: contract/service suites pass.
- [x] T009 — Add Vuex `zigbee-map` module, ws payload routing and logout cleanup in `frontend/src/store/`; IDs: FE-01/FE-03/AC-01/AC-03/AC-05/AC-17; done: store/ws/index cleanup tests pass.
- [x] T010 — Add pure mesh summary/weak-link/layout domain in `frontend/src/domain/zigbee/mesh-map.ts`; IDs: FE-02/FE-03/AC-11/AC-12; done: domain tests pass including BFS/fallback layout.
- [x] T011 — Build map UI in `frontend/src/components/zigbee/ZigbeeMeshMap.vue` and integrate `layout=map` in `DevicesLens.vue` + icon/toolbar/query handling; IDs: FR-04/FE-03/FE-04/AC-01/03/04/11–15; done: component compiles/builds and browser states pass.
- [x] T012 — Update mock server routes/websocket fixtures and add browser tests in `frontend/tools/server/routes.mjs`, `routes.test.mjs`, `frontend/e2e/`; IDs: FE-02/FE-04/AC-01/AC-03/AC-05/AC-11–15; done: routes tests 8 pass (Node 18 ws preload); Playwright desktop+mobile 28 pass.

## Verification and handoff

- [x] T013 — Update `docs/api/{openapi.yaml,websocket-events.md,README.md}`, `specs/README.md`, `frontend/package.json`/lock minor version; IDs: NH-04/FR-05/AC-18; done: docs updated, OpenAPI valid, version `3.20.0`.
- [x] T014 — Run backend unit/race/vet/build, frontend Jest/lint/build/type-check:e2e/Playwright affected suites; IDs: NH-05/SC-01; done: results recorded in plan (full Jest baseline 6 unrelated failures, package-sweep backend commands used because `backend/data` is unreadable in this environment).
- [x] T015 — Review diff, rule compliance, unresolved findings and update completion notes; IDs: NH-01–06/BE/FE; done: final diff/status reviewed; no unresolved feature findings (baseline environment failures documented).
- [x] T016 — Fix deployed Z2M map rejection caused by links to omitted/disabled nodes: omit unusable links and cover regression; IDs: FR-02, AC-08; done: `go test ./internal/meshmap/... ./internal/api/... ./internal/controllers/...` pass (commit 66ed4e51).
