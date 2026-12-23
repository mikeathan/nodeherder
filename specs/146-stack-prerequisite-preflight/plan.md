# Plan: Clear stack-start prerequisite preflight

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: agent draft for maintainer review | Updated: 2026-12-23
Constitutions: parent 1.0.0 (proposed); deployment scripts (no backend/frontend runtime code)

## Context and design

- `scripts/manage-stack.sh` currently validates Compose config and Docker
  daemon access, prepares backend data/log ownership, then runs `pull`/`up`.
  It does not inspect `DATA_ROOT` broker/Zigbee2MQTT bootstrap files,
  `backend/.env` MQTT values or `Z2M_DEVICE`.
- `backend/scripts/setup-backend.sh` is the explicit one-time host bootstrap:
  it creates `${DATA_ROOT}/mqtt/config/{mosquitto.conf,password.txt}`,
  `${DATA_ROOT}/zigbee2mqtt-data/configuration.yaml` and backend MQTT entries.
- On a fresh `DATA_ROOT`, Docker creates empty bind directories; Mosquitto
  crash-loops and Compose reports a generic unhealthy dependency. Missing or
  placeholder `Z2M_DEVICE` fails later with a raw Docker device error.

### Design

Add internal, side-effect-free helpers to `manage-stack.sh`:

- `env_file_value FILE KEY` reads the last `KEY=` line from a dotenv file
  without sourcing it or printing values.
- `check_stack_prerequisites` runs after input/TLS/Compose/Docker validation
  and before `build_images`, `pull`, `prepare_backend_storage` or `up`, only
  for real (not `--dry-run`) `start`, `rebuild` and `restart`.
  - Resolve `DATA_ROOT` with `env_value` (process env over root `.env`).
  - Collect problems for:
    - missing/unreadable `${DATA_ROOT}/mqtt/config/mosquitto.conf`;
    - missing/empty/unreadable `${DATA_ROOT}/mqtt/config/password.txt`;
    - missing/unreadable `${DATA_ROOT}/zigbee2mqtt-data/configuration.yaml`;
    - missing `backend/.env` or any non-empty missing `MQTT_USER`, `MQTT_PASS`,
      `MQTT_URL` entry (report key names only);
    - unset `Z2M_DEVICE`, placeholder containing `your-zigbee-dongle`, or a
      path that does not exist (`-e`), using `env_value` precedence.
  - If no problems, return quietly.
  - If problems exist, print one concise block to stderr listing all items,
    then remediation:
    - `./backend/scripts/setup-backend.sh` when config/backend-env keys are
      missing; ownership hint when `DATA_ROOT` itself exists but is not
      writable by the current user (or its parent is not writable when it
      doesn't exist);
    - set `Z2M_DEVICE` in `.env`, list existing `/dev/serial/by-id/*` paths
      when available, and say none were found otherwise;
    - exit non-zero before Compose pull/build/up calls.
  - Never echo dotenv values, only key names/paths and the configured device
    path for the device diagnostic.
- Keep `backend/scripts/setup-backend.sh` unchanged: credentials rotate on
  explicit setup runs and `manage-stack` must not auto-generate secrets.
- Update `manage-stack.sh` usage text and `docs/setup.md` so operators know
  `start`/`rebuild`/`restart` check setup and exactly how to remediate.
- Update `scripts/manage-stack.test.cjs` fixture to create valid bootstrap
  prerequisites by default (temp DATA_ROOT, config files, backend/.env,
  `/dev/null` as Z2M_DEVICE) and add regression cases for missing/partial
  files, placeholder/missing device, env-over-`.env` precedence, combined
  messages/no secret leakage, restart, and dry-run/non-start bypasses.

### Alternatives considered

- Auto-running `setup-backend.sh` from `manage-stack start`: rejected because
  setup generates/rotates broker credentials and modifies backend/Z2M files;
  automatic execution could rotate live credentials and is not a safe side
  effect of a start command.
- Relying on Docker Compose health check errors: rejected; that was the
  reported cryptic failure and leaves containers retrying.
- Making `setup-backend.sh` idempotent/less explicit: out of scope; existing
  setup tests and docs define its rotation behavior.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 146 defines outcomes, ACs, exclusions and resolved assumptions | PASS (draft complete) | PASS — spec/plan/tasks and docs updated with evidence |
| NH-02 | No device command/event/automation semantics change; only host setup preflight | N/A | N/A — diff is script/docs/tests only |
| NH-03 | No secret output in errors; no new network/auth path; setup remains explicit | PASS (design) | PASS — secret-safety test asserts configured password value never appears in errors |
| NH-04 | Script boundary stays in `scripts/manage-stack.sh`, docs/tests aligned; no Compose/API change | PASS (design) | PASS — 101 mocked CLI tests + 24 Compose config tests |
| NH-05 | AC-01…AC-09 map to mocked CLI tests, Compose test, shell syntax/shellcheck and docs checks | PASS (planned) | PASS with shellcheck unavailable noted below |
| NH-06 | No persistence change; preflight prevents partial/crash-looping starts without deleting data | PASS (design) | PASS — failures happen before pull/build/up; no files/data deleted |
| FE-01…FE-05 | No frontend code or browser contracts changed | N/A | N/A — diff scope verified |

## Contracts, data, rollout

- CLI: existing actions/options and exit behavior for valid hosts unchanged.
  Invalid/incomplete host bootstrap now fails earlier with exit 2 and actionable
  stderr; no Compose call mutates services before failing.
- No backend/frontend API, MQTT, WebSocket, persistence schema or Compose file
  change. `setup-backend.sh` output/files unchanged.
- Rollout: deploy script change only; existing hosts with valid setup pass
  preflight. Rollback is reverting the script/docs/tests.
- Versioning: **PATCH** — fix to existing deployment script; `frontend/package.json`
  is left unchanged for the merge workflow to increment.
- Security: no credentials printed; dotenv read via `sed`/`tail` value checks
  only. Error messages include paths, key names, and configured device path.

## Traceability and verification

Commands run from the repository root on Node v18.19.1.

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, FR-02, AC-01, AC-02 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | Mocked `start` with fresh DATA_ROOT and with partial files: non-zero, no pull/build/up, all missing paths/keys listed, no secret values | PASS — start/rebuild/restart fresh-DATA_ROOT tests, missing broker/Z2M files and missing backend keys/no-secret tests pass (101/101 suite) |
| FR-01, FR-03, AC-03, AC-06 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | Fixture prerequisites valid; env override precedence; start proceeds to pull/up | PASS — default valid fixture starts through existing pull/up assertions; env-over-`.env` and `.env`-fallback test passes |
| FR-01, FR-04, AC-04, AC-05 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | Placeholder/missing Z2M_DEVICE lists candidates/guidance; combined problems produce one block; ownership hint when needed | PASS — placeholder/missing device guidance/candidates and combined setup+device message tests pass; ownership hint path reviewed in script |
| FR-01, NFR-02, AC-07, AC-08 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | Dry-run/non-start bypass; restart blocked when missing and allowed with prerequisites; existing lifecycle tests remain green | PASS — bypass list (dry-run/status/validate/logs/stop/down/pull/build) and restart-blocked tests pass; existing lifecycle tests pass |
| NFR-01, SC-01, AC-09 | `scripts/manage-stack.sh`, `docs/setup.md`, tests | `node --test scripts/manage-stack.test.cjs`, `NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs`, `bash -n scripts/manage-stack.sh`, shellcheck if available, docs diff review | PASS — 101/101 CLI tests; 24/24 Compose config tests; `bash -n` pass; `shellcheck` not installed locally (unrun); docs diff reviewed; manual fake-`DATA_ROOT`/placeholder-device runs printed actionable grouped errors with exit 2 and no pull/up |

## Debt, risks, exceptions

- Preflight intentionally checks file presence/readability, not the semantic
  validity of `mosquitto.conf` or YAML; `setup-backend.sh` and Compose remain
  the source of valid generated files. A malformed operator-edited config can
  still fail in its service logs.
- `restart` now requires the same host bootstrap; existing valid deployments
  are unaffected. Missing prerequisites on a stopped/old stack will fail with
  guidance instead of restarting broken containers.
- `shellcheck` is not installed in this local environment; CI's shellcheck check
  remains unrun locally. `bash -n` and mocked CLI tests pass.
- Full CI matrix is deferred to PR checks; local mocked/compose tests cover the
  script contract.

## Completion

- Implemented and locally verified in `scripts/manage-stack.sh`,
  `scripts/manage-stack.test.cjs`, `docs/setup.md` and `specs/README.md`.
- Failures on fresh/incomplete host setup happen before any pull/build/up
  mutation, list all missing paths/keys without credential values, and include
  setup, ownership and coordinator-device remediation.
- Unrun: shellcheck (not installed) and full CI matrix; maintainer review pending.
