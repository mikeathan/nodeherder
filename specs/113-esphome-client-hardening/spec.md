# Spec: ESPHome client hardening

ID: 113 | Status: Draft — first increment implemented (unknown message types) | Owner: mikeathan | Updated: 2026-12-11
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

The ESPHome provider depends on a locally patched copy of
`mycontroller-org/esphome_api@v1.4.0` (`backend/third_party/esphome_api`). Spec 038's
AC-10 requires that invalid keys and failed handshakes release sockets, concurrent
observations pass race detection, and oversized/malformed frames fail without panic or
unbounded allocation. The current patch closes those reproduced defects, but two gaps
remain:

- An **unknown message type ID** makes the transport reader return an error, so the client
  stops and the provider session reconnects. A newer firmware that adds one message type
  therefore causes a persistent reconnect loop rather than a degraded but usable session.
- The in-suite Noise responder uses the same library as the client, so independent Noise
  interoperability and full encrypted-frame coverage are not demonstrated.

This spec is separate from spec 038 at the user's explicit request, so the client-hardening
acceptance and evidence stay distinct from the provider/release record; spec 038 remains the
owner of the provider, firmware and release gates.

In scope: the vendored client's frame decoding and reader lifecycle, bounded diagnostics for
ignored messages, and tests in the module's companion files.

Out of scope: provider/session/UI behavior, command semantics, firmware interoperability
evidence, new dependencies, publishing a fork, or changing the pinned upstream revision.

## Scenarios and acceptance

### US-01 — An unknown frame does not take the session down (P1)

Independent verification: a fake plaintext peer plus module tests; the encrypted path is
covered by a direct decrypted-frame unit test (not an encrypted fake-peer transcript).

- AC-01: Given a connected plaintext session, when the peer sends a frame with an unknown
  type ID, then the reader continues and a later known request/response still succeeds.
- AC-02: The client counts ignored unknown frames; the count is bounded memory and does not
  change the wire contract.
- AC-03: The same unknown-type handling applies to decrypted frames on the encrypted
  transport.
- AC-04: Malformed, truncated, oversized or unauthenticated frames still fail closed and
  close the session; unknown **type IDs** are the only skippable case.
- AC-05: Shutdown, cancellation and race behavior are unchanged; `-race` passes.

## Requirements and success

- FR-01: Introduce a sentinel error for an unknown message type and return it from both
  transports instead of a generic protocol error; AC-01, AC-03.
- FR-02: The client reader treats only that sentinel as skippable, increments a diagnostic
  counter, and continues; every other read error still ends the reader; AC-01, AC-02, AC-04.
- FR-03: The counter is exposed through an exported accessor with GoDoc; no new logging
  dependency or unbounded buffer; AC-02.
- NFR-01: No new module dependency; no change to the public provider, WS, HTTP or storage
  contracts; no migration.
- NFR-02: Existing bounded-frame, handshake, waiter and shutdown tests keep passing.
- SC-01: Before-fix test fails and after-fix tests pass; nested-module `go test -race`
  passes; backend provider tests still pass.

## Entities and external interfaces

`connection` returns `types.ErrUnknownMessageType` wrapped with the type ID; `client`
inspects it with `errors.Is`, increments an atomic counter and continues. The counter is a
client diagnostic only. The provider may consume it later; that is a separate change.

## Questions and assumptions

- Q-01 (resolved here): unknown type IDs are **ignored and counted**, not treated as a
  connection failure. Rationale: a reconnect loop is worse than skipping a message the
  client cannot decode; the counter keeps the event observable without unbounded state.
- Q-02: Whether to surface the counter in provider health/diagnostics. Deferred; needs a
  provider contract change and a spec-038 amendment.
- Q-03: Independent Noise/firmware interoperability remains spec 038 WP-06 evidence, not
  this spec. The transport-level dialer seam and retained independent fixture are recorded
  as follow-up tasks.
- Assumption: an unknown type ID cannot be a response the client is currently waiting for,
  because waiters are keyed by known response IDs.
