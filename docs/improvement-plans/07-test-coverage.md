# Plan: Test coverage

Status: Draft (programme plan; no implementation authorised) | Updated: 2026-12-03
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Tests (TST)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Turn every verified finding into a regression test in its owning companion file (AGENTS.md *Test
file ownership*), and add the missing system-level checks. Browser-test speed/flakiness is covered
separately in [plan 10](10-e2e-speed-and-reliability.md).

## Current state (verified)

166 Go `_test.go` files; 177 files under `frontend/src/__tests__` (including mocks, helpers,
fixtures); 26 Playwright specs (234 cases per project); race detection in CI. Strong domain coverage;
gaps are concentrated where the findings are.

## Workstreams

| ID | Workstream | Companion file(s) | Sev | Effort | Linked fix |
| --- | --- | --- | --- | --- | --- |
| TST-01 | Log filesystem/route regressions | `backend/internal/fs/filesystem_test.go`, `backend/internal/api/routes_test.go` | M | S | BEC-02 |
| TST-02 | HubState cache dirty/config invalidation | `backend/internal/api/routes_test.go` | M | S | BEC-03 |
| TST-03 | MQTT topic concurrency and broker-down startup | `backend/internal/mqtt/mqtt_test.go`, `backend/internal/controllers/hub-controller_test.go` | M | S | BEC-04 |
| TST-04 | JSON media-type parsing | `backend/internal/api/routes_test.go`, `backend/internal/mcp/transport/http/handler_test.go` | M | S | BEC-05 |
| TST-05 | `setup-backend.sh` golden-file test | new `scripts/setup-backend.test.cjs` beside existing script tests (owner: `backend/scripts/setup-backend.sh`) | H | S | BEC-07 |
| TST-06 | Backup/restore drill | `scripts/manage-stack.test.cjs` + CI-06 smoke | H | M | DEP-07 |
| TST-07 | Scheduler DST/timezone | `backend/internal/automations/scheduler_test.go` | M | S | BEC-06 |
| TST-08 | WS store reconnect and closed-socket commands | `frontend/src/__tests__/store/modules/ws/index.test.ts` | H | S | FEUI-01/02 |
| TST-09 | Targeted WS replies (two sessions) | `backend/internal/ws/eventhub_test.go`, `websocket_test.go` | H | S | PERF-01 |
| TST-10 | Auth matrix (scopes, alg confusion, issuer, epoch, limiter) | `backend/internal/auth/*_test.go` | H | M | SEC-03/05/06 |
| TST-11 | Metrics storage prune/batch/migration fixtures | `backend/utils/storage/key-value_test.go`, `backend/internal/metrics/storage/metrics_test.go` | M | M | PERF-02/03/06 |
| TST-12 | Coverage visibility | CI artifacts (CI-08) — done in spec 081 | L | S | — |

## Design

- Write the failing test before the fix (NH-05 regression evidence) and record the failing output in the
  owning spec.
- Concurrency tests use `utils.Clock` fakes and channels, never sleeps (BE-03); run with `-race`.
- TST-05 runs the script against a temp `DATA_ROOT` with a stubbed `docker` on `PATH` (no containers),
  asserting the resulting Z2M YAML and that the password is not printed.
- TST-06 runs inside CI-06 only (needs containers).
- TST-12 reports coverage without thresholds; thresholds may be proposed after two months of data.

## Constitution check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Tests ship inside their linked fix's spec | PASS (plan) | pending |
| NH-02 | Tests use fakes/in-memory MQTT; never household devices | PASS (design) | pending |
| NH-03 | No real credentials in fixtures | PASS (design) | pending |
| NH-04 | Companion-file ownership respected | PASS (design) | pending |
| NH-05 | Core purpose | PASS (design) | pending |
| NH-06 | Storage fixtures cover old formats (BE-04) | PASS (design) | pending |

## Traceability

Each TST row's *Actual result* is recorded in the linked fix's spec; this plan only tracks
completion. Done: TST-01…05/07/08 with spec 075, TST-09 with spec 076, TST-12 with spec 081.
Done additionally: TST-06 drill with spec 089 (CI run unverified); TST-11 prune/batch fixtures with spec 088 (migration fixtures still need PERF-06).
Remaining: TST-10 (roles were descoped); PERF-02 batch durability and PERF-06 migration fixtures.
