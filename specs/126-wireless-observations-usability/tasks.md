# Tasks: Usable BLE device classification, tracking and visualisation

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete (local verification recorded)

- [x] T001 — Add BLE metadata parsing (company/vendor, service UUIDs, appearance, Apple type hint), coarse device type, family token and tests in `backend/internal/observations/ble.go`, `ble_test.go`; IDs: FR-01, AC-01/02.
- [x] T002 — Family summary keys (`fam:<token>`), restart-safe same-day baseline merge in recorder, periodic in-progress saves and tests in `summarise.go`, `summarise_test.go`, `summaries/store.go`; IDs: FR-02, FR-04, AC-03/09/10.
- [x] T003 — Wire live reference RSSI, previous-class hysteresis, persisted transitions and reachable transient threshold in `classify.go`, `service.go`, `hub.go`, tests; IDs: FR-03, AC-05..08.
- [x] T004 — Resolve family triage decisions and attach `vendorName`, `deviceType`, `family`, `summaryKey` additively in models/service; IDs: AC-04.
- [x] T005 — Extend frontend observation types/contract parser for optional metadata/summary key and update contract tests; IDs: FE-02, AC-01/02.
- [x] T006 — Humanize titles/metadata, add signal-trend delta wording, add bounded session range-activity domain/component/composable with tests; IDs: FR-06/07, AC-11..17.
- [x] T007 — Update e2e fixture assertions and add heatmap/bearing honesty browser test; IDs: AC-15..17.
- [x] T008 — Run checks and record results; gates: NH-05:
  - Backend: `go test ./internal/observations/...`, `go test -race ./internal/observations/...`, `go vet ./internal/observations/...`, `go test ./internal/... ./models/... ./utils/... ./store/...` — PASS.
  - Backend full `go test ./...` / `go build ./...` — BLOCKED by pre-existing unreadable `backend/data/device-providers` permission (`open data/device-providers: permission denied`), unrelated to this change.
  - Frontend targeted Jest (`domain/observations`, `contracts/observations`, `useObservationViewer`, `theme/tokens`) — 7 suites / 199 tests PASS.
  - Frontend full `npm test -- --runInBand` — 182 suites / 1323 tests pass; 6 suites fail pre-existing environment assumptions (`File is not defined`, `globalThis.crypto` descriptor, locale weekday comma formatting) unrelated to changed files.
  - Frontend `npm run lint` — 0 errors, 116 pre-existing warnings; `npm run build` — PASS; `npm run type-check:e2e` — PASS.
  - Browser: `npx playwright test e2e/wireless.spec.ts --project=desktop` — 41 passed; `--project=mobile` — 4 passed.
- [x] T009 — Versioning: MINOR bump `frontend/package.json` + lockfile to `3.12.0` (new user-visible BLE metadata/titles, family triage/classification, activity heatmap).
