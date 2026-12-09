# Spec: Sun-based automation triggers with a place-picked hub location

ID: 104 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

FEAT-06 (plan 09, rank 6): automations can only start when a device property
changes (`deviceTrigger` is the sole entry in `triggerTypeRegistry`,
`backend/internal/automations/trigger.go`). The classic household case —
lights on at dusk, blinds at sunrise — needs a fixed clock time today, which
drifts seasonally. Computations need a hub location; FEAT-02 (spec 092)
saved timezone and base topic but explicitly left hub location optional and
unimplemented, and plan 09 marks the location-search reuse as *needs check*.
Maintainer decision (2026-12-09): the user must never type latitude/longitude;
they pick a place (town/postcode), and coordinates are an internal stored
result of that pick.

Two recorded constraints shape this spec:

- **Automations are keyed by host device.** A `Device` automation's id is a
  device id; `Configure` requires that device to exist, and manual runs look
  it up (`engine.go` `HandleManual`). Changing that identity model is spec
  071's decision-gated work, out of scope here: a sun trigger lives inside an
  existing device automation (the host device supplies identity, condition
  context and the manual-run path; actions may still target other devices).
- **Spec 068 feedback-loop guard.** Only a trigger's primary input (or a
  manual run) may start actions; `AffectedBy` must not widen. A sun trigger
  therefore *never* selects on device payloads: its primary input is a timer
  (or manual run), analogous to the existing manual bypass. ADR-001 records
  this and the spec-068/architecture addenda land with this change.

In scope: hub location setting (`hub.location`: display label + resolved
coordinates) saved through the existing `saveHubSettings` WS path; an
authenticated place-search endpoint (town via Open-Meteo geocoding, UK
postcode via postcodes.io — the same two services weather setup already
uses); a pure local NOAA solar calculator (no network at fire time);
`sun` trigger type (`sunrise|sunset|dawn|dusk`, dawn/dusk = civil twilight,
±offset minutes) owned by a new `AutomationHandler` beside the existing
scheduler handler; editor WHEN block gains a device-property/sun choice;
docs/OpenAPI updates; spec-068 + architecture addenda.

Out of scope: standalone (device-less) automations; weather-prefill of hub
location from an integration origin (the picker is one search; prefill is a
follow-up); browser geolocation and IP lookup (rejected: permission prompts
on wall panels, inaccuracy, data egress); nautical/astronomical twilight;
map UI; numeric coordinate entry anywhere in the UI.

## Scenarios and acceptance

### US-01 — Pick the hub place once, by name (priority P1)

Independent verification: settings cache tests; hub-location handler tests
against fake upstreams; General settings browser flow with intercepted
search results.

- AC-01: Given an authenticated session, when the user searches a town or
  UK postcode in Hub settings and picks a result, then the hub stores that
  place (label + coordinates) and the settings show the place name — never
  numeric coordinates as input.
- AC-02: Given an unreachable or malformed upstream response, when a search
  runs, then no partial/invalid place is stored, the error is bounded
  ("location search unavailable"), and hub operation is unaffected.
- AC-03: Given no saved location, when automations load, then existing
  behaviour is unchanged (no sun timers arm; nothing fires spuriously).
- AC-04: Given a saved location, when the user saves hub settings with a
  different picked place, then sun timers are recomputed from the new place
  without a restart (the existing automation reload path), and the previous
  place is fully replaced.

### US-02 — Sun triggers fire at the astronomical time (priority P1)

Independent verification: solar-calculator table tests against known
almanac times; handler tests with a fake clock; editor browser flow.

- AC-05: Given a sun trigger (e.g. sunset +15 min) in an enabled automation
  and a saved hub location, when the computed instant passes, then the
  trigger's conditions evaluate and its actions run exactly once.
- AC-06: Given dawn/dusk, then the instant is civil twilight (−6°), labelled
  as such in the editor; sunrise/sunset use the standard −0.833° limb.
- AC-07: Given a date/place where the event does not occur (polar day/night,
  or a summer night with no civil twilight), then that trigger simply does
  not fire that day: no error spam, no fallback to midnight/noon, and the
  next occurrence is armed when the event resumes.
- AC-08: Given the hub restarts or the automation is re-saved, then the next
  future occurrence is armed from the then-current time (no replay of
  occurrences missed while down, no double-fire).
- AC-09: Given a disabled automation, when a sun instant passes, then
  nothing runs (enabled state is checked at fire time, as for device runs).

### US-03 — The feedback-loop guard is untouched (priority P1)

Independent verification: trigger tests (`AffectedBy` always false for sun);
dependency-index tests; spec-068 addendum review.

- AC-10: Given any device payload (including the host device reporting the
  very property an action sets), when it arrives, then a sun trigger never
  starts actions from that payload; device telemetry cannot select it.
- AC-11: Given "Run now" on a sun trigger, when run manually, then it
  executes through the existing manual path (conditions permitting), exactly
  like a manual device-trigger run.

### US-04 — Editor truthfulness (priority P2)

Independent verification: domain/contract Jest tests; automations browser
spec (create, save, reopen).

- AC-12: Given a sun trigger in the editor, then the summary sentence states
  the event and offset in plain language (e.g. “When the sun sets, 15 minutes
  later, if …, then …”), and validation rejects unknown events and offsets
  outside ±720 minutes before save; the backend rejects them again at
  publish (defence in depth at the trust boundary).
- AC-13: Given an automation with a sun trigger saved against a hub with no
  location, when it loads, then the editor still opens the recipe truthfully
  and the settings link explains that a hub place is required for it to fire.

## Requirements and success

- FR-01: `settings.HubLocationConfig {Label, Latitude, Longitude}` under
  `hub.location`; `ValidateHubLocation` (label trimmed 1–120 runes;
  coordinates finite, lat ∈ [−90, 90], lon ∈ [−180, 180]); empty label means
  “clear” and stores nil. Legacy records without the field load as unset.
- FR-02: `AppConfigCache.SaveHubSettings(timezone, baseTopic, location)` —
  `location == nil` leaves the stored place unchanged; a rejected location
  leaves the whole save untouched (existing candidate/clone discipline).
  `HubLocation()` returns an owned copy or nil. Coordinates ride the public
  snapshot (authenticated settings surface; geocoder area centroids, see
  Entities) while the UI displays the label only.
- FR-03: `POST /api/system/hub/location/search` (protected, rate-limited):
  `{query}` → `{places:[{label,latitude,longitude}]}` (max 8). Town search
  via Open-Meteo geocoding; UK-postcode-looking queries via postcodes.io.
  Query length 2–80 runes after trim; upstream timeout 8 s; invalid entries
  are dropped, total upstream failure → bounded 502.
- FR-04: Pure calculator `solarEvent(lat, lon, date, zone, zenith)` in
  `internal/automations` (NOAA fractional-year algorithm, no I/O, no
  network): returns the local instant or `ok=false` when the sun never
  reaches that zenith angle on that date.
- FR-05: `SunTrigger` (`type:"sun"`, `event`, `offsetMinutes`, base
  name = event) in the trigger registry: `AffectedBy` always false;
  `Process` evaluates conditions (none required — the timer is the primary
  input) then actions; unknown event / out-of-range offset is an error.
- FR-06: `SunTriggerHandler` (`AutomationHandler`, Prepare/Activate/
  Rollback/Complete like `AutomationScheduler`): one `utils.Clock` timer
  chain per sun trigger, armed for the next occurrence (scanning forward
  day-by-day, cap 400 days), re-armed after each fire with fresh location/
  timezone reads; fires only when the automation is enabled, executing
  exactly the prepared trigger index via `EvaluateScheduledTrigger`.
- FR-07: `Device.Evaluate` device path unchanged; sun triggers excluded
  from the primary-name set in `triggerDependencies` (conditions still
  indexed); `EvaluateScheduledTrigger` added beside `EvaluateTrigger`.
- FR-08: Location/timezone changes through `saveHubSettings` reload the
  automation engine (existing `Initialize()` path) so timers recompute.
- FR-09: Frontend: `HubLocationPicker` in General settings (search → pick →
  saved-place label with remove), `services/location.service.ts`, types in
  `settings.type.ts`, `buildHubSettings` carries the location; trigger
  editor WHEN gains device/sun choice with event + offset controls,
  `domain/automation.ts` summary/validation for both trigger kinds.
- FR-10: OpenAPI route + spec-068 and architecture addenda; plan 09 status.
- NFR-01: No device-payload path may execute a sun trigger (spec 068);
  timer callbacks hold no locks while executing actions; shutdown stops all
  timers (handler lifecycle mirrors `AutomationScheduler`).
- NFR-02: All new routes sit behind the existing protected middleware
  (NH-03); the search handler never echoes upstream response bodies.
- SC-01: Calculator matches known sunrise/sunset/civil-twilight times
  within 2 minutes for the tabled places/dates.
- SC-02: Backend + Jest suites, lint/build, and desktop+mobile browser
  specs for automations and Hub settings pass.

## Entities and external interfaces

- **Hub location:** `{label, latitude, longitude}` persisted in settings
  (`hub.location`, omitempty). The label is the geocoder's area name
  (“Sheffield, England” / “S8 9ED, Sheffield”) — area-level, never a street
  address. Coordinates are exposed only inside the authenticated
  `AppConfig` snapshot (same trust tier as the existing timezone/base-topic
  settings) and are operationally required server-side; the UI never
  renders them as editable fields.
- **HTTP (protected):** `POST /api/system/hub/location/search`
  `{query}` → `200 {places[]}` | `400 invalid_query` | `502
  location_search_unavailable`.
- **WS (existing event, extended payload):** `saveHubSettings`
  `{timezone, baseTopic, location?}` — COORDINATE values in this payload
  come only from a search-result pick held in browser state; omission of
  `location` means unchanged. Producers/consumers: GeneralSettings →
  eventhub → hub-controller → settings cache; broadcast reply shape
  unchanged (AppConfig) + additive `hub.location`.
- **Trigger wire format (additive):** `{type:"sun", name:<event>,
  event:<sunrise|sunset|dawn|dusk>, offsetMinutes:<-720..720>,
  conditions:[], actions:[]}`. Older binaries reject the unknown type at
  load (existing registry behaviour) — downgrade recovery: remove sun
  triggers or stay on this version; documented in rollback notes.
- **Compatibility:** additive config/route/trigger type → MINOR. ADR-001
  (timer-primary selection + local NOAA + picker-only location) records the
  boundary decisions; spec 068 gains an addendum (no `AffectedBy` change).

## Questions and assumptions

- Q1 — Location entry. Resolution (maintainer, 2026-12-09): place picker
  only; numeric lat/lon entry rejected explicitly. Prefill from a weather
  integration's origin deferred (that origin is server-private today;
  exposing it is its own small contract change).
- Q2 — Which twilight is “dawn/dusk”? Resolution: civil twilight (−6°),
  labelled in the UI. Nautical/astronomical deferred (no household case
  established).
- Q3 — Host-device limitation. Resolution: accepted for v1 and stated in
  the UI help text (“runs as part of this device's automation”); the
  device-less identity model remains spec 071's gated decision. Assumption
  to validate in review: maintainers accept sun triggers inside a host
  automation for this bundle.
- Q4 — Missed-occurrence policy. Resolution: never replay (AC-08) —
  firing “sunset” three hours late after an outage would actuate devices
  at the wrong time (NH-02); next future occurrence only.
- Q5 — Search providers. Resolution: reuse the two already-configured
  services (Open-Meteo geocoding, postcodes.io) server-side behind one
  bounded endpoint, rather than a new dependency or browser-direct calls
  (BE-01/FE-02 precedent: providers are called by the hub, responses are
  validated at ingress).
