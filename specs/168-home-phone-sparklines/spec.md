# Spec: Show Quiet card sparklines on phone Home

ID: 168 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2026-12-31
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

Phone Home (≤560 px) hides all Quiet card sparklines to keep the two-column grid compact. The
operator now wants eligible cards to show the same sparklines on phone Home as desktop, accepting
slightly taller chart rows. Keep two-column widths, card controls, stale footers, offline/disabled
handling, 24 h hourly history, 15-minute visible refresh and hidden-tab suppression unchanged.

Out of scope: backend/API/storage/cache changes, card-width/column changes, new chart sensors,
or changing non-phone layouts. Version bumps MINOR `3.41.0` → `3.42.0` for the added user-visible
phone capability.

## Acceptance

- AC-01: At ≤560 px, fresh/starting/stale eligible numeric cards (Power/Temperature/Humidity/CO₂)
  render their existing sparkline below the value; cards without eligible readings or with
  offline/disabled states render no chart.
- AC-02: Phone Home requests history for visible eligible cards using the existing 1 h / 24 h
  bounded path (429 retry applies); hidden tabs still skip requests and Focus keeps charts.
- AC-03: Phone cards remain 1-column half-width (two-column grid), no horizontal overflow at
  320/390 px, non-chart cards/rows remain compact, and chart rows grow only as needed to fit.
- AC-04: Desktop/tablet layouts, card positions, interaction and accessibility behavior stay
  unchanged; existing tests/lint/build/type-check/browser checks stay green.
