# CI and pre-merge checks

[Workflow](../.github/workflows/ci.yml) · [Development policy](sdd/README.md)

CI runs on Ubuntu for pull requests to `main`, pushes to `main`, and merge groups.
Independent jobs provide feedback in parallel; container matrix failures do not
cancel the other component. Superseded PR runs are cancelled; main runs are not.

| Check | Errors caught |
| --- | --- |
| Workflow and Shell Checks | Invalid Actions syntax/expressions/inline shell; Bash syntax in tracked scripts; ShellCheck findings in every tracked project script (vendored `third_party` excluded) |
| Secret Scan | New credentials in the commits a change adds, detected by gitleaks with test-fixture allowlists |
| Deployment Tooling (Ubuntu) | Local launcher startup/shutdown/descendant cleanup; generated reporting-defaults drift and generator regressions; CLI scope/failure/dry-run/version regressions and backend storage ownership checks; pinned OpenAPI schema lint; nginx routing/caching assertions; real Compose merge, required variables, paths/ports/network, healthchecks, pinned images and logging using dummy fixtures |
| Backend Tests and Build | Go module checksum changes, Linux compilation failures, uncached unit regressions, `go vet` findings, new golangci-lint findings (staticcheck, errcheck, gosec, bodyclose, ineffassign, unused), reachable Go vulnerabilities, and a Go coverage profile |
| Backend Race Detection | Concurrent accesses exercised by backend tests; not proof that all races are absent |
| Frontend Tests, Lint and Build | Locked install failures, mock fixture route regressions, HIGH/CRITICAL advisories in shipped npm dependencies, existing ESLint errors, Jest regressions, Vue/TypeScript compilation, production bundle failures, more than five quarantined browser cases, and a Jest coverage report |
| Frontend E2E (desktop 4 shards, mobile 2 shards) | Broken user flows in a real Chromium at desktop and phone sizes: OAuth sign-in/out, dashboards and device commands, automation save payloads, device pages; UI-created dial toggles also execute through the real Go engine with in-memory MQTT (never real devices) |
| Container (backend/frontend) | Real Dockerfile/context/build failures on Linux/amd64; backend executable help; non-root user and healthcheck metadata; OCI version label; `/healthz`/`/readyz` behaviour without a broker; nginx config and built index smoke checks; fixed HIGH/CRITICAL OS/library CVEs in the built images |
| Real Stack Smoke | One `compose.yml` project starts Mosquitto, backend and frontend from the built images with dummy config; backend health/readiness, nginx proxy, auth-mode route, broker listener and publish/subscribe round-trip; offline backup → wipe → restore → health/auth probe; no Z2M or household device |
| Publish (main pushes only) | Multi-arch GHCR push failures for either component; releases the tagged version and `latest` after every verification job succeeds |
| GitHub Release (main pushes only) | Missing or failed release creation after a successful tag and image publish; accidental tag creation is prevented by verifying the tag first |

Container jobs build/load images on disposable runners and never push them. Within
`ci.yml`, the main-push `tag` job only creates and pushes the git tag. A separate `publish` matrix
job then builds backend and frontend in parallel and pushes
`ghcr.io/<owner>/nodeherder-{backend,frontend}` for `linux/amd64` and `linux/arm64`
with SBOM and provenance attestations. Both jobs use the short-lived `GITHUB_TOKEN`
(`contents: write` for the tag, `packages: write` for the images), not a stored registry
secret. The separate nightly workflow's failure job has `issues: write` only to report a failed
slow run. Image tags are the unprefixed release version (`2.2.0`) while the git tag is
`v2.2.0`. Builder stages run on `$BUILDPLATFORM`, so arm64 compiles natively on the
amd64 runner; QEMU is installed only for the frontend job, whose nginx stage runs
`apk upgrade` with target binaries. Smoke containers use `--network none`,
except the backend readiness probe and the disposable Real Stack Smoke project, which
publish loopback ports and use dummy broker/config.
backend help exits before application initialization. nginx targets the Compose
`backend` service; the offline config test maps that name to a local address for syntax checking.
No production credentials, broker, Zigbee coordinator, or household devices are used.
Go/Node use repository toolchain files. The backend Dockerfile builder is pinned to
the `go.mod` version and checked by the workflow; frontend builder tags remain declared
in the Dockerfile.
Dependency and component-specific image caches reduce repeat cost. Jobs have explicit
timeouts; verification gets read-only repository permission. Only the main-push `tag`,
`publish` and `release` jobs can write, after all checks succeed.

Once both `publish` entries succeed, the `release` job creates a GitHub Release for
`vX.Y.Z` with GitHub-generated notes and the tag as its title. It runs only on main
pushes (`needs: [tag, publish]`, guarded by `if: github.event_name == 'push' &&
github.ref == 'refs/heads/main'`) and overrides the workflow permission with
`contents: write`; no other job gains write access. It uses the short-lived
`GITHUB_TOKEN` (`GH_TOKEN`/`GH_REPO`), so no release secret is stored. Creation passes
`gh release create --verify-tag`, which fails if the tag is missing instead of creating
one; the release job never creates, deletes or moves a tag. The job checks out the run
commit with tags and resolves the tag from `git tag --points-at HEAD`, so rerunning only
the release job does not depend on another job's outputs. A rerun is idempotent: if the
release already exists the job refreshes its title and leaves the notes untouched, so a
manual note edit is not overwritten. Release notes come from GitHub's commit-based
generation; a custom `CHANGELOG.md` (DOC-05) is not part of this job. Pre-existing tags
and tags created outside this workflow get no automatic release.

## E2E elapsed time and isolation

E2E uses six independent shard jobs: desktop × 4 and mobile × 2.
`fullyParallel: true` shards by individual test rather than by file, which keeps the shards
even. Each job starts a fresh proxy and prebuilt UI bundle server, and every Playwright
worker owns its own Node mock and isolated Go automation hub. Two workers run per shard by
default (`E2E_WORKERS` raises or lowers this); the worker cookie lets the proxy on 4110
route the compiled app's HTTP and WebSocket traffic to that worker. Matrix failures do not
cancel other partitions. Every partition must pass through the existing `Run Tests`
aggregate, on PRs, main and merge groups. The desktop project runs every case except
deliberate soak (`@slow`) and quarantined (`@quarantine`) cases; the mobile project
additionally filters to `@responsive`/`@smoke` so it does not repeat viewport-independent
flows. The short 5-cycle leak check remains on the PR lane; the full 50-cycle version runs
in the nightly slow lane.

### Browser test tags and the slow lane

- `@responsive` — the case asserts phone/tablet layout, bounding boxes, overflow, safe area,
  touch, a bottom sheet, the mobile navigation drawer or a narrow control layout. Mobile keeps
  every one of these; desktop also runs them.
- `@smoke` — a small core flow that must boot on mobile (sign-in, Home and one device command,
  device list, settings sections, connection banner, notification inbox, panel rooms, automation
  list, entity control).
- `@slow` — deliberate soak work (the 50-cycle dialog leak check). PR and ordinary local runs
  exclude it; `.github/workflows/e2e-nightly.yml` runs it on a schedule and on
  `workflow_dispatch`, and comments on or opens one `Nightly E2E failed` issue when it fails.
- `@quarantine` — a known flake with an issue annotation, an owner and a removal date. PR runs
  exclude it; the nightly lane runs it on desktop (mobile when it is also `@responsive`/`@smoke`).
  At most five cases may be quarantined at once.

Ordinary cases that legitimately need more than the 15 s default call `test.slow()` with a
reason; they stay on the PR lane unless they are deliberate soak loops.

### Nightly slow lane

[`e2e-nightly.yml`](../.github/workflows/e2e-nightly.yml) runs daily at 04:17 UTC and on
`workflow_dispatch`. It builds the e2e bundle and Go fixture, sets `E2E_INCLUDE_SLOW=1` and
`E2E_WORKERS=1`, and runs `--grep '@slow|@quarantine'` on desktop and mobile in one job. It uploads `nightly` with the
report and timings; a failed test step also uploads `nightly-failure` containing the
`e2e-report.cjs` summary. The `report-failure` job downloads that summary, comments on the open
`Nightly E2E failed` issue or opens one, and includes the run URL and failing cases. Run the
workflow manually from the Actions tab to reproduce; a preflight lists both projects and fails if
either has no `@slow`/`@quarantine` cases, so a tag change cannot silently empty the lane. Locally:
`E2E_INCLUDE_SLOW=1 npx playwright test --grep '@slow|@quarantine'` runs both projects. Inspect the
artifacts before changing the shard totals.

Every shard restores `frontend/node_modules` from an `actions/cache` entry keyed on `.nvmrc`
and the lockfile, and runs `npm ci` only on a miss. It then builds its own e2e bundle
(`npm run build:e2e`, a few seconds) and compiles the Go browser fixture, and runs
`playwright test` directly. Shards do not wait for a prepare job: a shared build job would
serialize all six partitions behind it and could cost more wall clock than the repeated local
build. The cache only removes install time; a miss still works.

Browser tests run against the production-mode bundle served by `vite preview` on port 4100.
Because a built bundle has no dependency optimizer, there is no mid-test reload and no route
warm-up fixture. `E2E_DEV_SERVER=1` switches back to `vite --mode e2e` for local debugging.
`vite preview` uses Vite's SPA fallback, matching nginx's `try_files … /index.html`.

E2E jobs run inside `mcr.microsoft.com/playwright:v<version>-noble`, which ships
Chromium and every system library it needs. Nothing is installed from apt at run
time: doing that per job previously ranged from 20 seconds to 11 minutes depending on
hosted mirror load, and was the dominant cost of the whole workflow. The image tag
must equal the `@playwright/test` version in `frontend/package.json`; a dedicated step
fails with the fix if they drift. Container jobs use `--ipc=host`, as Playwright
recommends for Chromium.

Playwright manages port 4100 (UI), 4110 (routing proxy), and per-worker ports starting at
4210 (Node mock) and 4220 (Go fixture), stride 20. The proxy reads the page's
`nh-e2e-worker` cookie and forwards HTTP and WebSocket traffic from the compiled app's
4110 origin to that worker's mock; `page.request` and `route.fetch()` include the same
cookie, so they are isolated too. CORS preflight requests are answered by the proxy
locally because browsers do not attach cookies to them; the real request is worker-routed.
The Go toolchain comes from `backend/go.mod`.
`e2e/support/global-setup.ts` compiles the fixture test binary
(`backend/e2e-hub.test`) once for local runs; CI compiles it per shard and passes
`E2E_HUB_BINARY`. Each worker starts the binary directly; a local cold `go test` run is the
fallback. Fixture startup allows 90 s after the prebuild, so a slow machine is not
reported as a server failure. `backend/internal/hub_test.go` skips its long-running
fixture unless `NODEHERDER_BROWSER_HUB=1`. It binds loopback on
`NODEHERDER_E2E_HUB_PORT` and uses production auth/WS/routes and
`testing/hubharness` with synthetic dial/light metadata and in-memory MQTT. Each worker
also gets its own temporary `DATA_DIR`/`LOGS_DIR`, so settings and revoked-session files
are not shared. Its control routes exist only in the test binary; the reset/dial routes
require the normal session cookie, while the health handshake is public. Only the relevant
page's API/WS traffic is redirected to this fixture; all other browser tests retain the
worker's Node mock. Two identical dial events must publish native TOGGLE commands and
receive separate MQTT On/Off confirmations in the UI. The mock's Home layout is reset
between cases and the Go fixture resets its automation/dial/light state; neither loads
household automation configs.

For an externally managed run (`E2E_EXTERNAL_SERVERS=1`), start the UI preview on 4100,
the Node mock on 4110 and the Go fixture on 4120. External mode uses the Node mock
directly, not the worker proxy, and runs one worker. Use one run id for all servers and a
temporary data/log directory for the Go fixture:

```bash
export NODEHERDER_E2E_RUN_ID=local-external
export DATA_DIR="$(mktemp -d)" LOGS_DIR="$(mktemp -d)"
# terminal 1: Node mock on 4110
(cd frontend && NODEHERDER_MOCK_PORT=4110 NODEHERDER_E2E_RUN_ID="$NODEHERDER_E2E_RUN_ID" npm run test-server)
# terminal 2: Go fixture on 4120
(cd backend && NODEHERDER_BROWSER_HUB=1 NODEHERDER_E2E_HUB_PORT=4120 \
  NODEHERDER_E2E_FRONTEND_ORIGIN=http://localhost:4100 \
  NODEHERDER_E2E_RUN_ID="$NODEHERDER_E2E_RUN_ID" \
  DATA_DIR="$DATA_DIR" LOGS_DIR="$LOGS_DIR" \
  go test -count=1 -timeout=20m -run '^TestAutomationBrowserHub$' ./internal)
# terminal 3: UI preview on 4100
(cd frontend && npm run build:e2e && npm run preview:e2e)
# terminal 4: suite
cd frontend
E2E_EXTERNAL_SERVERS=1 NODEHERDER_E2E_RUN_ID="$NODEHERDER_E2E_RUN_ID" \
  E2E_HUB_API=http://localhost:4110/api \
  E2E_AUTOMATION_HUB_API=http://localhost:4120/api \
  npx playwright test --project=desktop
```

External mode verifies the supplied fixture run ids before any test. Stop the servers
with SIGINT/SIGTERM when finished.

Each completed partition uploads `playwright-timings-<project>-<shard>` containing
`timings.json` with per-test durations, including successful runs. Failed partitions
also upload `playwright-report-<project>-<shard>` with HTML, traces and screenshots.
Timings are kept 30 days and reports seven days. This lets a future slowdown be traced to a
test rather than inferred from the total job time.

The informational `Browser test summary` job runs after every shard (also when one fails),
merges the timing files with `frontend/tools/quality/e2e-report.cjs` and writes the run
summary: per-shard duration and counts, the 15 slowest tests, flaky tests (passed on the CI
retry) and failures. It is not part of the `Run Tests` gate. Locally:
`node frontend/tools/quality/e2e-report.cjs frontend/test-results/timings.json`.

### Flake policy

CI keeps `retries: 1` for diagnosis and the summary lists every case that passed on retry. Do
not hide a repeat failure with more retries or sleeps; fix the determinism or quarantine it.

A quarantined case carries `{ tag: '@quarantine', annotation: { type: 'issue', description:
'<issue URL>' } }`, names an owner and a removal date in the issue, and is excluded from PR runs
and included in the nightly lane. At most five cases may be quarantined at once. Enabling
`failOnFlakyTests` is the next gate once the suite is clean; it is not switched on while known
flakes remain.

### Measured timings and reproduction

Measured before this change in [PR run 39298242659](https://github.com/mikeathan/nodeherder/actions/runs/39298242659)
(2026-10-19):

| Work | Elapsed time |
| --- | --- |
| Whole PR workflow | 6m57s |
| E2E job, desktop then mobile on one worker | 6m45s |
| Browser test step, including server startup/reporting | 6m08s |
| Chromium/system dependency install | 21s |
| Backend ordinary/race jobs, already in parallel | 1m28s / 1m50s |
| Frontend unit/lint/build job | 37s |
| Backend/frontend container jobs | 51s / 1m22s |

After the Go browser fixture landed, [main run 39781252241](https://github.com/mikeathan/nodeherder/actions/runs/39781252241)
showed where the time actually went: E2E jobs finished their tests in about two
minutes, but the `playwright install --with-deps` step took 11m24s and 11m10s on two
of the four jobs while the other two took 18–21s. The run therefore ended at 14m15s
because of apt mirror variance, not test cost. The Playwright container image removes
that step entirely, so a shard is now compile, install dependencies, and about two
minutes of tests.

The pre-096 desktop project (50-cycle included) listed 241 cases (232 passed, nine phone-only
skips); the 2026-10-19 run quoted above logged 155 passes. The PR-filtered lane also lists 241
because the 50-cycle case is replaced on the PR lane by the 5-cycle variant. Entity-dialog tests
cost about 145s across both viewports, including about
50s for the two 50-cycle leak checks. Spec 080 removed the remaining timer waits:
confirmation timeouts, the permit countdown and the ESPHome poll use `page.clock`;
home pushes the device report it needs; layout checks wait for `#nh-content` and the
absence of `aria-busy` skeletons instead of `networkidle`. Spec 096 keeps a 5-cycle leak
check on the PR lane, moves the 50-cycle version to the nightly lane, and leaves the long
spatial walk and geometry sweeps on the PR lane with `test.slow()`.
Ordinary backend package execution is heaviest in automations
(21.7s) and controllers (16.3s); some tests use real-time waits. Compilation and
package scheduling also contribute to job duration.

The matching [main run 39299251928](https://github.com/mikeathan/nodeherder/actions/runs/39299251928)
took 7m15s, with E2E at 6m53s. The earlier main run 39053480876 took 4m22s,
with E2E at 4m02s; the intervening change expanded entity-dialog/history coverage.
Main verifies the merged commit with the same filtered PR lane, then tags. The current
adjustment speeds both PR and main runs. Desktop keeps four partitions; mobile now runs
only `@responsive`/`@smoke` cases. E2E-09 adds per-worker servers and two workers per shard;
the run summary decides whether to raise the worker count or change the partition count.
The remaining floor is fixed overhead (about 33s container start plus Go/Node
setup); use the run summary's per-shard durations before changing the partition count.
Tests execute afresh; existing dependency/build caches remain enabled.

Reproduce one partition from `frontend/`, using Node from `.nvmrc` and only isolated
mock servers (do not run these commands concurrently on the same default ports):

```bash
CI=true PLAYWRIGHT_JSON_OUTPUT_FILE=test-results/timings.json \
  npm run test:e2e -- --project=desktop --shard=1/4 --reporter=list,html,json
```

Repeat for desktop shards 2–4 and mobile shards 1–2
(`--project=mobile --shard=1/2` or `2/2`). Locally `npm run test:e2e` builds the bundle first;
`npm run test:e2e:desktop`, `test:e2e:mobile`, `test:e2e:changed` and `test:e2e:failed`
build once and run the focused subset. `npm run test:e2e:built` reuses an existing `dist` for
repeated runs. See [spec 023](../specs/023-ci-and-device-controls/plan.md) for discovery, local
execution and remaining rollout verification. Sharding follows
[Playwright's documented behaviour](https://playwright.dev/docs/test-sharding)
with `fullyParallel` (test-level partitions).

Before spec 096, local validation (macOS/Node 24): the unchanged suite passed in 3.7 minutes;
individual fresh-server partitions passed in 54.4s, 51.4s, 66.7s and 54.2s.
The executed reports cover the same 164 cases exactly once (155 passes, nine
existing skips). GitHub installation and queue time are excluded from these results.

## Static analysis and vulnerability scanning

The backend job runs `golangci-lint` v2.15.0 with the committed
[`backend/.golangci.yml`](../backend/.golangci.yml): the standard set (errcheck, govet,
ineffassign, staticcheck, unused) plus `bodyclose` and `gosec`. Existing findings are banked as
a new-code baseline (`only-new-issues`), so a PR fails only on findings it introduces; the
baseline is burned down over time rather than widened. Merge-group runs compare against the
queue's base SHA, which is why the backend checkout fetches full history.

`govulncheck` v1.10.0 scans the backend module and fails on vulnerabilities reachable through
called symbols. The frontend job audits shipped dependencies with
`npm audit --omit=dev --audit-level=high`; the mock server, moment and their peers are
`devDependencies` now, so dev-only advisories do not gate the shipped surface. The containers job
scans each image it builds with Trivy: fixed HIGH/CRITICAL OS/library findings fail;
`ignore-unfixed` means a finding with no available fix never blocks.

The `Secret Scan` job installs gitleaks v8.30.1 with Go and scans only the commits between the
change's base and head (`pull_request.base.sha`, `merge_group.base_sha`, or the push's `before`).
That keeps historical, already-removed values from failing unrelated work; the maintainer still
owns credential rotation. [`../.gitleaks.toml`](../.gitleaks.toml) extends the upstream rules and
allowlists test/fixture paths plus one known spec false positive; production paths are never
allowlisted. The job is part of the `Run Tests` aggregate.

Coverage is visible without a threshold. The backend test step writes `coverage.out`, adds the
total to the job summary and uploads `backend-coverage`; Jest writes `frontend/coverage` and
uploads `frontend-coverage`. Both artifacts are kept for 14 days.

All third-party Actions are pinned by commit SHA with a version comment. [`../renovate.json`](../renovate.json)
groups minor/patch updates, keeps majors separate, moves the Playwright package and browser image
together and pins Action digests. Renovate needs the hosted app installed by a maintainer; the
config alone does not schedule runs.

Local equivalents:

```bash
# backend/
golangci-lint run          # same config, report every finding
govulncheck ./...

# frontend/
npm audit --omit=dev --audit-level=high
npm test -- --ci --runInBand --coverage

# root, scan the commits this branch adds
gitleaks detect --source . --log-opts="origin/main..HEAD"

# root, against a locally built image
trivy image --severity HIGH,CRITICAL --ignore-unfixed nodeherder-backend:ci
```

Scanner versions and actions are pinned in the workflow; no step runs `latest`.

## Enforce before merge

In GitHub branch protection/rulesets, require **Run Tests**, the retained aggregate
status. It fails if any verification job fails, is cancelled, or is skipped; the
tag job depends on it. Workflow configuration alone does not enforce merge blocking.
Maintainers must configure required checks; this change does not alter GitHub settings.
Do not require `Tag Build` for PRs—it runs only on main pushes. If a publish entry
fails after the tag exists, re-run the failed jobs; that retries `publish` without
running the tag script again. `GitHub Release` also runs only on main. If it fails after
the tag and images succeeded, re-run that job from the run page or with
`gh run rerun --failed <run-id>`; it refreshes an existing release instead of failing
on it.

## Local reproduction and current gaps

```bash
# backend/
go mod verify
go build ./...
go test -count=1 -timeout=5m ./...
go vet ./...
golangci-lint run
govulncheck ./...
go test -race -count=1 -timeout=5m ./...

# frontend/ (Node from .nvmrc)
npm ci
npm audit --omit=dev --audit-level=high
npm run lint
npm test -- --ci --runInBand
node --test tools/server/history.test.mjs tools/server/routes.test.mjs tools/server/proxy.test.mjs
npm run build -- --mode production
```

Jest's global setup sets `TZ=Europe/London` before workers start, including on UTC CI runners.
History's spring/autumn DST and 33-date assertions run unconditionally; launch with `TZ=UTC`
to verify the setup is effective.

From the root: `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12`,
`shellcheck scripts/manage-stack.sh`, and the [stack-manager checks](setup.md#stack-manager).
Actionlint requires Go 1.25+; CI installs it separately from the application toolchain.

Inspect or retry the release job with the GitHub CLI (repository access required):

```bash
gh release list --limit 5
gh release view vX.Y.Z
gh run list --workflow ci.yml --branch main --limit 1
gh run rerun --failed <run-id>
```

The release step writes the release URL to the run summary. Rerunning only the release job
(or `gh run rerun --failed`) does not repeat the tag script; “Re-run all jobs” would.

Baseline verification on 2026-10-01: frontend lint passes with seven warnings,
9 Jest suites/44 tests pass, and production type-check/build passes. Backend module
verification, Linux/amd64 cross-compilation, and uncached ordinary tests pass. Backend vet
initially reported missing context cancellation in `utils/worker_test.go` (now fixed
along with test-local worker synchronization); race tests expose
existing backend concurrency failures on Go 1.26.1/macOS. Strict checks intentionally
report these failures rather than suppress them; scoped fixes are needed for green CI.
Full Ubuntu/GitHub image execution has not yet been observed locally.

2026-10-02 follow-up: bbolt v1.4.3 replaces legacy Bolt; synthetic old-file
read/write/reopen tests and storage race suites pass on macOS Go 1.26.1/1.24.8.
All ordinary backend tests, vet and Linux/amd64 cross-build pass. Full race checks
still report runtime concurrency failures, but no longer hit the Bolt pointer-check
crash. Existing test assertions/CI checks remain enabled; see
[scoped repair](../specs/003-backend-race-repair/plan.md) for evidence/rollout limits.

Limits: ESLint covers JS/config, TypeScript and Vue files, but the Vue rules stay at the
`essential` set rather than the formatting-heavy recommended preset. Image smoke checks and
the real-stack smoke do not establish full end-to-end WebSocket/device behavior or ARM64
support. Coverage is reported
without thresholds, and secret scanning covers the change range rather than full history.
Lint coverage for existing Go findings is incremental by design; the golangci-lint new-code
baseline must not be read as a clean bill for untouched files. The real-stack smoke job
(CI-06) covers backend readiness, nginx proxying, the auth-mode route and an offline
backup/restore drill that archives and restores the managed device-provider keyring with
`--include-keys`; release publishing (CI-07) now creates GitHub Release notes in the
`release` job (spec 099). The live release run is UNRUN here; it is first visible after the
next main merge.
Published images prove the two architecture builds, but no arm64 runtime smoke runs in
CI. SDD acceptance and constitutional review remain manual. See the
[verification spec](../specs/002-ci-verification/spec.md) for scope/results.

References: [GitHub required checks](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches),
[Go race detector](https://go.dev/doc/articles/race_detector),
[Docker CI](https://docs.docker.com/build/ci/github-actions/).
