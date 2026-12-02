# Plan: Panel device access

Spec: [spec.md](spec.md) | Status: Implemented (direction B selected) |
Author: engineering | Updated: 2026-12-02
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A

## Context and design

### Current behavior

| Concern | Today | Evidence |
| --- | --- | --- |
| Writable card | Whole card is a `<button>`; tap toggles through `useDeviceCommand` | `PanelButton.vue` template, `e2e/PanelButton.spec.ts` |
| Read-only card | Whole card is a `<RouterLink>` to `/devicepage/:id` | `PanelButton.vue` |
| Online state | Shown as the value or “Offline”; no explicit status row | `PanelButton.vue` `text` |
| Card size | 9.5 rem (8 rem narrow), 10.5 rem grid minimum | `PanelButton.vue`, `PanelMode.vue` |
| Night | Two columns of essentials, no dial | `PanelMode.vue` `.hp.is-night` |
| Navigation | Device page exists and is reached from Home/Devices | router, `DevicePage.vue` |

The gap is access, not control: the wall surface has no route to a controllable device's detail.

### Selected direction: B · Split control

**B · Split control** plus a panel-native sheet was selected on 2026-12-02. Steps:

1. `PanelButton` becomes a card container with two actions:
   - a body button that opens details for every device,
   - a separate power button that toggles when the device has a writable state.
2. The body opens `PanelDeviceSheet` (new component) with status, one large primary control, and
   “Open full device” → `/devicepage/:id`.
3. Offline cards keep the details action; controls are disabled and last-known values labelled.
4. Optional **C · room device list**: add a Controls/Devices switch only when a room has more than
   six panel items; rows open the same sheet.

Alternatives (selection mocks removed after the decision):

- **A · Footer to details:** body toggles; a status footer opens details. Lower misfire risk but
  adds ~52 px per card.
- **C · Room device list:** controls unchanged; a list view opens details. Safest for busy rooms,
  one extra mode; deferred.
- **D · Hold:** tap toggles, hold 650 ms opens. Rejected: undiscoverable and inaccessible.

### Component and data flow

- `PanelButton` keeps `useDeviceCommand`; it must not own a second command implementation.
- `PanelDeviceSheet` reads `findDevice`/`statusOf` and sends through `useDeviceCommand`; it renders
  the same confirmed/pending semantics.
- “Open full device” uses the existing route; query/history returns to the panel room.
- Sheet open/close is presentation state; optional last room/view storage stays browser-only.
- No new subscription or polling: the sheet subscribes to the same reactive device.

### Accessibility and wall behaviour

- Card has two non-nested interactive targets; the footer is at least 52 px tall (the whole card
  remains ≥ 9.5 rem).
- Status is dot + text; offline commands disabled.
- Sheet traps focus, Escape closes, focus returns to the opener; hit targets ≥ 64 px for the
  primary control.
- Night keeps the footer/action; verify the two-column night grid.
- No gesture-only path is shipped.

## Constitution Check

Exploration only; no implementation evidence claimed.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 073 with ACs; Q-01 resolved to B | PASS (questions recorded) | PASS (selected) |
| NH-02 | Opening is read-only; toggles keep the same command/confirmed path; offline sends nothing | PASS | Pending tests |
| NH-03 | No new entry points/secrets; existing device store and route only | PASS | PASS |
| NH-04 | No backend/route contract change beyond existing device page; no dependency | PASS | PASS |
| NH-05 | Browser/panel suites + new open/no-command cases | PASS (plan) | Pending runs |
| NH-06 | Offline last-known state, no queued commands; Back returns to the room | PASS | Pending browser checks |
| FE-01 | Presentation in panel components; commands via existing composable | PASS | Pending |
| FE-02 | No API/WS handler change; same device objects | PASS | PASS |
| FE-03 | Offline/pending/confirmed states preserved | PASS | PASS (panel suite) |
| FE-04 | Two labelled targets, focus return, ≥64 px, night/mobile | PASS (design) | Pending keyboard/viewport |
| FE-05 | No secrets; optional room/view is presentation-only | PASS | PASS |

## Contracts, data, rollout

- No backend/HTTP/WS/MQTT/MCP change.
- `/devicepage/:id` remains the only detail route.
- Rollout: A is additive (card footer + sheet); C is optional and gated by a room threshold.
- Rollback: restore the single-button card; the sheet is removable without state migration.
- No compatibility break for existing panel room/status/night keys.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01–04 | `PanelButton.vue`, new `PanelDeviceSheet.vue` | Browser: body opens, no command; sensor opens; offline details; full-device link/Back | PASS |
| FR-02/AC-05–07 | `PanelButton.vue`, `useDeviceCommand` | PanelButton spec: one command, pending/confirmed, no command on open, focus return | PASS |
| FR-03/AC-08–10 | card/sheet CSS, store status | Online/offline row; disabled offline controls; night suite | PASS |
| FR-04/AC-11–12 | C deferred; not implemented | No extra mode added | N/A (C not selected) |
| FR-05/AC-13–15 | sheet/card CSS, panel suites | 390/1280 panel + sheet, focus/Escape, night/essentials | PASS |

Implementation evidence: `PanelButton.spec` covers body→sheet with no command and power→one
command with confirmation; `PanelDeviceSheet.spec` covers the 390 px sheet, full-device link,
minimum/maximum button height and focus return. Panel suite: 16 desktop + 16 mobile passed.
The selection lab was removed after implementation.

Commands actually run (from `frontend/`): `npm test -- --runInBand` → 172 suites / 1133
tests passed; `npm run build` passed; `npm run lint` → 0 errors; `npm run type-check:e2e` passed;
`npx playwright test e2e/panel.spec.ts e2e/PanelButton.spec.ts e2e/PanelDeviceSheet.spec.ts` →
16 desktop + 16 mobile passed; `home.spec.ts:425` panel integration → 1 passed.

## Debt, risks, exceptions

- **Two targets on a wall card** can cause accidental opens. B makes the split explicit with a
  distinct 3.25 rem power control; the body is labelled as the details action for screen readers.
- **Card height stays 9.5 rem** (8 rem narrow); the power control is inside the existing icon row,
  so room density is unchanged. Verified with the panel geometry suite.
- **Sheet scope creep:** history/settings must stay in the full device page; the sheet should not
  become a second device application.
- **Night mode:** the two-column essentials layout keeps the power control; verified by the night
  suite. The sheet is full width at 390 px.
- **Tests:** `PanelButton.spec` now covers body→sheet with no command and power→one confirmed
  command; `PanelDeviceSheet.spec` covers mobile, focus return and the full-device link.
- No exceptions requested.

## Completion

Implemented 2026-12-02. B (split control + sheet) was selected; browser verification is recorded above. Q-02 (sheet vs full page as the default) remains a product preference: the sheet is the default and “Open full device” is explicit. C is deferred.
