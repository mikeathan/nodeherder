# Plan: Lightweight unchanged-report last-seen refresh

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-24
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Observed current behavior:

- `Update` collects expose changes, restores availability, assigns `last_seen`, then calls
  automation/metrics callbacks, the observation publisher and the spatial publisher
  (`backend/internal/services/device_lifetime.go:165-193`).
- Unchanged read-only values produce neither delta nor live data, but the two publishers
  are still invoked.
- `LastSeenFrom` already supplies receipt time when `last_seen` is missing or non-string
  (`backend/models/devices/device.go:564-580`).

Design:

1. Add a regression test for an online device with unchanged read-only spatial exposes and
   no `last_seen`. Configure a spatial mapping but do not seed, so any accidental spatial
   publication invokes the test callback. Assert receipt-time `last_seen` and no callbacks.
2. In `Update`, compute `last_seen` once with the existing `devices.LastSeenFrom`
   helper and store it in memory. After `collectUpdate`, return early only when
   `live.HasData()` is false and the device is already online. `delta` does not need
   its own guard because every changed expose already enters `live.Data`; a writable
   same-value echo also enters `live.Data`, while non-online devices keep the normal
   availability-restoration path.
3. Keep the existing normal path for availability restoration, changed/event values and
   writable echoes. Add GoDoc describing the early-return contract.
4. Re-run focused and full backend checks; review the final diff against BE-02/BE-03.

Alternatives rejected:

- Broadcasting or persisting liveness-only updates: explicitly rejected for this iteration
  because it adds processing and disk writes for frequent reports.
- Changing `NewUpdatePackage` or timestamp parsing: unrelated scope; deferred.
- Returning before `collectUpdate`: would miss changed/event values and writable echoes.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 148 records the narrow outcome, exclusions and acceptance before code | PASS | PASS (spec/plan/tasks present) |
| NH-02 | Early return requires no delta/live data; events, command echoes and availability restoration retain existing paths | PASS (design) | PASS (services suite and focused regressions) |
| NH-03 | No new entry point or external input accepted; existing payload handling unchanged | PASS (design) | PASS (diff review) |
| NH-04 | Change stays in the established lifetime service; no contract/schema/dependency change | PASS (design) | PASS (diff review) |
| NH-05 | Focused regression plus existing services/full backend checks planned | PASS (plan) | PASS (explicit backend suite, build, vet, race; `./...` permission limitation recorded) |
| NH-06 | No new background work; unchanged path performs less processing and no writes | PASS (design) | PASS (diff review) |
| BE-01 | Domain decision remains in `DeviceLifetimeService`; tests use callbacks/fakes | PASS (design) | PASS (focused tests) |
| BE-02 | Tests cover unchanged state, availability restoration, events and writable echoes | PASS (plan) | PASS (full services suite) |
| BE-03 | No goroutine/timer/shared-state changes; affected package race check planned | PASS (design) | PASS (`go test -race -count=1 ./internal/services`) |
| BE-04 | No storage/query/retention change | N/A | N/A |
| BE-05 | No API/assistant boundary change | N/A | N/A |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP or persistence changes. Unchanged-report `last_seen` remains
in-memory only, matching the requested lean behavior. Rollback is a source revert; no
migration or recovery step is required.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01 / NFR-01 | `backend/internal/services/device_lifetime.go`, `backend/internal/services/device_lifetime_test.go` | New unchanged-online regression asserts receipt-time stamp and zero callbacks | PASS — failed before the change on spatial publication; passes with the simplified `!live.HasData() && IsAvailable()` early return |
| FR-02 / AC-02 | `backend/internal/services/device_lifetime_test.go` | Existing unknown/offline restoration tests plus focused unchanged-value restoration case | PASS — unknown and offline unchanged reports emit one availability-only restoration |
| FR-02 / AC-03 | `backend/internal/services/device_lifetime_test.go` | Existing identical-event and writable-echo tests | PASS — full `internal/services` suite passes |
| AC-04 | `backend/internal/services/device_lifetime_test.go` | Existing disabled/cancelled lifetime tests | PASS — full `internal/services` suite passes |
| SC-01 | `backend/` | `go test -count=1 ./internal/services ./models/devices`; explicit backend package suite; `go build`/`go vet` on the same packages; `go test -race -count=1 ./internal/services` | PASS — focused packages, explicit full backend suite, build, vet and race all pass; `./...` forms fail before package discovery on `data/device-providers` permissions |

## Debt, risks, exceptions

- Unchanged-report timestamps remain memory-only and can be older after restart; this is
  the explicit accepted tradeoff for this iteration.
- Invalid/empty timestamp handling and offline timestamp preservation remain known
  follow-ups; this change does not widen or mask them.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-24; maintainer review remains pending.

Checks run from `backend/`:

- `go test -count=1 ./internal/services ./models/devices` — PASS.
- `go test -count=20 -run '^TestDeviceLifetimeService_Unchanged(OnlineReportOnlyRefreshesLastSeen|ReportStillRestoresAvailability)$' ./internal/services` — PASS.
- `go test -race -count=1 ./internal/services` — PASS.
- `go test -count=1 . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS.
- `go build . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS.
- `go vet . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS.
- `gofmt -d internal/services/device_lifetime.go internal/services/device_lifetime_test.go` and `git diff --check` — PASS (no output).

The literal `go test ./...`, `go build ./...` and `go vet ./...` forms fail during
package discovery with `open data/device-providers: permission denied`. The explicit
package list above covers the backend source/test tree without that unrelated data-directory
traversal. No frontend checks were required; no real devices were used.
