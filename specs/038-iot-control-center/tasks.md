# Tasks: Extensible IoT control center

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: implementation and validation in progress

- [ ] T001 — Inventory device identity, state, command, automation, persistence, WebSocket and public consumers; IDs: AC-02–05, AC-08; record code paths and compatibility hazards in research.
- [ ] T002 — Import exact `mycontroller-org/esphome_api@v1.4.0` into a pinned nested Go module with license/NOTICE, upstream revision, local replace, CI/Docker and dependency-maintenance documentation per [ADR 002](adr-002-esphome-client.md); IDs: FR-06, AC-10. Source, license, local replace, CI and Docker module-copy changes are in place; `docker build -f Dockerfile -t nodeherder-iot-build-check .` from backend passed. Dependency-scanning verification remains outstanding. Do not publish a fork or send upstream messages without authorization.
- [ ] T002a — Reproduce the socket leak, timestamp race and oversized-frame panic in isolated companion tests for the patched source files; fix socket ownership, synchronization, framing bounds and context-cancellable shutdown. Cover malformed messages (unknown types are handled separately by spec 113), concurrent I/O,
request waiters and idempotent close; IDs: AC-10, BE-03; depends: T002. Cleanup, timestamps, bounded frames, cancelled handshake, waiters and cancelled concurrent close have regression tests. Encryption/write serialization was added; independent concurrency and malformed-protocol coverage remain outstanding.
- [ ] T002b — Verify patched plaintext and Noise handshakes, invalid keys, entity discovery, subscription and commands with independent fake peers, fuzzing and race tests; record package version and limitations; IDs: AC-01, AC-04, AC-09–10; depends: T002a. A loopback responder using independently implemented Python noiseprotocol 0.3.1 completed an NNpsk0 handshake, inventory, state subscription and command exchange with the patched Go client. The temporary loopback fixture was removed after the evaluation; Python was a test dependency only. Broader firmware interoperability remains unverified.
- [ ] T003 — Verify version-specific firmware metadata and spatial semantics from source or separately scoped read-only inventory; IDs: AC-07, Q-02. The user explicitly requested a read-only check of their device: on 2026-10-31 its Native API identified Everything Presence Lite project 1.5.0, ESPHome 2026.10.0 and API 1.19. Its discovery inventory included three active flags and X/Y target sensors; the adapter accepted all 74 entity descriptors, with two service definitions ignored. Its one LED reported on/off capability only. A read-only subscription successfully decoded reported states from all supported state kinds without printing values or sending commands. This did not validate target semantics, persistent application connectivity or command behavior. The system `nc` executable connected to the device, while Go and Python network clients in the agent environment received EHOSTUNREACH; the cause was not established.
- [ ] T004 — Complete security, target policy, public exposure, key ownership and recovery design; IDs: AC-08, Q-03–04; [ADR 001](adr-001-device-boundaries.md) records a proposed boundary but requires concrete storage, network and recovery details.
- [x] T004a — Validate numeric RFC 1918/4193 targets, ports and optional 32-byte Base64 Noise keys without revealing input; reject hostnames and unsafe address ranges before a provider can dial. IPv4-mapped IPv6, zone identifiers and boundary ports covered in isolated tests; IDs: AC-08, NH-03. The onboarding handler and dialer are not yet implemented and must use these checks.
- [ ] T004b — Implement a separate encrypted enrollment repository using the established encrypted-record primitives, with atomic bounded writes, key separation, backup/restore, rotation and tests for corrupted data and duplicate endpoints; IDs: AC-08, NH-06.
- [ ] T005 — Define provider, entity, routing, state, WS/HTTP contracts, migration and acceptance tests; IDs: AC-01–07, AC-11, Q-05; [the contract](contracts/device-provider.md) now records implemented ownership, bounds and wire shapes; remaining open rows and schema-migration/rollback evidence are listed in its reconciliation table; review all constitutional gates before production edits.
- [ ] T006 — Implement and test existing device pipeline integration and command routing while preserving Zigbee behavior; IDs: AC-02–05; depends on T004–T005. Stable provider IDs, collision checks, ordered provider registration/reports/offline, generation replacement, ESPHome sink and shared UI/automation command boundary are implemented with isolated tests; additional end-to-end and failure-path coverage remains outstanding.
- [ ] T007 — Implement and test ESPHome onboarding, persistence, lifecycle, discovery, subscription and supported commands using isolated fakes; IDs: AC-01–04, AC-08–10; depends on T002b, T004–T006.
- [ ] T007a — ESPHome session has bounded ingress and command queues, inventory, subscription, cancellation and fake-client coverage. A single-device supervisor has reconnect/backoff, offline status and isolated tests; application command routing, registry health propagation and end-to-end peer verification remain outstanding.
- [ ] T007b — Provider manager and ESPHome driver restore and supervise persisted enrollments; protected onboarding, edit and removal, encrypted key-volume configuration, shutdown and classified connection health are implemented. Physical identities are bound before discovery and duplicate or changed identities are rejected. Independent native interoperability verification remains outstanding.
- [x] T007c — Fix ESPHome cross-origin browser preflight: reproduced the missing `X-NodeHerder-Request` allow-header on the running backend, permitted it only on ESPHome routes for configured origins, and tested allowed, disallowed and unrelated routes without weakening authentication. The existing running backend must be restarted to use the fix.
- [ ] T008 — Add ESPHome onboarding, device settings, discovered controls and real-time state within the existing UI per [UI design](ui-design.md), without changing existing layouts, colors, styles or Zigbee presentation. Add/manage dialogs, discovery candidates, protocol label, discovered labels and generic controls are implemented; final accessibility and before/after visual verification remain outstanding.
- [ ] T008a — Fix misleading ESPHome management empty/error/loading states, fence close/reopen requests and identify registry/enrollment mismatches without automatic data changes. Bound and alphabetize ESPHome-only readings, configuration and diagnostics with accessible search and pagination; cover mismatches, failures, navigation and unaffected legacy devices with isolated tests.
- [ ] T008b — Reproduce and fix early live reports lost while an initial snapshot is loading, with bounded buffering and tests for unknown devices, unknown fields and overflow. Verify the physical device using read-only diagnostics only.
- [ ] T009a — Make the spatial view's missing-mapping state and setup steps visible above the graph, including how discovered X, Y and active entities correspond; do not infer capabilities or alter device settings.
- [ ] T009b — Prevent live device updates from resetting mapping drafts or entity pagination. Reject incomplete, duplicate-axis and unavailable-entity selections with actionable errors; test editing while live reports arrive and verify invalid settings are not sent.
- [ ] T009d — Warn and block clearly mismatched numbered target/axis labels and wrong numbered rows while leaving unknown label schemes usable; cover both matching and mismatching discoveries.
- [x] T009e — Filter recognized target selectors to the matching target/axis while retaining unknown-label fallback and visible invalid saved selections. Reduce mapped-coordinate presentation throttling to 250 ms with bounded-output and regression coverage.
- [ ] T009c — Add a collapsible spatial help guide in the existing integration-help style, with accessible mapping and coordinate illustrations, keyboard operation, responsive layout and truthful troubleshooting; verify without touching household devices.
- [ ] T009 — Implement evidence-backed spatial mapping and accessible display; IDs: AC-07; depends on T003 and T005–T008. Generic explicit mappings and display options use existing per-device settings. Mapped coordinates receive bounded presentation-only freshness updates for repeated physical reports, and expire after five seconds without a report. Mocked desktop/mobile tests cover mapping submission, target display and offline behavior at 1440, 768 and 375 pixels. Live target semantics and persistence through a running application remain to be verified.
- [ ] T010 — Run required patched-module and backend/frontend, race, fuzz, contract, failure, accessibility and viewport checks; record results and unrun device checks; IDs: AC-01–12.
- [ ] T010a — Dependency scan on 2026-10-31 reported 27 reachable vulnerabilities in the existing Go toolchain and two existing dependencies (including `golang.org/x/net` and Eclipse Paho). The branch raises x/net from v0.33.0 to v0.34.0; the scanner's fixes for some findings require Go 1.26, above the repository's declared Go 1.24 and CI/Docker Go 1.25. Assess and remediate without silently changing the supported toolchain.
- [ ] T011 — Audit final diff against SOLID, DRY, state ownership, lifecycle, Go/Vue rules and public documentation; record findings and actual checks; gates: NH-01–06, BE-01–05, FE-01–05.
- [ ] T012 — Fix canceled manager operations, safe discovery fallback, entity grouping, spatial active semantics, inventory sorting and settings clarity; add owned regression tests and verify supported/unsupported control coverage. Recovery, grouping, safe text fallback and frontend clarity are implemented. Unknown entity types and advertised advanced light controls are explicitly identified as unsupported; implementing them remains outstanding. Active can be change-only, so a time-based expiry is unsafe without a device reporting guarantee.

## Latest verification

- Backend full test/build/vet and targeted provider, settings, store and lifecycle race tests passed. Patched client race tests and a three-second encrypted-frame fuzz run passed. The Docker build succeeded.
- Frontend unit tests passed (94 suites, 526 tests); build and lint passed with 28 existing warnings. Isolated Playwright checks passed for enrollment/management and spatial view on desktop and mobile, including 1440/768/375-pixel spatial layouts, plus a provider action confirmation check.
- The independent Noise fixture completed encrypted discovery, subscription, state and command exchange on loopback. The user-requested physical check was read-only and did not send control commands.
- A complete running-application-to-device connection has not been demonstrated: Go/Python clients in the agent environment received EHOSTUNREACH while the system `nc` client reached the device. The user's application hosting environment was not established. Security scan findings are recorded in T010a.
- Existing Graphify graphs were preserved rather than overwritten: backend source paths conflicted during staged merge, and the frontend semantic refresh required more concurrent agent slots than available. Neither merged source graph is current.

## Review corrections

- [x] T013: Fix session-owned availability and nonblocking keepalive; regressions and race checks (AC-13).
- [x] T014: Support automation buttons and observable guarded stateless submissions (AC-14).
- [x] T015: Fence management mutations, preserve rows and operation errors, disable conflicting controls (AC-15).
- [x] T016: Preserve bounded public metadata and entity classes; improve About and unnamed enrollment labels; audit documentation (AC-16).
- [x] T017: Run full checks and mocked UI regressions; record remaining release gates honestly.

### Review correction evidence — 2026-10-31

- AC-13: `TestQuietProviderAvailabilityBelongsToSession` crosses the existing monitor's real ticker boundary with a 48-hour-old report, then verifies explicit session-offline behavior. `TestSessionDelayedPingDoesNotBlockReports` uses controlled tick/report channels and verifies cancellation joins a pending ping.
- AC-14: backend `TestProviderButtonAutomationUsesNull`, frontend owned automation validation and command-composable regressions cover null-only button payloads, no optimistic state, bounded duplicate suppression and disconnect cleanup.
- AC-15: mocked browser tests cover polling that preserves save errors and loaded rows, plus save completion after close/reopen without clearing a new draft; conflicting edits are disabled.
- AC-16: sink tests verify bounded/allowlisted public metadata and entity classes; device JSON tests cover old records and metadata round-trip. Domain tests preserve hashed IDs and semantic binary words. Browser tests verify About and unnamed management labels on desktop/mobile.
- Full backend tests, build and vet passed. Affected provider/services/controllers/automations/store/device race checks and nested client/connection race checks passed.
- Frontend unit checks passed at 94 suites/535 tests in earlier runs. A subsequent run concurrent with backend/browser checks failed the existing history performance benchmark (p95 178 ms against 100 ms); no history code changed. A serialized final result follows.
- Fresh Docker build, dependency vulnerability scan, full browser suite, physical-device connectivity and broader firmware interoperability were not run for these corrections. Earlier security/interoperability gates remain open, with no inferred approval or production-readiness claim. Existing graphs were not refreshed.

- Final serialized frontend run: `npm test -- --runInBand` passed (94 suites, 535 tests), followed by passing `npm run build`, `npm run lint` (28 existing warnings) and `npm run type-check:e2e`. The timing failure above did not reproduce without concurrent checks.
- Final targeted browser command: `npx playwright test e2e/devices.spec.ts e2e/ExposeControl.spec.ts --grep 'ESPHome|provider button'` passed all 16 desktop/mobile checks (53.5 s), including the new error/race/metadata cases.
- Final backend `go test ./... && go build ./... && go vet ./...` passed. Race command: `go test -race ./internal/deviceproviders/... ./internal/services ./internal/controllers ./internal/automations ./store ./models/devices` passed; changed automation/provider packages were rechecked after their final regressions. Nested `go test -race ./pkg/client ./pkg/connection` passed. `git diff --check` passed.
- Final review: corrected findings have regression evidence; device commands remain unconfirmed until reports, stateless feedback says requested, metadata is bounded/allowlisted, mutation completions are generation-fenced, owned keepalive work is closed/joined, and test additions use their production owners' companion files. No new exception or maintainer approval is asserted.

- [x] T018: Refactor snapshot loading into focused request/replay responsibilities and audit/refactor the other changed frontend owners without behavior changes. Verify existing failure/lifecycle/contract tests and mocked UI checks; record results.

### Feature-folder grouping evidence — 2026-10-31

- ESPHome, spatial, provider and device-page modules now live in feature subfolders under `components/device`, `components/device-list`, `composables`, `domain` and `services`, with tests mirrored under `__tests__/`. Public import paths that resolved through folder indexes (`@/domain/devices`, `@/domain/spatial`, `@/domain/esphome`) were preserved by moving the existing modules to `index.ts`; all other imports were updated explicitly.
- `DeviceDashboard` now reuses the extracted `ESPHomeDeviceActions` instead of duplicating header buttons and dialogs.
- `npm run build`, `npm run lint` (28 existing warnings), `npm test -- --runInBand` (99 suites, 557 tests) and the targeted Playwright ESPHome/provider checks (16 desktop/mobile tests) passed after the move. No behavior change was intended or observed.

### Frontend responsibility refactor evidence — 2026-10-31

- `requestSnapshot` now only coordinates fetching, reconciliation and publication. Request lifetime/failure ownership is in `createSnapshotAttempt`; bounded Vuex report/config replay is in `hubSnapshotReplay.ts`, with separate report validation/coalescing, device reconciliation and config replay helpers. Existing overflow, cancellation, logout, timeout, retry and config replay coverage passes. Added companion regressions prove live registry replacement precedence and device addition/report reconciliation without mutating the HTTP snapshot.
- ESPHome contracts now own wire shapes and runtime decoding; the service retains authenticated transport and HTTP error translation, re-exporting types for compatibility. Management list polling/read cancellation moved into `useESPHomeEnrollmentList`; the dialog retains form interactions, confirmation and mutation-generation fencing. Add-dialog reset/input validation/payload/notification helpers separate submission concerns.
- Spatial validation and readable entity predicates live in `domain/spatial.ts`; `useSpatialTargets` owns freshness observation/timer cleanup while the component owns drafts and saving. Target assembly has focused freshness/conversion helpers. Entity inventory ordering now has stable computed dependencies separate from filtering/pagination, removing writes from the filtered computed. Command pending timer setup is shared between state commands and stateless actions. About field definitions moved out of templates.
- Audited the remaining touched frontend production files: small dashboard/list dialog wiring, shared expose renderer/control, automation option labels/validation, icons, protocol registry, contracts/types and static help/radar presentation retain focused existing ownership. No new dependency, store or transport abstraction was introduced. Public helper APIs and lifecycle ownership have JSDoc/comments.
- Final `npm test -- --runInBand`: 94 suites, 538 tests passed. `npm run build`, `npm run lint` (28 existing warnings), `npm run type-check:e2e`, and `git diff --check` passed.
- `npx playwright test e2e/devices.spec.ts e2e/ExposeControl.spec.ts`: all 26 desktop/mobile tests passed, including legacy controls, keyboard/drag confirmation, management cancellation/error flows, metadata and spatial mapping. Automated spatial layout assertions cover 1440/768/375 px. Desktop 1440 and resized 375 captures were inspected; the resized narrow capture retains an open navigation overlay, limiting unobstructed visual QA. Navigation/layout were not changed by this refactor.
- Backend `go test ./... && go build ./... && go vet ./...` passed (cached tests); backend source unchanged in this follow-up, so race checks were not rerun. No household-device traffic. Full unrelated browser suites, fresh Docker/security scanning and previously recorded firmware/deployment release gates remain unrun/open.

## Spatial workspace follow-up

- [x] T019 (AC-17/22): Add live dashboard navigation, shared room/zone canvas, truthful status, trails and contextual help.
- [x] T020 (AC-18/19/22): Add typed/validated workspace persistence, zone and room editing with numeric keyboard alternatives, first-zone guide and undo/reset.
- [x] T021 (AC-20): Add explicit discovered-entity entry/assumed-presence mapping and contextual explanation; preserve confirmed-device semantics.
- [x] T022 (AC-21): Add bounded session heatmap, range selection, activity/coverage summaries, confirmed clear and lifecycle cleanup.
- [x] T023 (AC-17–22): Verify owned pure-domain/settings regressions, mocked desktop/mobile keyboard/offline flows, full required checks and final rule/diff review; refresh existing graphs if possible.
- [x] T024 (AC-23): Add explicit rectangle-to-entity bindings, all-value preflight, requested/confirmed reporting and owned regressions; no household commands.

- [x] T025 (AC-24): Add validated correlated settings acknowledgements, confirmed-only Vuex publication, recoverable spatial draft lifecycle and owned success/failure/timeout/disconnect/identity regressions; preserve legacy WS saves and update mocks.
- [x] T026 (AC-25): Move rectangle bounds/resize rules into domain helpers; capture drag anchors in editor composable; regress crossing, keyboard geometry and undo.
- [x] T027 (AC-26): Use known-distance formatting and theme zone tokens; explain Go/TS polygon predicates and tolerance.
- [x] T028 (AC-24–26): Run required checks, mocked browser failures/keyboard/viewports, inspect final rule diff and refresh graphs; record actual results.

### Spatial workspace cleanup evidence — 2026-10-31

- Split spatial presentation logic into `domain/spatial/{workspace,canvas,view,entry,analytics,device-zones}.ts` and `composables/spatial/`, leaving Vue components to bind state and render. Workspace limits, roles, starter geometry, field labels, help illustrations, view ids and session formatting now have single owners.
- Workspace validation now enforces the same bounded role/shape/entity rules as the backend; duplicate slot counting, polygon area and coordinate bounds are regression-covered.
- Device identity now derives from primary measurement capabilities, with presence ahead of auxiliary lights and discovered labels used for provider-scoped hex IDs. A presence device with an LED resolves to the motion family.
- Provider entity labels fall back to the discovered description or device class when `attributes.label` is absent, so older/partial records never display raw hex entity keys. A 74-entity sink regression proves one provider inventory registers exactly one device, not one device per entity.
- History selector options and history/chart/entity-dialog labels now use the shared display-label helper; expose keys remain the stable query values. Regression tests cover provider hex IDs with description and device-class fallbacks.
- Occupancy investigation: the EPL session remained online with no transport failure. Provider inventory replacement now carries matching **binary** states across reconnects, so change-only occupancy is not reset to unknown before the device republishes; numeric readings are deliberately not carried. A process restart still has no prior in-memory state, so firmware initial-state/transition behavior remains relevant.
- Provider pages split measurements into read-only **Readings** and writable **Controls**, keeping Diagnostics and Device configuration separate; pagination and search remain per section.
- Zone creation and correlated settings saves use a canonical UUID helper that works on non-secure LAN HTTP origins, where Firefox does not expose `crypto.randomUUID`; the fallback uses `crypto.getRandomValues`.
- Context help now includes small inline SVG diagrams for zones, room builder, entry and heatmap; the Live help diagrams remain.
- Heatmap keeps room outline, furniture and sensor as optional context through a simple **Room context** toggle (default on). Zone fills, targets, trails, FOV and handles are always suppressed in heatmap view so activity cells stay legible.
- Spatial mapping selectors now reuse a stable inventory snapshot across live coordinate reports, so an open/changed select is not rebuilt mid-interaction. The browser flow selects and clears Target 2 under a saved partial mapping plus a concurrent live report.
- The spatial view lists inactive target status below the canvas: **Not active**, **Waiting for fresh X/Y**, **Mapping mismatch**, **Not mapped** or **Device offline**. Inactive/mapped targets are never rendered. Live status was removed from the mapping fieldset itself so selectors receive no live-reactive props; mapping remains editable while a target is inactive so it can be configured before detection.
- `npm test -- --runInBand`: PASS (109 suites, 595 tests). `npm run build` and `npm run lint`: PASS (28 existing warnings, zero errors). The status-label browser rerun was blocked by the locally running backend occupying port 4110; e2e type checking passed.
- `npx playwright test e2e/devices.spec.ts --grep 'spatial mappings|ESPHome entity sections'`: PASS (4 desktop/mobile checks), including the Room context toggle and the split Readings/Controls headings. `npx playwright test e2e/DeviceMetrics.spec.ts e2e/EntityViewDialog.spec.ts`: PASS (95, 9 skipped) for history selectors/charts and entity-dialog labels. `npx playwright test e2e/ActivityFeed.spec.ts e2e/SensorReportingSettings.spec.ts`: PASS (14) for shared-label regressions.
- Backend `go test ./...`, `go build ./...` and `go vet ./...`: PASS. No household-device traffic.

## Mapping interaction stability follow-up (2026-11-01)

- [x] T026 — Inspect mapping ownership and existing coverage; record AC-22/23 and
  frontend rule checks before implementation (NH-01).
- [x] T027 — Reproduce pending native selection under live reports in existing
  devices.spec.ts; cover saved complete Target 2 and persistent unmapping (AC-22/23).
- [x] T028 — Correct live-dependent editor updates and/or native selection commit
  in existing spatial source owners; preserve draft and confirmed-save boundaries.
- [x] T029 — Run frontend Jest, lint, build and isolated browser checks; inspect
  task diff against Vue rules and record actual results (NH-05, FE-04).

## Reconciliation evidence — 2026-12-11 (plan WP-04a)

- Amended [spec.md](spec.md): status now reflects the merged implementation; AC-21 points to
  spec 056, AC-23 polygon writes point to spec 042, and BLE is attributed to spec 064. Added
  an open-items section for D-09, D-12 and the client/contract gaps. No acceptance was
  weakened; superseded text is retained as history.
- Amended [contracts/device-provider.md](contracts/device-provider.md): status is now
  "implemented contract"; lifecycle vocabulary, pending-command count, step tolerance,
  unsupported-pattern behavior, enrollment read schema and persistence wording match the
  shipped code. Added a reconciliation table with an explicit disposition for every known
  divergence (documented vs open WP-03/WP-04b/D-12).
- Amended [ui-design.md](ui-design.md): recorded which onboarding controls shipped and that
  the Encrypted/Unencrypted choice and key "Show" control remain open (D-09).
- Removed the unreachable in-session heatmap help branch from
  `frontend/src/components/device/spatial/SpatialContextHelp.vue` and corrected the zone
  help to describe spec-042 polygon firmware writes instead of the manufacturer configurator.
- Open and not claimed done: T005 (contract still has open divergences), T011 (final diff
  audit), and the WP-01/WP-03/WP-04b/05…09 work. Reconcile checkboxes only with their exit
  evidence.

## Key custody and backup evidence — 2026-12-11 (plan WP-03)

- Default managed keyring moved to `<user-config>/nodeherder/device-provider/`; a legacy
  parent keyring is published there once with no-clobber copy semantics and removed
  best-effort (`backend/internal/deviceproviders/enrollment_bootstrap.go`).
  `managedKeyDirs`/`backupKeyDirs` include it, omit it when absent, and keep explicit
  directories strict (`backend/maintenance.go`).
- ESPHome routes use their own 4 KiB handler limiter with the shared 1 MiB route wrapper
  disabled, so oversized bodies are rejected before buffering
  (`backend/internal/api/{esphome,middleware,routes}.go`).
- CI real-stack drill now backs up with `--include-keys`, asserts the keyring entry, removes
  the live keyring, restores, compares hashes and checks the provider DB plus startup logs
  (`.github/workflows/ci.yml`). **Configured, not run for this change** (no Docker daemon
  here); the workflow lint passes.
- Tests: legacy-key migration (`enrollment_bootstrap_test.go`), default-directory selection and
  absent-key handling (`maintenance_test.go`), unsupported record-version fail-closed and a
  wrong-key restore rejection (`enrollments_test.go`,
  `TestEnrollmentRepositoryBackupAndIsolation`). Targeted packages pass; full backend
  `go test ./...`/`go build ./...` unrun here because `backend/data/device-providers` is not
  readable by this user.
- Frontend help change: `npm run lint` (0 errors), `npm run build`, `npm test -- --runInBand`
  (185 suites/1279 tests) and targeted spatial Playwright (2 passed) all pass.
- Docs updated: `backend/README.md`, `docs/setup.md` (new ESPHome section and keyring/backup),
  `docs/operations.md`, `docs/upgrade.md`, `docs/ci.md`, `docs/connections.md`, `.env.example`.
- Open: D-12 plaintext-session decision (no warning path is added here) and drill coverage for
  a wrong key and a non-empty enrollment; the unit suite covers wrong-key rejection.

## Client hardening increment evidence — 2026-12-11 (plan WP-01)

- [spec 113](../113-esphome-client-hardening/spec.md) added
  `types.ErrUnknownMessageType`; both transports wrap it after existing bounds/authentication
  checks, and the client skips/counts only that sentinel. Malformed/oversized/truncated frames
  and authentication failures remain fatal.
- Regressions: `TestPlaintextUnknownMessageTypeIsSkippable`,
  `TestDecodeEncryptedMessageUnknownTypeIsSkippable`,
  `TestUnknownMessageTypeKeepsReaderAlive` (fake peer keeps serving a later Ping).
- Nested `go test -race -count=1 ./...` and both 5-second fuzz runs passed; backend
  `./internal/deviceproviders/...` tests, scoped build and vet passed.
- Still open in WP-01: retained independent Noise fixture, transport-level injected dialer and
  broader encrypted-frame validation. Firmware interoperability remains WP-06.
