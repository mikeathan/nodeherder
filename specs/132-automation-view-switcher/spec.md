# Spec: Automation view switcher (Cards, List, Compact)

ID: 132 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-20
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The Automations screen (spec 122) has one presentation: a compact card grid. A
household with many automations, or with long trigger/action summaries, cannot
choose a reading style that fits the task. A plain table would be accurate but
visually dull; each view should feel intentionally designed and keep every
install action close at hand.

In scope:

- Add an always-available, keyboard-accessible view switcher on the Automations
  screen with three styles: **Cards** (existing compact grid), **List** (roomy
  flow rows) and **Compact** (dense scan rows).
- Store the selected view in the URL query (`?view=list`, `?view=compact`), so
  reloads, shared links and existing browser history entries are reactive and
  reproducible. Switching views replaces the current entry instead of flooding
  Back history with presentation changes.
- Preserve search, live count, sorting, metadata, run history, Run, On/Off,
  overflow actions, delete confirmation and unready presentation in every view.
- Responsive, touch-friendly layout at phone, tablet and desktop widths, with a
  subtle view-change transition that respects reduced motion.
- Stable column alignment across rows: identity/name, flow start, On/Off switch,
  Run slot and overflow menu line up vertically even when some rows have no Run
  button; phone rows stack flow steps into paired label/value lines.

Out of scope:

- Automation execution, enable/run payloads, run-history semantics, exports,
  search matching, sorting and backend/API/WS contracts.
- Browser-local persistence outside the URL, drag-and-drop reordering, grouping
  or editing the automation editor/creator.

## Scenarios and acceptance

### US-01 — Swap presentation styles without losing context (P1)

Independent verification: Jest domain tests for URL parsing/serialisation and
Playwright `automations.spec.ts` view-switcher coverage.

- AC-01: Given the Automations screen with at least one automation and no query,
  then the switcher is visible with Cards selected and the existing card grid is
  rendered; the switcher is present even with four or fewer automations.
- AC-02: Given the switcher, when the user selects List or Compact, then the list
  updates immediately to that presentation, `aria-pressed` moves to that option,
  the URL gains `view=list` or `view=compact`, and unrelated query keys survive.
- AC-03: Given a URL, reload or history entry containing `?view=list` or
  `?view=compact`, when the page is shown, then the matching presentation is
  rendered; an unsupported `view` value falls back to Cards without breaking the
  screen.
- AC-04: Given an active search query, when the view changes, then the query,
  filtered result set and live count remain unchanged.
- AC-05: Selecting Cards removes the default `view` query parameter rather than
  leaving a redundant `?view=cards`.

### US-02 — Cards stay unchanged and complete (P1)

Independent verification: existing Playwright card-grid coverage.

- AC-06: Given Cards view, then the spec 122 two-column / auto-fill grid,
  WHEN/THEN rows, visible On/Off label, metadata, Run and overflow actions keep
  their existing selectors and behavior; descriptions remain omitted.

### US-03 — List view is a readable flow, not a plain table (P1)

Independent verification: Playwright view-switcher test at 390 px and 1280+ px,
plus visual review in light/dark themes.

- AC-07: Given List view, then each automation is a full-width flow lane with an
  accent rail, icon, name, visible On/Off label and toggle, an inline
  `WHEN → THEN` flow (two labelled step cards joined by an arrow), metadata and
  actions. It is not rendered as a generic table row.
- AC-08: Given a long WHEN/THEN summary, when the lane narrows, then the text
  wraps inside its step card without clipping or horizontal page overflow.
- AC-09: Given an unready automation, then List view shows its status chip and
  issue, hides the enable switch and Run action and keeps the menu/editor link.

### US-04 — Compact view keeps many automations scannable (P1)

Independent verification: Playwright view-switcher test with the seeded many
automations plus phone/desktop geometry assertions.

- AC-10: Given Compact view, then rows sit in one bordered surface shell with
  hairline separators, showing icon, name, a compact `WHEN → THEN` flow, metadata,
  On/Off toggle and actions; descriptions remain omitted.
- AC-11: Given a narrow viewport, then Compact rows wrap their flow beneath the
  identity/controls instead of overflowing or hiding actions.
- AC-12: Given any view, then editor links, toggle names, Run, history button,
  overflow menu and all action labels keep their existing accessible names, and
  no state is conveyed by color alone (visible On/Off and text labels remain).

### US-05 — Responsive and polished motion (P1)

Independent verification: Playwright 320/390/768/1280 px checks and code review.

- AC-13: At 320, 390, 768 and 1280 px there is no horizontal page overflow in any
  view; cards remain single-column on phones; the switcher stays usable.
- AC-14: View switch buttons have visible focus, at least a 44 px coarse-pointer
  target, and the view transition is subtle and disabled under reduced motion.

### US-06 — Rows and in-row controls stay aligned (P1)

Independent verification: Playwright 1280/360 px column-edge assertions and
screenshots.

- AC-15: Given List or Compact view with a mix of single-trigger (Run present)
  and multi-trigger (no Run) automations at desktop width, then names, flow
  starts, On/Off switches, Run slots and overflow menus align vertically across
  rows; a row without Run reserves its column instead of shifting the switch or
  menu.
- AC-16: Given Compact view on a phone, then each WHEN/THEN label stays paired
  with its value, the two steps stack under the name with a downward connector,
  and the switch/Run/menu controls share one aligned footer row without overflow.

## Requirements and success

- FR-01: A pure `domain/automation-view.ts` module MUST define the supported
  values (`cards`, `list`, `compact`), default to `cards`, parse route queries
  safely and build a query that removes the default `view` key while preserving
  other keys. Acceptance: AC-02, AC-03, AC-05.
- FR-02: `AutomationList.vue` MUST derive the active view from the route query
  and update it via `router.replace`, keeping filtering and counts independent of
  the view. The toolbar/switcher MUST be shown whenever automations exist.
  Acceptance: AC-01..05.
- FR-03: Cards MUST retain existing structure, class hooks, styles and actions.
  Acceptance: AC-06.
- FR-04: List view MUST render the flow-lane structure described in AC-07..09,
  and Compact view the dense shell described in AC-10..12; both MUST use the same
  row model and shared enable/Run/overflow/meta controls as Cards.
  Acceptance: AC-07..12.
- FR-05: Shared view controls MUST use theme tokens only, accessible labels and
  visible focus, responsive wrapping and coarse-pointer target sizes. Motion MUST
  respect `prefers-reduced-motion`. Acceptance: AC-12..14.
- FR-06: List and Compact rows MUST share fixed alignment columns for identity,
  flow, enable switch, Run slot and overflow menu (reserving the Run slot when
  unavailable), and phone Compact MUST keep each step label with its value.
  Acceptance: AC-15, AC-16.
- NFR-01: No new dependency, backend/API/WS contract, store action or persistence
  format. Presentation state lives only in the URL query. Acceptance: existing
  suites remain valid.
- NFR-02: No horizontal overflow at 320, 390, 768 and 1280 px, and no loss of
  actions or information in any view. Acceptance: AC-08, AC-13.
- SC-01: New URL helper tests and Playwright view coverage pass alongside the
  existing automation, lint, type-check and build checks.

## Entities and external interfaces

No hub payload or type changes. `AutomationView` is a presentation-only union in
`domain/automation-view.ts`; the public URL query key is `view` with values
`list` and `compact` (default `cards` omitted). Existing automation row selectors
(`.nh-auto`, `.nh-auto-name`, `.nh-auto-enable`, `.nh-auto-flow`, `.nh-auto-meta`,
`.nh-auto-actions`, `.nh-auto-more`) and accessible names remain.

## Questions and assumptions

- Q-01 (assumed): URL query is preferable to hidden browser storage here because
  it makes the view shareable, reloadable and consistent across navigation,
  matching the Devices lens precedent.
- Q-02 (assumed): Three views balance choice and clutter: Cards, List, Compact.
- Assumption: The existing `72rem` content column and shared Vue/token primitives
  remain the visual foundation; no new icon or styling library is needed.
