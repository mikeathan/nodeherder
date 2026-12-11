# Tasks: ESPHome client hardening

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: first increment implemented

## Implementation

- [x] T001 — Write the spec, plan and task set; record the unknown-message policy (Q-01).
- [x] T002 — Add `types.ErrUnknownMessageType`; wrap it from both transports after existing
  bounds/authentication checks; IDs: FR-01, AC-03. Evidence: `pkg/types/types.go`,
  `pkg/connection/conn_plaintext.go`, `conn_encryption.go`.
- [x] T003 — Make only that sentinel skippable in `client.getMessage`; add the atomic counter
  and `SkippedMessages()` accessor; IDs: FR-02/03, AC-01/02/04. Evidence: `pkg/client/client.go`.
- [x] T004 — Add a plaintext transcript test, an encrypted-decoder unit test and a fake-peer
  client test proving a later request still succeeds; IDs: AC-01…04. Evidence:
  `TestPlaintextUnknownMessageTypeIsSkippable`,
  `TestDecodeEncryptedMessageUnknownTypeIsSkippable`,
  `TestUnknownMessageTypeKeepsReaderAlive`.
- [x] T005 — Run nested-module `go test -race`, both bounded fuzz runs, and the backend
  provider tests; IDs: AC-05, SC-01.
- [x] T006 — Update `NODEHERDER.md`, spec 038 WP-01 progress and the spec index; IDs: NFR-01.
- [x] T007 — Record the remaining follow-ups (transport dialer, independent Noise fixture,
  broader encrypted-frame validation) without claiming them done; IDs: Q-03.

## Verification

- [x] T008 — Final diff review against the Go rules and ADR-002; record pass/fail/unrun.

### Results

- Nested module: `go test -race -count=1 ./...` — PASS.
- Fuzz: `FuzzPlaintextRead` 5 s (~152k execs) and `FuzzDecodeEncryptedMessage` 5 s
  (~158k execs) — PASS.
- Backend: `go test ./internal/deviceproviders/...` — PASS; scoped `go build` and `go vet` —
  PASS.
- Not run: full backend `go test ./...` (local `backend/data/device-providers` ownership),
  Docker image build, and physical firmware interoperability (spec 038 WP-06).
- Follow-up review: the counter is atomic and GoDoc'd; no new dependency or contract change;
  malformed/oversized/truncated frames still fail closed.
