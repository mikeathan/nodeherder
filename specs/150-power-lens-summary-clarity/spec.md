# Spec: Power lens summary clarity for sources and recorded periods

ID: 150 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-26
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The Home Power lens has two summary-clarity defects:

1. Aggregate gauges and the Energy consumption card report coverage counts only
   (for example, "2 of 3 included sensors reporting" and "Observed across 3 included
   counters"). Contributing device names appear only in the lower Sensors card and
   contribution ring, so a user cannot identify the devices behind each summary.
2. The Period selector sits above Live electricity even though live gauges are current
   and not period-scoped. Separately, while a new period loads, the Energy consumption
   value displays partial intermediate totals as ready counters arrive, making the
   value look wrong for several seconds.

In scope:

- Show reporting and non-reporting source devices/labels in each live gauge caption
  and accessible name.
- Show included cumulative counters in the Energy consumption card as of the actual
  period in use, with existing device-history links.
- Place the Period selector in a clearly labelled Recorded consumption section below
  live gauges and explain that live readings are current.
- Hide the Energy consumption number as an em dash while any included counter history
  is still pending; show the observed total after loading settles (including labelled
  incomplete totals when a counter failed).
- Preserve exclusion, freshness, aggregation, unit, loading/error and accessibility
  behavior.

Out of scope:

- Backend, API, WebSocket, MQTT, storage, schema or dependency changes.
- Changing the shared serialized history queue or rate limiting.
- New sensor discovery, aggregation or persistence rules.
- Cost/tariff data or changing the lower Sensors list.

## Scenarios and acceptance

### US-01 — Identify sources directly in summaries (priority P1)

Independent verification: frontend domain Jest tests and Playwright `PowerLens.spec.ts`
against synthetic fixtures.

- AC-01: Given included power sensors with some reporting and some not reporting, the
  live gauge shows the reporting device/label sources and the non-reporting sources in
  its visible caption and accessible name.
- AC-02: Given included cumulative energy counters, the Energy consumption card lists
  each contributing counter as a device-history link using the device name and expose
  label; excluded counters are absent from that list.
- AC-03: Given an excluded sensor, it contributes neither to gauge source lists nor to
  the Energy consumption source list, while existing inclusion persistence stays intact.
- AC-04: Given a single-device sensor and multiple devices, source lists retain
  deterministic ordering and do not rely on colour alone; captions show at most three
  names per group plus a remaining count pointing to the lower Sensors list while the
  accessible name retains all sources; desktop/mobile layouts do not overflow.

### US-02 — Period scope and loading are clear (priority P1)

- AC-05: Given a loaded Power lens, the Period control belongs to a visible Recorded
  consumption section below Live electricity; Live electricity copy states readings are
  current and not filtered by the recorded period.
- AC-06: Given a period change with multiple counters, while any counter request is
  pending the Energy consumption number is "—", status says loading and no Partial
  coverage chip is shown; once all requests settle the correct observed total appears.
  A mix of ready and failed counters still shows the partial observed total with
  incomplete coverage status and chip.
- AC-07: Changing Period does not alter or delay the displayed live gauge values from
  the device snapshot.

## Requirements and success

- FR-01: Live quantity summaries MUST carry source metadata derived from included
  sensors and their evaluated liveness; gauges MUST display and expose those sources;
  acceptance: AC-01, AC-03, AC-04.
- FR-02: The Energy consumption card MUST list included cumulative counters using
  existing device-history routes and MUST omit excluded counters; acceptance: AC-02,
  AC-03.
- FR-03: Period controls MUST be scoped to Recorded consumption and loading MUST NOT
  present partial pending totals as the observed consumption value; acceptance:
  AC-05..07.
- NFR-01: No new network requests, persistence, dependencies or backend changes;
  acceptance: AC-02, AC-05, code review.
- SC-01: Domain and browser regressions pass with no horizontal overflow at desktop and
  mobile widths, including a controlled delayed-history loading case.

## Entities and external interfaces

Additive presentation-only fields on `LiveQuantitySummary` for source key, device/label
text and live state. No external contract or browser-preference changes. Device-history
links reuse `RouteName.DevicePage` with `tab=history` and `expose`.

## Questions and assumptions

- Confirmed: values remain correct after all requests settle; the observed delay and
  wrong-looking value came from serialized counter history loading and displaying
  partial totals while pending. Live gauges are current and intentionally independent
  of the recorded period.
