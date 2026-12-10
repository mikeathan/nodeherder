# ADR-001: Synthetic fixtures and removal of legacy household recipes

Status: Proposed | Date: 2026-12-10 | Spec: [spec.md](spec.md)

## Context

`docs/device_bridge.json` and `docs/hub_state.json` are live test fixtures, but they
were captured from a real Zigbee2MQTT household. The repository is public. Real
device identifiers also appear in the mock hub, mock metrics, browser-test constants,
design mocks and legacy automation recipes under `backend/configs/automations`.

The values cannot simply be deleted: backend and frontend suites and the mock hub read
them, and the automation scenario tests load the legacy recipes.

## Decision

1. Keep the two live fixtures at their current paths and replace every device
   identifier with a deterministic synthetic value:
   - IEEE/id values: `0x0000000000000001` upward in sorted original order (16 hex
     digits after `0x`).
   - Zigbee network addresses: `0x0001` upward.
   - The exact mapping is produced once and applied to the fixtures and every
     consumer; original values are never recorded in the repository or reused as
     synthetic values.
2. Preserve JSON shape, device counts and expose keys. Device/room/automation labels
   and timestamps are synthetic; only identifiers, labels and short network addresses change.
3. Move the three recipe fixtures used by tests to
   `backend/internal/automations/scenarios/testdata/` with synthetic IDs, then remove
   `backend/configs/automations/*.json` from the repository.
4. Remove the unused dumps (`device_context.json`, `hue_dial.json`,
   `dashboard-groups.json`) and move the root prototype to the spec 032 directory.
5. Record fixture ownership and a synthetic-only rule in the repository map.

## Consequences

- Tests keep their coverage and relative-import structure.
- Fresh checkouts no longer install someone else's automations. Existing deployments
  keep the recipes already migrated under `DATA_DIR/automations` (spec 106 copies once
  and never resurrects them).
- The current tree is clean, but git history is not. Credential rotation and history
  purge remain maintainer actions under SEC-01/DOC-01; this ADR does not claim they
  are complete.
- Generic labels remain. A future request to rename them would be a separate spec and
  must not reopen this decision silently.
