# Plan: Restored and offline device presentation

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A

## Context and design

Spec 102 intentionally keeps restored values visible and marks them `unknown`. The
backend contract is correct; the UI needs a presentation layer that keeps the value but
stops treating it as current.

Design:

1. **Pure helper** `frontend/src/domain/devices/presentation.ts`:
   - `presentationStatus(device, disabled, now)` returns `online | offline | disabled |
     unknown | starting | not-reporting`.
   - `unknown` + usable `last_seen` within the restore grace → `starting`;
     older than grace → `not-reporting`; no usable timestamp → `unknown`.
   - Grace: mains 5 minutes; battery 1 hour, using the existing power-source helper.
   - Labels/icons/tones and `isLastKnownStatus` live beside the helper.
2. **Read-only adapter** `useHub.presentationStatusOf(device, now)` uses the existing
   `isDeviceDisabled` lookup. Components use the shared `useNow()` clock, so there is
   no per-card timer.
3. **Surfaces**:
   - `EntityTile`: value marked `Last known` for not-reporting/starting; status text in
     the meta line; offline hides the value; unknown shows “No updates yet”.
   - `DeviceCard`: status chip and card border/tone; not-reporting keeps rows visible
     with a `Last known` footer; offline retains the overlay.
   - `EntityViewDialog`: presentation-specific banner and `Last known` label on the
     readout/slider; controls stay disabled.
   - `DeviceStatusChip`: includes Starting / Not reporting / Offline / Unknown.
   - `network.ts`, `overview.ts`, `HomeAttention`, `DeviceFilterBar`, `DevicesLens`:
     separate not-reporting count/filter/attention bucket.
   - `PanelMode`, `PanelButton`, `PanelDeviceSheet`: use the same presentation status so
     the wall panel agrees with Home.
4. **No backend change.** `deviceStatus`/`isOnline`/`canControl` stay the command-gating
   truth. `-race`/backend suites remain untouched except for shared test fixtures.

Alternatives considered:

- Change backend `unknown` to `offline` after a timeout. Rejected for this spec: it
  hides last-known values and requires availability/persistence semantics; presentation
  is additive and reversible.
- Reuse existing quiet/stale bands only. Rejected: mains devices would look current for
  up to two hours after a deploy; the approved restore grace is shorter.
- Add a new wire field. Rejected: `unknown` + `last_seen` already carry enough meaning.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec defines outcomes, exclusions and approved Q1–Q4 | PASS (design) | pending |
| NH-02 | No commands for non-online devices; last-known is explicitly unconfirmed; no automation/metrics change | PASS (design) | pending |
| NH-03 | No household data added; labels are presentation only | PASS (design) | pending |
| NH-04 | No HTTP/WS/MQTT/MCP/persistence contract change; pure helper and existing clocks | PASS (design) | pending |
| NH-05 | Traceability below; unit/browser coverage for all presentation states | PASS (design) | pending |
| NH-06 | No persistence or retention change; values remain available for history | PASS (design) | pending |
| FE-01 | Presentation helper in domain; components own only display/interaction | PASS (design) | pending |
| FE-02 | No browser contract change; existing device types/status remain | PASS (design) | pending |
| FE-03 | Not-reporting is distinct from confirmed offline; controls stay disabled | PASS (design) | pending |
| FE-04 | Text + icon statuses, accessible labels, desktop/mobile checks | PASS (design) | pending |
| FE-05 | No household data, secrets or new persistence | PASS (design) | pending |
| BE-01…05 | No backend source change | N/A | pending |

## Contracts, data, rollout

- No wire or persistence change. `availability` remains `online|offline|unknown`.
- Presentation is computed client-side; a future backend timeout can be added separately.
- Rollback is reverting the frontend; devices continue to load as today.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01…AC-08 | `domain/devices/presentation.ts`, `useHub.ts` | New unit tests for all states and grace periods | PASS: `presentation.test.ts` all states/graces |
| FR-02 / AC-01…AC-03 | `EntityTile.vue`, `DeviceCard.vue`, `EntityViewDialog.vue`, `DeviceStatusChip.vue` | Unit + browser restored/not-reporting/offline flow | PASS: desktop/mobile e2e; tile/card/dialog assertions |
| FR-02 / AC-09…AC-11 | `network.ts`, `overview.ts`, `HomeAttention.vue`, `DeviceFilterBar.vue`, `DevicesLens.vue` | Unit summary/filter/attention tests; browser filter flow | PASS: network/overview tests; not-reporting filter e2e |
| FR-02 | `PanelMode.vue`, `PanelButton.vue`, `PanelDeviceSheet.vue` | Panel e2e for not-reporting tile/sheet | PASS: panel and sheet e2e |
| FR-03 / AC-13/AC-14 | Commands and contracts | Existing command tests; diff review | PASS: online-only gating unchanged; no contract diff |
| FR-04 / AC-12 | Status components | Text/icon/accessible-name assertions | PASS: text + icon chips/warnings |
| NFR-01/02 | All | Shared clock; full Jest/lint/build/e2e desktop+mobile | PASS: Jest 185/1278; lint 0 errors; build/type-check; desktop 252/9; mobile 96 |

## Debt, risks, exceptions

- Grace periods are product policy; keep them exported and unit-tested so a future
  release can tune them.
- Battery sensors may legitimately be silent; 1 hour is a restore grace, not a health
  verdict. Existing quiet/stale thresholds still apply after online.
- No constitutional exception requested.

## Completion

Acceptance evidence in `tasks.md` and the PR. Design evidence:
[research note](../../docs/design/restored-device-availability.md) and
[mock](../../docs/design/mocks/restored-device-availability.html).
