# Tasks: Home clean cards and custom group icons

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md)

## Implementation

- [x] T001 Backend icon fields + shared icon-token validation for Device Groups and Home blocks;
      copy/sync icon through migration, group save, Home save and ETags; Go tests.
- [x] T002 Frontend types + contracts for optional group/Home icon token; Jest contract tests.
- [x] T003 Domain group icon options/normalizer/setGroupIcon + icons registry paths; Jest tests.
- [x] T004 Groups dialog icon picker + list/detail icons; Home sections/Focus render group icon.
- [x] T005 Quiet card cleanup (header name only, single icon, no chevrons/notes/chips/section
      badges, faint issue tints + tiny cue glyph, 86px spacing); update tests.
- [x] T006 Verification: Go + Jest + lint + build + type-check + desktop/mobile Playwright.

Review follow-up fixed:
- **Accessibility:** card accessible label now includes Stale / Starting / Alert active / No updates
  status, with hidden status text for screen readers; the value button is labelled
  `<label>: <value>, open details`.
- **Icon lifecycle:** unbound Home group blocks reject icons, deleting a group clears its icon from
  bound Home areas, legacy Home import preserves `group_id`/`icon`, empty icon tokens are coerced
  consistently, and an unknown stored token can be reset to Home in the picker.
- **Layout/touch:** header gap raised to 0.7rem (11.2px), muted issue tint aligned to 4%, coarse
  pointer picker buttons use `--nh-touch-h` (44px).
- **Coverage:** added Go API icon round-trip/validation/Home sync/clear test, DeviceGroups ETag icon
  test, legacy import icon test, icon-clear e2e step, and full-card click test.

- **Second re-review fixes:** null/empty icon tokens handled consistently across Go, TS contracts
  and the mock server; coarse picker targets; Go API test now asserts Home GET/PUT icon round-trip
  and Home ETag changes on sync/clear; added unknown-token reset e2e and muted 4% tint assertion.

- **CI axe fix:** value button accessible name now includes the visible reading
  (`<label>: <value>, open details`), resolving `label-content-name-mismatch` seen in CI
  GlobalSearchDialog and main-route axe suites (desktop + mobile verified).

Final verification:
- Backend: `go test ./models/settings/... ./internal/api/...` pass.
- Frontend: `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings);
  `npm run type-check:e2e` pass; 13 Jest suites / 80 tests pass.
- `npm run build:e2e` pass; final desktop `home.spec.ts`, `EntityTile.spec.ts`,
  `DeviceGroupsDialog.spec.ts` — 39/39 pass, plus `DevicesLens.spec.ts`,
  `PanelDeviceSheet.spec.ts`, `panel.spec.ts` — 39/39 pass; mobile `home.spec.ts`,
  `EntityTile.spec.ts`, `DeviceGroupsDialog.spec.ts` — 10/10 pass.
- Not run: full `npm test` under the local Node 18 runtime (pre-existing unrelated
  `useHomeLayoutFiles.test.ts` `File is not defined`); physical tablet soak.
