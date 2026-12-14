# Plan: ESPHome transport hardening and ignored-frame diagnostics

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed paths:

- Vendored client: `backend/third_party/esphome_api/pkg/client/client.go`,
  `pkg/connection/{conn_encryption.go,conn_encryption_test.go,conn_plaintext.go,conn_plaintext_test.go}`,
  `pkg/types/types.go`, nested `go.mod`.
- Provider health/session: `backend/internal/deviceproviders/esphome/{session.go,supervisor.go}`,
  `backend/internal/deviceproviders/{manager.go,enrollments.go}`.
- Frontend: `frontend/src/contracts/esphome.ts`,
  `frontend/src/components/device/esphome/ESPHomeManageDialog.vue`, companion tests.
- Contract docs: `specs/038-iot-control-center/contracts/device-provider.md`,
  `docs/api/openapi.yaml`, `backend/third_party/esphome_api/NODEHERDER.md`.

Design:

1. Client: extract `dialContext` taking a small exported `Dialer` interface; `DialContext`
   delegates with `&net.Dialer{}`; add `DialContextWithDialer` validating nil dialer,
   preserving timeout/cancellation/ownership cleanup. Add fake-dialer tests covering
   address/context, successful setup and close on setup failure.
2. Encryption: add `ErrInvalidEncryptedFrame`; reject empty/short auth-tag frames before
   decryption, wrap header/length/decryption failures, keep exact unknown-type sentinel after
   length/tag validation. Add an independent Noise NNpsk0 responder in the test file using
   `crypto/ecdh`, `crypto/hmac`, `crypto/sha256`, and `golang.org/x/crypto/chacha20poly1305`,
   implementing HKDF/MixKey/MixHash/MixKeyAndHash/EncryptAndHash/DecryptAndHash/Split per the
   Noise spec; exchange encrypted Ping request/response. Add malformed frame table tests;
   retain existing fuzz tests.
3. Diagnostics: session stores an optional `SkippedMessages() uint64` source from the real
   client and exposes safe GoDoc'd `SkippedMessages()`; supervisor tracks completed-session
   totals plus current-session count under its mutex; `deviceproviders.Health` and
   `Enrollment` gain additive `SkippedMessages`/`skippedMessages`; manager list copies it.
   Supervisor/manager/API tests cover accumulation and redaction; frontend contract parses
   non-negative finite count and dialog displays it only when > 0; contract/openapi/websocket
   docs updated.
4. Nested module `go.mod`: move existing pinned `golang.org/x/crypto v0.24.0` from indirect
   to direct requirement for test use; run `go mod tidy` check/verify no version change.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 119/plan/tasks and resolved Q-01..03 before edits | PASS | PASS |
| NH-02 | No command/state/automation/reconnect semantics change; diagnostics observational | PASS | PASS (provider tests unaffected) |
| NH-03 | No new network entry point; bounded errors omit payloads/keys; enrollment remains redacted | PASS | PASS (manager test keeps credential out) |
| NH-04 | Vendored module API additive; provider health additive field documented in spec 038 contract/OpenAPI | PASS | PASS (contract/OpenAPI/NODEHERDER updated) |
| NH-05 | Fake-peer/dialer/independent Noise/malformed/fuzz/race tests; provider/frontend contract tests | PASS | PASS (commands below) |
| NH-06 | Setup failure closes sockets; frame validation bounded; counters atomic; no unbounded buffers | PASS | PASS (dialer cleanup + malformed tests) |
| BE-01 | Transport/client and provider/session boundaries preserved; fake transports in tests | PASS | PASS |
| BE-03 | Dialer timeout/cancel cleanup, reader lifecycle, supervisor mutex/atomic counter; nested/backend `-race` | PASS | PASS (nested/backend race suites) |
| BE-04 | No storage/schema change; enrollment JSON additive field only | PASS | PASS |
| BE-05 | Contract docs/API schema updated; diagnostics never expose secrets/raw payloads | PASS | PASS |
| FE-02 | Frontend contract guard/type/test mirrors additive field; existing fixtures remain valid | PASS | PASS (Jest contract test + Playwright UI) |
| FE-03/04 | UI shows diagnostic only when present/non-zero; no changed control semantics | PASS | PASS (browser test only-when-present) |
| FE-05 | No secrets/household data in diagnostics or bundles | PASS | PASS |

## Contracts, data, rollout

- Additive client function/type and connection sentinel; existing callers unchanged.
- Additive enrollment `skippedMessages` omitted when 0; older clients ignore it; existing
  enrollment schema/encryption/backup unchanged.
- Version: PR already carries its single MINOR bump (`3.8.0`, spec 114).
- Rollback: revert code; no persisted migration; encrypted stores remain readable.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01,02 | `pkg/client/client.go`, `client_test.go` | `TestDialContextWithDialerUsesInjectedTransport`, `TestDialContextWithDialerClosesSocketOnSetupFailure` | PASS |
| FR-02/AC-03,04 | `pkg/connection/conn_encryption*.go`, `pkg/types/types.go` | `TestHandshakeWithIndependentNoiseResponder`, `TestEncryptedReadRejectsMalformedFrames`, existing unknown-type/fuzz tests | PASS |
| FR-03/AC-05..07 | esphome session/supervisor, deviceproviders health/manager, frontend contract/dialog, spec 038 contract/OpenAPI | `TestSessionDiscoversAndForwardsState` skipped assertion, `TestSupervisorHealthReportsSkippedUnknownFrames`, `TestManagerListIncludesSkippedUnknownFrames`, Jest contract test, Playwright device diagnostics test | PASS |
| NFR-01..02, SC-01 | all above | nested-module race/fuzz/vet, backend tests/race/vet/build, frontend Jest 186/1289/lint/build/type-check | PASS |

Commands actually run:

- Nested module (`backend/third_party/esphome_api/`): `go test -race -count=1 ./...`, `go vet ./...`, `FuzzPlaintextRead` 3 s (~80k execs), `FuzzDecodeEncryptedMessage` 3 s (~80k execs) — PASS. `go mod tidy` only promoted existing `golang.org/x/crypto v0.24.0` to direct.
- Backend (`backend/`): `go test -race ./internal/deviceproviders/... -count=1`; `go test -race ./internal/deviceproviders/... ./internal/controllers/... ./internal/api/... -count=1` (controller test rerun passed after a parallel-load flake); `go vet` and targeted `go build` — PASS.
- Frontend (`frontend/`, Node 24 Docker): Jest 186 suites / 1289 tests PASS; `npm run lint` 0 errors (116 pre-existing warnings); `npm run type-check:e2e`; `npm run build`; `npm run build:e2e`; Playwright desktop ESPHome ignored-frame diagnostic test PASS.
- Not run: physical ESPHome firmware interoperability (spec 038 WP-06 manual evidence), full desktop/mobile Playwright matrix (spec 120), Docker image build.

## Debt, risks, exceptions

- Physical ESPHome firmware interoperability remains spec 038 WP-06 manual evidence, not
  claimed by this spec; the independent in-suite responder is not a real device.
- Upstream maintenance/ADR-002 approval remains pending.
