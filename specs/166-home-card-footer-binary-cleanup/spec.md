# Spec: Home card footer age, cleaner group headers and binary readouts

ID: 166 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

Follow-up to merged spec 165. The top-right stale age chip adds visual noise to card headers,
section headers retain redundant stale/count affordances, and active safety cards render a
confusing `Open` alert button that squeezes state text (for example `Leak` becomes `L`). This work
changes only those three behaviours; card grid, sizes, positions, headings and other visuals stay
unchanged.

In scope:

- Move the stale age from the card header to a muted bottom-left footer line (`clock + age`, no
  pill) on stale/not-reporting cards only; fresh cards have no footer. Header stays clean; starting
  cue and existing status semantics remain.
- Remove the section-level `N stale` badge and the chevron hint from Quiet section headers. The
  header remains the same clickable Focus trigger.
- Remove the redundant active-alert `Open` button from Quiet cards; the whole card still opens the
  reading dialog. Audit binary display labels: keep concise labels for every known semantic,
  including Gas and Water leak alarm, and keep unknown values muted without a state dot.
- Keep layout, card positions, grid spans, headers, controls, history/ring/sparkline behaviour and
  all unrelated surfaces unchanged.

Out of scope: card style/layout changes, moving controls, new metrics/history queries, backend or
contract changes, redesigning section headers beyond removing the two right-side elements, or
changing device state rules.

## Scenarios and acceptance

### US-01 — Stale age lives in the card footer (priority P1)

Independent verification: `frontend/e2e/EntityTile.spec.ts`, `frontend/e2e/home.spec.ts`.

- AC-01: Stale/not-reporting Quiet cards show a muted clock + age line at the bottom-left with no
  pill/background; the card header shows no age chip.
- AC-02: Fresh online cards show no footer; stale cards remain neutral and keep accessible `Stale`
  status and existing click/toggle behaviour.

### US-02 — Section headers lose the stale badge and chevron (priority P1)

Independent verification: `frontend/e2e/home.spec.ts`.

- AC-03: Quiet section headers render no `.q-stale-badge` and no chevron hint; section title,
  count, icon and click/keyboard Focus trigger remain unchanged.

### US-03 — Binary states stay readable and unambiguous (priority P1)

Independent verification: `frontend/src/__tests__/domain/exposes.test.ts`,
`frontend/e2e/EntityTile.spec.ts`, `frontend/e2e/home.spec.ts`.

- AC-04: No `Open` alert button is rendered on active safety cards; the full state value (for
  example `Leak`) remains visible and the card still opens details.
- AC-05: Binary labels cover all supported semantics: Contact Open/Closed; Presence and Occupancy
  Detected/Clear; Smoke and Gas Detected/Clear; Water leak and Water leak alarm Leak/Dry; Alarm
  Sounding/Silent; Device fault Fault/OK; Tamper Tampered/OK; Battery low Low/OK; Test
  Testing/Idle; State On/Off. Unknown values remain muted with no dot.

## Requirements and success

- FR-01: Move stale age to footer; no global card/layout changes. Acceptance: AC-01, AC-02.
- FR-02: Remove section stale badge and chevron only. Acceptance: AC-03.
- FR-03: Remove Open button and complete binary labels/unknown handling. Acceptance: AC-04, AC-05.
- NFR-01: No new requests, writes, tokens or layout rules outside the touched elements; axe
  accessibility checks remain green in light/dark and desktop/mobile; no horizontal overflow.

## Questions and assumptions

- **Resolved (maintainer):** Footer option C selected; fresh cards legitimately have no age; only
  the three listed changes are requested; no broader layout/positioning changes.
- **Accepted layout effect:** the footer adds one compact line to stale cards, so auto-sized grid
  rows can grow to fit it; card spans, relative content positions and all other cards are
  unchanged. Geometry tests cover compact and wide-role footer placement.
