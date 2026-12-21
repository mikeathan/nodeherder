# Spec: Restored device liveness authority and card header layout

ID: 139 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Two user-visible defects were reported after a redeploy:

1. **Device card header loses the device name when a status label is present.**
   In `frontend/src/components/entity/DeviceCard.vue` the header is one flex row:
   icon, title/description (`flex: 1`), status chip (`Not reporting`, `Starting`,
   `Offline`, `Disabled`, `Unknown`) and chevron. The non-shrinking chip consumes
   most of the row, leaving titles truncated to a few characters (for example
   “Attic sm...”) and the native title tooltip covering the header on hover.

2. **Live devices show “Not reporting” after a redeploy.** Persisted snapshots are
   loaded with `availability=unknown` and the preserved `last_seen` (spec 102);
   the frontend deliberately presents an unknown device with an old `last_seen`
   as `Not reporting` (spec 111). A device recovers when Zigbee2MQTT publishes
   availability or a state report is processed. However, at startup the store's
   MQTT topic authority (`DeviceIdMapper`) is only populated when the retained
   `bridge/devices` frame is handled; it is not seeded from persisted devices and
   bridge metadata is not persisted. Retained per-device availability/state
   frames that arrive before `bridge/devices` are dropped by the wildcard
   handler. Battery/change-only devices that publish no later state frame stay
   `unknown` indefinitely and are shown as not reporting even though the bridge
   considers them online.

Confirmed code facts:

- `last_seen` is preserved across restart (`repository/device_file.go`); only
  `availability` is forced to `unknown`.
- `DeviceLifetimeService.Seed` already marks a restored device online on its
  first state report; `LastSeenFrom` already falls back to receipt time when a
  payload has no `last_seen`.
- `DeviceLifetimeService.Update` restores `offline` to `online` but not `unknown`
  to `online` when a lifetime already exists.
- `store.HasDeviceFriendlyName` resolves through `repository.DeviceIdMapper`;
  `NewAppStore` never calls `Configure()`, and `FileDeviceRepo` does not persist
  bridge metadata (`MemoryDeviceRepo.StoreBridge` only updates memory).

In scope:

- Card header layout so the device name keeps the full available width and the
  status chip never overlaps or crowds it; preserve accessible names, tones,
  truncation, tooltips and responsive no-overflow behavior.
- Seed the MQTT topic authority from persisted devices when the store is
  constructed, while preserving rename/removal/provider filtering rules.
- Any accepted MQTT state report promotes an existing `unknown` or `offline`
  lifetime to `online` (offline->online behavior and availability snapshot
  already exist; extend to unknown), keeping `last_seen` refresh semantics.
- Deterministic regression tests for the startup authority, lifetime promotion
  and card header geometry.

Out of scope:

- Changing the `last_seen` payload parsing contract (payload stamps stay verbatim,
  missing stamps use receipt time).
- New API/WS/MQTT fields, persistence schema changes or enabling Zigbee2MQTT
  availability automatically.
- Device groups/room filtering for the Devices lens; that needs separate design
  and is not implemented by this spec.
- Provider (ESPHome/integration) availability semantics.

## Scenarios and acceptance

### US-01 — Card names stay readable when a status label is shown (P1)

Independent verification: Playwright device-lens browser test at desktop and
mobile widths, plus existing contrast/accessibility assertions.

- AC-01: Given a device card with `Not reporting`, `Starting`, `Offline`,
  `Disabled` or `Unknown`, when the card renders in the Devices lens, then the
  status chip is laid out without overlapping the title and the title retains
  enough width to show a normal room/device name; only genuinely long names
  truncate with an ellipsis.
- AC-02: Given the status chip is present, when the header link is inspected,
  then its accessible name still contains the title and the status label once,
  and visible text/icon/contrast treatment is unchanged.
- AC-03: Given a narrow viewport (360/390 px) and a long device name, when the
  card renders, then the card and header do not overflow horizontally, the title
  remains visible and the status chip remains visible.

### US-02 — Live persisted devices are known before bridge/devices and recover on MQTT (P1)

Independent verification: store and lifetime unit tests, MQTT authority tests
where available, and full backend regression suite.

- AC-04: Given a device snapshot persisted in the device repository and a fresh
  `AppStore` with no bridge refresh yet, when `HasDeviceFriendlyName` is queried
  for its stored friendly name, then it is accepted; unknown names, removed
  devices and provider-only names remain rejected.
- AC-05: Given a stored MQTT device whose availability is `unknown` and has an
  existing lifetime, when a normal state report is accepted, then availability
  becomes `online`, an availability-bearing update is emitted/persisted, and
  automation/metrics behavior of normal reports is unchanged.
- AC-06: Given a state report without `last_seen`, when it is accepted, then
  `last_seen` advances to receipt time (existing `LastSeenFrom` contract); given
  a report with `last_seen`, the payload timestamp remains verbatim.
- AC-07: Given an unknown/removed/provider topic, when an MQTT frame arrives,
  then it is still dropped (no device creation or state change).

### US-03 — Existing availability semantics stay safe (P1)

Independent verification: existing lifetime/MQTT/controller tests.

- AC-08: Bridge `online`/`offline` behavior, repeated availability heartbeats,
  disabled/provider handling, ordering and no-automation/no-metrics guarantees
  remain unchanged.
- AC-09: No HTTP/WS/MQTT payload or persistence format changes are introduced.

## Requirements and success

- FR-01: The DeviceCard header MUST place the status chip so it does not reduce
  the title below normal device-name width or overlap it; preserve accessible
  name and responsive layout. Acceptance: AC-01..03.
- FR-02: `AppStore` construction MUST seed MQTT topic authority from persisted
  device state without waiting for `bridge/devices`, keeping bridge metadata
  authoritative when present and rejecting providers/removed/unknown names.
  Acceptance: AC-04, AC-07.
- FR-03: An accepted normal state report MUST transition a non-online lifecycle
  availability (`unknown` or `offline`) to `online` and refresh liveness without
  changing expose update, automation or metrics semantics. Acceptance: AC-05,
  AC-06, AC-08.
- NFR-01: Rebuild/authority lookup remains bounded to the in-memory mapper; no
  new per-message database scan, subscription, timer or dependency.
- NFR-02: Existing backend and frontend suites plus affected browser specs pass;
  no layout regression at 360/390/1280 px.
- SC-01: Regression tests reproduce the missing authority and unknown-lifetime
  promotion before the fix and pass after it; the Devices lens browser test
  asserts readable header geometry.

## Entities and external interfaces

No wire/storage contract changes. `Device.Availability` remains
`online|offline|unknown`; `last_seen` keeps existing RFC3339 payload/timestamp
meaning. Device card markup keeps the status chip inside `.nh-dcard-head` so
existing accessible names and selectors remain valid.

## Questions and assumptions

- Q1 — Root cause confirmation for the reported not-reporting devices: resolved
  from code inspection (persisted availability forced unknown; authority empty
  until retained `bridge/devices`; retained device frames before it dropped;
  unknown lifetime not promoted on `Update`). A retained availability/state
  frame arriving before `bridge/devices` is the redeploy-specific trigger;
  silent battery devices have no later state frame to recover themselves.
- Q2 — Group/room filtering for Devices is intentionally deferred to a separate
  design/spec; no group schema or UI is added here.
- Q3 — Assumption: accepted state reports are liveness evidence even without a
  payload `last_seen`; existing fallback already implements receipt time.
