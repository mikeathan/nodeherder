# Plan: Home Quiet Grid sections and Group Focus

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md)

## Design

### 1. Placement presentation size (single source of truth)

- **Backend model** `backend/models/settings/home.go`: add `Size string \`json:"size,omitempty"\``
  to `HomeCard`. Allowed values: `""`, `featured`, `tall`, `compact`, `wide`. Validation:
  size may only be set on `kind == "device"` cards; unknown values invalid; at most one
  `featured` per group block. `HomeETag` already hashes the full card, so no extra fence.
  Cache/group sync/legacy migration copy the struct by value; add tests proving persistence and
  validation.
- **Frontend contract** `src/types/home.ts` + `src/contracts/home/index.ts`: `HomeCardSize` union,
  optional `size` on `HomeCardPlacement`; ingress rejects invalid values, non-device size,
  or duplicate `featured` within a group. `cloneHome`, `moveHomeCard`, `withoutHomeCard` already
  copy/scalar preserve it. Local export reuses the same parser/serializer.
- **Domain helpers** `src/domain/home/layout.ts`: `homeCardSizeOptions(card, block)` returns valid
  sizes for the dialog; `moveHomeCard(layout, id, destination, panel, index?, size?)` applies the
  chosen size and clears it when moved to a standalone block; `setHomeCardSize` validates the
  one-featured-per-group rule and returns the owned proposal. `useHomeEditor.saveCardMove` passes
  the size; `MoveCardDialog` adds a Size select for device cards placed in a group.
- **UI** `src/components/home/MoveCardDialog.vue` and `GroupDashboard.vue` wiring only.
- Rationale: one persisted field, validated at every ingress (backend, API decode, import);
  no component owns a second size source or hidden browser state. Order is never used.

### 2. Quiet role resolver (UI phase foundation)

- `src/domain/home/quiet.ts` maps a `HomeCard` + section context to a `QuietRole`
  (`featured | tall | compact | wide | safety | glance | status | integration | presence |
  overview | observation`). Pure function of `card.size`/kind/expose metadata, never index.
- Binary exposes never resolve to graph/tall roles; safety exposes resolve to status roles;
  auto short numeric values may resolve tall only when a group has a featured card (otherwise
  compact), preserving the approved layouts. Unit tests lock order independence.

### 3. UI migration (next phase)

- New read-only section/card components render from the resolver using existing design tokens,
  `domain/exposes` metadata and existing dialogs for more-info/history. Edit mode keeps the
  existing drag/drop transaction surface until the new components support it, then old
  `AreaCard`/`HomeBlockHeader`/`HomeTile`-specific wrappers are removed.
- Group Focus route query `focus` on `/groupdashboard`; focus button in section heading; shared
  reading card component used by Home and Focus so typography/card roles stay identical. Focus
  shows only the accepted Home cards for the group (no canonical group expansion) on a bounded
  4-column grid (`featured 2×2`, `tall 1×2`, `wide 2×1`, `compact/status/safety 1×1`).
- Freshness: reuse `freshnessPolicy`/`reportFreshness`; hide fresh timestamp text on tiles, show
  only stale/not-reporting/offline chips. Binary alarms escalate via `isAlert` equivalent.
- Themes: scoped CSS only uses `--nh-*` tokens; no hex/`rgba()` in new component styles. Verify in
  Playwright with Fleece light/dark, Graphite dark and Ember dark.

### 4. Cleanup / single source of truth

- Keep `domain/exposes` as the only owner of expose labels/kinds/values/icons; new cards call it,
  never duplicate label maps.
- Keep layout persistence in `useHomeLayout`/store; components receive props and emit intents.
- Delete replaced components/styles and tests in the same change that removes their last use;
  do not leave unused CSS or alternate APIs. Update e2e selectors only where DOM intentionally
  changes.

### 5. Read-only layout parity and neutral card surfaces (follow-up 2026-12-30)

- Share one block masonry grid (`src/assets/styles/home-grid.css` + `useHomeGrid`) between
  read-only QuietSections and the edit surface: same auto-fill column rule, same 2-track block
  spans, same DOM-order placement, same measured `gridRowEnd` spans. Standalone block kinds are
  preserved from the accepted layout and `quietBlockClasses` is the single source of shared
  span classes so view/edit classes cannot drift. Standalone device cards fill their single-track
  block in read-only mode just as they do in edit.
- `<QuietSectionCards>` uses `grid-auto-rows: minmax(72px, auto)` (focus `minmax(96px, auto)`)
  and full-width non-device cards take an auto row at natural height instead of spanning four
  fixed rows.
- Remove non-panel `max-inline-size` caps from `IntegrationTile`; keep the panel-mode cap.
- Card colour rule (D2): neutral `--nh-surface` for every card in both modes; `--nh-kind-*` only
  on icon glyphs and chart strokes. Stale/open readings get a 4% amber wash plus footer note and
  no amber outline or pill; starting/unavailable stay neutral; active alarms keep a red border,
  chip and faint danger wash. Remove `QuietReadingCard` kind gradients and warn outline/pill;
  remove `EntityTile` “on” card wash and freshness bars; align All devices starting tone to muted
  and integration inventory stale cards to the soft wash. Safety trio uses compact 4×1 cards.
- Focus shows only the group's curated Home cards on a bounded 4-column grid; `domain/home/focus`
  expansion and its duplicate-sensor behavior are removed.

## Constitutional checks

- FE-01: Vuex/store and composables keep ownership; new domain module is pure.
- FE-02: layout DTO parsed at every ingress; backend and frontend validators match; export covered.
- FE-03: no new network calls in this slice; history stays optional in UI phase with explicit
  unavailable state.
- FE-04: Size control is a labelled select in an existing dialog; focus action will have labels;
  tests cover keyboard path; light/dark and viewport checks listed in tasks.
- FE-05: no new secrets/persistence/logging; layout remains private server state.
- Vue rules: typed props/emits, JSDoc on exported helpers, guard clauses, existing controls.

## Verification

- Backend: `gofmt`, `go test ./models/settings/...` (excluding inaccessible `backend/data` if
  needed), `go build ./...` over non-test packages.
- Frontend: affected Jest suites (`domain/home/layout`, contracts/home, MoveCardDialog/editor),
  `npm run lint`, `npm run build`.
- Browser (UI phase): `e2e/home.spec.ts` updated flow, focus view, theme/viewport geometry.
