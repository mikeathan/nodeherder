# Tasks: Storage compaction completion and operator metrics

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Write spec/plan/tasks; resolve auth, encrypted-DB exclusion and additive-route decisions.
- [x] T002 — Read parent/backend/frontend constitutions and Go/Vue/fullstack rules; record checks in plan.md.

## Bundle A — All-database online compaction

- [x] T003 — Add compact methods to settings/assistant/device/spatial/summaries/automation
  history stores and appStore/config cache forwarding with tests; IDs: FR-01/AC-01; depends: T002.
  Evidence: owner compact tests in repository/spatial/summaries/automations and `TestAppStoreCompactDatabaseRoutesOwnedTargets` PASS.
- [x] T004 — Add online coordinator + protected `POST /api/system/storage/compact/all` handler
  and hub wiring; IDs: FR-02/AC-02,03; depends: T003.
  Evidence: `internal/storage/compaction/online*.go`, `internal/api/system_storage.go`, `internal/hub.go`; coordinator and handler tests PASS.
- [x] T005 — Add storage usage entries + systemhealth tests; update hub/storage tests; IDs:
  AC-05; depends: T004.
  Evidence: `internal/systemhealth/storage.go` 10 bounded entries; `TestStorageUsageProvider...` PASS.
- [x] T006 — Add Storage & retention compact-all UI/confirm/results + browser coverage;
  IDs: FR-03/AC-04; depends: T004.
  Evidence: `StorageSettings.vue`, `StorageSettings.spec.ts`; desktop 17/mobile 5 PASS.

## Bundle B — Prometheus `/metrics`

- [x] T007 — Add Prometheus formatter + tests (`internal/systemhealth/prometheus.go`);
  IDs: FR-04/AC-06,08; depends: T002.
  Evidence: `prometheus.go`, `prometheus_test.go` PASS.
- [x] T008 — Add protected `/metrics` handler/route + tests + nginx location + docs;
  IDs: FR-04/AC-07..09; depends: T007.
  Evidence: `internal/api/system_metrics.go` + tests, `internal/hub.go` route, `TestSystemHealthRouteRequiresAuthentication` covers `/metrics` (401), nginx + Caddy configs and compose/nginx tests, docs/OpenAPI updated.

## Handoff

- [x] T009 — Update docs/OpenAPI/README; spec index row; version note (PR already MINOR 3.8.0).
  Evidence: `docs/api/{README.md,openapi.yaml}`, `docs/operations.md`, `docs/setup.md`,
  docs/nginx, improvement plan notes, `specs/README.md`; version remains 3.8.0 per PR-level MINOR.
- [x] T010 — Run Go tests/race/vet/build, Jest, lint, type-check/build, targeted Playwright;
  update plan/tasks actuals; gates: NH-05.
  Evidence: see plan.md traceability.

## Results

- Backend explicit package tests, affected race suites, vet and build: PASS.
- Frontend Node 24: Jest 186/1295 PASS, production/e2e build PASS, lint 0 errors,
  e2e type-check PASS, nginx config test 6 PASS, Playwright desktop 17/mobile 5 PASS.
- Full desktop/mobile Playwright matrix and OpenAPI lint are recorded in spec 120; live Prometheus scrape remains UNRUN.
  Encrypted integration/provider database online compaction was completed by spec 118.
