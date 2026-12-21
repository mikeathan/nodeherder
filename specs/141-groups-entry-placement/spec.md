# Spec: Single contextual entry point for device group management

ID: 141 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-21
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Spec 140 added a **Groups** button to both the Home page header (visible on the
Rooms, All devices and Needs a look lenses when not editing) and the All devices
lens toolbar. On the All devices lens the same control therefore appears twice,
and on Home views a device-configuration action sits in the presentation header
even though Home is a curated view and group management is configuration.

Observed in `frontend/src/components/home/GroupDashboard.vue` (header action) and
`frontend/src/components/home/DevicesLens.vue` (lens toolbar). The management
dialog itself and its save/filter behavior are unchanged.

In scope: remove the duplicate/Home-header Groups entry and keep one contextual
entry in the All devices lens toolbar, with regression coverage. Out of scope:
changing the Groups dialog, group model/API, Home area binding behavior, or
adding a new settings section.

## Scenarios and acceptance

### US-01 — One clear entry point for managing groups (priority P1)

Independent verification: `frontend/e2e/DeviceGroupsDialog.spec.ts` and existing
Home/Devices lens browser suites.

- AC-01: Given the Home page is on the Rooms or Needs a look lens, when the
  header renders, then no Groups button is shown there.
- AC-02: Given the Home page is on the All devices lens, when the toolbar
  renders, then exactly one Groups button is present and opens the Groups dialog.
- AC-03: Given a Home area is created, renamed or deleted and tied to a group,
  when the user opens All devices and manages groups, then the existing unified
  Home/group behavior still works.
- AC-04: Given a narrow mobile viewport, when All devices renders, then the
  single Groups control remains reachable without horizontal overflow.

## Requirements and success

- FR-01: The Groups management entry MUST appear only in the All devices lens
  toolbar; the Home page header MUST NOT render a Groups button; acceptance:
  AC-01, AC-02.
- FR-02: Opening the Groups dialog from All devices MUST preserve existing
  create/assign/rename/reorder/delete and Home binding behavior; acceptance:
  AC-03.
- NFR-01: The changed layout MUST keep accessible names, keyboard operation and
  no horizontal overflow at 390 px; acceptance: AC-04.
- SC-01: Browser verification reports zero Groups buttons on Rooms/Needs a look,
  one on All devices, and all affected group dialog scenarios passing.

## Entities and external interfaces

No API, WebSocket, persistence, or group contract changes. `DevicesLens` keeps
emitting `manage-groups` to `GroupDashboard`, which owns the shared dialog.

## Questions and assumptions

- Q1 — Where should the single entry live? Resolved: keep it in the All devices
  lens toolbar next to the device filters it configures; remove the global Home
  header button so configuration stays out of presentation views.
- Assumption: users reach group configuration from All devices, where both the
  Group filter and group-aware device inventory are visible.
