# Plan: E2E speed and reliability

Status: Draft; E2E-01 implemented by [spec 075](../../specs/075-security-backend-hardening/spec.md); E2E-02 and E2E-08 (dependency cache, per-shard build) by [spec 077](../../specs/077-e2e-ci-speed/spec.md); E2E-03…E2E-05 by [spec 080](../../specs/080-deterministic-browser-tests/spec.md); E2E-06, E2E-07, E2E-08 (shard totals), E2E-10 and E2E-11 by [spec 096](../../specs/096-e2e-pr-lane-speed/spec.md) (local checks + PR CI green; 2.5 min target partial; nightly dispatch pending). E2E-09 remains the next lever. | Updated: 2026-12-08
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Browser tests (E2E)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Make the Playwright suite fast and deterministic without losing coverage:

- **PR E2E wall clock ≤ 2.5 min** (at the 2026-12-03 baseline the slowest E2E job took 4m57s and was the CI critical path).
- **Runner minutes for E2E halved** (baseline: 8 jobs × 2m40s–5m).
- **No test waits on real time longer than 1 s**; no reliance on background mock timers.
- **Flaky outcomes visible per run and below 1 % of PR runs**, with a quarantine process instead of re-runs.

## Evidence (measured 2026-12-03)

Main run [46924368614](https://github.com/mikeathan/nodeherder/actions/runs/46924368614) (green, `playwright-timings-*` artifacts):

| Measure | Value |
| --- | --- |
| E2E jobs | 8 (desktop/mobile × 4 shards), 1 worker each |
| Job wall clock | 2m41s – 4m57s (other CI jobs ≤ 2m26s) |
| Fixed per-job overhead | container init 19–31 s, setup-go 10–15 s, `npm ci` 39–62 s, setup-node 1–6 s |
| Browser-test step | 68 s – 183 s (imbalanced: desktop-4 67 s vs mobile-2 181 s) |
| Test cases | 468 executions (234 per project, 9 desktop skips) |
| Summed test time | 1 042 s, of which the mobile project repeats the whole suite (~520 s) |
| Heaviest files | EntityViewDialog 185 s, ConnectionsPage 145 s, home 111 s, DeviceMetrics 95 s, devices 92 s, wireless 67 s, layout 44 s |
| Slowest cases | 50-cycle dialog leak check 26 s + 25 s; spatial mappings 19 s/17 s; layout overflow 14 s ×2; ESPHome polling 13 s/12 s |

Recent failures (both attempts failed, so CI reported "failed", not "flaky"; whether each was a
product regression or test timing is not recorded — *needs check*):

- [45814214594](https://github.com/mikeathan/nodeherder/actions/runs/45814214594): `NotificationBell.spec.ts:53` digest dismiss/return (desktop + mobile).
- [46920359468](https://github.com/mikeathan/nodeherder/actions/runs/46920359468): `StatusBanners.spec.ts:182` permit countdown; `PanelDeviceSheet.spec.ts:57` offline last-known reading; four ESPHome cases in `devices.spec.ts` each hitting the 30 s timeout twice (~4 min lost on one shard).

Code causes (verified):

1. **Dev server under test.** Playwright starts `vite --mode e2e` ([playwright.config.ts](../../frontend/playwright.config.ts));
   Vite's dependency optimizer can reload mid-navigation, so a worker fixture visits 11 routes before
   any test ([e2e/support/fixtures.ts](../../frontend/e2e/support/fixtures.ts) `warmRoutes`) and the config warms all components.
2. **Shared mutable mock, one worker.** `workers: 1` because all tests share one Node mock hub and one
   Go fixture; isolation relies on resets.
3. **Resets fail silently.** `resetMockState`/`resetHomeLayout` swallow errors (`.catch(() => undefined)`), so
   a failed reset shows up later as an unrelated assertion failure.
4. **Background timers in the mock.** Every connected client gets periodic `deviceUpdated` per device
   (`settings[].delayInMs`) and an `observations` snapshot every 2 s
   ([tools/server/ws.mjs:28-37,268-272](../../frontend/tools/server/ws.mjs)). Tests race these pushes, and some
   wait for them (`home.spec.ts:747` polls up to 20 s for periodic reports).
5. **Real-time waits.** No use of Playwright's `page.clock`; timer features (confirmation timeouts,
   permit countdown, notification digest) are tested in wall-clock time; fixed sleeps at
   `devices.spec.ts:440,541` (3.5 s) and `ConnectionsPage.spec.ts:212`; `networkidle` in
   `layout.spec.ts` and `Settings.spec.ts`; raised timeouts (60–90 s) in `devices`, `home`, `EntityViewDialog`.
6. **Whole suite on both viewports.** Most cases are not viewport-sensitive.
7. **Count-based sharding.** `fullyParallel: true` splits by test count, not duration, so shards are uneven.
8. **Failure cost.** 30 s test timeout × retry 1 means each genuinely broken test costs ≥60 s per shard.
9. **Docs drift.** [docs/ci.md](../ci.md) still describes file-level shards with `fullyParallel: false`.

## Workstreams

| ID | Workstream | Speed | Flake | Effort | Depends |
| --- | --- | --- | --- | --- | --- |
| E2E-01 | Run summary: per-run flaky/slow report from `timings.json`, docs drift fix | — | ✔ | S | — |
| E2E-02 | Test against a built bundle (`vite build --mode e2e` + `vite preview`); drop route warm-up | ✔ | ✔ | M | — |
| E2E-03 | Deterministic mock hub: no background timers in e2e; explicit push endpoints; loud resets | ✔ | ✔ | M | — |
| E2E-04 | Virtual time with `page.clock` for UI timers; short fixture timeouts for backend-driven timers | ✔ | ✔ | M | E2E-03 |
| E2E-05 | Replace sleeps/`networkidle` with readiness signals; normalise timeouts | ✔ | ✔ | S | — |
| E2E-06 | Mobile project runs only `@responsive`-tagged cases + smoke | ✔ | — | S–M | — |
| E2E-07 | Slow lane: 50-cycle leak checks and soak cases nightly; PR runs a short variant | ✔ | — | S | — |
| E2E-08 | CI overhead: cache `node_modules`, build frontend + Go fixture once, duration-balanced shards | ✔ | — | M | E2E-02 |
| E2E-09 | Per-worker hub isolation → `workers: 2–4`, fewer jobs | ✔ | ✔ | L | E2E-03 |
| E2E-10 | Flake policy: quarantine tag, issue link, failure budget, lower default timeout | — | ✔ | S | E2E-01 |
| E2E-11 | Local developer loop: `--only-changed`, `--last-failed`, single-project scripts | ✔ | — | S | — |

## Design

**E2E-01 Measure first.** A small Node script (`frontend/tools/quality/e2e-report.cjs`, beside the existing
`history-quality.cjs`) merges the shard `timings.json` files in a final CI step and writes a job summary:
per-shard duration, slowest 15 cases, cases with status `flaky`, retries used. Keep artifacts 30 days to
build a flake history. Update docs/ci.md to the current sharding and to this plan.

**E2E-02 Built bundle.** One `vite build --mode e2e` (same `VITE_*` as today via `.env.e2e`) then
`vite preview --port 4100 --strictPort` as the Playwright web server. Removes optimizer reloads, the
`warmRoutes` fixture and `server.warmup`; pages load faster (minified, no on-demand transforms). Local
`npm run test:e2e` builds once (~seconds); keep an opt-in `E2E_DEV_SERVER=1` for debugging with HMR.
Risk: `vite preview` SPA fallback must match nginx (`try_files … /index.html`) — covered by `layout.spec.ts`.

**E2E-03 Deterministic mock.** In `e2e` mode (`NODEHERDER_E2E_RUN_ID` set) the mock sends an initial
snapshot on connect and then nothing unsolicited. New test-only endpoints push events:
`POST /api/__test/device/:id/update`, `POST /api/__test/observations/publish`,
`POST /api/__test/console/log`. Fixture helpers (`pushDeviceUpdate(page, id, data)`) replace waits for
periodic reports. Dev mode (`npm run test-server`) keeps the timers for manual exploration.
Resets become `expect(response.ok())`-checked and return the mock's state version so a test can assert
isolation; failures fail the current test, not the next one.

**E2E-04 Virtual time.** Use `page.clock.install()` before navigation in tests of browser-side timers
(permit countdown, pending-command confirmation timeout, notification digest windows, relative times) and
`clock.runFor()`/`fastForward()` instead of waiting. For timers owned by the Go fixture, configure short
durations through its `__test` control routes (test binary only; production routes unchanged, per
[docs/ci.md](../ci.md) fixture rules). Targets the 31 s confirmation-timeout group and the 20 s periodic-report waits.

**E2E-05 Readiness, not waiting.** Replace `waitForTimeout`/`setTimeout` sleeps and `networkidle` with
web-first assertions on explicit readiness attributes (the history chart already exposes
`data-ready="true"`; add equivalents where needed). Remove per-test 60–90 s timeouts once E2E-03/04 land;
anything still slow is marked `test.slow()` with a reason.

**E2E-06 Viewport split.** Tag cases that depend on layout, touch or viewport (`{ tag: '@responsive' }`):
layout, panel, navigation drawer, history options sheet, drag/touch, dialogs' mobile variants. Mobile
project uses `grep: /@responsive|@smoke/`; desktop runs everything except `@slow`/`@quarantine`.
Review each spec file once to tag; the [AGENTS.md](../../AGENTS.md) rule uses
`npm run test:e2e:mobile` for layout/touch/viewport work.
Expected saving: most of the ~520 s mobile repeat.

**E2E-07 Slow lane.** `@slow` tag for 50-cycle leak checks (~51 s) and other soak cases; PR runs a
5-cycle variant asserting the same invariants; a scheduled nightly workflow (and `workflow_dispatch`)
runs `--grep '@slow|@quarantine'` on both projects and comments on or opens one issue on failure.

**E2E-08 CI overhead.**
- Cache `frontend/node_modules` with `actions/cache` keyed on `.nvmrc` + `package-lock.json`; skip
  `npm ci` on hit (saves ~40–60 s × jobs).
- Each shard restores `node_modules` from cache and builds its own e2e bundle and Go fixture
  binary. A shared prepare job was evaluated and rejected: `needs:` serialized every shard
  behind it, which can cost more wall clock than the few-second per-shard build. Playwright
  starts the binary directly through `E2E_HUB_BINARY`.
- Duration-balanced shards: `fullyParallel: true` already spreads cases from one file across shards, but
  by count. Use E2E-01 timings to pick the shard count, and remove the long tail (E2E-04/05/07) so case
  durations converge; do not split spec files into feature-named files (AGENTS.md test-file ownership).
- After E2E-06/09, re-evaluate: spec 096 currently uses desktop × 4 + mobile × 2; the run summary
  decides whether mobile needs more than two shards or desktop needs more.

**E2E-09 Per-worker isolation.** A worker-scoped fixture starts its own Node mock on `4110 + 10·workerIndex`
and routes the page's API/WS traffic to it (the same `page.route` + WebSocket shim used today by
`signInAutomationHub`); the Go fixture gains a `--port`/env port and runs per worker the same way.
Then `workers: 2–4` per job. Auth/origin checks in the Go fixture currently assume ports 4100/4120
([docs/ci.md](../ci.md)) — the spec must parameterise them. This is the largest change; do it after
E2E-02…08 show the remaining floor.

**E2E-10 Flake policy.**
- Keep `retries: 1` on CI for diagnosis, but report flaky cases in the summary (E2E-01) and fail the
  PR when a *new* case becomes flaky (`failOnFlakyTests` on PRs is an option once the suite is clean;
  *needs check* of the installed Playwright version's support).
- Quarantine: `test.fixme` is not allowed silently — a quarantined case carries `{ tag: '@quarantine',
  annotation: { type: 'issue', description: <url> } }`, runs in the nightly lane, and has an owner and a
  removal date. Max 5 quarantined cases.
- Applied by spec 096 after E2E-03/04/05 landed: the default timeout is 15 s so a broken case fails fast.
- Investigate the recent failures listed above (NotificationBell digest, StatusBanners countdown,
  PanelDeviceSheet offline reading, ESPHome management on mobile): each is a timer/periodic-update
  scenario that E2E-03/04 make deterministic; confirm root cause and record it in the spec.

**E2E-11 Local loop.** Scripts: `test:e2e:desktop`, `test:e2e:mobile`, `test:e2e:changed`
(`--only-changed=origin/main`), `test:e2e:failed` (`--last-failed`); document in frontend README and
AGENTS.md's PR-verification section (keeping its required-suite rules unchanged).

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Test-infrastructure change with no product behaviour change; one spec covering E2E-02…10 recommended, E2E-01/11 lightweight | PASS (plan) | pending |
| NH-02 | Tests still run only against isolated mock/Go fixtures with in-memory MQTT; never household devices | PASS (design) | pending |
| NH-03 | New `__test` routes exist only in the mock and the Go *test binary*; production routes unchanged | PASS (design) | pending |
| NH-04 | Mock contract changes mirror backend payloads (FE-02); fixture port parameterisation documented | PASS (design) | pending |
| NH-05 | Coverage preserved: every removed wait replaced by an assertion; slow cases move to a lane that still runs; before/after timings recorded | PASS (design) | pending |
| NH-06 | N/A — no persistence or device behaviour change | N/A | N/A |
| FE-02 | Mock push endpoints emit the same validated payload shapes as the backend | PASS (design) | pending |
| FE-04 | No UI control/layout change; mobile coverage is tracked by E2E-06/AC-02, not this rule | N/A | N/A |
| BE-03 | Go fixture per-worker processes have owned lifecycle and cleanup | PASS (design) | pending |

## Rollout

1. E2E-01, E2E-05, E2E-07, E2E-11 (small, independent) → measure.
2. E2E-02 and E2E-03 → measure; then E2E-04 per timer feature.
3. Done (spec 096, local checks): E2E-06 tags, E2E-07 slow lane, E2E-08 shard totals, E2E-10 policy and E2E-11 scripts.
4. E2E-09 remains the lever if the first PR run is still above the 2.5 min target.

Rollback: each step is a config/fixture change revertible on its own; the dev-server mode stays available.

## Traceability and verification

| IDs | Paths | Procedure | Actual result |
| --- | --- | --- | --- |
| E2E-01 | frontend/tools/quality, .github/workflows/ci.yml, docs/ci.md | Summary appears on a PR run; numbers match artifacts | PASS by spec 075: informational summary job merges shard timings; flaky reporting present |
| E2E-02 | frontend/playwright.config.ts, e2e/support/fixtures.ts, vite.config.js | Full desktop + mobile suite green; startup time recorded | PASS by spec 077: desktop 226/9 skipped (4.4 min), mobile 235 (4.8 min) |
| E2E-03 | frontend/tools/server/*.mjs, e2e/support/fixtures.ts, affected specs | Deterministic push routes; no background timers in e2e; suite green | PASS by spec 080: push routes, loud resets, home/observation flows green |
| E2E-04/05 | affected specs | No `waitForTimeout`/sleep/`networkidle` left (grep check in CI); timings before/after | PASS by spec 080: grep clean; confirmation/permit/ESPHome use `page.clock`; readiness replaced `networkidle` |
| E2E-06/07 | specs (tags), playwright.config.ts, nightly workflow | Mobile case count and duration recorded; nightly run green | PARTIAL (local+CI) by spec 096: mobile `--list` 87 cases (21 files), 3.7 min on one worker; two PR CI runs green, E2E 1m40s–2m29s and 1m52s–2m44s; 5-cycle PR and 50-cycle `@slow` cases pass locally; nightly workflow lints. UNRUN: scheduled/dispatched nightly run |
| E2E-08 | .github/workflows/ci.yml | Cache hit observed; job overhead before/after | PARTIAL by specs 077/096: dependency cache + per-shard bundle/fixture; shard totals desktop 4 / mobile 2; PR runs 1m40s–2m29s and 1m52s–2m44s, all green; the second run misses 2.5 min |
| E2E-09 | fixtures, mock server, backend/internal/hub_test.go | Suite green with `workers: 4` 5× consecutively; `go test -race ./internal` | pending (deferred; next lever if the focused lane misses the wall-clock target) |
| E2E-10 | playwright.config.ts, docs/ci.md | Quarantine rules documented; flaky report present | PASS (local+CI) by spec 096: 15 s default, `test.slow()` reasons, `@quarantine` contract documented; desktop 232 passed and mobile 87 passed, including the recent flake scenarios |
| E2E-11 | frontend/package.json, frontend/README.md, docs/ci.md | Focused local scripts run | PARTIAL (local) by spec 096: desktop/mobile/changed/failed scripts added; Playwright 1.56.1 supports `--only-changed` and `--last-failed`; UNRUN: `test:e2e:failed` end-to-end |

Acceptance for the whole plan: three consecutive PR runs with E2E wall clock ≤ 2.5 min, zero flaky
cases, and the same set of assertions (or a documented move to the nightly lane).
Commands: `npm run test:e2e:desktop`, `npm run test:e2e:mobile`, `npm run test:e2e:changed`,
`npm run test:e2e:failed`, `npm run type-check:e2e`, `npm run lint`; nightly
`E2E_INCLUDE_SLOW=1 npx playwright test --project=desktop --grep '@slow|@quarantine'`.
CI timings come from the E2E-01 summary.

## Risks

- Testing a built bundle hides dev-only warnings; keep `npm run dev` manual checks and Jest for those.
- Tagging for mobile can miss a viewport-sensitive case; mitigated by review of each spec file and by
  the desktop suite and the per-spec audit; the nightly lane runs only the @slow/@quarantine soak.
- Per-worker isolation touches fixture auth assumptions; staged last.
