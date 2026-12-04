# Plan: Entity tile footer shows only report age

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-04
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

`EntityTile.vue` renders a footer row with `.nh-tile-dev` (device friendly name, truncated) and
`FreshnessLabel` (report age, `short`). On phones the name is hidden by a media query, so the
dashboard already has a name-free presentation; desktop only kept the truncated name.

Design:

- Remove `.nh-tile-dev` and its styles/media query.
- Footer becomes one left-aligned line: decorative clock icon (`UiIcon name="clock"`), an
  `.sr-only` "Last seen " prefix, and the existing `FreshnessLabel` with `short` and
  `mode="seen"` so quiet/stale colour and suffix are unchanged.
- Keep the existing `RelativeTime` tooltip inside `FreshnessLabel` for the exact timestamp.
- The footer sits inside the existing `.nh-tile-body` button, so keyboard/focus behaviour and the
  click target are unchanged. The whole footer is conditional on `device` so a removed device
  does not render a lone clock icon.

Alternatives considered: keep a truncated name on wide cards only (rejected — the header/label
already identifies the reading and the user asked to remove it); use absolute time (rejected —
the exact time is already in the tooltip and relative age matches the rest of the UI).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Short spec with acceptance; presentation-only | PASS | pending |
| NH-02 | No device state/command change; freshness remains display-only | N/A | N/A |
| NH-03 | No new data exposure; same relative/tooltip data as today | PASS | pending |
| NH-04 | Uses existing `FreshnessLabel`/`UiIcon`/theme tokens; no new dependency | PASS | pending |
| NH-05 | Browser spec desktop + mobile; exact-time tooltip preserved | PASS | pending |
| NH-06 | No persistence change | N/A | N/A |
| FE-01 | Presentation stays in `EntityTile.vue`; no shared state added | PASS | pending |
| FE-02 | No payload/contract change | N/A | N/A |
| FE-03 | Freshness/quiet/stale semantics untouched; no command change | PASS | pending |
| FE-04 | Footer text has screen-reader context; icon decorative; desktop and phone widths checked | PASS | pending |
| FE-05 | No secrets or browser persistence | N/A | N/A |

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-02, FR-01..03 | src/components/entity/EntityTile.vue | `e2e/EntityTile.spec.ts` footer assertion | PASS: footer has clock icon + relative age, no friendly name |
| AC-03, FR-02 | EntityTile.vue, FreshnessLabel.vue | existing freshness classes; quiet/stale specs unaffected | PASS: stale/quiet suffix and colour preserved |
| AC-04, NFR-01 | EntityTile.vue | browser spec desktop + mobile; visual width check | PASS: EntityTile 2/2 each; home.spec 15/15 each |
| AC-05, FR-03 | EntityTile.vue | accessible-name assertion / review | PASS: sr-only "Last seen"; icon decorative |
| AC-06 | EntityTile.vue | review: footer is `v-if="device"` | PASS: removed device keeps "Device removed" without a lone icon |
| FR-04 | diff | no state/command code touched | PASS |
| SC-01 | frontend e2e | `npx playwright test e2e/EntityTile.spec.ts` both projects | PASS: desktop 2/2, mobile 2/2 |

Selected checks: `npm run lint`, `npm run build`, `npx playwright test e2e/EntityTile.spec.ts`
(desktop and mobile), plus the Home spec if the footer change affects it.

## Debt, risks, exceptions

- Without the device name, two identical expose labels in the same area rely on the area heading
  and value for distinction; this matches the existing phone layout.
- No exceptions requested.
