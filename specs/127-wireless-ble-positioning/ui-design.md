# UI design: one-proxy BLE detection and range

Date: 2026-12-18 | Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Math: [calculation-validation.md](calculation-validation.md)
Interactive mock: [`docs/design/mocks/wireless-one-proxy.html`](../../docs/design/mocks/wireless-one-proxy.html) ·
captures: [`shots-wireless-one-proxy/`](../../docs/design/mocks/shots-wireless-one-proxy/)

This is the concrete presentation for the current increment (one observing ESPHome proxy). There
is **no radar, polar plot or floorplan map** yet. One receiver measures signal strength only; the
honest visual is a device list, a detail panel with a linear range-band indicator, and source
diagnostics. A floorplan map is the future multi-anchor extension (ADR-002).

## Page frame (1280px)

```
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ Wireless observation                          [Integration settings]                  │
│ 12 devices · 1 source · last update 3 s ago                                         │
├──────────────────────────────────────────────────────────────────────────────────────┤
│ Status banner (only when relevant: off / waiting / subscription warning / stale)     │
├──────────────────────────────────────────────────────────────────────────────────────┤
│ Source: Hall proxy · Connected · Scanning · 18 packets/s · 742 decoded · last 2 s ago│
│                                                                        [Details ▾]   │
├──────────────────────────────────────────────────────────────────────────────────────┤
│ [Pause updates]  [Search devices…]  [Class ▾]  [Range ▾]  [Only new ☐]              │
│ Showing 8 of 12 devices · 4 hidden (installed equipment)   [Show them]              │
├───────────────────────────────────────────────────────────┬──────────────────────────┤
│ DEVICES                                                   │ DETAIL (selected)        │
│                                                           │ Front door tag           │
│ ● Front door tag          iBeacon · Home  ✓ known         │ iBeacon · stable         │
│   Near · 0.5–2 m    ↓ approaching · -61 dBm   just now    │ [Range indicator]        │
│                                                           │  near | mid | far        │
│ ● Apple · Phone           Apple · Home  ? untriaged       │      ▲ about 1–3 m       │
│   Mid · 2–6 m       → steady    · -72 dBm     2 min ago    │                          │
│                                                           │ Single receiver: range   │
│ ○ [rotating summary]  9 unidentified advertisers nearby   │ only, no direction       │
│                                                                                       │
│                                                           │ Signal (last 2 min)      │
│                                                           │  sparkline               │
│                                                           │ RSSI -61 / smoothed -63  │
│                                                           │ 14 samples · fresh       │
│                                                           │ [Mark known] [Ignore]    │
│                                                           │ [Calibration & source →] │
└───────────────────────────────────────────────────────────┴──────────────────────────┘
```

On mobile (390px) the page is one column: status, source strip, toolbar, device list; selecting
a row opens the detail panel below/in a full-width panel rather than squeezing a second column.
Table/list has no horizontal overflow; class/range are words as well as colour.

## What each area does

### Header and status

- Title **Wireless observation**, quiet summary line (`N devices · M sources · last update`).
- **Integration settings** keeps the existing authenticated route to enable/disable observation
  and edit range calibration.
- Disabled state has one notice and one action:
  `Bluetooth observation is off. Nothing is being recorded. [Turn observation on]`
  Sources are not labelled "check bluetooth_proxy" when the gate is simply off.

### Source strip and diagnostics

Always visible with one source (not hidden behind a collapsed summary):

- name, connection state, **receiving** vs silent, packet rate, decoded count, last
  advertisement, subscription/firmware state.
- `Details` opens counters: raw advertisements, decoded identities, accepted, coalesced/dropped,
  scanner mode if reported, calibration values.
- Distinct warnings:
  - `Connected, but no advertisements yet. Confirm the device runs bluetooth_proxy.`
  - `Received advertisements earlier, now silent while connected. ESPHome proxies stream raw
    advertisements to one API client at a time; check whether Home Assistant or another client
    subscribed. Prefer a proxy dedicated to NodeHerder.`
  - `ESPHome rejected the advertisement subscription` / `firmware API unsupported` with steps.
- Never shows raw payloads, credentials or scanner addresses.

### Device list

- Primary/default and usable with just one proxy.
- One compact row per **stable** identity: public/static address, iBeacon or Eddystone, with
  human title (operator label → advertised name → vendor/type → raw key), class badge and triage
  state.
- **Range band** is the primary proximity signal: `Near · 0.5–2 m`, `Mid · 2–6 m`,
  `Far · ≥6 m` (or configured coarse bands), or `Range unknown`.
- Signal trend is worded (`Approaching`, `Steady`, `Receding`, `No trend yet`) with dBm/delta;
  no invented direction/movement geometry.
- Last-seen uses coarse relative buckets; selected row stays highlighted.
- Rotating/unidentified traffic is not listed as devices: a bounded summary line/disclosure
  (`9 unidentified advertisers nearby`, with type/vendor hints when useful) appears below the
  stable list.
- Filters: search, class preset, range band, only-new; default hiding of installed equipment
  remains with an explicit `N hidden` and `Show them` action. Empty filtered state names the
  filter and offers clear.

### Device detail

Selecting a row opens the detail panel (no separate Focus "screen" or radar switch):

- identity title/key, stable kind, vendor/type/service hints, triage state and operator actions
  (`Mark known` / `Ignore` with pending state and backend confirmation).
- **Range indicator**: a linear near/mid/far gauge or band bar with an uncertainty halo/worded
  estimate (e.g. `about 1–3 m, signal-based`) derived from calibrated smoothed RSSI. It is not a
  compass/radar/2D point. Single-proxy caption: `One receiver estimates range from signal
  strength only — no direction or 2D position.`
- freshness/sample state; if readings are stale or <3 samples, the band shows `Unknown / stale`
  rather than a number.
- per-source readings table: raw RSSI, smoothed RSSI, dispersion, sample count, last seen;
  calibration values that applied (tx power, path-loss exponent, receiver offset).
- bounded signal sparkline/history (memory-only, ~120 samples/session) labelled signal strength
  vs time, not distance/position.
- classification evidence (stable devices only) with advisory wording and the existing evidence
  timeline/history link where valid.
- no `Radar`/`Focus` view tabs in this increment.

### States to design/test

| State | Presentation |
| --- | --- |
| Observation off | Banner + one enable/settings action; no false source fault |
| First load / waiting for snapshot | Waiting state, not "no devices" |
| No source connected | Guidance to enroll/connect an ESPHome Bluetooth proxy |
| Subscription rejected/no `bluetooth_proxy`/unsupported | Specific error + fix steps |
| Connected, never received | "No advertisements yet" guidance naming `bluetooth_proxy` |
| Previously receiving, now silent | Warning about single-subscriber proxy conflict (possible, not certain) |
| Receiving, no devices | "Listening for advertisements; no devices are advertising right now." |
| Devices but filters hide all | Names filter/query + clear action; hidden footer count |
| Stale/disconnected | "Disconnected. Showing last received data." and stale markers |
| Paused | `Frozen` label + `Resume updates`; heatmap/sparkline stops sampling |
| Malformed/missing config | Valid defaults or explicit error; last good view retained |

## Future UI (not in current increment)

With three-plus positioned ESP32-S3/ESP32 anchors and calibration, the same page gains an
optional **Map** tab: floorplan rooms/walls, anchor markers at coordinates, tracked-device markers
with uncertainty region and trails, pan/zoom/fit, selection shared with the detail panel, and an
accessible table alternative. One/two usable anchors fall back to the range/room states above;
the existing hash-spoke `ObservationRadar.vue` is deleted rather than dressed up as a map.
