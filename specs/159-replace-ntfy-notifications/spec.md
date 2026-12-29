# Spec: Replace public ntfy.sh notifications with free providers (Telegram and similar)

ID: 159 | Status: Draft — handover / planning only (not implemented) | Owner: engineering (handover for future scheduling) | Updated: 2026-12-29
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem and handover

Spec 105 made ntfy the only v1 notification channel and defaulted the server to
public `https://ntfy.sh`. That dependency must be removed and replaced with free
notification providers, with a Telegram bot as the primary candidate and similar
free providers (e.g. Discord webhook / generic webhook) as alternatives.

See [handover.md](handover.md) for the detailed current-code map, constraints,
decisions needed, secret-handling requirements, migration guidance and likely
touchpoints. This spec is a placeholder for future scheduling; no production
changes are authorised until it moves beyond Draft and decisions are resolved.

## Draft scope

- Remove all built-in/public `ntfy.sh` defaults and ntfy-only settings/UI/docs.
- Add free provider support behind `internal/notify.Channel`/`Dispatcher`
  (recommended: Telegram bot + Discord webhook and/or generic webhook).
- Keep existing notification sources: automation `notify` actions, health
  transition alerts, device offline/battery alerts, dedupe/status/test-send.
- Store provider credentials securely (keyring/secret pattern, write-only UI,
  redacted status/errors/logs); migrate legacy ntfy config safely.
- Update backend/frontend/OpenAPI/mock/docs/tests; assert no production ntfy.sh.

## Open decisions (see handover)

Provider set for first release, single vs multiple destinations, secret-store
mechanism, migration/removal policy, and priority mapping per provider.
