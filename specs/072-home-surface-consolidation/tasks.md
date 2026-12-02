# Tasks: Home surface consolidation

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: implemented (review recorded)

Each task maps to requirement/acceptance IDs or a constitutional gate. Evidence is recorded only
after the check ran.

## 0 — Selection

- [x] T000 — Reviewed the mocks; selected **A · One Home, three lenses** on 2026-12-02. Recorded in
  [ADR-006](adr-006-home-surface-consolidation.md). IDs: US-01/FR-01.
- [x] T000b — Names confirmed: Home landing; “Needs a look” attention; Devices is a lens, not a nav
  item. IDs: AC-01/AC-15.

## 1 — Pulse and Overview removal

- [x] T001 — `HomePulse.vue` extracted from the Overview verdict; `overviewIssues`/`summarizeNetwork`
  unchanged. IDs: FR-03/AC-09/AC-10.
- [x] T002 — Pulse on Home Rooms/Devices with clear and issue states; Review opens and focuses the
  attention lens. IDs: AC-09/AC-18.
- [x] T003 — `HomeAttention.vue` owns the ranked list, health line and activity; no duplicate
  verdict (the pulse is hidden there). IDs: AC-04/AC-11.
- [x] T004 — `/overview` redirects to the attention lens; notification/deep links follow. IDs:
  AC-11/AC-12.

## 2 — One device inventory

- [x] T005 — `DevicesLens.vue` renders cards/table with `?layout=cards|table`; existing
  `filterDevices`/`sortDevices` reused. IDs: AC-05.
- [x] T006 — `status`, `q`, `protocol`, `power` are read from and written to the URL; reload keeps
  the layout. IDs: AC-06.
- [x] T007 — `/devicedashboard` → devices lens; `/devicelist` → devices lens + table, preserving
  filters. IDs: AC-08.
- [x] T008 — ESPHome add/manage and per-device actions live in the lens toolbar/rows. IDs: AC-07.

## 3 — One Home

- [x] T009 — `/groupdashboard` is the Home route with `/home` alias; lens validation defaults to
  Rooms. IDs: AC-01–03.
- [x] T010 — Rooms content and edit mode unchanged behind the lens. IDs: FR-01.
- [x] T011 — Tab semantics (`role=tab`, `aria-selected`, `aria-controls`), single `<h1>`, focus
  moves to the attention heading. IDs: AC-18.
- [x] T012 — Edit layout only in Rooms; Panel mode available from every lens; device actions only in
  Devices. IDs: AC-01/AC-07.
- [x] T013 — Navigation reduced to Home, Automations, Integrations, Assistant, Settings; Home stays
  active on device pages. IDs: AC-15/AC-16.
- [x] T014 — Start views migrate (`groupdashboard→home`, `devices→devices`,
  `devicelist→devices-table`, `overview→attention`, `panel/present→panel`); invalid/blocked storage
  falls back to Home. IDs: AC-21/AC-22.

## 4 — Panel mode

- [x] T015 — `/panel` kept without an alias; label “Panel mode” restored; sidebar Panel destination removed.
  IDs: AC-14/AC-16.
- [x] T016 — Panel mode carries a validated `returnTo` and exits to the originating Home lens, else
  Home. IDs: AC-13.
- [x] T017 — Night, essentials, status page and target sizes unchanged; panel suite green. IDs:
  AC-14.

## 5 — Mobile and verification

- [x] T018 — 320/390/768/1280 layout checks pass; no horizontal page scroll. IDs: AC-17/AC-20.
- [x] T019 — Tab/keyboard focus and reduced-motion paths covered by the existing panel/layout
  suites and new focus case. IDs: AC-18/AC-19.
- [x] T020 — Unit tests: lens/default-view migration and store behaviour; Jest 172 suites / 1133
  tests passed. IDs: FR-06/NFR-02.
- [x] T021 — Playwright updates: overview redirect, Home lens/table reload, devices, panel
  return-to-lens; desktop + mobile affected suites green. IDs: SC-01.
- [x] T022 — Lens switch makes 0 `/api` requests (manual Playwright check); build/lint/type-checks
  passed. IDs: NFR-01/NFR-03.
- [x] T023 — Plan/spec traceability updated with actual evidence; selection mocks were removed.
- [x] T024 — Removed the Home pulse banner after owner review; the Needs a look tab badge is the
  only Home-level status entry. Follow-up screenshots refreshed.
- [x] T025 — Mobile All devices: filters collapse behind a summary row, view toggle stays compact,
  and filtered deep links open the panel. IDs: AC-17; `DevicesLens.spec.ts` mobile cases pass.
