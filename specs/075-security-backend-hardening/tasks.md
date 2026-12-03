# Tasks: Security and backend correctness hardening

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Baseline: `go test ./...` ok, `go vet ./...` clean, Jest 170 suites/1136 tests pass (2026-12-03).
- [x] T002 — User decisions recorded in spec (MCP local access, scope, file deletion, secret warning).

## Implementation (each with tests in companion files)

- [x] T010 — Client address helper + config validation; AC-04/07.
- [x] T011 — Context/MCP access gate + hub wiring + docs; AC-01..07.
- [x] T012 — Service token constant-time + failure limiter + audit; AC-08.
- [x] T013 — JWT validation options, secret warning, durable revocation, logout 204; AC-09..12.
- [x] T020 — JSON media type helper; AC-19.
- [x] T021 — Small defects/dead code (storage retention, key guard, fileserver, buildType, exit code); AC-20/21/33.
- [x] T022 — Fail-fast directories; AC-16.
- [x] T023 — Log directory root, cache invalidation, env/log init order; AC-17.
- [x] T024 — HubState generation + config invalidation; AC-18.
- [x] T025 — Graceful shutdown; AC-24.
- [x] T026 — Status codes + assistant persistence; AC-12/25.
- [x] T027 — Bounded/per-client limiters; AC-26.
- [x] T030 — Delete unreferenced personal files; AC-28.
- [x] T031 — Log stream level + CORS warning; AC-31.
- [x] T032 — Vite allowed hosts; nginx headers; compose bind addresses; AC-29/30/32.
- [x] T033 — setup-backend.sh rewrite + golden test; AC-27.
- [x] T034 — HUB_TIMEZONE + tzdata; AC-23.
- [x] T040 — MQTT topics, non-blocking connect, logging; AC-22.
- [x] T041 — Local sign-in CIDRs + PIN (backend, frontend, mock); AC-13/14.
- [x] T042 — Roles/scopes; AC-15. **Removed from scope** by the maintainer (ADR-001).
- [x] T043 — Remove FileDeviceRepo/no-op offline marking; AC-33.

## Scope extension (2026-12-03)

- [x] T060 — FEUI-01 unbounded, session-aware reconnect + tests; AC-34..37.
- [x] T061 — E2E-01 run summary script, CI job, 30-day artifacts, docs/ci.md; AC-38..40.
- [x] T062 — Rerun affected checks (Jest, lint, build, type-check:e2e, StatusBanners/desktop e2e, script tests).

## Handoff

- [x] T050 — Full checks (go build/vet/test, race, Jest, lint, build, type-check:e2e, affected e2e).
- [x] T051 — Docs: setup.md, integrations.md, runtime-reliability.md, improvement plans status.
- [x] T052 — Diff review against go/vue rules; record results in plan.
- [x] T063 CI-05: shellcheck project scripts in CI; fix `scripts/assistant.sh` findings (AC-41).
- [x] T064 FEUI-02: report unsent changes from `ws/emit`, silent reads, `false` result (AC-42..43).
- [x] T065 FEUI-03: remove `LastSeen.vue`, `time-elapsed.js`, `timeago.js` (AC-44); rerun checks.
