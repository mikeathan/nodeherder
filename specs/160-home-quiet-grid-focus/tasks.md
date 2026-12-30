# Tasks: Home Quiet Grid sections and Group Focus

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Phase 1 — Foundation (this change)

- [x] T001 Backend `HomeCard.Size` field, allowed-size and one-featured-per-group validation;
      Go tests for valid/invalid sizes, feature uniqueness, persistence/ETag.
- [x] T002 Frontend types + `contracts/home` ingress validation for optional card size and
      featured uniqueness; contract tests for valid/malformed cases.
- [x] T003 Domain layout helpers: size options, validated size change, `moveHomeCard` size
      preservation/clear-when-standalone; export/import round-trip; Jest tests.
- [x] T004 `MoveCardDialog` Size select for device cards in a group; `useHomeEditor` passes size
      in the existing atomic placement transaction; component/editor tests.
- [x] T005 `domain/home/quiet.ts` pure role resolver + tests (featured, tall short-value,
      binary never graph, safety trio, integrations, order independence).
- [x] T006 Run gofmt/go test/build, affected Jest suites, lint, build; update evidence.

## Phase 2 — Quiet Grid UI

- [x] T010 New token-based `QuietSection`/`QuietReadingCard` components; render read-only Rooms
      view from layout + resolver; preserve click-to-history and switch actions.
- [x] T011 Freshness/status chips: hide fresh timestamps; stale/offline/not-reporting only;
      critical alarm escalation with text + action.
- [x] T012 Group Focus route query `focus`, heading Focus action, group switcher, panel grid;
      shared reading card between Home and Focus.
- [x] T013 Integrate size control into edit flow visuals; ensure drag/transfer keeps size.
- [x] T014 Update/remove replaced Home components and styles; delete dead code/tests; sync docs.
- [ ] T015 Browser verification: Home edit/view flows, Focus flow/back/switch, themes
      Fleece light/dark + Graphite dark + Ember dark, widths 390/1024/1280/1440/1680, axe.

## Phase 3 — Cleanup / docs

- [ ] T020 Update spec/plan/tasks evidence with actual commands/results; note unrun checks.
- [ ] T021 Update README/Home docs and remove design-only residue if superseded.


## Verification evidence (Phase 1 — 2026-12-30)

- Backend: `gofmt -w models/settings/home.go models/settings/home_test.go`;
  `go test ./models/settings/...` pass; `go build ./models/settings/...` and
  `go vet ./models/settings/...` pass. Added `TestHomeCardSizeValidationAndETag` covering valid
  sizes, ETag participation, source-key stability, unknown size, two featured cards, size on an
  integration card and size on a standalone card.
- Frontend Jest (5 suites / 43 tests pass): `domain/home/layout.test.ts`,
  `domain/home/quiet.test.ts` (new), `contracts/home/index.test.ts`, `contracts/home/export.test.ts`,
  `composables/home/useHomeEditor.test.ts`.
- Frontend `npm run lint`: 0 errors (113 pre-existing warnings). `npm run build`: pass.
- Not run: full Jest suite, Playwright desktop/mobile (no UI change yet — Phase 2 required before
  those checks are meaningful), live hardware.


## Verification evidence (Phase 2 — read-only UI slice, 2026-12-30)

- Added token-only `QuietSections.vue`, `QuietFocusPanel.vue`, `QuietSectionCards.vue`,
  `QuietReadingCard.vue`, `domain/home/quietReading.ts`; wired GroupDashboard:
  - read-only Rooms renders Quiet Grid sections (group blocks + a virtual Home section for
    standalone placements) with focus buttons; `Edit layout` swaps to the existing editor surface.
  - `?focus=<blockId>` renders QuietFocusPanel with All rooms back, group switcher, Edit group and
    the shared 12-column focus grid; invalid ids fall back to sections. Lens switching clears focus.
- Quiet cards use `--nh-*` tokens only, reuse `domain/exposes`, `useHub`, `useDeviceCommand`,
  freshness and the more-info dialog, and keep existing `.nh-tile` / `.nh-tile-label` /
  `.nh-tile-ic` hooks for browser selectors.
- Focus card roles: featured spans 12×2, every other device reading 6×2; safety trio and `tall`
  rules from `domain/home/quiet` are covered by Jest.
- Checks: `domain/home/quiet.test.ts` 5 pass; `npm run build` pass; `npm run lint` 0 errors
  (113 pre-existing warnings).
- Not done / not run: sparkline/range charts in sensor cards (degrade to value-only; no fake
  trend), canonical device-group membership beyond curated block cards, focus Edit group scroll
  is best-effort, Playwright desktop/mobile + axe not run and existing Home e2e specs expect the
  old masonry DOM in read-only mode (must be updated with T014/T015). No old Home components were
  deleted because the edit surface still uses them.

## Review findings fixed (2026-12-30)

- **Featured conflict on drag**: moving a `featured` device card into a group that already has a
  featured card produced a layout the backend rejects. `moveHomeCard` now clears the moved card's
  size to auto for that transfer; dialog/move tests cover the rule.
- **Standalone visibility-only move**: an explicit size passed with `destination = null` could be
  written before the early return. The standalone branch now always clears `size`.
- **Tall option shown for binary/long readings**: the placement dialog offered Tall for every
  device; it now passes reading facts so Tall appears only for short numeric non-binary readings,
  and the label reads "Featured — large card" (no chart promise yet).
- **Unused/speculative domain API and field**: removed unused `setHomeCardSize` and the unused
  `kind` field from `QuietReadingFacts`; tests use `moveHomeCard`/`homeCardSizeError` instead.
- **Safety trio fallback presentation**: a lone safety reading now renders with the `status`
  presentation (compact 6×1) instead of keeping safety vertical styling while using compact
  footprint; safety trio count remains the only way to get 4×2 tiles.
- **Duplicate safety list**: QuietReadingCard now imports `QUIET_SAFETY_EXPOSES` from
  `domain/home/quietReading` instead of keeping its own set.

Re-run after fixes: affected Jest suites 45 tests pass; `npm run build` pass; `npm run lint`
0 errors (113 pre-existing warnings).

## Continued work (2026-12-30)

- Added section heading status badges (`All good` / `N open` / `N stale` / `N offline` / `Safety alert`)
  via pure `quietSectionBadge` in `domain/home/quiet.ts` and composable
  `composables/home/useQuietSectionStatus.ts`; wired into `QuietSections.vue` and
  `QuietFocusPanel.vue`. Heading badge uses text plus dot and token soft/strong colours.
- Added `quietSectionBadge` priority tests (safety alerts → offline → open → stale → all good;
  empty section has no badge).
- Re-ran: `domain/home/quiet.test.ts` 6 pass; `npm run build` pass; `npm run lint` 0 errors
  (113 pre-existing warnings).

## Continued work 2 — sparkline trend (2026-12-30)

- [x] Added `domain/home/quietChart.ts` with pure `quietSparklinePoints` for bounded numeric
  history, and tests in `domain/home/quietChart.test.ts` (numeric mapping, padded bounds, equal
  values, empty/non-numeric/single-point/binary degradation).
- [x] Added `composables/home/useQuietSparkline.ts`: loads one 24-hour `auto` history request per
  featured/focus numeric card through the existing shared `acquireHistory` queue; releases on
  target change/unmount; queue/network failures stay value-only (no fake trend or extra error UI).
- [x] `QuietReadingCard` renders the polyline only when `sparkReady`; binary cards never request
  history. Focus cards use a taller chart area, featured section cards get the compact one.
- Checks: `quietChart.test.ts` + `quiet.test.ts` 8 pass; `npm run build` pass; `npm run lint`
  0 errors (113 pre-existing warnings).
- Remaining: sparkline has no axes/labels (shape only, same as HA sensor card); integration/weather
  charts and Panel-mode reuse are still out of scope. Existing e2e/browser checks still not run.

## Continued work 3 — canonical group readings in Focus (2026-12-30)

> Superseded by Follow-up 2 (2026-12-30): user rejected canonical-group expansion. Focus now shows
> only the cards placed on Home for the group; `domain/home/focus.ts` and its test were deleted.

- [x] Added `domain/home/focus.ts` `quietFocusBlock(block, layout, devices)`: appends every
  measurement expose of devices assigned to the block's canonical device group (`group_id || id`)
  after the curated Home placements, deduplicating by source key. Missing/unloaded groups and the
  virtual Home section return the block unchanged.
- [x] `QuietFocusPanel.vue` now focuses the expanded block (count, status badge, card grid), so
  Focus shows group-only sensors that are not pinned to Home, while Home sections stay curated.
- [x] Tests: `quietFocus.test.ts` 2 pass (curated-first/dedup/measurement-only ordering; null
  layout + virtual Home unchanged).
- Checks: `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings).
- Spec open question resolved: canonical membership = device-groups `assignments[deviceId] ===
  group_id || block.id`; no backend change required.
- Remaining: range/comfort bars, section-level alarm action, editor-surface migration/deletion,
  Playwright/axe/theme/viewport verification.

## Review 2 fixes (2026-12-30)

- Sparkline requests are now limited to `entity.type === 'numeric'` (previously any non-binary
  expose, including enum/text, could enqueue a history request that could never draw a line).
- Section badge counts separate `offline` from other `unavailable` states (starting/unknown/
  disabled/removed): offline stays danger `N offline`; other unavailable states render warn
  `N unavailable` instead of being mislabelled offline. Composable + `quietSectionBadge` tests updated.
- Re-ran: `quiet.test.ts` + `quietChart.test.ts` + `quietFocus.test.ts` pass; `npm run build` pass;
  `npm run lint` 0 errors (113 pre-existing warnings).

## Review 3 + kiosk assessment (2026-12-30)

- Sparkline history is now restricted to `entity.type === 'numeric'`; enum/text exposes no longer
  enqueue undrawable history requests.
- Section badges distinguish `offline` (danger) from other `unavailable` states
  (starting/unknown/disabled/removed, warn `N unavailable`) instead of mislabelling them offline.
- Reviewed always-on tablet behaviour (Fully Kiosk Browser) without physical hardware; notes and
  settings checklist captured in `docs/tablet-kiosk.md`.
- Checks after review 3: `quiet.test.ts` 6 pass; `quietChart.test.ts` 2 pass;
  `quietFocus.test.ts` 2 pass; `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings).
- Kiosk-relevant strengths: PWA shell/service worker, indefinite WebSocket reconnect with snapshot
  reload, hidden-page polling pause, Panel mode wake lock + exit PIN, shared bounded history queue.
- Kiosk risks documented for on-device testing: screen sleep, multi-day WebView memory, stale
  assets after deploy, half-open sockets after Wi-Fi drop, `.local` mDNS reliability, self-signed
  certs, session loss, burn-in, background effects on low-end tablets.

## Kiosk-friendly navigation + memory review (2026-12-30)

- [x] Added browser-local desktop sidebar collapse (`useNavCollapsed.ts`, `AppShell.vue`,
      `NavSidebar.vue`, `AppHeader.vue`): subtle collapse button beside the logo; collapsed state
      hides the nav column and reuses the existing header menu button to expand; mobile drawer
      unchanged; persisted as presentation preference only.
- [x] Reviewed new Quiet components for always-on leaks: `useQuietSparkline` releases its history
      subscription on target change/scope dispose and generation-guards late replies;
      `useQuietSectionStatus` uses the shared `useNow` timer with scope cleanup; no per-card
      intervals or listeners remain after unmount.
- [x] Documented kiosk setup/risks and the sidebar recommendation in `docs/tablet-kiosk.md`.
- Checks: `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings).

## Review 4 — collapsed nav mobile regression (2026-12-30)

- Collapsed desktop sidebar preference could leak into the mobile drawer: with `navCollapsed`
  persisted, tapping the mobile menu only expanded the preference instead of opening the drawer,
  and the header label/aria-expanded described desktop state.
- `AppShell.vue` now tracks `matchMedia('(min-width: 961px)')` (listener removed on unmount) and
  passes `navCollapsedDesktop` to `AppHeader` / toggle logic; mobile drawer keeps its own state.
- Re-ran `npm run build` (pass) and `npm run lint` (0 errors, 113 pre-existing warnings).
- Deferred with reason: comfort/range bars need target thresholds that the device metadata does
  not provide (hard-coded 18–22 °C / 40–60 % would be invented truth); writable safety alarms use
  the existing quick toggle, read-only ones open the history/sensor dialog. Editor-surface
  migration and Playwright/axe/theme/viewport rewrites remain open.


## Editor migration + cleanup (2026-12-30)

- [x] Added `QuietEditSection.vue`: one edit surface for both named areas and standalone cards on
  the 12-column Quiet grid, keeping existing `HomeCardItem` drag/remove/move tools, the block drag
  handle (`.nh-area-handle`), move earlier/later, rename/delete area, delete standalone confirm and
  Add tiles. Cross-section card drops and reorders emit the same editor intents.
- [x] GroupDashboard now renders `QuietEditSection` for every block in Edit layout; deleted
  replaced `AreaCard.vue`, `HomeStandaloneCard.vue`, `HomeBlockHeader.vue`, `HomeCardList.vue`.
  No imports/usages remain.
- [x] Edit card column spans reuse `quietCardRole` / `quietRoleFootprint` (device columns by role,
  non-device full width); below 640px all edit cards span full width.
- Checks: `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings).
- Remaining: T015 browser/Playwright/axe/theme/viewport verification; old Home e2e DOM
  expectations need updating and running in an environment with the test fixtures.

## Full diff review (2026-12-30)

Fixed:
- Standalone placements no longer collapse into an appended virtual "Home" section, which broke
  accepted block order. Read-only `quietBlocks` now maps every block in order; a standalone
  placement stays in place as its own single-card section named with `homeCardTitle`.
- Collapsed desktop nav header button now reports `aria-expanded=false` while the nav is hidden
  (`!navCollapsed && navOpen`) instead of `true` with an "Expand navigation" label.
- Sparklines now refresh every 15 minutes while visible through the shared `useNow` bucket clock
  (no per-card interval); a failed refresh keeps the previous chart instead of blanking it, and
  hidden tabs skip the refresh. Target changes still clear old points immediately.

Remaining known items (not regressions introduced here):
- E2E specs for Home still target removed editor/read-only DOM; not rewritten or run here.
- `QuietReadingCard` does not expose range/comfort bars (no threshold metadata).
- Existing 113 lint warnings are pre-existing and untouched.
- New shared 15-minute clock keeps one timer while any sparkline card exists; hidden tabs still
  skip work inside the callback.

## Remaining-findings sweep (2026-12-30)

- [x] Sparkline visibility retry: `useQuietSparkline` now includes document visibility in its watch
  key and cleans up its one `visibilitychange` listener on scope dispose, so a bucket skipped while
  hidden refreshes as soon as the tab becomes visible again.
- [x] Read-only safety alert action: active alarm/smoke/leak/fault cards now show a text `Open`
  button (danger-soft token style, aria-label `Open <reading> sensor`) in place of the bare chevron.
- [x] Added `useNavCollapsed.test.ts` covering collapse/expand/toggle persistence and the
  presentation-only storage key.
- Checks: new test passes; `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings).
- Not fixable here without more inputs: range/comfort bars need threshold metadata; Home Playwright
  specs need the Go/mock fixture environment; physical kiosk soak needs the tablet.


## Independent reviewer findings fixed (2026-12-30)

- Semantic expose names: `quietReadingFacts`, `QuietReadingCard` and `useQuietSectionStatus` now
  use `exposeSemanticName` so opaque ESPHome/provider IDs with `device_class` still classify
  smoke/leak/alarm as safety and door/window as contact. Added `quietReading.test.ts` (renamed
  `quietFocus.test.ts` → `focus.test.ts` for test ownership).
- Legacy import: `importLegacyHome` preserves matching cards' accepted `size`; export regression added.
- Standalone edit cards: `QuietEditSection.columnsFor` returns 12 for standalone blocks.
- Move dialog: remembered size survives temporary option removal (Home / featured-taken group /
  unloaded device); select reflects only valid options and saves the remembered choice when valid.
- Missing device/expose: explicit Unavailable/Reading unavailable/Device unavailable states,
  muted tone, dead history button removed by opening dialog without entity guard; removed
  wrong Offline label. Tall/safety cards keep the history affordance.
- Touch targets: coarse-pointer rules give new focus/toggle/more/Open/switcher/nav-collapse controls
  ≥ `--nh-touch-h` (44px) hit areas.
- Focus → Panel: Focus Panel link passes `returnTo` + `focus`; `PanelMode` initializes
  `selectedId` from `focus`, so exit returns to the focused URL.
- Size options parity: Tall requires numeric short value (≤7 formatted chars); Featured is hidden
  for binary readings in the dialog.
- Dead styles/props removed (`is-first-row` read-only rule, `.nh-tiles` standalone rule,
  unused `is-standalone`, unused `block` prop on QuietReadingCard); Quiet section classes include
  `nh-area nh-home-block` and quiet cards expose `data-card-id`/`data-device`/`data-expose`/
  `data-presentation`/`data-tone` compatibility hooks.
- Collapse focus: collapsing sidebar moves keyboard focus to the header expand button.
- Kiosk doc updated for the 15-minute visible sparkline refresh.
- Spec AC-11 updated to the approved 12-column focus grid.
- Remaining: Home e2e/axe/theme/viewport specs still need fixture-backed rewrite/run (not available
  here); no live tablet soak.

## Final review fixes (2026-12-30)

- Touch targets: coarse-pointer cards now use a padded frame and taller grid rows (84px sections,
  104px focus) so 44px pseudo hit areas stay fully inside overflow:hidden cards; visual controls
  remain compact; tall/safety toggles covered by the same pseudo area.
- PanelMode focus: page list is built from full layout order and includes a focused block even when
  all its cards are panel-hidden (real tab/index, no invalid -1 tablist); loading guard only while
  layout is unresolved; empty focused page renders inside the normal pager.
- moveHomeCard explicit Featured clears competing roles only in the actual destination group
  (`sizeGroup = target`), so moving explicitly to standalone cannot clear the source group's
  Featured card. Regression tests added.
- Stale binary Featured parity: known non-binary siblings occupy the slot; missing sibling facts
  no longer hide Featured; unknown own facts preserve an existing Featured size but never allow a
  new Featured choice; saveCardMove rejects binary Featured regardless of destination.
- Final checks: affected Jest 10 suites / 56 tests pass; `npm run build` pass; `npm run lint`
  0 errors (113 pre-existing warnings); backend settings tests/build/vet pass.
- Residual: physical tablet soak remains unrun.

## Follow-up — read-only layout parity and calm card colours (2026-12-30)

- [x] T030 Spec/plan follow-up AC-14–AC-16 recorded before implementation.
- [x] T031 Share the block grid between QuietSections and edit; preserve standalone block kinds.
- [x] T032 Fix QuietSectionCards auto rows/natural-height non-device cards; remove IntegrationTile
      non-panel width caps.
- [x] T033 Neutralise card surfaces in QuietReadingCard and EntityTile; keep kind hue on icons and
      chart strokes and semantic warn/danger chips/borders.
- [x] T034 Add view/edit alignment and neutral-surface browser assertions; run Jest/lint/build/e2e.

Verification evidence (follow-up):
- `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings);
  `npm run type-check:e2e` pass.
- Affected Jest (domain/home, contracts/home, useHomeEditor, useHomeGrid): 12 suites / 76 tests
  pass. Not run: full `npm test`; unrelated existing `useHomeLayoutFiles.test.ts` fails under
  local Node 18 with `ReferenceError: File is not defined`.
- `npm run build:e2e` pass; desktop `e2e/home.spec.ts` + `e2e/EntityTile.spec.ts` 26/26 pass
  (including new AC-14/AC-15/AC-16 test covering standalone device cards, integration fill, and
  Fleece dark/light + Graphite dark + Ember dark surfaces; existing responsive/theme geometry
  sweep 390–1680 also passes); mobile `e2e/home.spec.ts` 5/5; desktop
  `e2e/DeviceGroupsDialog.spec.ts` 9/9.
- Review fixes: standalone device cards now fill their single-track block in view; shared
  `quietBlockClasses` domain helper replaces duplicated view/edit class logic with unit coverage;
  removed dead `.q-other.is-focus` class binding.

## Follow-up 2 — D2 status treatment + compact curated Focus (2026-12-30)

- [x] T040 Apply D2 status treatment to Home Quiet cards (4% stale tint + footer note, neutral
      starting, no amber outlines/pills), flatten safety trio to compact 1-row cards.
- [x] T041 Apply the same neutral-card rules to Home edit tiles, All devices starting cue and
      integration inventory stale cards.
- [x] T042 Focus shows only curated Home cards (removed `domain/home/focus.ts` expansion) on a
      bounded 4-column grid with featured 2×2 / tall 1×2 / wide 2×1 / compact-safety 1×1;
      sparkline only on the featured card.
- [x] T043 Update EntityTile/DevicesLens/Home browser coverage and run build/lint/type-check/e2e.

Verification evidence (follow-up 2):
- `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings);
  `npm run type-check:e2e` pass.
- Affected Jest (domain/home, domain/devices/presentation, contracts/home, useHomeEditor,
  useHomeGrid): 12 suites / 80 tests pass.
- Desktop Playwright: `home.spec.ts` + `EntityTile.spec.ts` + `DevicesLens.spec.ts` 43/43 pass
  (includes new Focus curated/compact-grid test and D2 surface assertions); mobile
  `home.spec.ts` + `EntityTile.spec.ts` 8/8 pass; desktop `ConnectionsPage.spec.ts` 33/33 pass.
- Review/fix notes: removed obsolete `focus.ts` + `focus.test.ts`; status pills removed from
  QuietReadingCard except active-alarm chip; starting tone is neutral/muted; focus grid bounded to
  `65rem` and mobile collapses to two columns.
- PR review follow-up: aligned PanelButton/PanelDeviceSheet starting/unknown/disabled cues to the
  muted neutral state; restored stale Integration card/row hover feedback; added stale tint and
  panel status-class assertions. Re-ran: build/lint/type-check pass; affected Jest 12 suites / 80
  tests; desktop Home/EntityTile/DevicesLens/PanelDeviceSheet/panel 66/66; mobile
  Home/EntityTile/PanelDeviceSheet 12/12.

## CI follow-up (2026-12-30)

- Kept QuietReadingCard's `.nh-tile-body` history button and `.nh-tile-label` text span so
  fixture-backed EntityViewDialog/DeviceMetrics flows target the real body/label rather than
  adding old visual classes.
- Split the Quiet tile's toggle icon from the history button, so the whole reading body opens
  history without nesting buttons, and kept toggle/quiet surface interactions working for pending
  confirmations.
- Restored last-known reading values for starting/not-restored states; compact status chip and
  detail copy now distinguish Starting, Stale, No updates, Offline, Disabled, Unavailable and
  Device removed without relative timestamps on fresh online tiles.
- Scoped edit-section `.nh-area-head` compatibility to named areas so standalone integration cards
  no longer appear as extra area headings during reorder/rename/delete flows.
- Updated EntityTile.spec.ts to assert Quiet Grid DOM/semantics (data-presentation, status chip,
  quiet note, disabled/missing controls) and removed stale masonry/timestamp assertions.
- Local fixture-backed checks: EntityTile desktop 10/10 and mobile 2/2; home.spec desktop 15/15
  and mobile 5/5; EntityViewDialog battery/empty-history/opens-full-screen cases; devices spatial
  mapping; Home layout JavaScript suite/build/lint remain green.
