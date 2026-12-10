# Tasks: HTTPS out of the box (TLS profile)

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: implemented (local checks; maintainer review pending)

Each task maps to requirement/acceptance IDs or a constitutional gate. Mark done only
with recorded evidence.

## Preparation

- [x] T001 — Resolve Q1–Q6 and record the Caddy/trust decision in
  `specs/108-https-tls-profile/adr-001-tls-edge.md`; IDs: NH-01, NH-03, NH-04; done:
  decisions recorded 2026-12-10, maintainer review pending.
- [x] T002 — Recheck the Constitution Check rows against the final design; IDs: NH-01…06,
  BE-01…05, FE-01…05; depends: T001; done: plan table updated with evidence.

## Coverage and implementation

- [x] T003 — Add Compose/manager regression coverage for the TLS overlay, `--tls`,
  runtime service set, HTTPS backend env, frontend bind, Caddy routing/headers and
  `tls-ca`; paths: `scripts/manage-stack.test.cjs`,
  `scripts/manage-stack.compose.test.cjs`; IDs: FR-01…FR-09, AC-01…AC-15; done: manager suite 91 pass and Compose suite 24
  pass, including hostname/port validation, TLS lifecycle, and `tls-ca` failure cases.
- [x] T004 — Add the TLS overlay and Caddy entrypoint/configs; paths:
  `docker-compose.tls.yml`, `deploy/caddy/*`; IDs: FR-01, FR-04…FR-07, NFR-01/NFR-02;
  depends: T003; done: Compose config/static cases pass, `sh -n`/`shellcheck` pass and
  `caddy validate` accepts both Caddyfiles; the overlay owns the loopback frontend port.
- [x] T005 — Extend the stack manager with `--tls`, the TLS service set, frontend bind
  exports and `tls-ca`; path: `scripts/manage-stack.sh`; IDs: FR-01, FR-07…FR-09,
  AC-01/04/08/11/13; depends: T004; done: `--tls` up/build/stop/status/logs, preflight hostname/mode/ACME email,
  port guards, leftover-Caddy warning and atomic `tls-ca` cases pass.
- [x] T006 — Make production frontend URLs same-origin and add runtime `ws`/`wss`
  resolution; paths: `frontend/.env.production`, `frontend/src/utils/env.utils.ts`,
  `frontend/src/store/modules/ws/index.ts`, `frontend/src/__tests__/utils/env.utils.test.ts`;
  IDs: FR-03, NFR-03, AC-03/09; depends: T002; done: helper and ws suites pass; full Jest 183 suites/1267 tests
  pass; production build contains no hard-coded hostname; ws-store test derives `wss`.
- [x] T007 — Document hostname/DNS, internal-CA trust, ACME limits, OAuth/CORS,
  persistence, rollback and troubleshooting; paths: `.env.example`, `docs/setup.md`,
  `docs/operations.md`, `docs/upgrade.md`, `docs/service/README.md`; IDs: FR-10,
  AC-02/07/12/15; depends: T005; done: setup/operations/upgrade/native notes reviewed against the
  overlay and manager paths.
- [x] T008 — Bump the MINOR version and update generated indexes/plan status; paths:
  `frontend/package.json`, `frontend/package-lock.json`, `specs/README.md`,
  `docs/improvement-plans/README.md`, `docs/improvement-plans/09-features.md`; IDs:
  versioning, NH-01; depends: T004…T007; done: `frontend/package.json` and lock report 3.6.0; spec and
  improvement-plan indexes include spec 108.

## Handoff

- [x] T009 — Run the planned checks: manager/Compose/static tests, `bash -n`/`sh -n`,
  Jest, lint, build, `type-check:e2e`; gate: NH-05; done: exact commands/results recorded in `plan.md` (manager 91, Compose 24,
  Jest 183/1267, lint/build/type-check), including unrun checks and consequences.
- [x] T010 — Run the local TLS smoke (HTTPS app, HTTP redirect, Secure cookie, WS, SSE)
  or record why it is unrun; IDs: SC-01, AC-01/03/04/06; done: HTTPS `200` (HTTP/2), HTTP `308`, local mode `200`, `Secure; HttpOnly` cookie,
  WS `101`, gzip, no duplicate headers, loopback frontend, `tls-ca` export and restart
  persistence. SSE buffering and live ACME unrun (MCP stopped; no public DNS).
- [x] T011 — Final diff/constitution review and docs/index consistency; gates:
  NH-01/NH-03/NH-04/NH-05/NH-06; depends: T009/T010; done: findings reported and any
  required maintainer review/exception recorded (none invented). No unresolved
  blocking findings; maintainer review remains.
