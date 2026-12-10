# ADR-001: Re-target an orphaned recipe by moving its host-device identity

Status: proposed | Date: 2026-12-10
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending | Rules: NH-02, NH-04, NH-06, BE-02, BE-04

## Context and options

Automations are stored one per host device (`$DATA_DIR/automations/<device-id>.json`) and
the engine routes device events by that id. When a device is re-paired under a new IEEE
address, the old recipe remains valid but cannot be configured; the UI currently cannot
see it (issue #152). The recipe's trigger names and expose conditions refer to properties
of the old host, and its actions may target other devices.

Options considered:

1. **Visibility and delete only.** Show the orphan, allow export/delete; no edit. Safe and
   small, but the user must rebuild the automation manually from the exported payload.
2. **Move the recipe to a replacement host id.** Keep the one-recipe-per-device model;
   validate the target and every host-property reference, then write the new file, delete
   the old file and force the recipe disabled. The user can enable it after review.
3. **Duplicate/identity model change.** Add a separate automation id and a `deviceId`
   routing field. This solves duplication (spec 071 option 2), not orphan recovery, and
   requires a storage migration, scheduler/routing changes and a spec-068 review.
4. **Automatic property mapping.** Infer equivalent exposes between models. Rejected:
   same names can have different semantics; silent mapping can actuate the wrong capability.

## Decision and consequences

Choose option 2 for orphaned recipes only.

- The identity remains the host device id. A move is a deliberate storage-key change, not
  a new automation identity model.
- Validation is authoritative on the hub: target exists and is enabled, target has no
  recipe, every device-trigger name and expose-condition name exists on the target, and
  every action still configures. The editor mirrors the checks for field-level feedback.
- The moved recipe is saved `enabled=false`. This is a safety gate because a different
  model may expose the same property name with different values; the user explicitly
  enables it after seeing the new source.
- New file before old-file deletion. A crash between the two leaves two ids; the next
  reload lists the old one as an orphan and publishes the new one, so nothing disappears
  silently. A failed move/delete rolls back the new generation where possible and returns
  a bounded error; an incomplete rollback is visible on the next reload.
- Only inactive recipes may be moved. Changing the source of a healthy automation is a
  separate future decision; normal edits stay on the existing save path.
- No storage schema migration, no new mount, no history migration. The old id's in-memory
  run history (spec 071) is cleared when the move succeeds.

## Alternatives considered

- Option 1 is still the fallback if validation proves too broad; the inventory and
  delete/export parts are independent of the move.
- Option 3 is rejected for this spec and already recorded as the duplicate decision in
  spec 071; it would be needed only if multiple automations per device become a
  requirement.
- Option 4 is rejected for safety; property mapping remains a human review.

## Consequences

- The inventory status and the move are additive WS/UI contracts (MINOR version).
- A same-named but semantically different property can pass existence validation; the
  forced-disabled save and the editor warning are the mitigations.
- Malformed recipe files still abort the storage scan; that is pre-existing debt and is
  not changed by this decision.
