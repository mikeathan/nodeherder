# Spec: Authoritative permit-join countdown and placement

ID: 158 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: engineering (agent draft for maintainer review) | Updated: 2026-12-29
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Permit join is currently a button in the global navigation footer with a
client-only countdown derived from when the tab first saw `permitJoin: true`.
Zigbee2MQTT already publishes authoritative `permit_join` and `permit_join_end`
in retained `bridge/info`, but NodeHerder ignores it. Consequences observed:

- Navigating to another page/panel or remounting can lose sight of the countdown
  and Stop control; after a reload the countdown restarts instead of using the
  real end time.
- A closed/expired Zigbee2MQTT window can remain "active" in the hub's local
  timer, causing a new start request to be rejected as already active; a stale
  local timer can also clear a newer window.
- The home/navigation footer is a poor permanent home for pairing control.

In scope:

- Consume `bridge/info` (`permit_join` bool + `permit_join_end` epoch seconds)
  as authoritative permit-join state: allow-list the topic, validate bounded
  payload, persist `permitJoin` + optional absolute `permitJoinEndsAt` (UTC
  RFC3339) in bridge settings only on change, emit `bridgeConfig` on change, and
  synchronize the backend active-window timer state (stopping stale timers; an
  external open window rejects duplicate starts).
- Request success callbacks persist the computed absolute end (`now + requested
  duration`) in addition to the existing timer fallback so older hubs/tests still
  work.
- Frontend `usePermitJoin` computes remaining time from `permitJoinEndsAt` when
  present (shared ticker), falling back to the prior local timer for payloads
  without it; expires at 0; never resets on navigation/remount/reload.
- Placement: remove Permit join from `NavSidebar`; add a **Permit join** card in
  **Settings → Devices → Zigbee network** with status, countdown, Start/Stop
  confirmations and connection-disabled explanation. Keep the global active
  permit-join banner with Stop, sticky under the header in the normal shell and
  visible in Panel mode's notices, so it cannot get lost while pairing.
- Tests/docs: backend cache/handler/timer/MQTT tests, composable tests, mock
  server timestamp support, Playwright placement/navigation/reload/panel tests.

Out of scope:

- Install codes, device-specific permit join (`device` field), Touchlink,
  extending the 254 s Z2M maximum, panel redesign, new public/MCP endpoints.
  Existing WS `bridgePermitJoin` request shape remains compatible.

## Scenarios and acceptance

- AC-01: Given `bridge/info` with `permit_join:true` and future
  `permit_join_end`, the hub persists `permitJoin=true` and the UTC RFC3339 end
  time, emits bridgeConfig once, and ignores repeated identical payloads.
  Given `permit_join:false`, an expired end, or an empty/malformed/oversized
  payload, state is cleared or unchanged safely with no raw payload logging.
- AC-02: Given a permit-join request succeeds, saved config includes a future
  absolute expiry for starts and clears it for stops; existing timeout/manual
  stop flows still clear the flag.
- AC-03: Given an external/authoritative close, backend active-window state is
  cleared so a subsequent start is accepted; an authoritative open window blocks
  duplicate starts without invoking a local callback.
- AC-04: Given `bridgeConfig` with `permitJoinEndsAt`, the countdown equals the
  absolute remaining seconds and survives remounts; at expiry active is false
  and remaining 0. Without `permitJoinEndsAt`, the legacy 120 s local fallback
  still works.
- AC-05: Settings → Devices → Zigbee network shows a Permit join card with
  Closed/Open status, countdown, Start/Stop button, confirmation on start, and
  disabled explanation when disconnected; the global navigation no longer has a
  permit join button.
- AC-06: While active, the global banner shows countdown + Stop on every normal
  page, remains reachable while scrolling (sticky), and in Panel mode; navigating,
  reloading or switching to Panel does not lose the counter; Stop closes it and
  resets the settings card to Closed.
- AC-07: Mock server + Playwright prove the card/confirmation/navigation/reload/
  Panel flow and disconnected state; docs/WS catalogue describe the optional
  `permitJoinEndsAt`.

## Requirements and success

- FR-01: MUST treat Zigbee2MQTT bridge/info as authoritative permit-join state
  and retain an optional absolute expiry end-to-end; AC-01–04.
- FR-02: MUST move pairing control to Zigbee network settings and keep active
  stop/countdown surfaces persistent and accessible; AC-05–07.
- NFR-01: bounded bridge/info payload (≤2 MiB), validated types, no secrets/
  raw payload logs, timers cleaned up, backward-compatible optional field.
- SC-01: affected Go tests/race, Jest, build/lint, Playwright desktop/mobile and
  OpenAPI lint pass.

## Questions and assumptions

- Q-01 (resolved by requester 2026-12-29): refactor/fix permit-join logic and
  rethink placement because it is not suitable in Home/navigation.
- A-01: Zigbee2MQTT 2.14.4 republishes retained `bridge/info` with
  `permit_join` and `permit_join_end` whenever permit join changes.
- A-02: Keeping the existing WS command/event names keeps older clients working;
  `permitJoinEndsAt` is additive JSON.
