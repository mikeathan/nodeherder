# Spec: Fast, focused PR browser lane

ID: 096 | Status: Implemented (local + PR CI checks green; 2.5 min target partial; nightly dispatch pending) | Owner: engineering | Updated: 2026-12-08
Constitution: 1.0.0 (proposed) | Components: frontend browser-test tooling, CI

Implements the remaining workstreams of improvement plan
[10 — E2E speed and reliability](../../docs/improvement-plans/10-e2e-speed-and-reliability.md):
E2E-06 (viewport split), E2E-07 (slow lane), the duration/shard part of E2E-08,
E2E-10 (flake policy) and E2E-11 (local loop).

## Problem, scope, exclusions

The PR browser jobs are the CI critical path. Eight shard jobs (desktop/mobile × 4) measured
2m41s–4m57s on main run 46924368614 against the plan's 2.5 min goal. The mobile project repeats
roughly 520 s of viewport-independent tests, the 50-cycle dialog leak check and other soak work run
on every PR, and shards are split by test count rather than duration. Local re-runs have no focused
commands, so a developer either runs the whole suite or guesses a file.

Facts from the current tree:

- `frontend/playwright.config.ts` defines `desktop` and `mobile` projects over every spec,
  `workers: 1`, `retries: 1` on CI, a 30 s default timeout and no tags or project filters.
- `.github/workflows/ci.yml` runs desktop/mobile × shards 1/4 with a hard-coded `--shard=x/4`;
  `docs/ci.md` describes the same eight-job layout.
- `e2e/EntityViewDialog.spec.ts` already marks the 50-cycle leak case `test.slow()` and says
  E2E-07 owns the move.
- The measured slowest cases are the 50-cycle leak check (~51 s), the spatial walk (~19 s/17 s),
  layout overflow (~14 s × 2) and ESPHome polling (~13 s/12 s). Recent CI failures were
  NotificationBell digest, StatusBanners permit countdown, PanelDeviceSheet offline reading and
  ESPHome management on mobile; each is a timer/periodic-update scenario.

Scope:

- Tag viewport/layout/touch cases as `@responsive`, a small core set as `@smoke`, and deliberate
  soak work as `@slow`; filter the mobile project to `@responsive|@smoke`.
- Add the short PR variant of the leak check and a nightly/dispatch slow lane for the full soak.
- Choose per-project shard counts from the measured suite and update the CI matrix/artifact names.
- Lower the default timeout to 15 s, define the `@quarantine` policy, and add local focused scripts.
- Record the investigation of the recent flaky cases.

Exclusions:

- Per-worker hub isolation and `workers > 1` (E2E-09). It is the largest and riskiest change and
  remains deferred until this lane shows the remaining floor.
- New mock routes, production code, browser contracts or device-command behaviour.
- Silently dropping a layout, touch or viewport assertion. A case moved off the PR lane keeps a
  short variant or an explicit nightly entry.
- Changing the required-suite rules in `AGENTS.md`; only the documented commands change.

## Scenarios and acceptance

### US-01 — The PR lane runs the cases that can fail there (priority P1)

Independent verification: `npx playwright test --list` for both projects, tag audit in the spec
traceability, and a full local run on the built bundle.

- AC-01: Given the PR configuration, when the desktop project starts, then it runs every case except
  `@slow` and `@quarantine`; when the mobile project starts, then it runs only `@responsive` and
  `@smoke` cases (also excluding `@slow` and `@quarantine`).
- AC-02: Given a case that asserts a phone viewport, bounding box, overflow, touch gesture, mobile
  navigation, full-screen sheet or narrow layout, then it carries `@responsive`; given a case whose
  assertions are viewport-independent, then it is not tagged and remains covered by desktop.
- AC-03: Given the tag audit, then every spec area previously executed on mobile is either tagged
  `@responsive`/`@smoke` or recorded in the plan as viewport-independent with its desktop coverage
  unchanged. No responsive case disappears without that record.
- AC-04: Given the CI matrix, then desktop and mobile use their own shard totals and the
  `--shard=<n>/<total>` values match; timing artifacts keep unique names and the `Run Tests`
  aggregate still depends on every partition.
- AC-05: Given a PR run after this change, then the slowest E2E job is at most 2.5 minutes and E2E
  uses no more than the current eight runner jobs. The run URL and measured durations are recorded;
  if the first run misses the wall-clock target, the measured shard is recorded and per-worker
  isolation (E2E-09) is the named next lever.

### US-02 — Soak checks run on a schedule, not on every PR (priority P1)

Independent verification: local `@slow` runs for both projects; workflow lint; a `workflow_dispatch`
run recorded in the plan.

- AC-06: Given the dialog leak check, when PR runs, then a 5-cycle case asserts the same memory,
  listener, body-scroll and canvas invariants as the 50-cycle case; when the slow lane runs, then
  the 50-cycle case runs.
- AC-07: Given the nightly workflow or a manual dispatch, then it runs `@slow` cases on desktop and
  mobile against the isolated fixtures; on failure it opens or comments on one issue with the run
  URL and failing test names.
- AC-08: Given the PR command, then `@slow` and `@quarantine` cases are excluded; any remaining case
  that legitimately needs more than the default budget carries `test.slow()` with a reason.

### US-03 — Flakes are visible and bounded (priority P2)

Independent verification: full local suite plus targeted reruns of the named cases.

- AC-09: Given the default timeout, when a case hangs, then it fails in 15 s rather than 30 s;
  cases that legitimately need longer use `test.slow()`.
- AC-10: Given a quarantined case, then it carries `@quarantine` with an issue annotation, an owner
  and a removal date in the spec/issue, runs nightly, and is excluded from PR runs. At most five
  cases are quarantined at once.
- AC-11: Given the recent failures (NotificationBell digest, StatusBanners countdown,
  PanelDeviceSheet offline reading, ESPHome management), then each is rerun against the
  deterministic fixtures and recorded as fixed, reproducible with a linked issue, or quarantined
  with an owner and removal date.
- AC-12: Given the run summary, then flaky cases remain reported. `retries` stays 1; enabling
  `failOnFlakyTests` is recorded as the next gate once the suite is clean, not silently switched on
  while known flakes remain.

### US-04 — A developer can run the relevant browser cases locally (priority P2)

Independent verification: each script run on a clean checkout.

- AC-13: Given `npm run test:e2e:desktop`, `test:e2e:mobile`, `test:e2e:changed` and
  `test:e2e:failed`, then each builds the e2e bundle once and runs the documented subset; changed
  and failed runs use Playwright's `--only-changed`/`--last-failed` flags.
- AC-14: Given the local commands, then they use only the isolated Node mock and Go fixture, never a
  household hub, and the docs state that CI remains the merge gate.

## Requirements and success

- FR-01: The mobile project MUST filter to `@responsive|@smoke`; desktop MUST run the untagged suite
  except excluded `@slow`/`@quarantine` cases.
- FR-02: Every viewport/layout/touch case MUST carry `@responsive`; the audit MUST be recorded.
- FR-03: The 50-cycle leak check MUST have a 5-cycle PR variant and a 50-cycle `@slow` nightly case.
- FR-04: The nightly workflow MUST run on a schedule and `workflow_dispatch`, and MUST report
  failures on one issue.
- FR-05: The default test timeout MUST be 15 s; long cases MUST declare `test.slow()`.
- FR-06: `@quarantine` MUST carry an issue annotation and be excluded from PR runs; the maximum is 5.
- FR-07: Local focused scripts and their scope MUST be documented.
- NFR-01: No production route, browser contract, persistence format or device-command behaviour may
  change. All added routes/flags are test-only or workflow-only.
- NFR-02: The change MUST NOT remove a viewport/layout/touch assertion from the repository; mobile
  keeps every such case, and desktop keeps every case except explicit nightly soak/quarantine.
- NFR-03: The slowest PR E2E job MUST be at most 2.5 minutes on a CI run, measured from the E2E job
  wall clock; runner minutes SHOULD fall with fewer partitions. Local timings are indicative only.
- NFR-04: Tests MUST continue to use the isolated mock and Go fixture with in-memory MQTT.
- SC-01: Desktop and mobile local runs are green, `npm run type-check:e2e`, `npm run lint` and
  `npm run build` pass, the nightly workflow lints, and the PR timing evidence is recorded.

## Entities and external interfaces

- `frontend/playwright.config.ts` owns projects, tags/filters, workers, retries and timeouts.
- `frontend/e2e/*.spec.ts` own test tags and the shared leak helper.
- `.github/workflows/ci.yml` owns the PR matrix and shard totals; a new nightly workflow owns the
  scheduled slow lane.
- `frontend/package.json` owns the local scripts; `docs/ci.md` and `frontend/README.md` document
  them.
- The Node mock and Go browser fixture are unchanged. Tag filtering changes which tests an
  invocation selects, not what a selected test asserts.

## Questions and assumptions

- Q1 — Smoke set (resolved 2026-12-08). Fourteen cases: local sign-in and the Google round trip,
  Home dashboard light toggle, device list to a device page, Settings section reachability,
  connection loss on Home and Panel plus the permit countdown, notification inbox and digest,
  ESPHome management, panel room tabs, automations list, and the entity brightness control (also
  `@responsive`). A broader set would keep mobile slow; a narrower one loses the mobile boot/error
  path. The audit is in the plan.
- Q2 — Shard totals (resolved 2026-12-08). Desktop keeps 4 shards; mobile uses 2 because the
  focused suite measured 3.7 min for 87 cases on one worker locally. The first
  `Browser test summary` confirms or adjusts the totals.
- Q3 — `--only-changed` (resolved 2026-12-08). Playwright 1.56.1 supports both
  `--only-changed=origin/main` and `--last-failed`; no custom git-diff helper is needed.
- Q4 — Nightly issue dedupe (resolved 2026-12-08). The failure job searches one open issue whose
  title contains `Nightly E2E failed` and comments on it, otherwise creates it. `issues: write`
  is scoped to that job only.

## Completion

Implemented on 2026-12-08. Local evidence: `--list` desktop 241 / mobile 87; desktop suite 232
passed and 9 phone-only skips (6.2 min); mobile suite 87 passed (3.7 min); 5-cycle leak check green
on both projects; 50-cycle `@slow` green on desktop (28.0 s) and mobile (28.7 s); `type-check:e2e`,
lint, `vue-tsc` and build pass; actionlint passes for both workflows; no `waitForTimeout`/`networkidle`
remain; zero quarantined cases.

PR CI evidence: run [48165075084](https://github.com/mikeathan/nodeherder/actions/runs/48165075084)
E2E 1m40s–2m29s (target met); run [48165849443](https://github.com/mikeathan/nodeherder/actions/runs/48165849443)
E2E 1m52s–2m44s (target missed). All checks green and PR #144 mergeable, but AC-05/NFR-03 are
PARTIAL because the wall clock is not consistently ≤2.5 min; E2E-09 is the next lever. Unrun: a
`workflow_dispatch` nightly run. Version: PATCH handled by the post-merge automation (test/CI-only
change; no `frontend/package.json` bump).
