# Plan: Quiet connection transitions

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-02
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A

## Context and design

`useNotificationProducers` started a 30 s outage timer on `ws/setConnectionStatus`, wrote a
`hub-connection` notification, and rewrote it on restore. `domain/notifications` existed only for
that transition mapping; `notifications/resolveConnection` existed only for the rewrite. The header
`ConnectionStatus` and `StatusBanners` already cover the actionable state.

Changes:

- Remove the producer, its AppShell call, the domain transition helper and their tests.
- Remove `resolveConnection`; add `notifications/removeCategory`.
- After Vuex persistence hydration, commit `removeCategory('connection')` once. This purges legacy
  rows from existing browser stores without touching device/automation/system items.
- Keep `StatusBanners` snapshot + Retry and `ConnectionStatus` untouched.
- Operation-failure notifications in `ws/index.ts` remain.

Alternatives rejected: keeping connection rows but marking them read (still accumulates and
increments the count on reconnect); hiding the category in the UI (stale storage); removing the
snapshot banner (still needed to explain stale values).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 074 with ACs; supersedes only 070's connection-notification AC | PASS | PASS |
| NH-02 | No connection/device semantics changed; producer only removed | PASS | PASS (panel/device suites) |
| NH-03 | No network/auth change; storage category removal only | PASS | PASS |
| NH-04 | Removes code; no boundary/dependency/contract change | PASS | PASS |
| NH-05 | Store + browser notification tests; exact commands recorded | PASS | PASS |
| NH-06 | No timers/subscriptions left; old rows purged safely | PASS | PASS |
| FE-01 | Shared state stays in the notifications store | PASS | PASS |
| FE-03 | Header/banner still report offline and Retry | PASS | PASS |
| FE-04 | No new controls; banner/header unchanged | PASS | PASS |
| FE-05 | No secrets/household data added; removes data | PASS | PASS |

## Contracts, data, rollout

- `nodeherder_notifications` schema unchanged. A one-time client purge removes
  `category: 'connection'`; other items keep their ids/read state.
- No backend, HTTP/WS/MQTT/MCP change. Rollback: restore the producer/domain and remove the purge;
  historical connection rows are already gone, which is acceptable.
- Header pill, snapshot banner and Retry remain the only connection feedback.

## Verification

Commands run (from `frontend/`):

- `npm test -- --runInBand` → 170 suites / 1128 tests passed.
- `npm run build` → passed.
- `npm run type-check:e2e` → passed.
- `npm run lint` → 0 errors, 110 warnings (pre-existing).
- `e2e/NotificationBell.spec.ts` → 4 desktop + 4 mobile passed, including the legacy-purge and
  quick-reconnect cases. `e2e/StatusBanners.spec.ts` desktop → 7 passed. The header/snapshot banner
  behaviour remains covered.

## Risks and completion

- A genuinely long outage no longer leaves a durable receipt; the header/banner is transient and
  disappears when reconnecting. This is intentional noise reduction; logs remain available.
- Browser tests cannot easily simulate a 30 s outage; store-level purge and the absence of the
  producer are covered instead.
- Implemented 2026-12-02; unit, build, type-check, lint and browser cases verified.
