# Plan: Home Quiet card visuals and clickable section headers

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md) | Status: Complete (local checks; maintainer review pending) | Updated: 2026-12-31
Constitutions: parent 1.0.0; frontend 1.0.0

## Context and design

- `frontend/src/domain/home/quietReading.ts`: add pure helpers used by card and section without
  duplicating classification:
  - `quietSparklineEligible(expose)` → numeric and semantic name in
    `power|temperature|local_temperature|device_temperature`.
  - `quietRingPercent(expose)` → `null` unless numeric Brightness/Humidity with finite live data;
    Brightness uses `displayNumber` (0–100) and `rangePercent`, all rounded/clamped 0–100.
  - `quietValueParts(displayValue, numeric)` → separates formatted numeric value and unit without
    inventing units or changing `formatExposeValue` semantics.
  - `quietAgeLabel(lastSeen, now)` → compact `min`/`h`/`d` age using `reportAgeMs`.
  - `quietIsStale(presentation, freshness)` and `quietBinaryStateTone(semantic, active)` → shared
    stale and binary state semantics.
- `frontend/src/composables/home/useQuietSparkline.ts`: keep lease/abort/15-minute refresh as-is;
  request `resolution: '1h'` and update JSDoc. No backend/contract change; backend already accepts
  `1h` and falls back to raw when rollups cannot cover the range.
- `frontend/src/components/home/QuietReadingCard.vue`:
  - token-based kind gradient/border on `.q-card`; binary tint; neutral `.is-stale` override;
    preserve `is-tone-*` and status cue semantics for non-stale states.
  - split formatted numeric value/unit; add semantic state dot for online binary cards; render
    live ring with CSS conic gradient (no history); keep toggle/Open buttons and history dialog.
  - show compact age chip for stale instead of cue icon/amber wash; keep stale `statusAria` and
    `data-presentation` hooks.
  - sparkline shown for eligible numeric online cards (not `wide`) when `chartEnabled`; existing
    phone gate passes `chartEnabled=false` for non-Focus cards. Add area fill polygon from points.
  - preserve `.nh-tile-body`, `.nh-tile-label`, `.nh-tile-value` and value text so existing
    card/dialog/toggle specs remain meaningful.
- `frontend/src/components/home/QuietSections.vue`:
  - compute per-block stale count from device store, `presentationStatusOf`, `reportFreshness` and
    `quietIsStale` with shared `useNow`; render `N stale` badge in header.
  - replace `.q-focus-btn` with a stretched transparent header button labelled
    `Focus <section title>`; keep the real `h2`/ARIA labelling, add visible focus and hover
    affordance; content is pointer-transparent so the overlay receives clicks without nesting.
  - preserve `focus` emit and existing tests that locate the Focus button by name.
- `frontend/package.json`: MINOR bump `3.39.0` → `3.40.0` (new user-visible Home capability).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks record user-approved scope and resolved cache/HA questions. | PASS | PASS (artifacts updated) |
| NH-02 | Presentation-only; quick toggles, commands, pending/confirmation, automation inputs untouched. | PASS | PASS |
| NH-03 | No new endpoints/auth/persistence; card reads existing store and bounded history queue. | PASS | PASS |
| NH-04 | No backend/HTTP/WS contract change; existing `resolution: '1h'` consumer only; pure helpers keep domain boundary. | PASS | PASS |
| NH-05 | Domain/composable tests, updated Playwright Home/EntityTile coverage, lint/build/type-check/e2e planned. | PASS | PASS (results recorded) |
| NH-06 | Missing/stale/offline never become zero or fake trends; stale age preserves last-known value and status wording; history failures degrade value-only. No storage change; PATCH/minor version handled per policy. | PASS | PASS |
| FE-01 | Presentation in existing components; shared pure rules in domain, lease in existing composable. | PASS | PASS |
| FE-02 | No payload shape change; existing decoded history series consumed; `1h` already typed/validated. | PASS | PASS |
| FE-03 | Online check prevents stale/offline rings/charts; empty/single-point history stays value-only; controls unchanged. | PASS | PASS |
| FE-04 | Header trigger has accessible name, keyboard focus and visible focus; status has text/aria not colour alone; responsive/theme checks planned. | PASS | PASS |
| FE-05 | No secrets, HTML or persistence added. | PASS | PASS |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP or persistence changes. The only observable network change is that existing
Home sparkline requests upgrade `resolution` from `auto` to `1h` (24 hourly points for 24 h) and are
limited to eligible Power/Temperature cards. Backend already accepts `1h`, chooses hourly rollups
when covered, and falls back to raw otherwise. Rollback is a frontend revert.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01 | `QuietReadingCard.vue`, `home.spec.ts` | Playwright theme/surface assertions in Home geometry test | PASS: Home theme-tinted surface sweep (Fleece light/dark, Graphite dark, Ember dark) |
| FR-02 / AC-02 | `quietReading.ts`, `QuietReadingCard.vue`, domain + Home/EntityTile specs | Ring unit tests + browser ring/no-history assertions | PASS: domain unit tests + new Option 1 Playwright (72%/69%, no ring on stale) |
| FR-03 / AC-03 | `quietReading.ts`, `QuietReadingCard.vue`, domain + binary card browser assertions | Binary state dot/tint and existing quick toggle tests | PASS: domain binary tone tests + Option 1/EntityTile browser toggles/dots |
| FR-04 / AC-04–AC-06 | `useQuietSparkline.ts`, `QuietReadingCard.vue`, composable + Home specs | Unit request-resolution/visibility tests; Playwright request filtering/count/resolution and phone no-fetch | PASS: composable hidden/visible/no-target/failure tests; Option 1 exactly 2 hourly 24 h requests; stale-online and phone make none |
| FR-05 / AC-07–AC-08 | `quietReading.ts`, `QuietReadingCard.vue`, `QuietSections.vue`, EntityTile/Home specs | Stale age chip, neutral surface, section badge count assertions | PASS: EntityTile stale/dark/long-label + Option 1 neutral stale cards, `3 stale` badge and no stale ring/chart |
| FR-06 / AC-09–AC-10 | `QuietSections.vue`, `home.spec.ts` | Playwright click header/keyboard focus + no focus button assertion | PASS: desktop + mobile header click, keyboard Enter, `.q-focus-btn` count 0 |
| NFR-01 / NFR-02 / SC-01 | all above | Home desktop/mobile geometry, theme sweep, lint/build/type-check e2e | PASS: desktop 33/33 + mobile 14/14 Home/EntityTile, responsive Option 1 checks; physical tablet soak unrun |

## Debt, risks, exceptions

- Existing Home browser specs must be updated where Option 1 intentionally supersedes the old D2
  amber stale wash/stale cue expectations; no new visual regressions are waived.
- Rings rely on semantic names (Brightness/Humidity) and live finite values only; no comfort
  thresholds are invented.
- Sparkline history remains a bounded local rollup read; no backend cache is introduced because
  hourly rollups make the measured 24 h cost negligible.
- No approved exceptions.

## Completion

Planned: focused Jest suites (domain/home, composable), lint, build, `type-check:e2e`,
`build:e2e`, desktop and mobile Playwright Home/EntityTile coverage (plus affected shared specs).
Record actual commands/results in `tasks.md`; unrun checks listed with cause.
