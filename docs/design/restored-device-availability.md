# Restored and offline device presentation — research and design note

Status: Implemented by [spec 111](../../specs/111-restored-device-availability/spec.md) (local checks; maintainer review pending).
Related: [spec 102](../../specs/102-last-known-device-state/spec.md), [mock](mocks/restored-device-availability.html).

## Problem

After a restart, spec 102 loads persisted device snapshots with availability forced to
`unknown`. The current UI then shows the last-known value and its age on the dashboard
tile (`100% · 22 min ago`), while the detail dialog treats any non-`online` device as
“Device offline”. A restored device that never reports again stays `unknown`
indefinitely: it is not counted as offline, not in the offline filter, and its value
still looks current. That is the ambiguity reported after the 3.7.0 deployment.

## What comparable systems do

### Home Assistant

- Home Assistant separates **`unknown`** (“the entity has no value”) from
  **`unavailable`** (“the entity cannot provide its state right now”, for example
  because the device/service cannot be reached). The state object also exposes a
  `restored` attribute when the integration has not set the entity up, with state
  `unavailable`.
  [State and state object](https://www.home-assistant.io/docs/configuration/state_object/)
- An entity’s `available` property is `False` when Home Assistant cannot read or
  control the device; the state becomes `unavailable`.
  [Entity class — availability](https://developers.home-assistant.io/docs/core/entity/)
- MQTT entities are **unavailable at startup until discovery/state is received**;
  availability topics and birth/last-will messages are the normal way to mark a device
  offline. Home Assistant does not treat a restored value as confirmed live state.
  [MQTT integration — availability](https://www.home-assistant.io/integrations/mqtt/#availability)
- The tile card renders the entity state, and the community UI treats `unavailable` as a
  greyed/special state rather than a normal value; `state_content` can show
  `last_changed`/`last_updated` separately.
  [Tile card](https://www.home-assistant.io/dashboards/tile/)

### openHAB

- A Thing has an explicit status: `UNINITIALIZED`, `INITIALIZING`, `UNKNOWN`, `ONLINE`,
  `OFFLINE`, `REMOVING`, `REMOVED`. `UNKNOWN` means the binding cannot yet tell whether
  it is online or offline; `OFFLINE` means it is assumed not to work.
  [openHAB Things — Thing Status](https://openhab.org/docs/concepts/things)
- Item states distinguish `NULL` (“never received a state since openHAB loaded”) from
  `UNDEF` (“the binding has no way to determine the state”, including lost
  communication). A binding may set `UNDEF` when it loses contact with a Thing. UIs
  commonly show `-` for these states rather than a stale value.
  [openHAB Items — Item State](https://openhab.org/docs/configuration/items)

### Synthesis

Mature hubs keep three ideas separate:

1. **No value yet** (`unknown` / `NULL`) — neutral, not a device failure.
2. **Cannot reach / cannot confirm** (`unavailable` / `OFFLINE`+`UNDEF`) — explicit
   warning; controls unavailable.
3. **Last known value** — useful in detail/history, but not presented as the current
   state on the main card.

NodeHerder already has the backend distinction (`online` / `offline` / `unknown`) and
`last_seen`. The missing piece is presentation: `unknown` currently borrows the
“value is current” treatment on the tile and the “offline” wording in the dialog.

## Proposed NodeHerder presentation

Keep the wire contract unchanged for the first fix. Derive a presentation state from
`availability`, `last_seen` and the existing freshness policy:

| Backend state | Additional condition | UI state | Tile / card | Controls |
| --- | --- | --- | --- | --- |
| `online` | — | **Online** | normal value + updated age | enabled |
| `offline` | — | **Offline** | value replaced by `Offline`; red icon; last seen | disabled |
| `disabled` | — | **Disabled** | disabled treatment | disabled |
| `unknown` | no `last_seen` | **Unknown** | “No updates yet”; neutral | disabled |
| `unknown` | recent `last_seen` (restore grace) | **Starting** | “Waiting for first report”; neutral | disabled |
| `unknown` | older than grace | **Not reporting** | last-known value marked `Last known`; amber icon/badge; age | disabled |

Recommended behaviour:

- **Not reporting** is a first-class attention state, not silently “online” and not
  automatically “offline”. It appears in the Home “Needs a look” list, the device
  filters and the header summary alongside offline.
- The **detail dialog** says “Not reporting · last seen 22 min ago · controls
  unavailable”, labels values as `Last known`, and shows the history gap rather than
  implying a fresh sample.
- The **device card** gets a status chip/overlay and the same last-seen wording.
- **Offline** (when Zigbee2MQTT has actually reported availability offline) keeps a
  stronger red treatment and hides the value, matching the existing `offline` contract.
- Colour is never the only signal: every state has text and an icon.

### Grace period options

The restore grace is the one open decision:

- **A — short restore grace (recommended):** mains devices become `Not reporting`
  after ~5 minutes without a first report; battery devices after ~1 hour. This makes
  post-deploy offline lights visible quickly without flagging sleepy battery sensors.
- **B — reuse freshness policy:** mains after 2 hours, battery after 24 hours. Less
  noisy, but the reported post-deploy case would look “current” for up to two hours.
- **C — backend transition:** after a grace period, persist/mark restored devices
  `offline`. Stronger semantics, but hides last-known values and needs a new
  availability/restore contract; not recommended for the first fix.

## Implementation

Implemented by [spec 111](../../specs/111-restored-device-availability/spec.md). The
shipped UI keeps the existing status select rather than introducing filter chips, and
the detail dialog keeps last-known values visible with an explicit **Last known** chip
for offline devices. The header summary also breaks out Starting, Unknown and Disabled
when present so the counts add up. The mock has been updated to reflect these decisions.

## Mock

Open [restored-device-availability.html](mocks/restored-device-availability.html) in a
browser, or view the [rendered screenshot](mocks/restored-device-availability.png). It
shows the current-vs-proposed tile, online / starting / not-reporting / offline /
unknown tiles, device cards, the detail dialog, the attention list and the filter chips.
All values and names are synthetic.

A later mobile follow-up compares flatter tile treatments, using the pre-#156 design as
the baseline, in
[home-tile-offline-redesign.html](mocks/home-tile-offline-redesign.html). The flat
status option is implemented by
[spec 112](../../specs/112-compact-offline-indication/spec.md).

## Follow-up

If the short-grace presentation is approved, write a new spec (for example
`111-restored-device-availability`) covering:

- the presentation-state helper and its tests;
- tile/card/dialog/attention/filter changes;
- the grace-period policy and accessibility wording;
- browser coverage for a restored snapshot that never reports.
