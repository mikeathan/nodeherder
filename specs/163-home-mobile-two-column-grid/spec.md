# Spec: Home mobile two-column card grid

ID: 163 | Status: Draft | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

On phone widths, `QuietSectionCards` forces every Home card to span all 12 grid columns and one
row. That stacks 86–92px cards one per row as oversized full-width tiles with large empty areas,
instead of the compact tile rhythm used on the rest of Home and in Focus. The mobile layout should
show two compact cards per row again.

In scope:

- Read-only Home Quiet Grid at phone widths (≤560px): two-column layout matching the existing
  Focus mobile grid.
- Every section card (compact, status, safety, tall, featured, wide and integration) uses the
  compact 1×1 tile form and spans one column; featured charts are hidden on Home phones (Focus
  keeps the full role form). Standalone card blocks span full width.
- Regression coverage for the mobile grid and existing desktop/tablet layouts.

Out of scope:

- Edit layout mobile layout (its row-style EntityTiles remain full width and usable).
- Changing desktop/tablet column rules, Focus layout, or card content/typography.

## Scenarios and acceptance

### US-01 — Phone Home keeps compact two-column tiles (priority P1)

Independent verification: Playwright `home.spec.ts` mobile + desktop.

- AC-01: At 390px width a Home section's `.q-grid` has two columns; every section card (including
  featured/tall/wide roles and integration tiles) spans one column with compact height, and at
  least two cards share a row. No section card becomes a full-width oversized Power/card tile.
- AC-02: Standalone card blocks and presence/overview cards still span full width; Focus retains
  the featured chart/full role form in its two-column mobile grid.
- AC-03: Edit layout remains full-width and desktop/tablet grids are unchanged (featured is half
  width on the 12-column grid, not full width). Phone Home does not request hidden featured
  sparkline history until the desktop grid or Focus renders the chart. Long integration tags
  ellipsize inside half-width tiles without overflow at 320px.

## Assumptions and resolved questions

- **Resolved:** The mobile regression is the forced `span 12` rule in `QuietSectionCards`; restoring
  a two-column Quiet Grid (matching Focus mobile) is the intended compact phone layout.
