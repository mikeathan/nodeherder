# Plan: ESPHome client hardening

Spec: [spec.md](spec.md) | Status: First increment implemented; dialer/independent-Noise/frame-validation follow-ups implemented by spec 119; provider counter reporting added by spec 119 | Author: mikeathan | Updated: 2026-12-14
Constitutions: parent 1.0.0; backend 1.0.0 (both proposed)

## Context and design

Observed behavior: `pkg/connection/conn_plaintext.go` and `conn_encryption.go` return a generic
protocol error when `api.NewMessageByTypeID` returns nil; `client.getMessage` propagates every
error to `messageReader`, which closes the socket. The provider supervisor then reconnects and
repeats the failure, so one unknown frame type is effectively a permanent outage.

Smallest suitable change:

1. Add `types.ErrUnknownMessageType` as a sentinel.
2. In both transports, return `fmt.Errorf("%w: %#x", types.ErrUnknownMessageType, id)` after
   the existing bounds/authentication checks. Malformed framing still returns its existing
   errors.
3. In `client.getMessage`, treat only that sentinel as skippable: increment an atomic
   `skippedMessages` counter and return nil so the reader loop continues. Keep every other
   error fatal.
4. Expose `SkippedMessages() uint64` with GoDoc for diagnostics.

Affected paths:

- `backend/third_party/esphome_api/pkg/types/types.go`
- `backend/third_party/esphome_api/pkg/connection/{conn_plaintext.go,conn_encryption.go}`
- `backend/third_party/esphome_api/pkg/client/client.go`
- Companion tests: `pkg/client/client_test.go`, `pkg/connection/conn_plaintext_test.go`,
  `pkg/connection/conn_encryption_test.go`, `NODEHERDER.md`.

Alternatives considered:

- **Silently return nil from the transports**: loses the distinction from an empty handshake
  message and hides protocol drift; rejected.
- **Close/reconnect on unknown messages**: current behavior; rejected because newer firmware
  would be unusable.
- **Reset subscriptions and resync**: stronger recovery but requires provider scheduling and a
  contract change; deferred until evidence shows unknown frames accompany lost state.
- **Treat unknown as fatal but with backoff cap**: still an outage for a healthy device;
  rejected.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | This spec defines the outcome before edits; Q-01 records the policy | PASS (spec) | PASS with diff review |
| NH-02 | No device/command/automation semantics change; unknown frames are not device state | PASS (design) | PASS (no such paths) |
| NH-03 | No new entry point, secret or data exposure; bounded counter only | N/A (no change) | N/A |
| NH-04 | Vendored module boundary unchanged; no public contract change; ADR-002 remains the dependency record | PASS (design) | PASS (no contract diff) |
| NH-05 | AC-01…05 map to named regressions; race and fuzz checks | PASS (design) | PASS (tests below) |
| NH-06 | No persistence, resources or lifecycle beyond the existing reader; no unbounded storage | PASS (design) | PASS (no new state) |
| BE-01 | Transport/client domain only; no handler or store change | N/A | N/A |
| BE-02 | No lifetime/automation path change | N/A | N/A |
| BE-03 | Reader ownership and shutdown unchanged; counter is atomic | PASS (design) | PASS (`-race`) |
| BE-04/05 | No storage/query/route/assistant change | N/A | N/A |

## Contracts, data, rollout

The module is consumed through the existing local `replace`; no HTTP/WS/MQTT/MCP, storage or
configuration change. The only observable behavior change is that an unknown frame no longer
ends the session. Rollback is a code revert; no data to restore. The pinned upstream revision
and license are unchanged.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-03 | `pkg/connection/conn_plaintext.go`, `conn_encryption.go` | a plaintext transcript test and a direct decrypted-frame unit test assert `errors.Is(err, types.ErrUnknownMessageType)` for an unknown ID; malformed frames keep their existing errors | pass (`TestPlaintextUnknownMessageTypeIsSkippable`, `TestDecodeEncryptedMessageUnknownTypeIsSkippable`) |
| FR-02, AC-01/02/04 | `pkg/client/client.go`, `client_test.go` | plaintext fake peer sends an unknown frame, then answers a Ping; assert the client stays connected and `SkippedMessages()==1`; existing malformed/oversize tests still pass | pass (`TestUnknownMessageTypeKeepsReaderAlive`) |
| FR-03, AC-02 | `client.go` accessor | GoDoc review; counter is atomic and bounded | pass (review; atomic.Uint64) |
| AC-05, SC-01 | nested module | `go test -race -count=1 ./...`, two bounded fuzz runs | pass (race suite; 5 s each fuzz) |
| Integration | `backend/` | `go test ./internal/deviceproviders/...`, scoped build/vet | pass |

Before-fix evidence (scratch copy with the pre-change transports): `TestUnknownMessageTypeKeepsReaderAlive`
fails with EOF, the plaintext transcript test fails, and the encrypted-decoder unit test fails
with the old generic protocol error. After the change all three pass.

No household-device traffic. Firmware interoperability remains spec 038 WP-06.

## Debt, risks, exceptions

- Ignoring an unknown frame can hide a state update the client cannot decode. The counter makes
  the event observable, but provider health reporting remains a follow-up (spec Q-02).
- The patch still carries upstream-maintenance debt (ADR-002, unapproved). No exception is
  requested.
- Follow-ups: transport-level injected dialer; retained independent Noise fixture; broader
  encrypted-frame validation. These are not claimed as done by this spec.

## Completion

Acceptance evidence belongs in `tasks.md`. This spec does not close spec 038; it records one
hardening increment. Update `NODEHERDER.md` and the 038 WP-01 progress when the increment
lands.
