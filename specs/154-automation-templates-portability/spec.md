# Spec: Automation template gallery and portable import/export

ID: 154 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-28
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Users can build automations from scratch or duplicate an existing recipe, but there is
no guided starting point for common household rules and no way to bring an exported
recipe into another NodeHerder installation. The existing client export
(`services/automation-export.ts`) writes a version 1 JSON envelope containing only
automation payloads; import was deliberately left out. Because recipes embed host
device ids, action device ids and expose names, an export from one hub cannot be
saved unchanged on another hub.

In scope:

- A built-in template gallery on New automation for common rules: motion turns a
  light on/off, button turns on a light, sunset turns on a light, door/window opened
  notification, and low-temperature notification.
- Template slots mapped to compatible local devices; template parameters for the
  button action value and low-temperature threshold; live rule preview using the
  existing sentence formatter; creation saved turned off and opened in the editor.
- Version 2 export envelope with optional device hint metadata (`id`, friendly name)
  while still importing version 1 and version 2 files.
- Portable import dialog: choose a JSON file, inspect every referenced source/target
  device, map old device references to local devices (same id or unique friendly-name
  hint suggested automatically), review per-automation validation and existing-host
  conflicts, optionally allow replacing an existing automation, and import selected
  valid automations turned off.
- Action references are remapped and validated against the mapped devices; missing
  or read-only exposed properties block that item with a visible reason.

Out of scope:

- Backend, HTTP/WS/MCP contracts, storage schema, scheduler, engine execution and
  recipe identity changes (automations remain one recipe per host device).
- Server-side template storage, community download service, versioned migration of
  saved recipes, and automatic expose-name rewriting beyond the same expose name.
- Integration instance/signal remapping; recipes referencing integrations import
  unchanged and surface validation errors when the local integration catalog differs.
- Editing imported recipes before import; the editor remains the place to adjust them
  after import.

## Scenarios and acceptance

### US-01 — Start from a template (P1)

Independent verification: domain template tests and Playwright on New automation.

- AC-01: Given compatible devices, when the user opens New automation, then a
  template gallery lists each template with its name, summary and required device
  roles, and choosing one opens a setup dialog.
- AC-02: Given a template setup dialog, when the user chooses a compatible device
  for every slot, then a readable preview of the resulting triggers/actions appears
  and Create automation saves a valid recipe for the host slot turned off.
- AC-03: Given a slot device is incompatible or already owns an automation for the
  host role, then it is not offered for that role; invalid parameter input (for
  example a blank threshold) keeps Create automation disabled with a reason.
- AC-04: Given a created template automation, then saving uses the existing
  `saveAutomation` WS command with real device ids, expose names and values from the
  selected devices, and opens the new automation in the editor.

### US-02 — Portable export (P1)

Independent verification: service unit tests and list export behavior.

- AC-05: Given one or all automations, when exported, then the downloaded JSON is a
  version 2 envelope with `exportedAt`, normalized automation payloads and a device
  hint list containing only ids referenced by those automations.
- AC-06: Given an older version 1 export, when parsed by the importer, then it is
  accepted and device hints are absent without failing.

### US-03 — Portable import with device mapping (P1)

Independent verification: service/domain tests and Playwright with the Go hub.

- AC-07: Given a valid export file, when chosen in Import automations, then the
  dialog lists each referenced original device with its hint name and roles and
  preselects the local device with the same id or a unique matching friendly name.
- AC-08: Given a referenced device is unmapped, then affected automations show a
  clear mapping error and cannot be imported until mapped or unchecked.
- AC-09: Given a mapped automation, then host and action/step device ids are
  rewritten to the local devices, its friendly name follows the mapped host, and
  validation blocks missing source, missing expose names and read-only action
  exposes.
- AC-10: Given the mapped host already owns an automation, then the item is blocked
  with a conflict message unless the user explicitly enables replacing that host's
  automation for that item; two items in the same file cannot target one host.
- AC-11: Given valid included items, when the user imports, then each selected item
  is saved through the existing `saveAutomation` command with `enabled: false`,
  turns the imported recipe off regardless of the file, and reports the imported
  count; skipped or unchecked items are not saved.
- AC-12: Given malformed JSON, an unknown envelope version, a structurally invalid
  recipe or an oversized file, then import shows an error and sends nothing; no
  imported recipe executes until the user enables it.

### US-04 — Accessible and responsive surfaces (P2)

Independent verification: Playwright responsive/accessibility checks and review.

- AC-13: Given keyboard-only use, then gallery cards, setup selects, file choose,
  mapping selects, include/replace checkboxes and footer actions have accessible
  names, visible focus and logical order; errors use text plus icon, not colour alone.
- AC-14: Given 320/390 mobile and 1280 desktop widths, then the gallery and dialogs
  have no horizontal page overflow and remain operable.

## Requirements and success

- FR-01: MUST provide the built-in template gallery with compatible-device slot
  selection, parameters, preview and turned-off creation; acceptance AC-01–04.
- FR-02: MUST export a version 2 hint-bearing envelope while parsing version 1 and
  version 2 files; acceptance AC-05–06.
- FR-03: MUST map referenced devices, validate mapped recipes (including action
  exposes), handle host conflicts/replacement and save valid included items turned
  off; acceptance AC-07–12.
- FR-04: MUST keep both surfaces accessible and responsive using existing shared
  components and tokens; acceptance AC-13–14.
- NFR-01: No new network endpoint, dependency, storage key or backend change; export
  JSON is user-initiated download and import reads a local file only.
- NFR-02: Import parsing is bounded (2 MB file, 200 automations) and rejects invalid
  shapes before touching store state.
- SC-01: Domain/service Jest tests, frontend lint, build, e2e type-check and affected
  Playwright checks pass locally; actual results recorded in the plan.

## Entities and external interfaces

- Existing `Automation`, `Device`, `Expose` types and `validateAutomation` domain
  function are reused; `validateAutomation` gains an opt-in action-property check
  used by templates/import without changing default editor behavior.
- Export envelope version 2 adds `devices: { id, friendly_name }[]`; parsed imports
  normalize recipes through `automationPayload` and strip inventory-only fields.
- New pure helpers own template capability matching/instantiation and portability
  reference mapping/validation; Vue components own file/dialog/presentation state.
- Import creation uses the existing `saveAutomation` WS event and optimistic store
  update; the hub's inventory broadcast remains the authoritative update.

## Questions and assumptions

- Q1: Should imported automations preserve enabled state? Resolved: no; they are
  saved disabled so cross-household imports cannot act before review.
- Q2: How should host conflicts resolve? Resolved: blocked by default; an explicit
  per-item replace checkbox allows overwriting that host's automation, consistent
  with one recipe per device.
- Q3: Are expose names remapped? Resolved: no in this change; mapped devices must
  offer the same expose names or validation names the missing/read-only property.
