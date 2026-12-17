# Spec: Usable BLE device classification, tracking and visualisation

ID: 126 | Status: Draft — implemented locally; verification recorded | Owner: agent draft for maintainer review | Updated: 2026-12-17
Constitution: 1.0.0 (Proposed) | Components: both (backend + frontend)
Follows: [064](../064-wireless-observations/spec.md), [065](../065-observation-classification/spec.md), [066](../066-wireless-viewer-legibility/spec.md).

## Problem, scope, exclusions

BLE observation is accurate but not useful after weeks of use. Rotating-address devices
are displayed as `fp:<hash>`, never accumulate enough history under one identity key to
be classified, and cannot be triaged across rotations. Several classifier features are
implemented in pure functions but not wired into the service: reference-RSSI neighbour
scoring, hysteresis, class transitions and transient classification. Evidence is
overwritten after a restart on the same UTC day. Most advertisements expose no vendor,
type or family metadata, so the UI cannot explain what a device probably is. The BLE
"radar" places devices on a hash-derived bearing, which is not a measurement.

The BLE medium is RSSI-only at each proxy. One proxy yields a range band and a
proximity trend, never a bearing or 2D position. Approaching/receding is already
computable from the smoothed signal window and must be presented as a signal trend, not
movement geometry. With two or more positioned proxies, rough 2D positions and a
position heatmap become possible; source coordinates are not part of the observation
contract today, so this spec adds a range activity heatmap from session snapshots and
defines the multi-anchor position seam as future work rather than faking geometry.

Outcome: human-readable identities and families, family-level evidence and triage,
working classification/transitions, durable daily evidence, honest real-time
approaching/receding, and a session range-activity heatmap that makes movement across
range bands visible.

Exclusions: no IRK enrollment UI, no ML model, no claim that BLE proves room occupancy,
no multi-anchor multilateration implementation (requires source coordinate contract),
no mmWave entry/exit event implementation in this increment, no raw payload persistence.

## Scenarios and acceptance

### US-01 — Read devices without hash labels (P1)

- AC-01: Given an advertisement with manufacturer company ID, service UUID, appearance
  or known beacon format, when the snapshot renders, then the row title uses vendor and
  coarse device type (`Apple · phone-like`, `Beacon`, etc.) rather than `fp:<hash>`; the
  raw key remains available in Focus/details.
- AC-02: Given an operator or advertised label, when both metadata and label exist, then
  the label takes precedence over the generated vendor/type title.
- AC-03: Given rotating addresses with the same normalised advertisement signature, when
  evidence is recorded, then they share one family summary key and one classification;
  they do not each require 24 hours under separate hashes.
- AC-04: Given a family triage decision, when a new rotation of that family appears, then
  the decision applies to the new rotation without re-triaging every hash.

### US-02 — Classification keeps working (P1)

- AC-05: Given enough evidence and a strong device in range, when a weak device is
  classified, then reference RSSI is supplied and `neighbour` is reachable.
- AC-06: Given a cached class and contrary evidence that only marginally favours another
  class, when classification refreshes, then hysteresis holds the incumbent and reports
  the candidate; a decisive change updates the class.
- AC-07: Given a class change between settled/provisional classes, when classification
  refreshes, then a transition row is persisted and returned by the history route.
- AC-08: Given a stored summary with two observed hours, when classified, then transient
  classification is reachable for brief total observation rather than being impossible.
- AC-09: Given a restart mid-day, when the same identity is recorded again, then the
  existing same-day summary is merged (packets, hour mask, RSSI stats, crossings) rather
  than overwritten; in-progress days are saved periodically.
- AC-10: Given a rotating address with no family metadata, when recorded, then it does
  not consume a per-address permanent accumulator slot indefinitely; family grouping
  bounds the in-progress map in normal use.

### US-03 — Real-time approaching/receding is honest and visible (P1)

- AC-11: Given a recent signal window whose newer half is at least the deadband stronger
  (or weaker) than the older half, when the snapshot renders, then the row/Focus/radar
  shows approaching (or receding) with a word and signal delta, labelled as a proximity
  trend rather than position.
- AC-12: Given a window with fewer than three readings or a reading older than the trend
  horizon, then the trend is unknown and no movement is claimed.
- AC-13: Given the radar/blip, when a device approaches or recedes, then the visible
  direction cue stays paired with text; the caption states a single proxy has no bearing.

### US-04 — Find devices and their activity over time (P2)

- AC-14: Given the viewer is open, when snapshots arrive, then a bounded session history
  (time × range band) records which visible devices were near/mid/far; the activity
  heatmap shows time on one axis and range bands on the other, with accessible labels
  and no invented bearing.
- AC-15: Given a device moves from far to near over several samples, when the heatmap
  renders, then its cells progress across distance bands so the movement is visible.
- AC-16: Given no history yet or paused view, then the heatmap shows an honest empty or
  frozen state rather than fabricating cells.
- AC-17: Given the viewer at 1280px and 390px, then the updated list/radar/heatmap do not
  overflow horizontally and controls remain keyboard reachable.

## Requirements and success

- FR-01: MUST parse BLE manufacturer company ID, service UUIDs, appearance, beacon and
  known Apple Continuity/Fast Pair type hints into vendor name, coarse device type and
  a stable normalised family signature; store no raw payloads.
- FR-02: MUST derive summaries and classification per family for unstable identities,
  and attach family classification/history to each member.
- FR-03: MUST apply previous-class hysteresis, room reference RSSI, persisted
  transitions and reachable transient classification in the service.
- FR-04: MUST merge same-day summary writes and periodically persist in-progress days.
- FR-05: MUST resolve operator decisions by family for unstable identities.
- FR-06: MUST provide human-readable frontend titles from metadata and a session range
  activity heatmap from live snapshots.
- FR-07: MUST preserve honest BLE trend wording and single-anchor bearing limitation.
- NFR-01: Summary rows remain bounded (one row per summary key per day; <=30 days).
- NFR-02: Session activity history is browser-memory only, bounded (<=180 samples) and
  cleared on unmount.
- NFR-03: No new runtime dependency; no new public network surface; all new payload
  fields optional/additive for compatibility.
- NFR-04: Family signatures are hashes/short tokens, never raw advertisement payloads.

## Entities and external interfaces

Additive optional fields on `Identity`/`IdentityView`: `vendorName`, `deviceType`,
`family`, and `summaryKey` on the view; frontend contracts parse them optionally. Summary
keys for unstable identities use the family key; decisions for unstable identities use
the family key. No change to authentication, HTTP routes or MQTT/MCP.

## Questions and assumptions

- Q1: Single-anchor BLE position is impossible without direction finding or multiple
  anchors; accepted and documented as range-only. Multi-anchor positioning needs a
  separate source-coordinate contract and is deferred.
- A1: Manufacturer/type hints are advisory best-effort; Apple Continuity formats change.
- A2: Family grouping is local and privacy-sensitive; raw payloads are not stored.
