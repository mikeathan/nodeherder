# ADR-001: Correlated WebSocket replies

Status: proposed | Date: 2026-12-04
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering (pending review) | Rules: NH-03, NH-04, BE-03, FE-01, FE-02

## Context and options

`handleHubEvents` replies by broadcasting, so a metrics frame up to 8 MiB reaches every tab and
one tab's error raises a toast in all tabs. Only settings saves correlate (`requestId`).

Options:

1. **Broadcast with an ignore flag.** Clients discard frames not addressed to them. Keeps the
   fan-out and the household payload exposure; does not meet NFR-01. Rejected.
2. **Wrap replies in one `reply` event** carrying `{requestType, payload}`. Changes every
   consumer mapping, the mock and the tests, and loses per-event validation. Rejected.
3. **Optional `id`/`replyTo` envelope fields plus a targeted write** (chosen). Additive, keeps
   event types, lets the dispatcher choose per response whether it is a per-request reply or a
   state broadcast.

## Decision and consequences

Requests may carry a top-level `id`; replies echo it as `replyTo`. The dispatcher knows the
session (melody already provides it) and writes per-request results to that session only.
State snapshots that other sessions consume stay broadcast. Requests without `id` keep the old
broadcast behaviour, so old tabs and a rolling deploy remain compatible; a new browser against
an old hub releases its pending entry on the legacy response type.

Costs: one extra required parameter through the WS dispatch path; a bounded browser pending
registry; mock parity maintenance. No persistence, migration or dependency change. The
`deviceConfigSaveResult` payload token remains for its own acknowledgement path, with `replyTo`
added additively.

Reconsider if the WS layer is replaced or if a full request/response RPC layer is introduced
(larger than this fix).

## Supersession

None.
