# Spec: Outbound notifications (ntfy) from automations and system health

ID: 105 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

FEAT-07 (plan 09, rank 7): NodeHerder can actuate devices and record health
(spec 082) but cannot tell the household anything when nobody has the UI
open. Plan 09 fixes the shape: channel definitions hold secrets outside
settings JSON, sources are an automation `notify` action, system-health
degradations and device battery-low; delivery is rate-limited/deduplicated
and failures are visible in health; outbound text must never actuate
anything (NH-02).

Maintainer decisions (2026-12-09): **ntfy is the only v1 channel** (behind a
pluggable channel interface); Pushover (paid per-user), Telegram (bot/chat-ID
setup UX) deferred; Web Push deferred because the app has no service worker
or push subscription lifecycle today (that is FEUI-06-scale work); battery-low
deferred (no battery signal exists in the health collector; needs its own
threshold policy). Ntfy access-token auth is also deferred: v1 sends without
credentials, so the topic itself is the capability — the UI must say to use a
long random topic on a public server, or self-host.

In scope: `hub.notify` settings `{enabled, serverUrl, topic, healthAlerts}`
(defaults disabled; `https://ntfy.sh`); `internal/notify` package
(dispatcher with dedupe + bounded status, ntfy channel, health watcher on
collector transitions); `notify` automation action bound to the dispatcher
at publish; health snapshot `notifications` section (bounded failure
category only); protected status/config/test-send HTTP routes; Settings →
Notifications section (config form, status line, test send); editor THEN
gains a “Send notification” action (title, message, priority); OpenAPI
updates.

Out of scope: other channels; battery-low alerts; per-automation channel
selection (one configured channel in v1 — the action references the hub
channel, not a device); retries with backoff (one bounded attempt; failure
is recorded and visible, the next event tries again); message history/
delivery receipts; sending household payloads by default (messages are the
exact user-authored action text, or bounded health component names).

## Scenarios and acceptance

### US-01 — Configure and test a channel (priority P1)

Independent verification: notify handler tests against an `httptest` ntfy
server; Notifications settings browser flow against the live backend with
an unreachable URL for the failure case.

- AC-01: Given an authenticated session, when the user saves ntfy settings
  (server URL, topic, health alerts on/off) and presses “Send test”, then
  the fake/real server receives one message with the test title/body and
  the UI reports success from the hub's response — not from optimism.
- AC-02: Given notifications disabled or topic missing, when test-send (or
  any send) is attempted, then nothing is transmitted and the response/UI
  states the bounded reason (`disabled` / `not_configured`).
- AC-03: Given an invalid server URL or topic, when saving, then the save
  is rejected with a field-level message and the previous configuration is
  untouched.

### US-02 — Notify from an automation (priority P1)

Independent verification: action/engine tests with a fake sender and a fake
ntfy server; automations browser flow (add action, save, run by hand).

- AC-04: Given a `notify` action with title/message/priority, when its
  trigger runs (device or sun/manual), then exactly one message with that
  content is handed to the dispatcher; a delivery failure surfaces as that
  action's failure (joined with any other action failures, logged bounded)
  and never blocks or alters other actions in the same trigger.
- AC-05: Given the identical title+body sent again within the dedupe
  window (60 s), then the duplicate is suppressed (counted in status, not
  an error); after the window it sends again.
- AC-06: Given notifications not configured on the hub, when an automation
  with a `notify` action is saved, then the save still succeeds (configuring
  notifications is hub state, not a publish precondition) but running it
  fails that action loudly (`notifications not configured`) instead of
  silently dropping the message.

### US-03 — Health degradations notify once per transition (priority P1)

Independent verification: watcher tests with a fake collector snapshot
sequence and fake clock; health snapshot test for the new section.

- AC-07: Given health alerts enabled, when a watched component transitions
  into degraded/disconnected (MQTT, storage, integrations, Zigbee2MQTT
  bridge; the aggregate status is deliberately not watched because it is
  their union and would duplicate one incident), then
  one bounded message is sent naming only the component (“MQTT broker
  disconnected”); repeated polls in the same state send nothing.
- AC-08: Given a component transitions back to ok, then one recovery
  message is sent; a component flapping inside the 15-minute repeat window
  sends at most one further alert per window.
- AC-09: Given health alerts disabled, when transitions occur, then
  nothing is sent (automation `notify` actions still work).

### US-04 — Failures are visible where operators look (priority P2)

Independent verification: dispatcher status tests; system-health snapshot
test; Settings status line in browser flow.

- AC-10: Given the last delivery failed, then `GET /api/system/notify/status`
  and the health snapshot's `notifications` section show only the bounded
  category (`send_failed`), last-sent time and counters — never the server
  URL's credentials, topic, response body, or household values.
- AC-11: Given the hub is offline in the browser, then the Notifications
  section disables its controls and explains why (existing offline pattern);
  no queued replay occurs on reconnect.

## Requirements and success

- FR-01: `settings.NotifyConfig {Enabled, ServerURL, Topic, HealthAlerts}`
  under `hub.notify`; `ValidateNotifyConfig` (absolute http/https URL, no
  userinfo/query/fragment; topic `^[A-Za-z0-9_-]{1,64}$` required iff
  enabled; empty URL defaults to `https://ntfy.sh`). `SaveNotifyConfig`
  follows the backup pattern (validate → mutate → restore on save failure);
  `LoadNotifyConfig` returns an owned copy or the disabled default.
- FR-02: `internal/notify.Dispatcher`: `Send(ctx, Message) error` with
  config-provider injection, 60 s identical-message dedupe (bounded map,
  pruned), disabled/not-configured sentinels, and thread-safe status
  `{configured, lastSentAt, lastErrorCategory, sentCount, suppressedCount}`.
  The channel sits behind a `Channel` interface; v1 implements ntfy only.
- FR-03: Ntfy channel: `POST {server}/{topic}` with `Title`/`Priority`
  headers, body = message; caller-bounded 10 s timeout; non-2xx → bounded
  `send_failed` (status code only, body discarded unread beyond drain).
- FR-04: `notify` automation action (`type:"notify"`, `title`, `message`,
  `priority` 1–5): `Configure` validates lengths (title ≤ 120, message
  1–1000 runes, priority range) with no device lookup; the engine binds the
  dispatcher sender at publish (small consumer interface in
  `internal/automations`); unbound execution is a loud action error.
- FR-05: Health watcher in `internal/notify`: polls an injected snapshot
  func on an owned clock timer (30 s), transition-only alerts per component
  plus recovery, 15 min per-component repeat window; `Start(ctx)`/`Wait()`
  lifecycle mirroring `systemhealth.Monitor`; no-ops while disabled.
- FR-06: HTTP (all protected): `GET /api/system/notify/status`;
  `POST /api/system/notify/config`; `POST /api/system/notify/test`
  (rate-limited; `200 {sent:true}` | `409 disabled|not_configured` |
  `502 send_failed`). OpenAPI updated.
- FR-07: System-health snapshot gains `notifications` (configured flag,
  last error category, last sent at) via a collector source wired in
  `hub.go`; additive/omitempty — older consumers ignore it.
- FR-08: Frontend: `services/notify.service.ts` (status/config/test with
  validated ingress), Settings → Notifications section (form, status line,
  test button, offline gating), editor `NotifyAction` then-strategy
  (title/message/priority, no device target), domain summary/validation.
- NFR-01: One bounded attempt per send, 10 s timeout, no retries that could
  duplicate device commands (notifications actuate nothing, but duplicate
  alerts are the analogous NH-02 hazard — hence dedupe windows above).
- NFR-02: No new unauthenticated surface; secrets discipline: v1 has no
  token, topic is treated as sensitive config (never logged, never in
  errors/status beyond the authenticated settings surface that already
  carries it); NH-03.
- NFR-03: Watcher/dispatcher own their goroutines/timers with joined
  shutdown (BE-03); tests use fake clocks + httptest servers only.
- SC-01: End-to-end in tests: automation run → fake ntfy server receives
  the exact title/body/priority; health transition → one alert + one
  recovery; duplicates suppressed and counted.
- SC-02: Backend + Jest suites, lint/build, desktop+mobile browser specs
  for automations editor and Notifications settings pass.

## Entities and external interfaces

- **Notify config:** `hub.notify` in settings (persisted; topic rides the
  authenticated AppConfig snapshot like other hub settings, and is excluded
  from logs/errors/status). Defaults: disabled, `https://ntfy.sh`, health
  alerts on. Legacy records load as disabled-default.
- **Message:** `{title ≤120 runes, body ≤1000 runes, priority 1..5}`
  (ntfy priority names min/low/default/high/max). Health messages use fixed
  component sentences authored in code — no device names or values.
- **HTTP (protected):** status/config/test as FR-06. Config save returns
  the sanitized config projection (echoes topic to the authenticated saver
  only, like other settings saves).
- **Automation wire format (additive):**
  `{type:"notify", title, message, priority}` inside a trigger's actions;
  `id` unused (no target device). Older binaries reject at load like spec
  104's trigger.
- **Compatibility:** additive routes/config/snapshot field → MINOR (with
  spec 104). ADR-001 records channel abstraction, synchronous bounded send,
  and the deferred-token/topic-as-capability stance.

## Questions and assumptions

- Q1 — Channels for v1. Resolution (maintainer, 2026-12-09): ntfy only;
  others deferred with reasons in Problem. Assumption: the channel
  interface keeps later additions additive (no action/config rework).
- Q2 — Sources for v1. Resolution: `notify` action + health transitions;
  battery-low deferred (needs collector signal + threshold policy).
- Q3 — Token auth. Resolution: deferred; topic-as-capability with UI
  warnings (long random topic or self-host). Revisit when a self-hosted
  auth deployment needs it; the keyring-encrypted secret slot is the
  recorded future home (plan 09), not v1 scope.
- Q4 — Send synchrony in automations. Resolution: synchronous bounded send
  inside action execution (10 s), so failures join the trigger's normal
  failure reporting instead of vanishing into a detached goroutine (NH-06
  bounded visibility). Monitored risk (review M2): because automation runs
  execute on the device's ordered lane, a slow/dead server delays that
  device's remaining actions AND its queued telemetry processing by up to
  10 s. Accepted for v1 and documented here plus ADR-001; moving delivery to
  a bounded worker while still awaiting the result is the recorded
  follow-up if lane latency ever becomes visible.
- Q5 — Health snapshot surface. Resolution: minimal additive section
  (FR-07) rather than only the settings card, per plan 09 “failures visible
  in health”.
