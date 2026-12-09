# ADR-001: One pluggable channel (ntfy first), synchronous bounded sends

Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending | Rules: NH-02, NH-03, NH-04, NH-06, BE-01, BE-03

## Context

FEAT-07 offers four candidate channels with very different costs. The hub
already has: a settings store with backup-style config save patterns, an
integration keyring that encrypts the integrations DB (tied to that
repository, not a generic secret store), device actions that execute
synchronously inside a trigger run, and a health monitor with owned
polling. Web Push additionally requires a service worker and subscription
lifecycle that do not exist in the app today.

## Decision

1. Delivery sits behind a `Channel` interface in `internal/notify`
   (`Send(ctx, Message) error`); the dispatcher owns config reads, dedupe
   and status, channels own wire format. v1 ships exactly one adapter:
   ntfy (POST `{server}/{topic}`, Title/Priority headers).
2. Sends are synchronous and bounded (10 s, one attempt). In automations,
   delivery failure joins the trigger's existing action-failure reporting;
   the health watcher records the same bounded category in status/health.
   No detached send goroutines, no retry queues.
3. No credential in v1: the topic is the capability. Config (including the
   topic) lives in settings and is never logged or echoed in errors, but
   does ride the authenticated settings snapshot. A future token slot
   would be keyring-encrypted per plan 09; adding it must not change the
   `notify` action or dispatcher contracts.
4. Dedupe is layered: dispatcher suppresses identical title+body for 60 s
   (all sources); the health watcher additionally sends only on transitions
   with a 15 min per-component repeat window.

## Alternatives considered

- All four channels in v1: rejected — Pushover adds per-user licensing,
  Telegram adds bot/chat-ID onboarding, Web Push adds a service-worker
  project; none is required for the household value (alerts that arrive).
- Async queue with retries: rejected for v1 — unbounded-ish lifecycle,
  duplicate-delivery hazards, and failures detached from the run that
  caused them. Bounded sync failure is more truthful (NH-02/NH-06).
- Bot-direct/provider SDKs: rejected — hand-rolled bounded HTTP matches
  every existing provider call in the codebase and needs no dependency.

## Consequences

- Adding a channel later = one adapter + config union field; automations,
  watcher and UI contracts stay stable.
- A slow/dead ntfy server delays its automation run by ≤10 s. Because runs
  execute on the device's ordered lane, that device's queued telemetry is
  delayed by the same bound (spec Q4); a bounded worker that still awaits
  the result is the follow-up if this becomes visible.
- Public-server users must treat the topic as a secret; documented in UI
  help and operations docs.
