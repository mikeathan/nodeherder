# Spec: Restored and offline device presentation

ID: 111 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Spec 102 restores persisted device snapshots after a restart with availability forced
to `unknown`. The current presentation is ambiguous:

- the Home tile shows the last value and its age as if it were current (`100% · 22 min ago`);
- the detail dialog labels every non-`online` device “Device offline”;
- restored devices that never report remain `unknown` indefinitely, are not counted as
  offline, and do not appear in the offline filter.

After a deployment this makes genuinely unreachable devices look healthy. Home Assistant
separates `unknown` (no value) from `unavailable` (cannot reach/control); openHAB
separates the Thing status from Item `NULL`/`UNDEF`. NodeHerder should preserve the
useful last-known value while making its unconfirmed state explicit.

In scope: a presentation state derived from availability, `last_seen` and power source;
consistent dashboard tile, device card, detail dialog, status chip, attention list,
header summary and device filters; accessibility wording; unit/browser coverage.

Out of scope: backend availability or persistence changes, new HTTP/WS fields, automatic
removal of ghost devices, and changing command gating. Offline remains the confirmed
backend state; `unknown` remains unconfirmed and never enables controls.

## Scenarios and acceptance

### US-01 — A restored device is not presented as live (P1)

- AC-01: Given a device with `availability=unknown` and a `last_seen` older than the
  restore grace, when Home renders, then the tile shows its last value marked
  **Last known**, the status **Not reporting**, and the reported age.
- AC-02: Given the same device, when the detail dialog opens, then it says
  **Not reporting · last seen … · controls unavailable**, marks the value **Last known**,
  and leaves controls disabled.
- AC-03: Given the same device, when the Devices lens renders its card, then the card
  shows **Not reporting**, the last-known value, and the last-seen age instead of an
  online treatment.
- AC-04: Given a restored device, when its last report is within the restore grace,
  then it shows **Starting** and “Waiting for first report” without claiming it is online.
- AC-05: Given a restored device with no usable `last_seen`, then it shows **Unknown** /
  “No updates yet” and no fabricated value.

### US-02 — Offline and unknown are distinguishable (P1)

- AC-06: Given `availability=offline`, then the tile/card shows **Offline**, the value is
  not presented as current, and the dialog says **Offline · last seen …**.
- AC-07: Given `availability=online`, presentation and controls remain unchanged.
- AC-08: Given `disabled`, presentation remains **Disabled** and controls remain off.

### US-03 — Users can find not-reporting devices (P1)

- AC-09: The Home header summary includes a **not reporting** count separately from
  **offline**.
- AC-10: “Needs a look” includes not-reporting devices with a clear reason and last-seen
  time.
- AC-11: The Devices status filter includes **Not reporting**; “Needs a look” includes
  not-reporting; offline filtering still returns only confirmed-offline devices.
- AC-12: Status chips use text and icons, not colour alone, and retain accessible names.

### US-04 — Semantics stay safe (P1)

- AC-13: Command gating remains `online`-only; not-reporting/starting/unknown/offline
  devices cannot be controlled.
- AC-14: No backend/HTTP/WS/MQTT/MCP contract or persisted format changes.
- AC-15: Mains devices use a 5-minute restore grace; battery devices use 1 hour.
  Existing freshness thresholds continue to drive quiet/stale hints for online devices.

## Requirements and success

- FR-01: Add a pure presentation helper (availability + last_seen + power source); AC-01…AC-08.
- FR-02: Apply it consistently to tile, card, dialog, status chip, attention, summary and filters; AC-01…AC-11.
- FR-03: Keep command gating and backend contracts unchanged; AC-13/AC-14.
- FR-04: Add accessible text/icon status labels; AC-12.
- NFR-01: No new timers beyond the shared clock; no per-card intervals.
- NFR-02: No layout regression at desktop/mobile widths; existing e2e lanes pass.
- SC-01: Unit tests cover all six presentation states and both grace periods; browser
  tests cover restored, not-reporting, offline and filter flows.

## Entities and external interfaces

No wire/storage changes. Presentation state values: `online`, `offline`, `disabled`,
`unknown`, `starting`, `not-reporting`. Existing `DeviceStatus` remains the command
gating contract; presentation is additive and frontend-only.

## Questions and assumptions

- Q1 — Restore grace. Approved: 5 minutes for mains, 1 hour for battery. Owner:
  maintainer.
- Q2 — Label. Approved: “Not reporting” for unconfirmed restored devices, “Offline” only
  when the backend reports offline. Owner: maintainer.
- Q3 — Offline values. Tile/card hide the value; the dialog may show last-known values
  clearly labelled. Owner: maintainer.
- Q4 — Backend transition. Not in this spec; keep `unknown` and let presentation handle
  it. A later backend timeout can be considered separately. Owner: maintainer.
