# Plan: Home clean cards and custom group icons

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md)

## 1. Clean Quiet Reading Cards

- `QuietReadingCard.vue`: remove header `q-label-icon`, `statusNote`/footer block, `.q-chip`,
  `.q-note`, `.q-more` and chevron; move active-alarm `Open` into `.q-row`. Card click (outside
  its toggle/Open controls) opens the reading detail dialog. Add `cueIcon` computed
  from status (clock for stale/starting, alert/offline/disabled/unknown glyphs for other issues)
  rendered as a small `.q-cue`; active alarm uses `warn`, stale/starting/open/offline/unavailable/
  unknown/disabled use faint 4% warn tint (danger 5%); no danger border or pill. Expose status in
  the card accessible label plus hidden status text, and label the value button
  `<label>: <value>, open details` so visible text stays inside the accessible name.
- Card layout: min-height 86px, padding 13px 14px 14px, header margin-bottom 11px; grid rows
  `minmax(86px, auto)` in `QuietSectionCards.vue` (focus grid same row height); adjust mobile /
  coarse rows to keep 44px hit areas.
- Remove section status pills: `QuietSections.vue` and `QuietFocusPanel.vue` stop rendering
  `q-badge`; delete `useQuietSectionStatus.ts` and `quietSectionBadge`/counts from `quiet.ts` and
  its test block. Keep focus button.
- Update e2e EntityTile/Home tests for no chips/notes/icons/chevrons, faint tints and tiny cues.

## 2. Group icon token

- Backend model (`models/settings/home.go`, `device_groups.go`):
  - `HomeBlock.Icon string \`json:"icon,omitempty"\`` and `DeviceGroupEntry.Icon string
    \`json:"icon,omitempty"\``.
  - `validGroupIcon`: empty or `[a-z][a-z0-9-]{0,31}`. Validate Home group blocks, unbound group
    blocks (icon requires `group_id`), and card blocks (reject icon); deleting a group clears its
    bound Home block icon.
  - `DeviceGroupsFromHome` copies Home icon; `syncHomeGroups` and `commitHomeLocked` propagate
    group icon to bound Home blocks (same revision/ETag transaction as rename).
- Frontend types/contracts:
  - `HomeBlock.icon?: string`, `DeviceGroupEntry.icon?: string`.
  - `contracts/groups` and `contracts/home` read optional token with runtime validation; card
    blocks reject icon. Export/import inherits via existing parsers.
- Domain/UI:
  - `domain/groups.ts`: `GROUP_ICON_OPTIONS`, `GroupIconName`, `DEFAULT_GROUP_ICON = 'home'`,
    `groupIconName(value)`, `setGroupIcon(layout, id, icon)` (clears icon when default).
  - `components/ui/icons.ts`: import the chosen MDI glyphs and expose `groupIconPath(icon)` with
    `home` fallback.
  - `DeviceGroupsDialog.vue`: icon button/picker for selected group, accessible pressed state,
    saves via existing `useDeviceGroups().save`, updates status message; list rows and detail
    heading show chosen icon.
  - `QuietSections.vue`, `QuietFocusPanel.vue`: render `groupIconPath(block.icon)` for group marks
    and focus switcher chips (standalone/card blocks fall back to home).

## Constitutional checks

- FE-01: Vuex/composables/services keep ownership; icon picker calls existing `save(proposal)`.
- FE-02: Group/Home layout DTO parsed and icon token validated at every ingress; backend and
  frontend regex match; legacy layouts without icon remain valid.
- FE-03: No new network calls; existing revision/ETag/failure semantics retained.
- FE-04: Icon picker is keyboard-operable with accessible labels/pressed state; card status keeps
  a non-colour glyph; mobile/desktop widths and contrast tested.
- FE-05: Only bounded presentation tokens stored; no new secrets/persistence.

## Verification

- Backend: `gofmt`, `go test ./models/settings/... ./internal/api/...` (groups/home tests), `go
  build ./...` or affected packages.
- Frontend: affected Jest suites (`domain/groups`, `domain/home`, `contracts/groups`,
  `contracts/home`, editor/layout), `npm run lint`, `npm run build`, `npm run type-check:e2e`.
- Playwright: `home.spec.ts`, `EntityTile.spec.ts`, `DevicesLens.spec.ts`, `panel.spec.ts`,
  `PanelDeviceSheet.spec.ts`, `DeviceGroupsDialog.spec.ts` (desktop + mobile responsive).
