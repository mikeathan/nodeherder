# Spec: Hub settings and performance hygiene

ID: 092 | Status: Implemented (local checks; review follow-ups recorded) | Owner: engineering | Updated: 2026-12-06
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Households cannot set the hub's IANA timezone or the Zigbee2MQTT base topic from the UI.
`HUB_TIMEZONE` exists only as an environment variable (`backend/internal/automations/scheduler.go`)
and the MQTT base topic is the constant `zigbee2mqtt/` (`backend/internal/mqtt/mqtt.go:42`), so a
non-default Zigbee2MQTT install cannot connect and schedule clock times can disagree with the
container `TZ` default introduced by spec 083. The hub also subscribes to every device topic
individually, re-wraps router middleware per request, and the remote log hook marshals and
unmarshals every line before broadcasting it.

This spec delivers two improvement-plan groups in one branch:

- **Bundle A (FEAT-02, FEUI-07, PERF-05):** editable hub timezone and MQTT base topic, env-based
  MQTT TLS configuration, timezone-aware browser formatting, and one wildcard MQTT subscription.
- **Bundle B (PERF-07, PERF-08, PERF-09):** router/protected middleware composed once, the remote
  log hook delivering the structured message without a JSON round-trip, cached device getters, and
  a recorded bundle review.

Out of scope: live reconnect when the base topic changes (a hub restart applies it), MQTT TLS
secrets in settings or the browser (they stay in environment variables), Sun triggers (FEAT-06),
last-known device state (FEAT-04), full i18n, Pinia/Vitest migration (FEUI-09), and changing the
remote log stream's default level (spec 075 kept every level by default). Also deferred after
review: moving Today/Yesterday, daily buckets and custom-range parsing to the hub zone, the panel
and spatial clocks, chart date ticks, and the remaining browser-local status timestamps (see
`plan.md` follow-up).

## Scenarios and acceptance

### US-01 — Set the hub timezone and MQTT base topic (priority P1)

Independent verification: `internal/controllers`/`models/settings` tests, Settings Jest tests and the
desktop Settings browser spec.

- AC-01: Given a signed-in admin, when they choose an IANA timezone and save, then the hub persists
  `hub.timezone`, returns the updated app config, and new/rebased automation schedules use that zone.
- AC-02: Given an invalid timezone, when it is submitted, then the save fails with a bounded error,
  the previous setting stays active, and no schedule changes.
- AC-03: Given a valid MQTT base topic (for example `home/zigbee`), when it is saved, then the hub
  persists `mqtt.baseTopic` and the UI states that a hub restart applies it.
- AC-04: Given a base topic containing `#`, `+`, a leading/trailing slash, an empty segment, or
  whitespace, when it is submitted, then the save fails with a bounded error and the previous value
  stays active.
- AC-05: Given the hub restarts with `hub.timezone`/`mqtt.baseTopic` saved, then schedule parsing uses
  the saved zone and MQTT uses the saved base topic without requiring the environment variables.
- AC-06: Given an existing settings record with no timezone or MQTT section, when the hub starts,
  then defaults are filled from `HUB_TIMEZONE`, then `TZ`, then `Europe/London`, and the base topic
  from `MQTT_BASE_TOPIC` or `zigbee2mqtt`; the record is not rewritten until the next save.

### US-02 — Configure MQTT TLS from the environment (priority P1)

Independent verification: `internal/mqtt` unit tests and a hub start with missing files.

- AC-07: Given `MQTT_TLS_CA_FILE`, `MQTT_TLS_CERT_FILE`/`MQTT_TLS_KEY_FILE` and
  `MQTT_TLS_SERVER_NAME`, when the hub starts, then the paho client receives a TLS config with the
  custom root CA, client certificate and server name.
- AC-08: Given only one of the cert/key pair is set, or a configured file cannot be read/parsed,
  then startup fails with a bounded error naming the MQTT TLS setting; it never silently falls back
  to system roots or cleartext.
- AC-09: Given no MQTT TLS variables, then the client keeps its current behaviour and no TLS config
  is forced.

### US-03 — Receive device reports through one wildcard subscription (priority P1)

Independent verification: `internal/mqtt` tests and the existing controller/MQTT regression suites.

- AC-10: Given a connected hub, when it starts or reconnects, then it subscribes once to
  `<baseTopic>/#` at QoS 1 instead of one subscription per bridge/device topic.
- AC-11: Given a message for a known device or a known `bridge/*` topic, when it arrives, then it
  reaches the existing handler with the base prefix removed exactly as before.
- AC-12: Given `.../set`, `.../get`, an unknown bridge topic, or a non-bridge topic that is not a
  known device, when it arrives, then it is ignored without creating a device or logging a routing
  error; bridge/state is still recorded and not forwarded.
- AC-13: Given a device is added or removed, then the known-topic set follows `AddTopic`/`RemoveTopic`
  without a per-topic broker subscribe/unsubscribe, and reconnect does not lose the wildcard.

### US-04 — Compose middleware and log delivery once (priority P2)

Independent verification: `internal/api` and `utils` tests.

- AC-14: Given a registered route, when requests are served, then global and protected middleware are
  wrapped once rather than rebuilt per request; CORS still runs for unmatched routes and preflights.
- AC-15: Given the remote logger is enabled, when a line is logged, then the emitter receives the
  `logging.LogMessage` struct directly and no marshal/unmarshal round-trip occurs; `LOG_STREAM_LEVEL`
  filtering and the hook-free local loggers are unchanged.

### US-05 — Show hub times and keep device reads cheap (priority P2)

Independent verification: Jest `display-time`/history-format/date-utils tests, store tests and the
DeviceMetrics/History browser specs.

- AC-16: Given `hub.timezone` is set, when history moments, clock labels, axis labels, console
  timestamps or the home presence card time render, then they use the hub zone and the viewer's
  locale; the zone label next to history shows the hub zone. (Calendar-range boundaries, panel and
  spatial clocks and chart date ticks are the deferred follow-up listed above.)
- AC-17: Given `hub.timezone` is empty or absent (legacy payload), then formatting falls back to the
  browser zone and existing output is unchanged.
- AC-18: Given device state changes, when components read `hub/devices` or `hub/deviceMap`, then they
  receive a Vuex-cached value instead of a newly allocated array/lookup closure, and updates remain
  observable.
- AC-19: Given the production bundle is built, then the largest route chunks are recorded and no
  unused font weight import is removed without evidence; the audit result is reported.

## Requirements and success

- FR-01: Persist `hub.timezone` and `mqtt.baseTopic`; expose them in the app config. Acceptance:
  AC-01…AC-06.
- FR-02: Validate timezone (IANA) and base topic on save; keep the previous value on failure.
  Acceptance: AC-02, AC-04.
- FR-03: Build the MQTT TLS config from environment files and fail closed on invalid input.
  Acceptance: AC-07…AC-09.
- FR-04: Subscribe once to `<baseTopic>/#` and filter inbound topics by known bridge/device names.
  Acceptance: AC-10…AC-13.
- FR-05: Compose router middleware once and pass the log message struct to the emitter.
  Acceptance: AC-14, AC-15.
- FR-06: Centralise display-zone formatting and use the hub zone in history/presence/console
  surfaces. Acceptance: AC-16, AC-17.
- FR-07: Provide cached `devices`/`deviceMap` getters and use them in hot paths. Acceptance: AC-18.
- NFR-01: A timezone change re-parses automation schedules within the same save (no restart);
  a base-topic change intentionally requires a restart and is labelled in the UI.
- NFR-02: No household data, broker credentials or TLS key material enters settings JSON, logs or the
  browser bundle.
- NFR-03: Unknown wildcard traffic is dropped before it can create a device or reach the ordered
  ingress lane, bounding work per broker message.
- SC-01: With a 50-device synthetic broker, the hub opens exactly one MQTT subscription after
  connect and after reconnect. Verified by the fake-paho test.
- SC-02: Existing Go test suites, frontend Jest/lint/build/type-check and the affected Playwright
  specs pass.

## Entities and external interfaces

- `AppConfig` gains `hub.timezone` (string, IANA name) and top-level `mqtt.baseTopic` (string).
  Existing saved records without them resolve defaults as in AC-06; the next save writes them.
- New WS request `saveHubSettings` with `{timezone, baseTopic}`; it broadcasts the existing
  `appConfig` event to every tab and reports `operationFailed` on validation/storage failure.
- `GET /api/hubstate` and `loadAppConfig` carry the new fields through the existing app-config
  payload. Consumers: the Settings UI, the display-time helpers and the backend scheduler/MQTT
  composition root.
- MQTT broker contract: one subscription `<baseTopic>/#`; published topics are unchanged.
- Environment variables: `HUB_TIMEZONE`, `TZ`, `MQTT_BASE_TOPIC`, `MQTT_TLS_CA_FILE`,
  `MQTT_TLS_CERT_FILE`, `MQTT_TLS_KEY_FILE`, `MQTT_TLS_SERVER_NAME`. No secret is exposed to the UI.

## Questions and assumptions

- Assumption: the base-topic change may require a hub restart rather than a live reconnect. Rationale:
  the plan only requires a reconnect, and restart is the established deployment action; the UI says
  so. Consequence: users restart the hub after changing it. Owner: engineering; validated by AC-03.
- Assumption: the remote stream keeps all levels by default because spec 075 explicitly preserved
  that behaviour. Consequence: PERF-08 only removes the JSON round-trip. Owner: engineering.
- Assumption: existing `AddTopic`/`RemoveTopic` call sites stay as bookkeeping so that inline flow
  changes are bounded; the broker no longer receives per-topic subscriptions. Consequence: one
  in-memory known-topic set remains. Owner: engineering; recorded as debt in the plan.
- Assumption: all imported font weights are referenced, so PERF-09 records the bundle review without
  removing a weight. Owner: engineering; AC-19 requires evidence.
