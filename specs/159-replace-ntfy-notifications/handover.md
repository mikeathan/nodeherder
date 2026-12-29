# Handover: Replace public ntfy.sh notifications with free providers (Telegram and similar)

Status: Handover / planning only — not scheduled, not implemented | Updated: 2026-12-29

## Why

The current notification feature is hard-wired to [ntfy](https://ntfy.sh):
`DefaultNotifyServerURL = "https://ntfy.sh"` and the only channel implementation
is `internal/notify/ntfy.go`. Public ntfy.sh is not acceptable as the default/
primary notification path; we need to remove it and replace it with free
providers such as a Telegram bot (and similar free channels such as Discord web
hooks / a generic webhook). Existing notification behaviour (automation
`notify` actions, health alerts and device offline/battery alerts) should keep
working through the replacement.

## Current implementation map (verified in the tree)

### Backend

- `backend/models/settings/config.go`
  - `DefaultNotifyServerURL = "https://ntfy.sh"`.
  - `NotifyConfig { Enabled, ServerURL, Topic, HealthAlerts,
    DeviceOfflineAlerts, DeviceBatteryAlerts }` persisted under `hub.notify`.
  - `ValidateNotifyConfig` validates an absolute http(s) `ServerURL` and an
    ntfy topic matching `^[A-Za-z0-9_-]{1,64}$`.
  - `DefaultNotifyConfig` enables nothing but defaults `ServerURL` to ntfy.sh.
- `backend/internal/notify/`
  - `notify.go`: `Channel` interface, `Message {Title, Body, Priority}`,
    `Dispatcher` with 10 s timeout, 60 s identical-message dedupe, bounded
    `Status`, sentinel errors and config callback. `NewDispatcher` hard-codes
    the channel factory to `&NtfyChannel{...}`.
  - `ntfy.go`: `NtfyChannel` posts `{server}/{topic}` with `Title`/`Priority`
    headers. Priority is ntfy 1..5 (min…max). Error bodies/URLs deliberately
    not logged.
  - `health.go` / `device.go`: transition watchers that call the dispatcher;
    provider-agnostic apart from `NotifyConfig` fields/config callback.
- `backend/internal/api/system_notify.go`: protected `GET /api/system/notify/status`,
  `POST /api/system/notify/config`, `POST /api/system/notify/test`; config
  request/response is ntfy-shaped (`serverUrl`, `topic`); status/test use
  bounded categories (`disabled`, `not_configured`, `send_failed`).
- `backend/internal/automations/notify_action.go`: automation action
  `type:"notify"` with `title`/`message`/`priority`; comments and priority
  range are ntfy-flavoured; `Configure` does not depend on ntfy config.
- `backend/internal/hub.go` + `models/settings/cache.go`: construct the
  dispatcher and watchers from `LoadNotifyConfig`; snapshot exposes a bounded
  notifications status section.
- Tests: `internal/notify/{notify,ntfy,health,device}_test.go` use fake
  `httptest` ntfy endpoints; `internal/api/system_notify_test.go`,
  `models/settings/cache_test.go`, `notifications` settings/frontend specs.

### Frontend

- `frontend/src/types/settings.type.ts`: `NotifyConfigType { enabled,
  serverUrl, topic, healthAlerts, deviceOfflineAlerts, deviceBatteryAlerts }`.
- `frontend/src/contracts/notify.ts`: defaults include `serverUrl:
  'https://ntfy.sh'`; parser requires `serverUrl` and `topic` strings.
- `frontend/src/services/notify.service.ts`: calls the three notify routes;
  failure copy mentions server URL/topic; validates status/config.
- `frontend/src/components/hub/settings/NotificationsSettings.vue`: copy and
  form fields are explicitly ntfy (“ntfy server URL”, topic, ntfy app). Alerts
  toggles should remain provider-agnostic.
- `frontend/src/contracts/settings.ts`, `frontend/src/store/modules/hub-state`,
  mocks (`frontend/tools/server/state.mjs`, `routes.mjs`), and browser specs
  assume the ntfy shape/default.
- Docs: `README.md`, `docs/setup.md`, `docs/operations.md`, `specs/105-*`,
  `docs/improvement-plans/09-features.md` mention ntfy/public ntfy.sh.

## Required outcome (recommended)

1. **Remove public ntfy.sh / ntfy as the built-in channel.** No code path
   should post to `ntfy.sh`, default to it, or require an ntfy topic. Existing
   saved ntfy settings must not cause outbound ntfy requests after upgrade.
2. **Replace with free channel(s)** behind the existing `Channel`/dispatcher
   abstraction:
   - **Telegram bot** as the primary replacement (free): BotFather token +
     chat ID; Bot API `sendMessage`; no paid service.
   - **At least one “similar” free provider**: recommended Discord webhook
     (webhook URL) and/or a generic webhook (JSON POST to a user URL), so a user
     is not tied to one free service. Keep the provider list extensible.
   - Optional later: Slack/Mattermost/Gotify (self-hosted) — not required for
     the first replacement.
3. **Secrets handling (important):** Telegram bot tokens and webhook URLs are
   bearer credentials. Do not persist them in plain `hub.notify` settings that
   are echoed in app-config snapshots/backups. Store secrets in the appropriate
   existing keyring/secret-store pattern (see integration/device-provider
   keyrings) or explicitly documented environment configuration; settings hold
   only provider selection, enabled/alerts flags, non-secret chat ID/destination
   metadata, and a “secret configured” indicator. Browser forms must be
   write-only for tokens, never display them back, and status/errors/logs must
   never include tokens/webhook URLs. Document backup/restore and keyring
   handling if a managed keyring is added.
4. **Delivery semantics preserved:** keep the existing dispatcher contract
   (bounded 10 s attempt, 60 s identical-title+body dedupe, bounded status
   counters/error category, no retries/queueing, health/device transition
   watchers, test-send outcome semantics). Provider priority mapping is
   provider-specific (e.g. Telegram has no priority; optionally suppress
   notification sound for low priority or ignore priority with documented
   mapping). Keep the automation `notify` action wire format
   (`type:"notify"`, title/message/priority) and its save/execute semantics.
5. **Settings/UI redesign:** Notifications settings should present a provider
   selector (Telegram / Discord webhook / generic webhook) with provider-specific
   fields, non-secret alert toggles, masked secret state, inline validation,
   connection-disabled state, test-send, and the same status counters. Copy must
   not mention ntfy. Keep accessible labels/keyboard/mobile behaviour and mock
   server fixtures.
6. **Migration / compatibility:** additive/MINOR-vs-MAJOR decision required.
   Existing `hub.notify` records have `serverUrl`/`topic` and no provider.
   Recommend migration that disables legacy ntfy config (and clears ntfy
   fields) without enabling/sending to Telegram; update config/contracts to
   accept new provider shape and ignore/remove old fields cleanly. Prefer a
   new schema version or documented defaults so old records load safely.
   Backups created before this change must restore without failing or sending
   ntfy; existing automations with notify actions remain valid.
7. **Docs & tests:** update README/setup/operations/specs 105 references,
   OpenAPI notify schemas/routes, mock server, frontend unit tests, backend
   notify/api/settings tests with fake Telegram/Discord HTTP servers (no real
   external calls), and Playwright settings/automations flows. Add a grep-style
   guard/assertion that production defaults contain no `ntfy.sh`.

## Decisions needed before implementation

1. **Provider set for first release:** recommended Telegram + Discord webhook
   (+ generic webhook). Confirm whether only Telegram is wanted initially;
   “similar” free providers should be easy to add through the channel factory.
2. **Single active provider vs multiple destinations:** v1 currently supports
   one configured channel. Recommendation: one active provider per hub first
   (selector + provider config), with a follow-up for multiple destinations if
   wanted; otherwise specify fan-out/partial-failure semantics.
3. **Secret storage:** existing integration/device-provider keyrings are the
   natural pattern; confirm whether a dedicated managed notification keyring is
   acceptable vs environment variables. This affects backups/restore and
   settings APIs/OpenAPI.
4. **Migration policy:** recommend disabling legacy ntfy settings on load and
   clearing legacy fields; confirm whether to keep old fields hidden for
   rollback or drop via migration.
5. **Notification priority semantics:** keep stored 1–5 for automation
   compatibility; decide mapping per provider (Telegram ignore or silent for
   low, Discord embed/mention, generic webhook field).

## Likely implementation touchpoints (for the future spec/plan/tasks)

- Backend: `models/settings/config.go` (+ cache/backup tests), new
  `internal/notify` providers (`telegram.go`, `discord.go`/webhook), dispatcher
  provider factory/secrets interface, `internal/api/system_notify*.go`,
  `internal/hub.go`, OpenAPI.
- Frontend: `types/settings.type.ts`, `contracts/notify.ts`,
  `contracts/settings.ts`, `services/notify.service.ts`,
  `NotificationsSettings.vue` (+ section/status tests), mocks, e2e specs.
- Docs/specs: README, docs/setup.md, docs/operations.md, spec 105 follow-up
  record, improvement-plan 09/README, this handover.
- Verification: fake HTTP server tests for Telegram/Discord/webhook payloads and
  error states, secret-redaction tests, migration fixtures, full Go race /
  Jest / lint / build / Playwright / OpenAPI lint.

## Explicitly not in this handover

No code changes are made here. Do not delete ntfy code or change settings until
a proper spec/plan/tasks is picked up and the provider/secret/migration
decisions above are resolved.
