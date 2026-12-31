# Spec: Dense device control cards

ID: 164 | Status: Draft | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

All devices → Cards is a control surface: operators use it to switch and adjust devices without
opening settings. On phones the cards are visually bulky — large header/footer chrome and pill
chips add height around the readings. Summary/collapse mocks that hid readings were rejected
because every sensor and control must remain on the card.

In scope (selected Suggestion 1 — dense control card):

- Keep every reading row and every control visible on the card; no collapse, “+N more”, or metric
  summary hiding.
- Tighten device-card header (smaller icon/padding/type), use a quieter inline metadata line in
  the footer instead of chip pills, and use denser rows for read-only readings.
- Keep actionable rows at a comfortable touch height (switch/text/number/button/choice rows >=44px;
  slider ranges stay 44px) and preserve command, pending, keyboard and status behaviour.
- Leave the metric-tile hybrid layout (Suggestion 2) out of scope.

## Scenarios and acceptance

### US-01 — Dense control cards keep all readings and controls (priority P1)

Independent verification: Playwright `DeviceDashboard.spec.ts` and `DevicesLens.spec.ts`.

- AC-01: Read-only rows in `.nh-dcard` use the dense row style (<=40px at 390/1280 widths) while
  every measurement row remains rendered; no readings are removed.
- AC-02: Actionable rows keep a comfortable touch target (>=44px) and slider inputs stay >=44px;
  existing command/pending/confirmation tests remain unchanged and passing.
- AC-03: The card footer renders one quiet inline metadata line (protocol, link, power, updated)
  with no pill chips in the footer and a footer height under 38px; status chips in the card header
  and offline/disabled/unknown overlays remain unchanged.

## Assumptions and resolved questions

- **Resolved:** Maintainer selected **Suggestion 1 only** for this change; Suggestion 2 (hybrid
  metric tiles) is not included.
- **Resolved:** Device cards must not hide readings or controls; the existing header link and all
  inline controls remain available.
