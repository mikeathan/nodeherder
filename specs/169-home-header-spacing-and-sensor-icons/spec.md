# Spec: Tighten Home section header spacing and refine smoke/alarm icons

ID: 169 | Status: Draft — implemented locally; checks recorded; maintainer review pending | Owner: agent draft for maintainer review | Updated: 2027-01-01
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem and scope

On touch phones the Home Rooms section header reserves a 44 px touch target while vertically
centring its compact content, then adds the normal bottom margin. The resulting visual gap before
the first card row is about twice the desktop gap. Smoke readings use a wave glyph that reads as
antlers, smoke-detector variants are inconsistent across expose and device surfaces, and alarm
readings use a siren glyph rather than the requested alarm bell.

In scope:

- Keep the 44 px coarse-pointer header touch target while reducing the visible gap before the card
  grid to the compact layout spacing.
- Map smoke/smoke-concentration readings, smoke device family, alarm readings and alarm-kind
  fallbacks consistently: smoke detector for smoke, alarm bell for alarm.
- Cover the behaviour with a phone browser geometry assertion and icon mapping unit tests.

Out of scope:

- Backend/API/device semantics, card data or layout structure, section ordering, other sensor icons,
  new dependencies, package version changes (CI bumps PATCH on merge).

## Scenarios and acceptance

- AC-01: At a coarse-pointer phone viewport, the gap from a section header's icon/content to the
  top of its card grid is no more than 16 px while the header trigger remains at least 44 px tall.
- AC-02: `smoke` and `smoke_concentration` readings and smoke-family device icons use the smoke
  detector glyph; `alarm` and alarm-kind fallback exposes use the alarm bell glyph.
- AC-03: Desktop spacing, keyboard-accessible header focus trigger, and existing Home layout tests
  remain unchanged.

## Requirements and success

- FR-01: Compensate coarse-pointer header centring in the header margin without shrinking the touch
  area. Acceptance: AC-01.
- FR-02: Expose and device icon registries agree on smoke detector and alarm bell glyphs.
  Acceptance: AC-02.
- FR-03: Keep existing responsive/card behaviour unchanged. Acceptance: AC-03.

## Verification

- `frontend/src/__tests__/components/ui/icons.test.ts` — icon mapping.
- `frontend/e2e/home.spec.ts` phone grid test — header-to-grid gap.
- `frontend` lint, Jest, e2e type-check, production build and affected browser checks.
