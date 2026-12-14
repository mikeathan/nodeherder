# Spec: Automation operations polish, cleanup truth and accessibility

ID: 117 | Status: Implemented (local checks; maintainer review pending) | Owner: mikeathan | Updated: 2026-12-14
Constitution: 1.0.0 (proposed) | Components: both

## Problem, scope, exclusions

Persistent automation history (spec 115) is not yet easy to act on: the automation list
shows no last-run or failure state, operators can only clear one automation's history at a
time, and Settings → Data & cleanup still claims server history/log deletion is absent
even though Storage & retention and Logs & diagnostics now provide those actions. The
remaining frontend plan item FEUI-08 also has no automated accessibility gate.

In scope:

- Additive run-summary fields on automation inventory rows, live updates from
  `automationRun` frames, and a compact, keyboard-accessible row indicator that opens the
  existing history dialog.
- Add a protected, rate-limited HTTP action to clear all persisted automation history,
  broadcast convergence to open history views, and expose it in Settings → Data & cleanup
  with accurate scope/counts, confirmation and success/error feedback.
- Replace stale cleanup copy with working links to Storage & retention and Logs &
  diagnostics, and describe browser-local versus hub-side data accurately.
- Add `@axe-core/playwright` checks for the main routes (desktop) failing on serious or
  critical violations, and fix findings in touched layouts.

Out of scope:

- Changing run recording semantics, retention caps, history dialog design, or automation
  execution/feedback-loop behavior.
- Per-user authentication scopes/roles (descoped by spec 075) or scheduled deletion.
- Full WCAG certification or exhaustive audit of every modal/dialog state.

## Scenarios and acceptance

### US-01 — Run health is visible at a glance (P1)

Independent verification: Go automation/controller/API tests, Jest store/domain tests,
Playwright automations spec.

- AC-01: Given an automation with recorded runs, when the inventory is loaded, then its
  row includes an additive bounded summary (`total`, `failures`, `lastAt`, `lastOutcome`)
  only when runs exist; recipes without runs keep the existing payload shape.
- AC-02: Given failures exist, the automation row shows a `Failed N×` indicator with an
  accessible name describing the failure count; clicking it opens the existing history
  dialog. A successful-only automation may show a subtle last-run state without adding a
  failure alarm.
- AC-03: Given a live `automationRun` frame while the history dialog is closed, then the
  row summary updates without accumulating full records; clearing one automation or all
  history resets the summary.

### US-02 — Clear all automation history safely (P1)

Independent verification: Go RunHistory/API/controller tests, Jest store tests, Playwright
cleanup flow.

- AC-04: Given an authenticated caller posts `POST /api/automations/history/clear`, then
  the rate-limited action removes all retained run records, returns `{runs, automations}`,
  broadcasts `automationHistoryCleared` with generations for open views, and leaves every
  automation recipe/enabled state unchanged.
- AC-05: Given unauthenticated access, the route returns 401; repeat calls within the
  window return 429; unavailable/failed clearing returns a bounded error without leaking
  paths or internals.
- AC-06: Given Settings → Data & cleanup, then an operator sees browser-local controls and
  a Hub maintenance card showing saved run count/automations, confirms the exact scope,
  receives a count-based success message or inline error, and can follow links to Storage
  & retention and Logs & diagnostics. Offline/busy states disable the action.

### US-03 — Main routes have an automated accessibility gate (P2)

Independent verification: Playwright layout/a11y spec on desktop.

- AC-07: Given the main authenticated routes (overview, group dashboard, device dashboard,
  device list, device page, automations, editor, creator, assistant, settings sections,
  logs, panel), an axe scan fails the test on serious or critical violations only, without
  false failures from color contrast or third-party canvas internals that are triaged and
  documented.
- AC-08: The new cleanup card and automation row indicators meet keyboard/name/focus and
  mobile no-overflow requirements.

## Requirements and success

- FR-01: `RunHistory` exposes a bounded summary (total, failures, last timestamp/outcome),
  an all-clear snapshot returning removed counts and per-automation generations, and the
  engine/inventory serialises `run` additively. Acceptance: AC-01..03.
- FR-02: Add protected rate-limited `POST /api/automations/history/clear` and WS
  `automationHistoryCleared` broadcast; update frontend automation state/summary and the
  cleanup UI. Acceptance: AC-02..06.
- FR-03: Replace stale cleanup copy with accurate browser/hub scope, links, and a
  confirmed clear-all operation. Acceptance: AC-06, AC-08.
- FR-04: Add `@axe-core/playwright` dependency and desktop axe checks for main routes;
  document triage/exclusions if any. Acceptance: AC-07.
- NFR-01: No history schema migration; summary is derived from retained in-memory records;
  clear-all persistence uses existing reset path and remains bounded.
- NFR-02: No new data exposure: summary contains only counts and timestamps; clear-all is
  authenticated/rate-limited and returns counts only.
- SC-01: Go race/tests, Jest, build/type-check/lint, Playwright automations/settings/layout
  (desktop+mobile) and axe reports pass; unrun checks recorded.

## Entities and external interfaces

- Inventory additive field `run?: { total, failures, lastAt?, lastOutcome }`.
- Route `POST /api/automations/history/clear` protected; success
  `{ runs: number, automations: number }`; errors `429`/`500`/`503`.
- WS event `automationHistoryCleared`: `{ runs, automations, generations?: Record<string, number> }`,
  broadcast to every tab after a successful clear; open history views clear locally.

## Questions and assumptions

- Q-01 (resolved): Use an HTTP maintenance route (like storage/history purge) rather than
  another WS request so the Settings UI awaits a confirmed response and shows exact counts.
- Q-02 (resolved): Summary counts retained records/newest outcome; no unbounded history is
  sent with inventory.
- Assumption: Providers/routes use the existing session/bearer middleware; no new auth
  scope is introduced.
