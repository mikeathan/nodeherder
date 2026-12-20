# Spec: Device attention alerts for low battery and offline recovery

ID: 134 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 | Components: both (backend + frontend)
Follows: [105](../105-outbound-notifications/spec.md),
[133](../133-device-availability-liveness/spec.md), [070](../070-ui-trust-and-surfaces/spec.md).

## Problem, scope, exclusions

### Problem

NodeHerder can send ntfy alerts for system-health problems and automation
notifications, and its Home “Needs a look” view already highlights offline and
low-battery devices. It cannot tell the household when a device goes offline or
a battery runs low while nobody has the UI open. Spec 105 deliberately deferred
battery-low alerts until a threshold policy and device signal existed; spec 133
now provides authoritative device availability, and the frontend already uses a
20% low-battery threshold (`domain/devices/index.ts`).

### Outcome

- An operator can opt in, in Settings → Notifications, to device offline alerts
  and low-battery alerts alongside the existing system-health alerts.
- A device that transitions offline or below 20% battery sends one clear ntfy
  alert naming the device and (for battery) its level; recovery sends one clear
  confirmation. Repeat reports do not spam.
- Alerting is transition-based and in-memory: hub restarts (including a short
  startup settle window that absorbs retained state/availability replay) and
  newly enabled options establish a silent baseline instead of replaying every
  currently offline or low-battery device.
- Device state, metrics, history, automations and commands are untouched by
  alert evaluation. Alert delivery never blocks device processing lanes.
- The settings experience uses the existing card/setting/field/toggle language,
  explains the policy in plain language, and works with keyboard and at mobile
  and desktop widths.

### Scope

- Additive opt-in notification settings for device offline and low-battery
  alert types, persisted with the existing `hub.notify` configuration.
- Backend detection of device availability and accepted battery-state
  transitions, a bounded asynchronous delivery path over the existing
  `internal/notify` dispatcher, and controller/lifetime wiring.
- Settings → Notifications UI refresh that presents the channel and alert-type
  choices using shared UI components and existing design tokens.
- Additive HTTP/OpenAPI contract update, documentation and tests.

### Exclusions

- Additional notification channels (Pushover, Telegram, Web Push), ntfy token
  auth, delivery retries, or a backend notification inbox/history.
- A user-configurable battery threshold in v1: the fixed threshold is 20%,
  matching the existing Home/Devices low-battery label. Changing that shared
  policy later is a follow-up.
- Automations, triggers, actions or device commands based on alert state.
- Changing device availability semantics, last-seen parsing, state reports,
  metrics/history recording, spatial samples, persistence or backup format.
- Alerting on disabled devices, unknown topics, removed devices, or replayed
  retained state as a startup “onset”.
- Offline grace delays or cross-device batching; a bridge-wide outage remains
  covered by the existing system-health alert.

### Current-code evidence

- `backend/internal/notify/{notify.go,health.go,ntfy.go}` — shared dispatcher,
  ntfy channel, dedupe, bounded status and transition-based health watcher.
- `backend/models/settings/config.go`, `cache.go` — `hub.notify` with
  `enabled`, `serverUrl`, `topic`, `healthAlerts`; legacy records backfill
  defaults and invalid records disable notifications.
- `backend/internal/api/system_notify.go`, `docs/api/openapi.yaml` — protected
  status/config/test routes with strict decoding.
- `backend/internal/services/device_lifetime.go`, `device_processor.go` —
  availability callbacks on broker online/offline, local timeout and provider
  offline; accepted state updates precede filtered publication.
- `backend/internal/controllers/hub-controller.go` — device events, availability
  handling, removal and settings-config listeners.
- `frontend/src/components/hub/settings/NotificationsSettings.vue` — existing
  channel form and delivery status; shared `UiCard`, `UiField`, `UiToggle`,
  `UiSettingRow`, `UiButton` controls exist.
- `frontend/src/domain/devices/index.ts` (`LOW_BATTERY = 20`),
  `domain/network.ts`, `domain/overview.ts`, `components/home/HomeAttention.vue`
  — existing low-battery and offline attention presentation.

## Scenarios and acceptance

### US-01 — Configure device alerts in Notifications settings (priority P1)

Independent verification: Jest service/config tests, Playwright
`Settings.spec.ts` desktop and mobile, backend API tests.

- AC-01: Given Settings → Notifications is open, then the section separates
  the notification channel from alert types and offers, with plain-language
  help, “System health problems”, “Device goes offline” and “Low battery”
  switches. The low-battery help states the 20% threshold and the device-offline
  help states that already-offline devices are not alerted after a hub restart.
- AC-02: Given a saved legacy notification config without the new fields, when
  it loads, then both device alert options are off, the channel still works and
  the UI renders without an error. Saving and reloading preserves the chosen
  values and returns them in the hub config.
- AC-03: Given the connection is offline or the hub snapshot is not ready, then
  the new switches and save/test controls are disabled with the existing
  explanatory status. Inline validation, dirty-state gating, saved feedback and
  test-send feedback remain truthful to the hub response.
- AC-04: Given the user changes only a new device alert switch, then the form
  marks dirty, saves all notification settings, updates from the hub projection,
  and another tab/reconnect converges without overwriting an active edit.

### US-02 — Offline and recovery alerts are truthful and non-repeating (priority P1)

Independent verification: notification watcher tests with fake clock/channel,
device-lifetime/controller tests, race tests.

- AC-05: Given an enabled channel with device-offline alerts on and a device
  previously observed online, when a valid availability transition marks it
  offline (broker, local timeout or provider session), then one ntfy message is
  queued naming the device. Repeated offline observations send nothing further.
- AC-06: Given that device later becomes online, when the transition is
  observed, then one recovery message is queued. A recovery is sent only when
  the episode's onset alert was actually queued; a device first observed
  offline (including after a hub restart or restored snapshot) that later comes
  online sends no recovery.
- AC-07: Given the hub starts with devices already online or offline, or
  retained state and availability frames replay in either order during the
  bounded startup settle window, then those observations establish a baseline
  and send no onset or recovery alert. After the settle window, real
  transitions alert normally.
- AC-08: Given a device is disabled, removed, or its alert option/channel is
  turned off, then its alert state is forgotten/reset; no alert is sent for
  those changes, and re-enabling starts a fresh baseline so currently-offline
  or low-battery devices do not alert retrospectively.
- AC-09: Given a provider device or an MQTT device without broker availability
  transitions through the existing availability callbacks, then it follows the
  same device-alert policy. Alert evaluation never writes device availability,
  exposes, metrics, history, spatial samples or automation inputs.

### US-03 — Low-battery alerts follow accepted state and the shared 20% policy (priority P1)

Independent verification: device helper tests, watcher transition tests,
device-lifetime accepted-state tests.

- AC-10: Given an enabled channel with low-battery alerts on and a device whose
  accepted battery reading was at or above 20%, when an accepted reading drops
  below 20%, then one alert names the device and reports the level. Repeated
  readings below 20% send no further alert; a reading of exactly 20% is not
  low.
- AC-11: Given that low-battery episode was alerted, when an accepted reading
  reaches 20% or more, then one recovery alert is queued and the episode resets.
  Missing, non-numeric, non-finite, negative or over-100 battery values are
  ignored without changing alert state. Both `battery` and `battpercentage`
  expose names are read consistently with the frontend.
- AC-12: Given a battery report is accepted but the live publication filter or
  debounce suppresses the UI update, when the reading crosses the threshold,
  then the device alert still evaluates from accepted state. Existing
  automation, metric, broadcast and history behavior is unchanged.
- AC-13: Given a device is first observed at startup already below 20%, then the
  baseline is low and no alert is sent; a later recovery to 20% or more sends
  no recovery because no onset was alerted. A subsequent drop below 20% alerts
  once.

### US-04 — Alerts are private, bounded and never block device processing (priority P1)

Independent verification: watcher/dispatcher tests (fake slow channel),
controller tests, race/shutdown tests, OpenAPI/contract tests.

- AC-14: Given a configured ntfy topic, then messages contain only a clear
  title/body with the sanitized, length-bounded device friendly name and, for
  battery alerts, the percentage. They contain no device IDs, IEEE addresses,
  raw payloads, other expose values, credentials or topic strings; the topic is
  never logged or returned in error categories.
- AC-15: Given the channel is disabled or has no topic, or the ntfy server is
  slow/failing, then no device-processing path blocks: observation returns
  without waiting for network I/O, pending delivery is bounded, and a single
  send failure remains visible through the existing dispatcher status/health
  and notification settings counters.
- AC-16: Given the hub shuts down while alerts are pending or an ntfy send is
  in flight, then the watcher immediately refuses new observations, clears
  state and pending alerts, cancels the in-flight send and is joined
  synchronously by hub shutdown without leaking goroutines or timers. Alert
  state is memory-only and is cleared on shutdown; no database, file, backup
  format or WS event is added.

### US-05 — The settings UI feels like the rest of NodeHerder (priority P1)

Independent verification: Playwright `Settings.spec.ts` desktop and mobile,
keyboard/focus checks, review against frontend constitution.

- AC-17: Given the Notifications section at desktop or 390px mobile width, then
  the channel and alert types are grouped in shared `UiCard` surfaces using
  `UiSettingRow` for switches and `UiField` for text inputs; no raw duplicated
  toggle rows or nested card borders are introduced, and there is no horizontal
  page scroll.
- AC-18: Given a keyboard or assistive-technology user, then every switch has a
  unique accessible name matching its visible label, controls are reachable in
  logical tab order with visible focus, help/error text is readable and status
  is never conveyed by colour alone. The section keeps exactly one level-2
  heading and one heading per card.

## Requirements and success

- FR-01: `hub.notify` MUST gain additive opt-in booleans
  `deviceOfflineAlerts` and `deviceBatteryAlerts`, defaulting to false for new
  and legacy records; omitted new request fields MUST preserve the saved value
  and responses MUST always include both. Acceptance: AC-01, AC-02, AC-03, AC-04.
- FR-02: The backend MUST evaluate per-device alert transitions from full
  device observations fed by device-added, accepted-state, update and
  availability events, treating the first valid observation per hazard and a
  bounded startup settle window as a silent baseline and forgetting state on
  disable/remove/option-off. Acceptance: AC-05, AC-06, AC-07, AC-08, AC-09.
- FR-03: Offline alerts MUST send once on known online→offline and one recovery
  on offline→online only when the onset alert was queued; no alert may be sent
  for duplicate, baseline, disabled or replayed states. Acceptance: AC-05..09.
- FR-04: Low-battery alerts MUST use accepted device battery state, the shared
  fixed 20% threshold (`<20` low, `>=20` recovered), `battery` then
  `battpercentage` fallback, and ignore invalid values; repeated low reports
  MUST NOT re-alert. Acceptance: AC-10..13.
- FR-05: Alert delivery MUST reuse the existing `internal/notify` dispatcher
  and ntfy channel from a bounded worker owned by the hub context; observation
  MUST be non-blocking, reset/forget/option-off MUST drop pending alerts and
  cancel an in-flight delivery for that scope, shutdown MUST join synchronously,
  and delivery failures/final status MUST use existing bounded dispatcher
  telemetry. Acceptance: AC-14, AC-15, AC-16.
- FR-06: Message text MUST be fixed, human-readable and bounded with sanitized
  device names and only operationally needed values; it MUST NOT expose IDs,
  addresses, raw payloads or unrelated household data. Acceptance: AC-14.
- FR-07: The HTTP config/test/status routes MUST remain authenticated and
  backward compatible; OpenAPI and documentation MUST describe the additive
  settings and alert policy. Acceptance: AC-02, AC-03, AC-15.
- FR-08: Settings → Notifications MUST present the channel and alert types using
  shared design-system cards/rows/fields/toggles, honest help copy and existing
  lock/save/test/feedback behavior; the frontend service MUST validate and
  normalize the additive config. Acceptance: AC-01..04, AC-17, AC-18.
- NFR-01: Observation MUST have constant bounded work and never wait on
  network/disk; at most one alert delivery attempt is in flight per hub, a slow
  ntfy call is bounded by the existing send timeout, and pending alerts are
  bounded. Alert memory is O(observed devices) with per-device state removed on
  disable/remove and cleared on shutdown.
- NFR-02: No new dependency, database/file, migration, WebSocket event or
  automation rule is introduced. Existing backup/restore round-trips the new
  booleans through `hub.notify`; legacy configs load safely and invalid saved
  records retain the existing disable-with-warning behavior.
- NFR-03: The changed settings UI MUST satisfy FE-04 at desktop and 390px
  mobile widths, including keyboard operation, visible focus, unique accessible
  names, readable contrast through existing tokens and no horizontal overflow.
- SC-01: Backend tests prove baseline silence, offline/recovery, battery
  threshold/recovery, disabled/removed/option-off reset, invalid battery
  handling, accepted-state evaluation under suppressed publication, non-blocking
  observation, bounded queue/worker shutdown and privacy-bounded message text.
- SC-02: Backend `go test`, `go build`, `go vet` and race runs on affected
  packages pass; frontend Jest/lint/build and Playwright Settings desktop+mobile
  pass with recorded results. No routine test contacts real devices or a real
  ntfy server (loopback fake server only).
- SC-03: A new or legacy notification channel with device alerts off produces
  zero new messages; enabling a device alert option while devices are already
  offline/low produces zero immediate messages until a real transition occurs.

## Entities and external interfaces

- Settings/config: additive optional `hub.notify.deviceOfflineAlerts` and
  `hub.notify.deviceBatteryAlerts` booleans, default false, cloned/persisted by
  existing `AppConfigCache`, included automatically in the existing `appConfig`
  settings snapshot/broadcast. No new route or event.
- HTTP: existing `POST /api/system/notify/config` accepts optional new booleans
  (omitted preserves current saved values) and returns both; `GET
  /api/system/notify/status` and `POST /api/system/notify/test` keep their
  shapes. Protected middleware and rate limits unchanged.
- Internal device signals: availability transitions already emitted through
  `DeviceRequestEvents.OnDeviceAvailabilityChanged` / device-update availability
  snapshots, plus a new optional accepted-state callback carrying the updated
  device snapshot after accepted state changes; saved device and availability
  semantics are unchanged.
- Outbound messages: ntfy title/body through `notify.Dispatcher.Message` with
  priorities in the existing 1–5 scale: offline onset high (4), recoveries and
  battery alerts default/high as specified in plan; fixed human copy, no new
  channel adapter.
- Frontend: `NotifyConfigType`, `notify.service.ts`, hub-state defaults and
  `NotificationsSettings.vue` consume the two additive fields; no new store
  module, composable or browser persistence is added.

## Questions and assumptions

- **Resolved decision — fixed threshold:** v1 uses `<20%` low and `>=20%`
  recovered, matching the existing frontend `LOW_BATTERY` constant and attention
  labels. A configurable threshold is a future follow-up if needed.
- **Resolved decision — opt-in defaults:** both device alert options default
  off so upgrading a working channel does not start sending new household
  messages without explicit consent.
- **Resolved decision — baseline-only startup:** alert episode state is
  in-memory and transition-based; hub restart/re-enable establishes a silent
  baseline rather than replaying outages or low batteries. A fixed 5-second
  startup settle window absorbs retained state/availability replay in either
  ordering; transitions during that window are baseline-only.
- **Assumption to validate in tests:** existing availability callbacks cover
  broker, local-timeout and provider transitions; the provider-offline fallback
  path must also feed the observer (verified in controller wiring task).
- **Assumption to validate in tests:** accepted battery state is available via
  the new accepted-state callback even when the live publication filter hides
  the numeric change; the device expose helper matches frontend key precedence.
- No unresolved safety, security or acceptance question blocks planning.
