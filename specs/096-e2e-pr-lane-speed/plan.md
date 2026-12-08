# Plan: Fast, focused PR browser lane

Spec: [spec.md](spec.md) | Status: Implemented (local + PR CI checks green; 2.5 min target partial) | Author: engineering | Updated: 2026-12-08
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed)
Programme source: [plan 10, E2E-06…E2E-11](../../docs/improvement-plans/10-e2e-speed-and-reliability.md)

## Context and design

Observed in the current tree:

- `frontend/playwright.config.ts` runs both projects over every spec with one worker, 30 s timeout,
  one CI retry and no tag filter. `.github/workflows/ci.yml` names eight jobs with a literal
  `--shard=x/4`; `docs/ci.md` documents that layout.
- Measured main run 46924368614: E2E jobs 2m41s–4m57s, test step 68–183 s per shard, 468
  executions, ~520 s of the mobile project repeating viewport-independent work. Slowest cases:
  50-cycle leak (~51 s), spatial walk (~19 s/17 s), layout overflow (~14 s × 2), ESPHome polling
  (~13 s/12 s).
- Spec 077 built the bundle per shard and cached `node_modules`; spec 080 made the mock
  push-driven and replaced real-time waits. The 50-cycle leak test already carries `test.slow()`
  and a comment reserving E2E-07.
- `e2e/support/fixtures.ts` owns the isolated mock/Go-hub reset and push helpers. No production code
  or route is involved.

### Viewport split (E2E-06)

Use Playwright tags rather than test-file moves, so ownership and companion-test rules stay intact.

- Add `{ tag: '@responsive' }` to each test that asserts phone/tablet layout, bounding boxes,
  overflow, safe-area, touch, the mobile navigation drawer, a bottom sheet or a narrow settings/
  history layout. Tag whole `test.describe` blocks where every case is layout-specific
  (`responsive layout`) and individual tests elsewhere.
- Add `{ tag: '@smoke' }` to the small core flow set from spec Q1.
- Project config:
  - desktop: no positive grep; `grepInvert` excludes `@slow|@quarantine` unless `E2E_INCLUDE_SLOW=1`.
  - mobile: `grep: /@responsive|@smoke/`, plus the same `grepInvert`; slow/quarantine cases
    join mobile only when they are also tagged `@responsive`/`@smoke`.
- The project config keeps desktop on the full suite minus `@slow`/`@quarantine` and mobile on
  `@responsive|@smoke`. Nightly sets `E2E_INCLUDE_SLOW=1` and runs `--grep '@slow|@quarantine'`;
  a slow case joins mobile only when it is also `@responsive`, and a nightly preflight fails if
  either project has no selected cases.
- Audit evidence: `--list` output and a table in the spec traceability that names the tagged areas
  and the viewport-independent remainder.
Why not move responsive cases into new files? AGENTS.md ties every test file to a production
source file; moving cases would break that ownership and duplicate fixtures. Tags keep the source
companion intact.

### Slow lane (E2E-07)

- Extract the leak-check body from `EntityViewDialog.spec.ts` into a local helper that takes a cycle
  count. Add:
  - a 5-cycle `@responsive` case for PR/local runs (same heap, listener, body-scroll and canvas
    assertions);
  - the existing 50-cycle case tagged `@slow` and `test.slow()`, run only in the slow lane.
- Keep the spatial walk in the PR suite with `test.slow()` and a comment: it is a story test, not a
  soak loop. Other cases that need more than 15 s get `test.slow()` with a reason.
- New `.github/workflows/e2e-nightly.yml`: `schedule` + `workflow_dispatch`, one browser-test job
  running both projects plus a separate failure-reporting job, Playwright container, build bundle,
  compile Go fixture, `E2E_INCLUDE_SLOW=1`, run `--grep '@slow|@quarantine'`, upload the report. A
  dependent failure job uses `gh` to comment on or open one `Nightly E2E failed` issue with the run
  URL and the failing-case summary.
- Why no shards in the nightly lane? Soak cases are few and sequential by design; extra jobs add
  overhead without changing wall clock.

### Shards and CI overhead (E2E-08 remainder)

- Replace the `project × shard` Cartesian matrix with explicit includes carrying `project`, `shard`
  and `shards`, so desktop and mobile can differ. Desktop keeps 4 shards; mobile uses 2 (its focused
  suite measured 3.7 min for 87 cases on one worker locally). Recheck both totals from the run summary.
- Keep the existing cache and per-shard bundle/fixture build. Keep artifact names unique.
- Document in `docs/ci.md` that shard counts are chosen from the `Browser test summary` timings, not
  guessed; the next adjustment starts from a real run summary.

### Flake policy (E2E-10)

- Lower the default timeout to 15 s. `retries` stays 1 on CI.
- Define the quarantine contract: `{ tag: '@quarantine', annotation: { type: 'issue', description:
  <url> } }`, an owner and a removal date in the issue/spec, maximum five, PR excluded, nightly
  included.
- Re-run the four recent failure scenarios against the deterministic fixtures. Record each as
  fixed/deterministic or quarantined. Do not enable `failOnFlakyTests` while known flakes remain;
  record it as the next gate in `docs/ci.md`.
- The existing `e2e-report.cjs` summary already reports flaky retries; no new reporter is needed.

### Local loop (E2E-11)

Add scripts in `frontend/package.json`:

- `test:e2e:desktop` → build the e2e bundle, run `--project=desktop` (the project config excludes
  `@slow|@quarantine`).
- `test:e2e:mobile` → build, run `--project=mobile` (project filter selects `@responsive|@smoke`,
  and the project config excludes the same cases).
- `test:e2e:changed` → build, run `--only-changed=origin/main` (changed test files).
- `test:e2e:failed` → build, run `--last-failed`.
- Keep `test:e2e` and `test:e2e:built` unchanged. Document that CI remains the merge gate.

### Alternatives considered

1. Move mobile cases into a `mobile.spec.ts` list. Rejected: breaks file ownership, duplicates
   fixtures and makes a new place for coverage to drift.
2. Run the full suite on mobile but with fewer shards. Rejected: keeps ~520 s of viewport-independent
   work per PR and does not address the critical path.
3. Tag each test with a shard number for perfect duration balance. Rejected: tags must be
   regenerated whenever durations change; start from measured shard totals and revisit with the run
   summary.
4. Enable per-worker isolation now (E2E-09). Rejected for this spec: port parameterisation and
   worker-scoped hubs is an L-size change; measure the remaining floor first.

### Tag audit (2026-12-08)

`npx playwright test --list` after tagging: **desktop 241 cases** (the PR-filtered lane; 242 with
`@slow`), **mobile 87 cases in 21 files** (the mobile count includes loop-generated viewport
cases). One case is `@slow`; nine `test.slow()` calls cover ten cases (nine PR stress/timer cases
plus the 50-cycle soak).

| Area | `@responsive` cases | Why mobile keeps them |
| --- | --- | --- |
| `layout.spec.ts` | overflow sweep, mobile hamburger | phone-width overflow, drawer, safe area, touch targets |
| `panel.spec.ts` | dock targets, narrow/short disconnect, 320 px clock, deferred-shell drawer | wall-panel dock geometry, short viewports and the mobile drawer |
| `PanelDeviceSheet.spec.ts` | 390 px sheet, offline and unknown details | phone sheet bounds, last-known and availability labels |
| `DevicesLens.spec.ts` | both mobile lens cases | 390 px filter disclosure |
| `EntityViewDialog.spec.ts` | phone drag, brightness fullscreen, read-only shell, 320×568 controls, nine family shell loop, two shell viewports, slider touch drag, 5-cycle leak | bottom sheet, full-screen shell and touch |
| `DeviceMetrics.spec.ts` | environmental widths, binary lanes, 10k aggregation, sparse phone focus, touch zoom, full-history widths, desktop/phone toolbar, phone plot-first | chart geometry, options sheet and touch |
| `DeviceDashboard.spec.ts` | card packing, command geometry, card slider touch drag | 320–1920 card/rail/footer geometry and touch |
| `ConnectionsPage.spec.ts` | collection headers, narrow board, long names, weather paging, integration/editor overflow, saved-schedule/cached-header geometry | stacked cards, 320/390 overflow, phone paging and cached geometry |
| `ActivityFeed.spec.ts` | activity search | page-width overflow at the phone viewport |
| `StorageSettings.spec.ts` | retention disconnected | page-width overflow at the phone viewport |
| `SensorReportingSettings.spec.ts` | four settings flows | page-width overflow at the phone viewport |
| `SystemHealth.spec.ts` | keyboard/counters | page-width overflow at the phone viewport |
| `devices.spec.ts` | spatial walk, ESPHome config/entity overflow | 375 px spatial/player and configuration layouts |
| `ExposeControl.spec.ts` | slider rails, touch drag confirmation | 320/390 rail and target geometry, touch |
| `home.spec.ts` | integration card geometry, touch area reorder, presence-overview caps | 390–1680 card placement, touch and phone-height caps |
| `Settings.spec.ts` | phone rail | horizontal rail scroll at 390 px |
| `wireless.spec.ts` | phone radar, layout widths, phone classification, phone filters | 390 px radar/list/filter layout |

`@smoke` (14): local sign-in, Google round trip, Home light toggle, device list → device page,
Settings sections, connection loss on Home and Panel, permit countdown, notification inbox,
notification digest, ESPHome management, panel room tabs, automations list, entity brightness
control.

Viewport-independent remainder (desktop-only by design): auth edge cases, automation editing,
Assistant, Logger/MCP settings, NotificationBell reconnect/legacy migration, StatusBanners
snapshot/delayed-auth, overview, EntityTile functional flows, PanelButton, Home standalone-card
geometry and desktop-width reorder drags (`home.spec.ts:253`, `:486`, `:571`). Across the changed
specs, mobile now tags 87 cases and leaves 154 desktop-only: wireless 36, ConnectionsPage 19,
EntityViewDialog 19, home 10, panel 9, DeviceMetrics 7, Storage 5, devices 5, Settings 4,
SensorReportingSettings 2, and layout/DevicesLens/DeviceDashboard/SystemHealth 1 each; the other
34 are the non-layout flows above (auth 10, StatusBanners 4, overview 5, Logger/MCP 4, automations
3, Assistant 2, EntityTile 2, NotificationBell 2, PanelButton 1, ExposeControl 1), totalling 154.
None of these assert a phone layout or touch gesture; their desktop coverage is unchanged.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 096, plan and tasks; test-infrastructure change with no product behaviour | PASS | pending |
| NH-02 | Tests still use synthetic pushes and the isolated fixtures; no device semantics change | PASS | pending |
| NH-03 | No new production route; nightly uses the existing isolated mock/Go fixture; no household data | PASS | pending |
| NH-04 | Test-only tag/filter contracts documented; no product interface change | PASS | pending |
| NH-05 | `--list` audit, full desktop/mobile runs, targeted slow runs, type-check/lint/build recorded | PASS | pending |
| NH-06 | N/A — no persistence, retention or recovery change | N/A | N/A |
| FE-01 | No component/state ownership change | N/A | N/A |
| FE-02 | No browser contract or mock payload change | N/A | N/A |
| FE-03 | No observable network state change | N/A | N/A |
| FE-04 | No UI control/layout change; the mobile coverage requirement is tracked by AC-02/FR-02/NFR-02 | N/A | N/A |
| FE-05 | No secrets, persistence or assistant content change | N/A | N/A |
| BE-03 | No Go fixture lifecycle/ownership change | N/A | N/A |

## Contracts, data, rollout

- Test-only Playwright tags (`@responsive`, `@smoke`, `@slow`, `@quarantine`) and project filters;
  no production contract, persistence or deployment format changes.
- The nightly workflow adds `issues: write` only to its failure job; PR workflows keep read-only
  permissions.
- Rollback: revert the config/tag/workflow changes; the full suite remains runnable with no filters.
- Versioning: test/CI-only internal change → PATCH handled by the post-merge automation; do not set
  a MINOR version.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-03, FR-01/02 | `frontend/playwright.config.ts`, `frontend/e2e/*.spec.ts` | `npx playwright test --list` for both projects; tag audit table | PASS (local): desktop 241 / mobile 87 in 21 files; desktop suite 232 passed/9 skipped (6.2 min); mobile 87 passed (3.7 min); audit table above |
| AC-04, AC-05, NFR-03 | `.github/workflows/ci.yml`, `docs/ci.md` | matrix review; PR run summaries; job wall clock | PARTIAL (PR CI): run 48165075084 E2E 1m40s–2m29s (met); run 48165849443 E2E 1m52s–2m44s (missed). All partitions green, but the 2.5 min wall clock is not consistent; E2E-09 is the next lever |
| AC-06…AC-08, FR-03/04 | `frontend/e2e/EntityViewDialog.spec.ts`, `.github/workflows/e2e-nightly.yml` | 5-cycle and 50-cycle local runs; `workflow_dispatch`; workflow lint | PARTIAL (local): 5-cycle green both projects; 50-cycle `@slow` desktop 28.0 s / mobile 28.7 s; actionlint clean. UNRUN: scheduled/dispatched run |
| AC-09…AC-12, FR-05/06 | `frontend/playwright.config.ts`, `docs/ci.md` | full local suite; targeted NotificationBell/StatusBanners/PanelDeviceSheet/ESPHome runs | PASS (local): 15 s default; desktop 232 passed/9 skipped; mobile reruns: NotificationBell inbox 4.6 s, digest 1.5 s; StatusBanners connection loss 4.3/3.3 s, permit 1.3 s; PanelDeviceSheet offline 0.7 s; ESPHome management 1.9 s; quarantine contract documented |
| AC-13/AC-14, FR-07 | `frontend/package.json`, `frontend/README.md`, `docs/ci.md` | run each script; `--help` confirms `--only-changed`/`--last-failed` | PARTIAL (local): scripts added; desktop/mobile suites exercised via the direct Playwright equivalents; `--only-changed=origin/main --list` selects 21 files (314 tests); flags present in 1.56.1. UNRUN: `test:e2e:failed` end-to-end |
| NFR-01/02/04 | all changed paths | diff review; `--list` counts; grep that no assertion was deleted | PASS (local): test/CI-only diff; no production path; all mobile-responsive cases tagged; 241 desktop cases retain the full suite minus `@slow` |
| SC-01 | frontend | `npm run type-check:e2e`, `npm run lint`, `npm run build`, desktop and mobile suites | PASS (local + PR CI run 48165075084): desktop 232 passed/9 skipped, mobile 87 passed (3.7 min); `tsc` e2e type-check, lint (0 errors, 109 pre-existing warnings), `vue-tsc` and production build pass; PR checks all green |

Commands: `cd frontend && npm run build:e2e`, `npx playwright test --project=desktop --list`,
`npx playwright test --project=mobile --list`, `npm run test:e2e:desktop`,
`npm run test:e2e:mobile`, `npm run type-check:e2e`, `npm run lint`, `npm run build`;
nightly `E2E_INCLUDE_SLOW=1 npx playwright test --project=desktop --grep '@slow|@quarantine'`.

## Debt, risks, exceptions

- **Coverage redistribution.** Mobile stops rerunning viewport-independent cases; those remain on
  desktop. The audit and the desktop suite are the mitigation. A future product bug that only
  reproduces on mobile and is not layout-related would now be caught by desktop only.
- **Smoke set is a judgement call.** Too broad keeps the lane slow; too narrow loses the mobile
  boot path. The maintainer review of Q1 is the control.
- **CI timing evidence.** Two green PR runs: E2E 1m40s–2m29s and 1m52s–2m44s. The 2.5 min wall
  clock is not consistent, so AC-05/NFR-03 remain PARTIAL; E2E-09 (per-worker isolation) is the next
  lever.
- **E2E-09 remains deferred.** If the focused lane is still above 2.5 min, per-worker isolation is the
  next lever; it needs its own spec/plan for port parameterisation.
- **Multi-width sweeps stay tagged.** Cases that set their own 320–1920 widths remain `@responsive`
  because they assert phone widths (AC-02). If the first CI run misses the wall-clock target,
  E2E-09 is the next lever; removing a phone-width tag requires a spec amendment, not a local
  judgement call.
- **PR leak window is shorter.** The 5-cycle case compares an early midpoint with the final sample;
  a slow leak is caught by the nightly 50-cycle backstop rather than every PR.
- **CDP session detach.** The leak helper detaches its CDP session after sampling; an assertion
  that throws before that point skips the explicit detach, but Playwright closes the session with
  the page. This is the pre-existing pattern, not a new leak.
- **Nightly issue spam.** One open issue is reused; if the issue is closed manually the next failure
  opens a new one, which is the intended signal.
- **No exceptions requested.**

## Completion

Implemented on 2026-12-08 with the local evidence in the traceability table. Desktop and mobile
suites pass, the slow lane runs the full leak check, and the docs/improvement plan record the new
tags, shard totals, flake policy and local scripts. The first PR run must confirm the wall clock
and shard balance; the nightly workflow still needs its first `workflow_dispatch` run. Version:
PATCH (test/CI only), no MINOR bump.
