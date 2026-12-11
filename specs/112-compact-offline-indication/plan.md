# Plan: Compact offline and restored indication

Spec: [spec.md](spec.md) | Status: Implemented (local checks; automated review passed; maintainer review pending) | Author: engineering | Updated: 2026-12-11
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A

## Context and design

Spec 111 established the presentation states and applied them across tiles, cards,
dialogs, filters and panels. Its `EntityTile` treatment added a card wash, inset rail,
border, pill and a wrapping status sentence. On a 360 px two-column Home grid that
consumes the small text column and grows the tile. The selected direction is the
pre-#156 flat tile with the state carried by:

1. a tinted circular icon (`warn-strong` for not-reporting, `info-strong` for
   starting, `danger-strong` for offline, muted for unknown);
2. one compact status line under the value: warning glyph + relative age for
   not-reporting, clock + `waiting` for starting, clock + last-seen age (or
   `last seen unknown`) for offline, clock + `no updates` for unknown;
3. explicit text where the state would otherwise be colour-only (`Offline` value,
   `waiting`, `no updates`) and screen-reader text for every state. Visible short
   details are `aria-hidden` where the `sr-only` phrase already carries the full
   status, avoiding duplicate announcements;
4. `--nh-warn-strong`, `--nh-info-strong` and `--nh-danger-strong` for small text and
   meaningful icon glyphs, with light/dark contrast verified.

`DeviceCard` keeps its existing status chip and overlay semantics, removes the
gradient/border wash, and tints the header icon to match. The chip already carries
text + icon, so the card no longer reads as online.

Long names: the label becomes single-line ellipsis with a `title` attribute; the value
and status line are single-line with overflow hidden. The full label remains in the
accessible name because the text node is unchanged.

Alternatives rejected:

- Keep the spec 111 wash but shorten the copy. Rejected: the wash itself is the main
  complaint and still dominates a small card.
- Move the status into a pill. Rejected: the pill was clipped on a 360 px tile and
  pushed the value line out of the card.
- Use only a coloured dot. Rejected: colour-only and too subtle for the offline case.
- Add a new presentation state or backend timeout. Rejected: spec 111 semantics are
  correct; this is a visual correction.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec records the user problem, selected direction, scope and acceptance | PASS (spec) | PASS (local checks); review pending |
| NH-02 | No command/gating change; non-online controls stay disabled; values remain unconfirmed | PASS (design) | PASS: command assertions unchanged |
| NH-03 | Presentation-only; no new data, secrets or entry points | PASS (design) | PASS: frontend-only diff |
| NH-04 | No HTTP/WS/MQTT/MCP/persistence contract change; existing components/helpers reused | PASS (design) | PASS: no contract paths changed |
| NH-05 | Traceability below; tile/card browser coverage at phone and desktop widths | PASS (design) | PASS: focused desktop/mobile suites |
| NH-06 | No persistence/retention change; no new timers or resources | PASS (design) | PASS: shared clock only |
| FE-01 | Components keep presentation ownership; no competing state | PASS (design) | PASS: component-local styles only |
| FE-02 | No browser contract change | PASS (design) | PASS: no contract diff |
| FE-03 | Loading/offline/reconnect behaviour unchanged; confirmed state only | PASS (design) | PASS: command/gating assertions |
| FE-04 | Text/icon cues, accessible names, keyboard/focus unchanged; mobile/desktop checks | PASS (design) | PASS: warning glyph + sr-only; light/dark tile + card contrast; 360/390/1280 |
| FE-05 | No household data, secrets or bundle persistence | PASS (design) | PASS: no data paths changed |
| BE-01…05 | No backend change | N/A | N/A |

## Contracts, data, rollout

No wire or persistence change. `presentationStatus` remains the source of truth.
Rollback is a frontend revert; devices continue to load exactly as today. No migration
or deployment ordering.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01…AC-05, AC-13 | `frontend/src/components/entity/EntityTile.vue`, `frontend/src/domain/devices/presentation.ts` | `EntityTile.spec.ts` not-reporting/starting/offline/unknown/online-no-last-seen/disabled/missing; presentation unit tests | PASS: desktop 10; mobile 2; value, single-line, exact accessible-name and contrast assertions |
| FR-02 / AC-08…AC-10 | `frontend/src/components/entity/DeviceCard.vue` | `DevicesLens.spec.ts` not-reporting/starting/offline/unknown/disabled cards; table row | PASS: desktop 11; mobile 7; tint, chip, overlay, footer and contrast assertions |
| FR-03 / AC-06/07 | `EntityTile.vue` | Long synthetic label at 360/390/1280; no page overflow, label title/ellipsis | PASS: long-label e2e at 360/390/1280; card internal overflow checked |
| FR-04 / AC-11/12 | Existing presentation helper and command paths | `presentation.test.ts`; existing command assertions | PASS: Jest presentation tests; starting/unknown/offline/disabled gating |
| FR-05 / AC-14 | `tokens.css`, `EntityTile.vue`, `DeviceCard.vue` | `expectContrast` + `expectColorToken`; `tokens.spec.ts` hue/neutral checks in light/dark | PASS: all tile states and tinted card states in light/dark; disabled chip in light; text ≥4.5:1, glyphs ≥3:1; warn/info/danger/muted hues independently checked |
| NFR-01/02 | All touched frontend paths | Jest, lint, build, type-check:e2e; desktop + mobile browser lanes | PASS: Jest 185/1279; lint 0; build/type-check; Home desktop 15/mobile 5 |
| SC-01 | All | Unit + browser evidence recorded in `tasks.md` | PASS: results below |

## Debt, risks, exceptions

- The selected mock used a clock for not-reporting; this plan uses a warning glyph to
  keep the state non-colour-only. Review should confirm the visual balance.
- Truncating labels hides long names in the tile; the title and accessible name retain
  the full value. The device card/list remain available for full names.
- Existing quiet/stale hints for online devices are unchanged; only the non-online card
  wash is removed.
- Text-safe status colours are mixed with `--nh-text`; both themes are verified, but
  future palettes must keep the strong tokens readable.
- No constitutional exception requested.

## Completion

- Acceptance evidence: [tasks.md](tasks.md) results (2026-12-11).
- Design comparison and selected direction:
  [home-tile-offline-redesign.html](../../docs/design/mocks/home-tile-offline-redesign.html);
  context in [restored-device-availability.md](../../docs/design/restored-device-availability.md).
- Jest/lint/build/type-check ran under Node 24; browser suites ran in the Playwright
  image (Node 22). Automated reviewer re-review passed with no findings; maintainer
  review pending.
