# Plan: Restored device liveness authority and card header layout

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-20
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- `frontend/src/components/entity/DeviceCard.vue`: `.nh-dcard-head` is a flex row
  with icon, `.nh-dcard-t` (`flex: 1; min-width: 0`), status chip and chevron.
  The chip's `white-space: nowrap` keeps its full width, shrinking the title.
- `backend/repository/mapper.go`: `DeviceIdMapper.Configure()` builds the
  friendly-name map from bridge metadata plus provider devices. It is only
  invoked from `AppStore.StoreBridgeInfoList` (after `bridge/devices`).
- `backend/store/store.go`: `NewAppStore` creates the mapper but never calls
  `Configure()`. `HasDeviceFriendlyName` only reads the mapper/current bridge
  and device record; no repository scan per message.
- `backend/internal/services/device_lifetime.go`: `Seed` sets `online` on the
  first report; `Update` calls `restoreAvailability` which only handles
  `offline -> online`. `LastSeenFrom` already falls back to receipt time when
  the payload omits `last_seen`.

Design:

1. **Card header layout** (`frontend/src/components/entity/DeviceCard.vue`):
   move the status chip into the `.nh-dcard-t` block and lay that block out as
   a two-column grid: the title spans the full row, and the description and
   compact status chip share the second row (description truncates, chip keeps
   its width). For online cards (no chip) the same markup renders title and
   description as before. Keep the chip inside `.nh-dcard-head` so the link's
   accessible name, selectors and tones do not change. Keep the title attribute
   for truncated names.
2. **Startup authority** (`backend/repository/mapper.go`,
   `backend/store/store.go`):
   - `DeviceIdMapper.Configure()` rebuilds the map atomically: bridge metadata
     entries win for their device IDs, stored non-provider devices fill in the
     remaining Zigbee identities (needed before the first bridge refresh after
     restart), and provider devices are added only when no Zigbee/bridge
     mapping claims the name. This preserves rename/removal cleanup semantics:
     a stale stored name for a device already in the bridge list is not added.
   - Guard a nil repository for tests that construct a store without devices.
   - Call `Configure()` from `NewAppStore` after constructing the mapper so
     persisted devices are accepted immediately, including retained MQTT frames
     delivered before `bridge/devices`.
3. **Lifetime promotion on accepted state reports**
   (`backend/internal/services/device_lifetime.go`): extend
   `restoreAvailability` to restore any non-online availability (`unknown` or
   `offline`) to `online` and reset the local timeout, emitting the existing
   availability field on the update package. No changes to expose collection,
   automations, metrics, publisher filtering or availability payload parsing.
4. **Tests**:
   - `backend/store/store_test.go`: `NewAppStore` accepts a persisted device's
     friendly name before any bridge refresh; still rejects unknown/provider
     names. Re-run existing rename/removal tests to prove bridge authority stays.
   - `backend/internal/services/device_lifetime_test.go`: `Update` on an
     `unknown` lifecycle with a changed expose and no `last_seen` marks online,
     emits `Availability=online`, and refreshes `last_seen` to receipt time;
     state/automation behavior matches existing update tests.
   - `frontend/e2e/DevicesLens.spec.ts`: extend the long-name status test to
     assert title and chip geometry do not overlap and the title has room for a
     normal name; keep existing 360/390/1280 overflow and accessible-name checks.

Alternatives rejected:

- Scanning all devices in `HasDeviceFriendlyName` on every MQTT frame: avoids
  startup initialization but adds per-message work; rebuilding the existing
  in-memory mapper once at store construction is bounded and preserves the
  current O(1) lookup.
- Persisting bridge metadata or changing the storage schema: unnecessary for
  restored devices; stored device snapshots already contain friendly names and
  ids, and the next `bridge/devices` refresh remains authoritative.
- Moving the card status chip to the footer: would remove it from the header
  link's accessible name and change existing selector/label contracts.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 139 records reproduction, scope, exclusions and ACs before edits | PASS | PASS (implementation evidence below) |
| NH-02 | State/event semantics unchanged; availability remains liveness-only, state report updates keep automation/metrics ordering and dedupe | PASS (plan) | PASS (lifetime tests + full backend suite) |
| NH-03 | No new entry points or access; MQTT topic authority remains strict and provider/unknown topics stay rejected | PASS (plan) | PASS (store/MQTT tests) |
| NH-04 | Existing store/repository/lifetime boundaries; no schema, dependency or wire contract change; alternatives recorded here | PASS | PASS |
| NH-05 | Planned unit/browser regression tests and full component checks | PASS (plan) | PASS (records checks below) |
| NH-06 | No destructive change; mapper rebuild is in-memory; no new timers/goroutines; recovery unchanged | PASS | PASS |
| BE-01 | Domain mapper/lifetime logic remains testable without broker; store initializes authority through repository boundary | PASS | PASS |
| BE-02 | Availability promotion preserves expose dedupe, automation delta, metrics and publisher semantics; existing tests re-run | PASS (plan) | PASS |
| BE-03 | No new goroutine/timer; mapper lock rebuild is atomic; race test on affected packages | PASS (plan) | PASS (race run) |
| BE-04 | No storage/config/default changes | N/A | N/A |
| BE-05 | No API/assistant contract change | N/A | N/A |
| FE-01 | Presentation-only layout change in DeviceCard; no store changes | PASS | PASS |
| FE-02 | No API/WS shape change; accessible names preserved | PASS | PASS |
| FE-03 | Existing status/gating semantics unchanged | N/A | N/A |
| FE-04 | Chip keeps text/icon/tone, accessible name and focus behavior; responsive browser checks at 360/390/1280 | PASS (plan) | PASS |
| FE-05 | No secrets/household data added | N/A | N/A |

## Contracts, data, rollout

- Inbound MQTT topics and payload parsing unchanged. Per-device
  `<friendly>/availability` still routes only for known registered devices.
- Outbound WS `deviceUpdated` keeps existing fields; the unknown->online
  promotion emits the existing `availability` field and updated `last_seen` on
  the normal update path.
- Persistence unchanged: device snapshots still force restored availability to
  `unknown` and preserve `last_seen`; no migration or rollback work.
- Rollback: pure source revert; no data migration.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01..03 | `frontend/src/components/entity/DeviceCard.vue`, `frontend/e2e/DevicesLens.spec.ts` | Devices lens browser tests: restored/not-reporting, starting, offline, normal-name readability, long-name geometry and no overflow | PASS — new normal-name case and existing long-name geometry pass; desktop 13/13, mobile 8/8 |
| FR-02 / AC-04, AC-07 | `backend/repository/mapper.go`, `backend/store/store.go`, `backend/store/store_test.go` | Store tests for restored-device authority before bridge refresh, unknown/provider/non-MQTT rejection, existing rename/removal suite | PASS — failing regression test now passes; `store` and `repository` tests pass |
| FR-03 / AC-05, AC-06, AC-08 | `backend/internal/services/device_lifetime.go`, `backend/internal/services/device_lifetime_test.go` | Lifetime test for unknown->online on report without `last_seen`; existing availability/ordering suites | PASS — new regression and full `internal/services` suite pass |
| NFR-01 / NFR-02 / SC-01 / AC-09 | affected backend/frontend paths | Backend explicit package suite via `go test . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...`, `go vet`/`go build` same patterns, race on `repository store internal/services internal/mqtt internal/controllers`; frontend `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, DevicesLens desktop+mobile specs | PASS with noted pre-existing frontend unit failures and `./...` data-dir permission limitation |

## Debt, risks, exceptions

- Risk: retained device state without a payload `last_seen` is treated as seen
  at receipt time by existing code; this affects display freshness but not
  automation/metrics. Documented existing behavior, unchanged here.
- Risk: bridge metadata remains in memory; an active bridge device with no
  stored snapshot can still miss a retained frame that arrives before
  `bridge/devices`. Devices with stored snapshots (the reported case) are
  fixed; persisted bridge metadata would be a separate storage change.
- No exceptions or approval claimed; component constitutions remain proposals.

## Completion

Implemented and verified locally on 2026-12-20; maintainer review remains pending.

Checks run from `backend/`:

- `go test . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS.
- `go vet . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS (no output).
- `go build . ./configs/... ./internal/... ./mocks/... ./models/... ./repository/... ./store/... ./testing/... ./utils/...` — PASS (no output).
- `go test -race ./repository ./store ./internal/services ./internal/mqtt ./internal/controllers` — PASS.
- `go test ./...`, `go vet ./...`, `go build ./...` — BLOCKED by unreadable ignored runtime directory `data/device-providers` (existing workspace permission limitation); explicit package patterns above cover the module without it.
- Regression tests were confirmed failing before the fixes (`TestHasDeviceFriendlyNameAcceptsPersistedDeviceBeforeBridgeRefresh`, `TestUpdateRestoresUnknownAvailabilityAndMissingLastSeen`).

Checks run from `frontend/`:

- `npm run lint` — PASS (0 errors, 113 pre-existing warnings).
- `npm run build` — PASS.
- `npm run type-check:e2e` — PASS.
- `npm run test:e2e -- e2e/DevicesLens.spec.ts --project=desktop` (after `build:e2e`) — PASS 13/13.
- `npm run test:e2e -- e2e/DevicesLens.spec.ts --project=mobile` — PASS 8/8.
- `npm test -- --runInBand` — 195 suites passed, 6 pre-existing environment-sensitive failures unrelated to this diff: `domain/integrations/connection-board.test.ts`, `services/home/export.test.ts`, `integrations/weather/day-card.test.ts`, `domain/integrations/waste-calendar.test.ts`, `utils/unique.test.ts`, `composables/home/useHomeLayoutFiles.test.ts` (locale day punctuation / missing `File` / `crypto.randomUUID` Node test environment).

No runtime data, household fixtures or device configuration were modified. Device groups moved to spec 140 and were implemented in the same branch; the final independent reviewer pass approved the complete staged change with no confirmed findings (maintainer review remains pending).
