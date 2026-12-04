# Plan: Security and backend correctness hardening

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-03
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

Programme source: [plan 01](../../docs/improvement-plans/01-security.md),
[plan 02](../../docs/improvement-plans/02-backend-correctness.md). ADR: [adr-001](adr-001-context-access-and-roles.md).

## Context and design

**Client address (shared).** `utils.ResolveClientIP(r)` is extracted from `IsLocalRequest` with identical
trust rules (ADR-024): forwarded headers only from `TRUSTED_PROXY_CIDRS` peers, fail closed on forgery.
`IsLocalRequest` becomes `ResolveClientIP` + private check. Reused by the MCP gate, the token-endpoint
limiter and the per-client context limiter. `utils.NetworkConfigWarnings` reports bad CIDR lists at startup;
an invalid list fails closed.

**SEC-02 access gate.** `auth.ContextAccess(policy)` wraps the formerly public routes (POST/GET `/api/mcp`,
`/api/mcp/events`, `/api/context/devices`): a valid cookie/bearer token attaches claims exactly like
`Auth`; otherwise `public` passes, `local` passes loopback/private/`MCP_ALLOWED_CIDRS` clients, and
everything else gets 401. Invalid tokens from local clients are ignored rather than rejected (AC-06).
Routes stay registered as router-public so the protected middleware does not run twice.

**SEC-05/06.** Constant-time comparison over SHA-256 digests of every configured secret (no early
exit). Failure-only limiter per client address (5/min, bounded map). JWT parse pins HS256, issuer and
30 s leeway. Revocation list persisted as SHA-256 token hashes + expiry in `DATA_DIR/revoked-sessions.json`
(atomic write, expired entries pruned, load errors logged and ignored so logout never breaks).

**SEC-04.** `LOCAL_SIGNIN_CIDRS` narrows the existing local decision (an invalid list offers local
sign-in to no one). `LOCAL_SIGNIN_PIN`: `/auth/mode` adds `pinRequired: true` (omitted otherwise, so
the PIN-less response is byte-identical); the login page submits a top-level form POST (`pin`) to
`POST /api/auth/offline/start` so cookie and redirect match the GET flow; GET start returns 403 when a
PIN is configured; SHA-256 + constant-time comparison; wrong PINs share the service-token failure
limiter (5/min per client) and redirect to `/?auth=pin-invalid` or `/?auth=pin-locked`.

**SEC-03 (removed).** The maintainer decided roles are not needed; findings in
[ADR-001](adr-001-context-access-and-roles.md).

**BEC.** Fail-fast directory validation at startup; `fs.LogDirectory` over `os.OpenRoot(LOGS_DIR)`
with list cache invalidated on delete; env load before file logger; HubState generation counter +
serialized refresh (mutex) + `AppConfigCache` change callback; `utils.IsJSONContentType`;
`HUB_TIMEZONE` (`time/tzdata` already linked via `models/integrations/calendar.go`); awk-based
section-aware `setup-backend.sh`; `Shutdown` then wait before hooks; typed metrics errors
(`ErrInvalidQuery`); bounded limiters; MQTT topic mutex, non-blocking connect, topics recorded while
disconnected and resubscribed on connect (the retained `bridge/devices` list is re-delivered; the
old nil-payload request, which paho rejected, is removed), async publish-error logging.

**FEUI-01 (AC-34..37).** `store/modules/ws`: `scheduleReconnect` no longer stops at 10 attempts. Attempts
0–9 use `min(1 s·2^n, 30 s)`, later attempts 60 s; every delay gets ±20 % jitter. From attempt 10 the
status stays `disconnected` (`connect` keeps it for automatic attempts) and each retry first calls the
auth service's `restoreSession` directly: `null` (401) commits `auth/logout`, which already stops the
hub connection; errors are ignored so a hub outage adds no session banner. A retry or probe that
completes after `ws/disconnect` (status `idle`) does nothing. Manual Reconnect still resets attempts.

**E2E-01 (AC-38..40).** `frontend/tools/quality/e2e-report.cjs` reads Playwright JSON reports (one per
shard), and prints Markdown: per-shard duration/pass/fail/flaky, 15 slowest tests, flaky and failed
lists. New CI job `e2e-report` (`needs: frontend-e2e`, `if: always()`) downloads
`playwright-timings-*` and appends the output to `$GITHUB_STEP_SUMMARY`; it is informational and
not part of the required `Run Tests` gate. Timing artifacts keep 30 days. Companion node:test file
runs in the existing "Check deployment tooling" step.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | This spec/plan/tasks; user decisions recorded | PASS | PASS (verified 2026-12-03) |
| NH-02 | No command semantics change: QoS 0 kept, no retries | PASS (design) | PASS (QoS 0, no retry; publish errors logged only) |
| NH-03 | Narrows MCP/context exposure; removes committed secrets; durable revocation | PASS (design) | PASS (verified 2026-12-03) |
| NH-04 | ADR-001; env vars and status changes documented in setup/integrations docs | PASS (design) | PASS (verified 2026-12-03) |
| NH-05 | Regression tests per AC in companion files (table below) | PASS (design) | PASS (verified 2026-12-03) |
| NH-06 | Fail-fast dirs; shutdown ordering; revocation file recovery path | PASS (design) | PASS (verified 2026-12-03) |
| BE-01 | Gate/limiters in transport adapters; policy in `internal/auth` and `utils` | PASS (design) | PASS (verified 2026-12-03) |
| BE-02 | No DeviceLifetimeService change (FEAT-04 excluded) | N/A | N/A |
| BE-03 | Limiter maps bounded; MQTT topics mutex; singleflight; race tests | PASS (design) | PASS (verified 2026-12-03) |
| BE-04 | Timezone default unchanged and documented; revocation file format documented | PASS (design) | PASS (verified 2026-12-03) |
| BE-05 | Route auth/error changes documented in `docs/integrations.md` | PASS (design) | PASS (verified 2026-12-03) |
| FE-03/05 | Login PIN entry only through auth service; no secret in `VITE_*` | PASS (design) | PASS (verified 2026-12-03) |

## Contracts, data, rollout

- MCP/context: public-address callers need `Authorization: Bearer` (service token). Rollback: `MCP_ACCESS=public`.
- `/api/auth/logout` without session: 500 → 204. Metrics validation errors: 500 → 400 (internal errors:
  generic 500 text). Assistant non-JSON upstream: passthrough → 502 JSON. Trigger errors keep 412
  (spec 005). `/api/auth/mode` gains optional `pinRequired`; `POST /api/auth/offline/start` added.
- MQTT: the hub no longer waits for the broker at startup; every connect resubscribes `bridge/devices`.
- Log routes keep returning `logs/<file>` names and accept bare names.
- New optional env vars only; no storage migration (new revocation file created on first logout).
- Version: MAJOR, confirmed by the maintainer (0.25.0 → 1.0.0): remote MCP/context callers need a token.

## Traceability and verification

| IDs | Paths | Test | Actual result |
| --- | --- | --- | --- |
| AC-01..07 | utils/network.go, internal/auth/access.go, internal/hub.go | utils/network_test.go, internal/auth/access_test.go, internal/hub_test.go | pass (2026-12-03) |
| AC-08..12 | internal/auth, utils/enviroment.go | internal/auth/*_test.go, utils/enviroment_test.go | pass (2026-12-03) |
| AC-13..14 | internal/auth, frontend LoginPage/useLoginSession/auth service | auth_test.go, Jest, e2e auth.spec.ts | pass (2026-12-03) |
| AC-15 | — | removed from scope (ADR-001) | not implemented |
| AC-16..21 | utils, internal/fs, internal/api, main.go, store, metrics/domain | companion tests | pass (2026-12-03) |
| AC-22..27 | internal/mqtt, controllers, automations, api/server.go, ratelimiter, setup-backend.sh | companion tests, scripts/setup-backend.test.cjs | pass (2026-12-03) |
| AC-28..33 | docs, nginx.conf, compose, logger, middleware, vite.config.js | compose test, logger/middleware tests, review | pass (2026-12-03) |
| AC-34..37 | frontend/src/store/modules/ws/index.ts | src/__tests__/store/modules/ws/index.test.ts; e2e StatusBanners.spec.ts | pass (2026-12-03) |
| AC-38..40 | frontend/tools/quality/e2e-report.cjs, .github/workflows/ci.yml, docs/ci.md | frontend/tools/quality/e2e-report.test.cjs | pass (2026-12-03) |
| AC-41 | .github/workflows/ci.yml; scripts/assistant.sh | local `shellcheck` on project scripts | pass (2026-12-03) |
| AC-42..43 | frontend/src/store/modules/ws/index.ts | src/__tests__/store/modules/ws/index.test.ts | pass (2026-12-03) |
| AC-44 | frontend/src/components/device, src/modules, package.json | lint, build, Jest | pass (2026-12-03) |

## Debt, risks, exceptions

- Docker Desktop peers look local (documented). MQTT QoS 1 / command failure propagation deferred
  (needs PERF-01 correlation). TLS profile, DEP-03 and FEAT-04 deferred. No exceptions requested.

## Verification (2026-12-03)

- Backend: `go build ./...`, `go vet ./...`, `go test ./...` pass; `-race` passes on utils, auth,
  ratelimiter, api, fs, mqtt, controllers, automations, store, models/settings and internal.
- Frontend: Jest 170 suites / 1144 tests; `npm run lint` 0 errors (pre-existing warnings only);
  `npm run build`; `npm run type-check:e2e`; full desktop e2e (226 passed, 9 skipped); auth spec on
  mobile (12 passed).
- Scripts: `scripts/manage-stack.compose.test.cjs` (16) with real Compose; `backend/scripts/setup-backend.test.cjs` (4); shellcheck clean.
- Not run locally: `nginx -t` (Docker daemon not running); CI's frontend image job runs it.
- Diff reviewed against the Go/Vue rules (T052); one fix made (consistent warning for an invalid
  `MCP_ALLOWED_CIDRS`).
- Scope extension (FEUI-01, E2E-01): Jest 170 suites / 1149 tests; lint 0 errors; build;
  `type-check:e2e`; full desktop e2e (226 passed, 9 skipped); `StatusBanners.spec.ts` on mobile (7 passed);
  node script tests (77 passed, including `e2e-report.test.cjs`); report verified on a real Playwright
  JSON file. Not run locally: actionlint (CI's workflow-lint job runs it).
