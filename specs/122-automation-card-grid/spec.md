# Spec: Automation list compact card grid

ID: 122 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-15
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The automations list spans the full content width, so each row has a long trigger
sentence on the left and a small control cluster far to the right with a large empty
area between them. The text is hard to scan and the page looks empty at wide
viewports, especially with only a few automations. The previous responsive-card
layout (spec 121) fixed stacking and touch targets, but kept the single wide row.

In scope:

- Turn the automations list into compact cards in a left-aligned grid inside a
  `72rem` content column that matches the Settings/Home reading-width convention.
- Show a terse `WHEN` / `THEN` summary on each card instead of the long single
  sentence; keep the existing full sentence helper for the editor.
- Remove the description line from cards while keeping description searchable and
  editable.
- Handle many automations: show search and a result count when there are more than
  four automations, use a balanced two-column grid for small lists, and let larger
  lists auto-fill additional columns from the same left-aligned column.
- Keep every action on the card on mobile and narrow screens; no list/detail
  drill-down screen.

Out of scope:

- Automation execution, enable/run payloads, run-history/clear semantics, exports
  and backend/API/WS contracts.
- Changing the automation editor or creator layouts.
- Split-pane/master-detail layout (rejected: mobile would need an extra,
  low-value selection screen).

## Scenarios and acceptance

### US-01 — Automations are scannable and balanced on desktop (P1)

Independent verification: Playwright `automations.spec.ts` and visual review.

- AC-01: Given a desktop viewport with four or fewer automations, when the list
  loads, then cards sit in a left-aligned two-column grid whose left edge aligns
  with the page title, the page header/actions remain full-width like other pages,
  and there is no horizontal page overflow.
- AC-02: Given an automation card, when it is rendered, then it shows the device
  icon, name, visible On/Off label and toggle, a compact `WHEN` row and `THEN` row,
  and metadata/history/overflow actions; it does not show the description line; the
  long full-sentence summary is not rendered in the list.
- AC-03: Given a card whose `THEN` text is long, when the card is narrow, then the
  text wraps inside the card rather than being clipped or overflowing.

### US-02 — Many automations remain findable and balanced (P1)

Independent verification: Playwright responsive test with seeded synthetic
automations plus Jest domain helper tests.

- AC-04: Given more than four automations, when the list is shown, then a search
  input and live result count are visible, the grid uses `auto-fill` columns with
  a minimum card width so wide layouts show three columns at the `72rem` column,
  and filtering does not stretch matching cards to full width.
- AC-05: Given a search that matches no automations, then the existing no-match
  empty state appears and the search/count remain usable; clearing the query
  restores all matching cards.

### US-03 — Mobile and keyboard/touch behavior stay complete (P1)

Independent verification: Playwright automations layout test at 320/390/1280 px,
existing axe/layout sweep, and manual keyboard focus check.

- AC-06: Given a phone-width viewport, when the list loads, then cards are a single
  column with all controls inline (toggle, Run where available, overflow menu),
  no horizontal overflow, toggle proportions preserved, and coarse-pointer
  Run/overflow actions keep at least a 44×44 px hit area.
- AC-07: Given an unready automation, then the card retains its status chip/issue,
  has no enable switch or Run button, and still exposes the existing actions/menu
  and editor link.
- AC-08: Given keyboard or screen-reader use, then the automation name link, toggle
  name, Run button, history button and overflow menu keep their existing
  accessible names/roles and visible focus; state is not conveyed by color alone
  (visible On/Off label and status text remain).

## Requirements and success

- FR-01: `AutomationList.vue` MUST render cards in a `.nh-auto-list` grid within a
  left-aligned `max-width: 72rem` content wrapper, keeping `UiPageHeader` full-width.
  Acceptance: AC-01.
- FR-02: Each card MUST render the icon/name, `.nh-auto-enable` with visible On/Off
  and toggle, compact WHEN/THEN rows, metadata (status/scheduled/run history/more
  triggers), Run and overflow actions; descriptions MUST NOT be rendered on cards.
  Acceptance: AC-02, AC-07.
- FR-03: A new pure `describeTriggerParts` helper in `domain/automation.ts` MUST
  provide compact `when`/`then` text for device, sun, condition, notify, step and
  preset actions; `describeTrigger` MUST remain unchanged for the editor.
  Acceptance: AC-02, AC-03.
- FR-04: The grid MUST use two columns for up to four automations and auto-fill
  columns (`minmax(min(100%, 20rem), 1fr)`) above four; a toolbar with search and a
  live count MUST appear only above four; search filtering MUST keep card width
  stable (auto-fill, not auto-fit). Acceptance: AC-04, AC-05.
- FR-05: Below the narrow breakpoint cards MUST collapse to one column with all
  controls inline; coarse-pointer hit targets and existing selectors/names MUST be
  preserved. Acceptance: AC-06, AC-08.
- NFR-01: No horizontal overflow at 320, 390, 768, 1280 and wide desktop widths;
  cards stay within the `72rem` column; no new dependency, theme token, or styling
  library.
- NFR-02: No contract, state, persistence, execution or payload changes. Existing
  Jest/Playwright behavior remains valid except assertions intentionally updated
  for the card grid.
- SC-01: Responsive Playwright checks pass for phone and desktop geometries, and
  list/history/orphan/Run flows continue to pass.

## Entities and external interfaces

`Automation`, `AutomationRunSummary`, run-history dialog and trigger services are
unchanged. Existing selectors `.nh-auto`, `.nh-auto-name`, `.nh-auto-body`,
`.nh-auto-side`, `.nh-auto-meta`, `.nh-auto-enable`, `.nh-auto-actions`,
`.nh-auto-more` and accessible names remain for consumers/tests where practical;
the internal card structure moves from a row to header/flow/footer sections.
`describeTrigger` remains available to the editor; `describeTriggerParts` is a new
pure domain export used by the list.

## Questions and assumptions

- Q-01 (resolved with owner): Use card grid D, not the split/detail view C or the
  full-width table E. D keeps one screen on mobile and fills the column with cards.
- Q-02 (resolved): Descriptions are omitted from cards; they remain searchable and
  visible in the editor.
- Q-03 (resolved): Keep the existing visible On/Off label and accessible names;
  card controls stay inline on mobile.
- Assumption: `72rem` matches the Settings two-column footprint (~71.2rem) and
  other narrower pages use left-aligned body widths; keeping the header full-width
  matches Home/Settings/Logs/Integrations.
