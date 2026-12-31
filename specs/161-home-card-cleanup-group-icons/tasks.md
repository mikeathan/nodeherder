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

Verification evidence:
- Backend: `gofmt` on touched Go files; `go test ./models/settings/... ./internal/api/...` pass.
- Frontend: `npm run build` pass; `npm run lint` 0 errors (113 pre-existing warnings);
  `npm run type-check:e2e` pass; affected Jest 13 suites / 80 tests pass.
- `npm run build:e2e` pass; desktop `home.spec.ts` + `EntityTile.spec.ts` +
  `DeviceGroupsDialog.spec.ts` 37/37 pass; mobile `home.spec.ts` + `DeviceGroupsDialog.spec.ts` +
  `EntityTile.spec.ts` 10/10 pass.
- Not run: full `npm test` under the local Node 18 runtime (pre-existing unrelated
  `useHomeLayoutFiles.test.ts` `File is not defined`); physical tablet soak.
