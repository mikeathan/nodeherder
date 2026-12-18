# Spec: Wireless device detail page and distinguishing identifiers

ID: 128 | Status: Draft — implemented locally | Owner: agent draft for maintainer review | Updated: 2026-12-18
Constitution: 1.0.0 (Proposed) | Components: frontend

Follows: [064](../064-wireless-observations/spec.md), [066](../066-wireless-viewer-legibility/spec.md),
[127](../127-wireless-ble-positioning/spec.md).

## Problem, scope, exclusions

### Problem

The wireless viewer opens a selected stable device as a narrow side column beside the list.
That compresses the detail content and leaves the list competing for attention when the
operator has already chosen a device. The operator expects detail to become the main page
view, with a clear Back to devices action.

Unnamed stable devices with the same coarse metadata (for example several
`Apple · Bluetooth device` entries) are indistinguishable in the list because the stable
address or beacon identifier is present in the snapshot key but only rendered in the detail
header. First-seen and raw-key facts are also missing from the detail facts grid. The
operator cannot tell which row is which without opening several rows one by one.

### Scope and exclusions

In scope: frontend list/detail navigation in `WirelessViewer`, full-width main-page detail
presentation, accessible Back to devices action, focus restoration, and list/detail display
of distinguishing identity data: stable identifiers, first-seen/raw-key facts, and additive
optional snapshot metadata already parsed from BLE advertisements (`serviceUUIDs`,
`appearance`, `appleType`) rendered with human-readable labels. No raw-payload retention,
decryption, or external runtime library is added.

Exclusions: no advertising-payload decryption/decryption keys, IRK enrollment or RPA
resolving, no dynamic proprietary Apple payload fields (battery/model/encrypted payload
contents), no URL route or browser-history persistence for selection (filters/search/sort
remain session-only and survive an in-page Back), no device commands, and no changes to
triage decisions, range math, classification, or automation behavior.

## Scenarios and acceptance

### US-01 — Device detail opens as the main page (P1)

Independent verification: Playwright `wireless.spec.ts` desktop and mobile cases plus code
inspection.

- AC-01: Given the stable-device list, when the operator activates a device row, then the
  detail replaces the list, toolbar, filters, and list-only controls in the main content
  area (full-width section, not a side column) while the page header, status/source context,
  and notices remain usable.
- AC-02: Given detail is open, when the operator activates the Back to devices action or
  presses Escape outside an editable field, then the list view returns with the previous
  search, filters, sort, and frozen state intact.
- AC-03: Given detail is open, when the device leaves the snapshot, then the selection-lost
  notice is shown and the list view is available without a dead detail pane.
- AC-04: Given detail opens from a row, when rendering completes, then keyboard focus moves
  to the detail region; returning to the list moves focus to the device list region. Escape
  while editing the operator label keeps the detail open and does not discard edits.

### US-02 — Distinguish devices with the same vendor/type title (P1)

Independent verification: Jest presentation tests and Playwright list/detail assertions.

- AC-05: Given a stable identity whose key is an `addr:` address, when shown in the list or
  detail, then the address is displayed as a readable identifier labelled "Bluetooth
  address" (without the `addr:` prefix), with long beacon UUID/namespace values shortened
  in the list while the detail shows the full value.
- AC-06: Given an iBeacon identity, when shown, then the UUID, major, and minor derived from
  its key are displayed as an "iBeacon ID"; given an Eddystone identity, then namespace and
  instance are displayed as an "Eddystone ID".
- AC-07: Given an identity whose key has an unexpected/opaque format, when shown, then the
  full raw key is displayed under "Device key" rather than rendering empty or fabricating an
  address.
- AC-08: Given detail is opened, then it shows the human-readable identifier, retains the
  raw identity key as a "Technical ID" fact, and shows First seen alongside existing
  packets, signal, freshness, vendor, type, and calibration facts.
- AC-09: Given a row's accessible name, then it includes the device title, identifier, and
  range label so assistive-technology users can distinguish same-named rows.
- AC-13: Given an identity whose advertisement supplies service UUIDs, appearance, or an
  Apple continuity message type, when the snapshot renders, then those optional fields are
  validated, enriched across later packets, and shown with friendly labels (for example
  "Heart Rate", "Watch", "Nearby Info") in detail and compact hints in the list; unknown
  values fall back to a readable raw identifier rather than blanking or guessing.
- AC-14: Given an older snapshot lacking these optional fields, then it parses and renders
  unchanged; malformed types/ranges are rejected by the contract parser.

### US-03 — Preserve existing behavior, privacy, and layout (P2)

Independent verification: existing wireless Jest/contract suites, lint/build/type-check,
and responsive Playwright checks.

- AC-10: Given existing triage, label editing, filtering, sorting, pausing, source
  diagnostics, range-band, trend, and anonymous rotating-advertiser behavior, then behavior
  and wording remain unchanged except for the deliberate navigation/label updates.
- AC-11: Given 1280px and 390px viewports, when list and detail views are shown, then
  neither overflows horizontally, controls are keyboard reachable with visible focus, and
  status is not conveyed by color alone.
- AC-12: Given an older/current backend snapshot without the optional metadata fields, then
  the viewer parses and renders; raw keys remain local display data and are never placed in
  browser storage or external requests.
- AC-15: Given the detail signal chart with at least two valid readings, when rendered at
  any viewport width, then its stroke keeps a uniform visual thickness, RSSI variation uses
  the full padded plot height, and the taller gridded scope with a soft fill and end marker
  reads as a radio-frequency trace without changing the min/max dBm readout.
- AC-16: Given a usable range estimate, when the distance band renders, then the taller
  squared-off near/mid/far track, uncertainty outline, aligned zone labels and pointer remain
  legible together and introduce no directional or 2D-position claim.

## Requirements and success

- FR-01: MUST render selected device detail as the main content view with an explicit Back
  to devices action and Escape return; acceptance: AC-01..AC-04, AC-10.
- FR-02: MUST surface the existing stable identifier, readable metadata labels, and
  first-seen/raw-key facts so same-named devices are distinguishable; acceptance:
  AC-05..09, AC-13, AC-14.
- FR-03: MUST preserve existing wireless viewer behavior, accessibility, and responsive
  layout; acceptance: AC-10..AC-12.
- FR-04: MUST add optional, validated BLE metadata (`serviceUUIDs`, `appearance`,
  `appleType`) to the additive snapshot contract and enrich it across packets without
  storing raw advertisement payloads; acceptance: AC-13, AC-14.
- NFR-01: No new dependency, API/WS/MQTT/MCP route, raw-payload persistence, or unbounded
  snapshot collection; metadata arrays are bounded and optional/additive for compatibility.
- NFR-02: Layout width 1280px and 390px has no horizontal overflow (<= 1px tolerance);
  keyboard focus moves between list and detail views.

## Entities and external interfaces

Additive optional fields on the existing authenticated observation snapshot:
`serviceUUIDs?: string[]` (canonical service UUID text, bounded), `appearance?: number`
(16-bit GATT appearance value), and `appleType?: number` (Apple continuity message type
byte). Backend `Identity`/`IdentityView` and frontend types/parser carry them; older
snapshots without these fields remain valid. Stable identifiers and raw keys remain local
display data; no raw advertisement payload is parsed, stored, logged, or sent beyond these
advisory values.

## Questions and assumptions

- Q1: Should selection changes be URL-addressable? Assumed no for this increment: the user
  asked for a Back link in the page; selection and filters remain component session state,
  matching existing viewer behavior. Revisit if deep links are requested.
- Q2: Can more readable BLE device information be obtained? BLE advertisements are broadcast
  in plaintext; no decryption is possible/needed for the standard AD fields. The decoder
  already extracts service UUIDs, appearance and Apple continuity type internally, so this
  increment exposes those as verified optional snapshot fields and maps them to human labels
  using local rules/tables. External libraries are not required; IRK/RPA resolution requires
  paired-device keys and remains deferred under security review. Dynamic proprietary Apple
  payload contents are not exposed because they are version-dependent/privacy-sensitive.
