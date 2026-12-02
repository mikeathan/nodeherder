# Spec: Panel device access

ID: 073 | Status: Implemented (direction B selected) | Owner: engineering | Updated: 2026-12-02
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Panel mode is a wall control surface. Its card (`components/panel/PanelButton.vue`) renders a
`button` when the device has a writable state and a `RouterLink` only when it does not. A light,
plug or radiator therefore toggles on tap but has **no way to open its device page**; a read-only
sensor does. Online is inferred from the value, not stated. At 2 m, a hidden gesture or a small
link would not fix that.

Observed 2026-12-02:

- `PanelButton.vue`: writable devices → `<button>` toggles; non-writable → `<RouterLink>` to the
  device page. The existing browser test (`e2e/PanelButton.spec.ts`) asserts the toggle only.
- Panel cards are 9.5 rem (8 rem on narrow screens); rooms use a 10.5 rem minimum grid. Targets are
  already wall-sized, so an added action must not shrink them.
- Night mode currently hides the dial and shows two columns of essentials; any detail action must
  remain usable there.
- `/devicepage/:id` already exists and is reachable from Home/Devices. Panel does not need a second
  device model.

**Goal:** every device card has a discoverable, wall-sized path to details while the common
toggle stays one tap. Details should stay usable inside the kiosk, with the full device page as an
escape hatch.

**In scope:** `PanelButton` interaction, an optional panel detail sheet, a room device-list view,
device-page navigation, offline/last-known handling, night and keyboard use, tests.

**Out of scope:** device commands, freshness/availability semantics, panel essentials/night tuning,
Home/Devices layout, backend or protocol changes.

## Scenarios and acceptance

Direction B is selected (Q-01): card body opens a panel-native sheet; a dedicated power control toggles. Acceptance is written for B and notes where A/C differ.

### US-01 — Open a controllable device (P1)

Independent verification: browser case with a real mock light; no command on open.

- AC-01: Given a writable light/plug/radiator, when the user activates its details action, then a
  panel detail view opens without sending a device command.
- AC-02: Given a read-only sensor, then the whole card continues to open details (no toggle is
  invented).
- AC-03: Given the detail view, then “Open full device” reaches `/devicepage/:id` and Back returns
  to the same panel room.
- AC-04: Given the panel card is offline, then details still open, last-known values remain
  visible, and controls are disabled.

### US-02 — Keep one-tap control (P1)

- AC-05: Given a writable card, when the user taps its power control, then exactly one command is
  sent through the existing path and the card keeps its pending/confirmed behaviour.
- AC-06: Given the card body, then it opens details without sending commands; the power control is
  a separate, labelled target (not nested inside the open button).
- AC-07: Given the room, then the body toggle and details action are distinguishable at a glance
  (status text/icon + “Details”), not only by hover.

### US-03 — Online/offline is explicit (P2)

- AC-08: Given any panel card, then Online/Offline is shown as dot + text, not by opacity alone.
- AC-09: Given the hub link is down, then details open with “Paused/Offline”, controls disabled and
  no command is attempted.
- AC-10: Given night mode, then the details action follows the night layout and keeps its
  accessible name.

### US-04 — Room list for busy rooms (P2, C)

- AC-11: Given C is enabled, then a room has Controls/Devices views; the Controls view is unchanged
  and the Devices view rows are ≥64 px and open the same detail view.
- AC-12: Given C is not enabled, then no extra mode or empty tab is added.

### US-05 — Accessibility and tests (P1)

- AC-13: Given keyboard-only use, then both toggle and details are reachable in order with visible
  focus; the sheet traps focus and Escape closes it.
- AC-14: Given 1024/1280/1920 widths, then no horizontal page scroll and cards keep their minimum
  targets; the sheet is responsive on 390 px.
- AC-15: Given the existing panel/panel-button suites, then command counts, pending state and
  night/essentials behaviour remain unchanged; new cases cover open/no-command and Back.

## Requirements and success

- FR-01: MUST expose a details action for every device card; AC-01–04.
- FR-02: MUST preserve one-command tap semantics; AC-05–07.
- FR-03: MUST show online/offline explicitly and pause controls safely; AC-08–10.
- FR-04: SHOULD provide a room device list when a room exceeds a configurable threshold; AC-11–12.
- FR-05: MUST keep the kiosk keyboard/touch/night behaviour; AC-13–15.
- NFR-01: Details MUST NOT add a subscription, polling loop or command path; it reuses the hub
  store and `useDeviceCommand`.
- NFR-02: MUST NOT shrink wall targets below 64 px or add a dependency.
- SC-01: Affected panel and panel-button browser suites pass with new cases; exact commands and
  results are recorded in the plan.

## Entities and external interfaces

No backend change. Panel detail reads the existing device store; commands use
`useDeviceCommand`. “Open full device” uses the existing `/devicepage/:id` route. No new storage
except an optional last-selected room/view (presentation only, existing panel key).

## Questions and assumptions

- **Q-01 (resolved 2026-12-02):** B — split control: card body opens the panel-native sheet, a
  dedicated power button toggles. Evidence: selection mocks (removed after the decision). A/C remain
  recorded alternatives; D is rejected.
- **Q-02:** should the default destination be a panel sheet or the full device page? The mocks use
  a sheet; the spec assumes sheet-first with an explicit full-page action.
- **Q-03:** should C be available in every room, or only above a device threshold? Assumption:
  only when a room has more than ~6 panel items.
- **Q-04:** should the details action appear at night? Assumption: yes, but within the essentials
  layout; verify with the panel night suite.


## Implementation result (2026-12-02)

Implemented B. The card body opens `PanelDeviceSheet`; a separate 3.25 rem power control toggles
the writable state through `useDeviceCommand`. The sheet shows online/offline state, last-known
values, one large primary control, brightness for lights, and “Open full device”. It is full width
on a 390 px screen, traps focus, closes on Escape/scrim, and returns focus to the opener. Offline
controls are disabled; opening details sends no command. Unknown availability is labelled
“Unknown” (not “Removed”), and offline/disabled sheets keep the last-known reading instead of
replacing it with the status word.
