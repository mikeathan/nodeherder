# Spec: ESPHome transport hardening and ignored-frame diagnostics

ID: 119 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

Spec 113's first increment made unknown ESPHome message types skippable and counted, but
left three recorded WP-01 follow-ups in `specs/113-esphome-client-hardening` and
`specs/038-iot-control-center`: a transport-level injected dialer seam for the patched
client, a retained independent Noise interoperability fixture, broader encrypted-frame
validation, and surfacing the skipped-frame counter in provider health/diagnostics (the
spec 113 Q-02 deferral needing a spec 038 provider contract amendment).

In scope:

- Add an injectable `Dialer` seam to the vendored client while preserving `DialContext`
  and all existing lifecycle/cancellation behavior.
- Retain an independent Noise NNpsk0 responder in the module's tests implemented directly
  from the Noise/X25519/ChaCha20-Poly1305 primitives rather than the flynn/noise library,
  and exercise an encrypted handshake plus application ping through it.
- Tighten encrypted frame validation: reject empty/short/oversized/malformed ciphertext
  frames deterministically with bounded errors while keeping unknown well-framed type IDs
  skippable.
- Surface the ignored-unknown-frame counter on provider enrollment health/diagnostics with
  additive wire/UI fields, bounded values and contract tests; amend the spec 038 provider
  contract text for the additive field.
- Update triage/plan/spec-index documentation and run nested module plus backend checks.

Out of scope:

- Changing protocol/API versions, encryption scheme/key format, command/state semantics,
  reconnect policy, or provider health status vocabularies.
- Physical-device/firmware interoperability evidence (spec 038 WP-06 remains separately
  scoped) or publishing the patched module upstream.
- New dependencies beyond the already-present transitive `golang.org/x/crypto` promoted
  for test-only ChaCha20-Poly1305 use.

## Scenarios and acceptance

### US-01 — Transport can be injected and setup failures release sockets (P1)

Independent verification: nested-module client tests.

- AC-01: Given `DialContextWithDialer` with an injected dialer, then the dialer receives
  the bounded setup context/network/address and returns a connection the client uses;
  `DialContext` keeps its existing default TCP behavior; nil dialer returns a bounded error.
- AC-02: Given dialing succeeds but key/handshake setup fails or cancellation occurs, then
  the dialed connection is closed before returning and no reader goroutine remains.

### US-02 — Independent Noise interoperability and strict encrypted frames (P1)

Independent verification: nested-module connection tests with an independent responder.

- AC-03: Given a peer implementing Noise NNpsk0 with stdlib X25519/SHA-256 and
  ChaCha20-Poly1305 directly (not `github.com/flynn/noise`), then `EncryptedConnection`
  completes the ESPHome handshake and exchanges an encrypted Ping request/response.
- AC-04: Given malformed encrypted transport input (wrong preamble, empty frame, short tag,
  truncated header/body, tampered ciphertext, invalid inner length/header), then `Read`
  fails closed with a bounded error and no panic; unknown well-framed type IDs remain
  skippable; existing fuzz targets continue to pass.

### US-03 — Operators can see ignored unknown frames (P2)

Independent verification: Go provider/supervisor/API tests and frontend contract/UI tests.

- AC-05: Given a session ignores unknown frames, then health reports the cumulative
  skipped count across active and reconnected sessions; manager list/diagnostics include an
  additive non-negative `skippedMessages` value and the redacted enrollment never exposes
  credentials/raw payloads.
- AC-06: Given ESPHome connection management in the UI, then the skipped count is parsed
  defensively (negative/non-numeric ignored) and shown only when non-zero with clear text;
  existing status/reconnection display remains compatible.
- AC-07: Given spec 038 contract/openapi/API docs, then the additive `skippedMessages`
  field is documented without claiming maintainer approval or physical interoperability.

## Requirements and success

- FR-01: Add exported `Dialer` and `DialContextWithDialer` to the patched client; keep
  default `DialContext` behavior; tests cover injection and setup cleanup.
- FR-02: Add retained independent Noise responder fixture and malformed encrypted-frame
  tests; add `ErrInvalidEncryptedFrame` bounds in transport/decode paths. Acceptance: AC-03,04.
- FR-03: Propagate `SkippedMessages()` from client through session/supervisor to provider
  `Health`, manager/enrollment `skippedMessages`, frontend contract/UI and docs. Acceptance: AC-05..07.
- NFR-01: No wire-breaking changes to existing enrollment fields; additive omitted when 0;
  counters are atomic/bounded; no secrets/household payloads in errors/diagnostics.
- NFR-02: No new module version/download; `go.mod` only promotes the existing pinned
  `golang.org/x/crypto` to a direct test dependency; nested module `-race`, vet/build pass.
- SC-01: Nested-module race/fuzz tests, backend provider/controller/API tests, frontend
  Jest/build/lint/type-check pass; physical firmware interop remains explicitly unrun.

## Entities and external interfaces

- Go client API: `type Dialer interface { DialContext(context.Context, string, string) (net.Conn, error) }`;
  `func DialContextWithDialer(...) (*Client, error)`.
- Additive enrollment JSON field `skippedMessages?: number` (non-negative integer; omitted
  when zero), mirrored in `frontend/src/contracts/esphome.ts` and diagnostics text.
- Connection error sentinel `connection.ErrInvalidEncryptedFrame` (wrapped with bounded
  context); existing `types.ErrUnknownMessageType` behavior unchanged.

## Questions and assumptions

- Q-01 (resolved): Promote the existing pinned `golang.org/x/crypto` in the nested module to
  a direct requirement for the retained test-only independent Noise AEAD primitive; no new
  module/version and production code keeps using the existing flynn/noise dependency.
- Q-02 (resolved): Skipped count is cumulative for the supervisor lifetime and resets only
  when the enrollment/manager is replaced; the UI shows it only when greater than zero.
- Q-03: Physical firmware interoperability and upstream publication remain outside this
  spec; ADR-002 maintainer approval remains pending.
