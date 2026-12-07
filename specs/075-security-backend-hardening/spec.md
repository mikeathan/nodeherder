# Spec: Security and backend correctness hardening

ID: 075 | Status: Implemented | Owner: engineering | Updated: 2026-12-03
Constitution: 1.0.0 (proposed) | Components: backend (primary), frontend (login, dev server), deployment

## Problem, scope, exclusions

The 2026-12-03 review ([plan 01](../../docs/improvement-plans/01-security.md),
[plan 02](../../docs/improvement-plans/02-backend-correctness.md)) found household-data exposure
(public MCP and device-context routes), credential weaknesses, and backend defects that cause stale
data, silent data loss, panics and startup hangs. This spec implements both plans in one branch with
defaults that keep every existing local client working.

**User decisions (2026-12-03):**
- MCP/context access: callers on the local network keep working **without a token**; callers outside
  it need a service bearer token. `MCP_ACCESS=public` restores the previous behaviour.
- Scope: all workstreams of plans 01 and 02; anything that cannot be made safe is reported, not forced.
- Committed personal files that nothing references are deleted; git history is not rewritten and the
  maintainer rotates the broker password.
- A `JWT_SECRET_KEY` shorter than 32 bytes logs a warning; startup is not refused.

**Overrides of plan defaults (to avoid breaking existing installs):** broker/Z2M ports stay published
by default with an opt-in bind address (SEC-07); the remote log stream keeps all levels by default
(SEC-09; superseded by [spec 094](../094-performance-foundation/spec.md): default warning, env
override); the Vite dev server stays on all interfaces (SEC-10); local sign-in keeps GET `/offline/start`
(SEC-04); roles (SEC-03) are out of scope, see below; schedules keep
Europe/London unless `HUB_TIMEZONE` is set (BEC-06); MQTT publish stays QoS 0 (BEC-04, NH-02).

**Removed from scope (user decision, 2026-12-03):** roles/scopes (SEC-03, AC-15) are not needed; every
signed-in user and service token keeps full access. Findings are recorded in
[ADR-001](adr-001-context-access-and-roles.md). Two existing contracts were kept rather than changed:
unknown automation triggers keep 412 (spec 005 AC-10/FR-04) and the assistant user message is stored
before the upstream call (`TestAssistantMessageHandlerDoesNotConcealFailedWrite`).

**Out of scope:** git history purge and credential rotation (maintainer action); TLS/Caddy profile
(FEAT-09); persisting last-known device state (FEAT-04, BE-02 scope); Compose network consolidation
(DEP-03); a timezone setting in the UI (FEAT-02).

## Scenarios and acceptance

### US-01 — Household data is not public beyond the local network (P1)

- AC-01: Given default configuration, when a loopback/private-network client calls `/api/mcp`,
  `/api/mcp/events` or `/api/context/devices` without a token, then it succeeds as before.
- AC-02: Given default configuration, when a public-address client calls them without a valid token,
  then it receives 401 and no household data.
- AC-03: Given a public-address client with a valid service bearer token, then it succeeds.
- AC-04: Given a request through an untrusted peer carrying forged `X-Forwarded-For`, then it is not
  treated as local (401 without token).
- AC-05: Given `MCP_ACCESS=public`, then any client succeeds (previous behaviour); given
  `MCP_ACCESS=token`, then only token holders succeed; given `MCP_ALLOWED_CIDRS`, then those ranges
  count as local.
- AC-06: Given a local caller sending an expired/invalid token, then it still succeeds without
  identity (no regression for stale LAN clients); a valid token attaches identity so SSE sessions stay
  bound to one principal.
- AC-07: Given an invalid `TRUSTED_PROXY_CIDRS` or `MCP_ALLOWED_CIDRS`, then startup logs a warning.

### US-02 — Credentials are harder to guess, forge or replay (P1)

- AC-08: Service secrets are compared in constant time; after 5 failed `/api/auth/token` attempts per
  client address in a minute further attempts get 429 with `Retry-After`; successful clients are not limited.
- AC-09: Tokens signed with another algorithm, issuer, or after expiry (beyond 30 s leeway) are rejected;
  existing HS256 `nodeherder` tokens keep working.
- AC-10: A short `JWT_SECRET_KEY` logs a startup warning.
- AC-11: A session revoked by logout stays revoked after a backend restart until it expires.
- AC-12: Logout without a session returns 204 instead of 500.

### US-03 — Local sign-in and roles can be narrowed (P2)

- AC-13: Given `LOCAL_SIGNIN_CIDRS`, then only clients in those ranges are offered local sign-in;
  unset keeps current behaviour.
- AC-14: Given `LOCAL_SIGNIN_PIN`, then local sign-in requires the PIN (POST form, constant-time,
  rate-limited) and GET start is refused; the login page asks for the PIN. Unset keeps GET working.
- AC-15 (removed from scope by the maintainer; kept for traceability): Given `ADMIN_USER_IDS` (and service `SERVICE_SCOPES_<id>`), then
  non-admin users and services without the matching scope cannot call mutating HTTP routes or mutating
  WS events (403 / operation error); unset keeps everyone admin.

### US-04 — Backend data paths fail loudly and stay fresh (P1)

- AC-16: Given a data/log directory that cannot be created, then startup fails naming the path (no
  silent temp-dir fallback).
- AC-17: Log list/load/delete operate only inside `LOGS_DIR`; `..`, absolute paths, symlinks out and
  other directories are rejected; a deleted log disappears from the next list; `LOGS_DIR` from `.env`
  is honoured by the writer. Names `logs/<file>` (current wire format) and `<file>` are both accepted.
- AC-18: Settings saves invalidate `/api/hubstate`; a change during a refresh is not lost.
- AC-19: JSON endpoints accept `application/json; charset=utf-8`.
- AC-20: `/api/system/storage` reports the current retention.
- AC-21: A malformed short metrics key returns an error instead of panicking.

### US-05 — Runtime robustness (P2)

- AC-22: Concurrent MQTT topic additions and reconnect subscription are race-free; the HTTP server
  starts while the broker is down and every (re)connect resubscribes `bridge/devices` (Zigbee2MQTT's
  retained device list; the former nil-payload publish was rejected by paho and is removed).
  Connection loss is logged at Warn; publish failures are logged.
- AC-23: Schedules parse in `HUB_TIMEZONE` (default Europe/London); an invalid zone is reported and
  never panics; zones resolve without OS tzdata.
- AC-24: Shutdown lets in-flight requests finish (bounded 10 s) before closing stores.
- AC-25: Status codes: metrics validation → 400 with the reason; metrics internal errors use generic
  text; non-JSON upstream assistant replies become 502 JSON and are never stored. Kept per existing
  contracts: unknown automation trigger stays 412 (spec 005) and the user message is stored before the
  upstream call (a failed write is not hidden).
- AC-26: Rate limiter maps are bounded; the public context route limits per client rather than globally.
- AC-27: `setup-backend.sh` edits only `mqtt.*`/`serial.port` keys, never `frontend.port`, does not
  print the password, works with BSD and GNU sed, and does not write `permit_join`.

### US-06 — Repository and deployment hygiene (P3)

- AC-28: `docs/notes`, `docs/auth/jwt`, `docs/mqtt/info`, `docs/service/info` are removed.
- AC-29: nginx adds `X-Content-Type-Options` and `Referrer-Policy` on every location.
- AC-30: Broker/Z2M published ports bind to `${MQTT_BIND_ADDRESS:-0.0.0.0}`/`${Z2M_BIND_ADDRESS:-0.0.0.0}`.
- AC-31: Remote log streaming honours `LOG_STREAM_LEVEL` (default: all; superseded by
  [spec 094](../094-performance-foundation/spec.md) AC-27…AC-29: default warning); blocked CORS
  origins are logged locally at most once per origin per 10 minutes.
- AC-32: The Vite dev server accepts `.local`/localhost/IP hosts plus `NODEHERDER_DEV_ALLOWED_HOSTS`
  instead of every host.
- AC-33: Dead code (`fileserver.go`, `OfflineStartProxyHandler`, `FileDeviceRepo`, no-op
  `markProviderDevicesOffline`) is removed; `-buildType` is accepted but ignored.

## Scope extension (2026-12-03): next "Now" items

The maintainer asked to continue in the same PR with the next items from the improvement plans'
suggested order: FEUI-01 ([plan 04](../../docs/improvement-plans/04-frontend-ui.md)) and E2E-01
([plan 10](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)).

### US-07 — The browser never gives up reconnecting while signed in (P1)

- AC-34: Given the hub is unreachable, when the socket keeps failing, then the client keeps retrying
  with exponential backoff capped at 30 s (±20 % jitter) for the first 10 attempts, then every 60 s
  (±20 %) indefinitely; it no longer stops after 10 attempts.
- AC-35: After 10 failed attempts the status is "Disconnected" (banner with Reconnect stays) and does not
  flicker back to "Reconnecting" on each slow attempt; a manual Reconnect resets the backoff.
- AC-36: Before each slow attempt the client checks its session with `GET /api/auth/me`; a definite 401
  signs the browser out (so an expired session goes to sign-in instead of looping); a network failure
  is ignored and adds no session banner.
- AC-37: Signing out or leaving the shell cancels pending retries and probes; no command is queued or
  replayed on reconnect (NH-02).

### US-08 — CI reports slow and flaky browser tests (P3)

- AC-38: After the browser-test matrix (even when it fails) one job merges every shard's `timings.json`
  and writes a job summary: per-shard duration and counts, the 15 slowest tests, flaky tests (passed on
  retry) and failed tests.
- AC-39: Per-shard timing artifacts are kept 30 days for flake history.
- AC-40: `docs/ci.md` describes the current test-level sharding and the summary.

### US-09 — Quick follow-ups: unsent changes, shellcheck, dead code (P2)

Added at the maintainer's request for further quick items (CI-05, FEUI-02, FEUI-03).

- AC-41: CI shellchecks every tracked project `*.sh` (vendored `backend/third_party` excluded); current
  scripts pass.
- AC-42: A change (any `ws/emit` other than `load*` reads and the console stream toggle) attempted while the
  socket is not open shows one "not connected — not sent" error; it is never queued or replayed (NH-02).
  `ws/emit` resolves `false` when nothing was sent.
- AC-43: Reads and the console stream toggle fail silently while offline; reconnect reloads them.
- AC-44: Unused `LastSeen.vue`, `src/modules/time-elapsed.js` and the `timeago.js` dependency are removed
  (`moment` stays: the mock server uses it).

## Requirements and success



- FR-01: Context/MCP access policy per US-01; AC-01..07.
- FR-02: Credential handling per US-02; AC-08..12.
- FR-03: Optional local sign-in narrowing per US-03; AC-13..14 (AC-15 removed).
- FR-04: Backend correctness per US-04/05; AC-16..27.
- FR-05: Hygiene per US-06; AC-28..33.
- FR-06: Unbounded, session-aware reconnect per US-07; AC-34..37.
- FR-07: Browser-test run summary per US-08; AC-38..40.
- FR-08: Quick follow-ups per US-09; AC-41..44.
- NFR-01: No new runtime Go dependency.
- NFR-02: Every new goroutine/map has an owner and bound (BE-03); `go test -race` on touched packages.
- NFR-03: Existing clients keep working with unchanged configuration except: public-address MCP/context
  callers now need a token (documented; `MCP_ACCESS=public` restores).
- SC-01: `go build/vet/test ./...`, race tests, Jest, lint, build, type-check:e2e and the auth/settings
  browser specs pass.

## Entities and external interfaces

New environment variables (all optional): `MCP_ACCESS`, `MCP_ALLOWED_CIDRS`, `LOCAL_SIGNIN_CIDRS`,
`LOCAL_SIGNIN_PIN`, `HUB_TIMEZONE`, `LOG_STREAM_LEVEL`,
`MQTT_BIND_ADDRESS`, `Z2M_BIND_ADDRESS`, `NODEHERDER_DEV_ALLOWED_HOSTS`. New file:
`DATA_DIR/revoked-sessions.json` (hashes and expiry only). `/api/auth/mode` gains additive
`pinRequired` (only when a PIN is required). `POST /api/auth/offline/start` added (form field `pin`;
refusals redirect to `/?auth=pin-invalid` or `/?auth=pin-locked`). Status-code changes listed in AC-12/25.

## Questions and assumptions

- Assumption: LAN assistant/MCP clients reach the backend from private addresses (direct :4110 or via
  nginx with `TRUSTED_PROXY_CIDRS`, which `manage-stack.sh` resolves on start/rebuild).
- Known limitation: Docker Desktop/userland-proxy rewrites every peer to a private gateway address, so
  port-forwarded internet traffic looks local there. Documented; set `MCP_ACCESS=token` for such hosts.
- Versioning: removing anonymous public-address MCP access is plausibly breaking → treat as **MAJOR**
  until the maintainer decides (AGENTS.md versioning). Recorded in the PR.
