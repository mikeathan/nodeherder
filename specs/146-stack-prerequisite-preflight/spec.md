# Spec: Clear stack-start prerequisite preflight

ID: 146 | Status: Implemented (local checks; maintainer review pending) | Owner: agent draft for maintainer review | Updated: 2026-12-23
Constitution: 1.0.0 (proposed) | Components: deployment scripts

## Problem, scope, exclusions

### Problem

`./scripts/manage-stack.sh start all --image-tag X.Y.Z --registry ...` validates
Compose interpolation but does not check whether the host has run
`./backend/scripts/setup-backend.sh` or configured a real Zigbee coordinator.
On a fresh `DATA_ROOT` (empty `/opt/nodeherder` in the reported failure), Compose
creates the bind directories and starts the stack, then:

- `nodeherder-mqtt` crash-loops with `Error: Unable to open config file
  /mosquitto/config/mosquitto.conf` and fails its healthcheck, producing only
  `dependency failed to start: container nodeherder-mqtt is unhealthy`.
- A placeholder `Z2M_DEVICE=/dev/serial/by-id/your-zigbee-dongle` is rejected by
  Docker only after containers have started, with a raw daemon device error.
- Missing `backend/.env` MQTT values or Zigbee2MQTT `configuration.yaml` fail
  later during startup instead of telling the operator to run the setup script.

The stack manager currently prepares only `backend/data`/`logs` ownership. The
broker config, password file, Zigbee2MQTT config, backend MQTT credentials and
coordinator path are all required before starting services.

### Outcome

`start`, `rebuild` and `restart` validate host prerequisites after the existing
CLI/Compose validation and before pulling/building/starting containers. All
problems are collected and reported together with exact remediation commands.
A valid host behaves exactly as before.

### Scope

In scope:

- Add a `manage-stack.sh` preflight that checks, based on `DATA_ROOT` from the
  environment or root `.env`:
  - `${DATA_ROOT}/mqtt/config/mosquitto.conf` exists;
  - `${DATA_ROOT}/mqtt/config/password.txt` exists and is non-empty;
  - `${DATA_ROOT}/zigbee2mqtt-data/configuration.yaml` exists;
  - `backend/.env` exists and has non-empty `MQTT_USER`, `MQTT_PASS` and
    `MQTT_URL` values;
  - `Z2M_DEVICE` (environment or `.env`) is not the example placeholder and
    exists on the host.
- Collect all failures into one message; include the one-time setup command
  and, for a bad device, available `/dev/serial/by-id/*` candidates and how to
  set `Z2M_DEVICE`.
- If the setup command is needed and `DATA_ROOT` is missing or not writable by
  the current user, include the ownership fix hint without printing secrets.
- Skip preflight for `--dry-run`, `validate`, `status`, `stop`, `down`, `logs`,
  `pull`, `build`, backup/restore/compact and TLS-only operations.
- Update the script usage text and `docs/setup.md`; add mocked CLI tests.

Exclusions:

- No automatic credential generation or secret rotation from `manage-stack.sh`
  (setup stays an explicit one-time script); no change to Compose service
  definitions, images, volumes, API/backend/frontend code or data formats.
- No change to `setup-backend.sh` behavior or credential formats.
- No host device auto-discovery or installation of Docker/OpenSSL.

## Scenarios and acceptance

### US-01 — Fresh host explains the missing setup before starting anything (priority P1)

Independent verification: `node --test scripts/manage-stack.test.cjs`.

- AC-01: Given `DATA_ROOT` points to a fresh directory missing broker
  `mosquitto.conf`, `password.txt` and Zigbee2MQTT `configuration.yaml`, when
  `start` or `rebuild` runs, then it exits non-zero before any Compose `pull`,
  `build` or `up` call, and lists each missing path plus
  `./backend/scripts/setup-backend.sh`.
- AC-02: Given `mosquitto.conf` and `password.txt` exist but `configuration.yaml`
  or `backend/.env` MQTT values are missing, when `start` runs, then the message
  names the missing file/key and does not reveal any credential value.
- AC-03: Given both setup files and a valid device path exist, when `start` runs,
  then the existing pull/up sequence executes normally.

### US-02 — Bad coordinator path is caught with the right fix (priority P1)

Independent verification: `node --test scripts/manage-stack.test.cjs`.

- AC-04: Given `Z2M_DEVICE` is the example placeholder or points to a missing
  host path, when `start` runs, then it exits non-zero before pull/up, names the
  configured value, explains how to set `Z2M_DEVICE`, and lists existing
  `/dev/serial/by-id` entries when available.
- AC-05: Given multiple prerequisite problems, when `start` runs, then every
  problem is reported in one error block and remediation includes `setup` and
  device guidance as applicable.
- AC-06: Given `Z2M_DEVICE`/`DATA_ROOT` are supplied through the process
  environment or root `.env`, preflight honours the same precedence as Compose.

### US-03 — No regressions to other lifecycle actions or dry runs (priority P2)

Independent verification: `node --test scripts/manage-stack.test.cjs`,
`NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs`,
and existing shell checks.

- AC-07: Given `--dry-run` or a non-start action (`validate`, `status`, `logs`,
  `stop`, `down`, `pull`, `build`), no prerequisite error is emitted for
  dry-run; those actions keep their current behavior.
- AC-08: `restart` fails fast with the same prerequisite guidance when host
  bootstrap is missing, and runs normally when prerequisites exist.
- AC-09: Shell syntax/tests pass; no secret value appears in preflight output;
  docs describe the preflight and the ownership/setup/device fixes.

## Requirements and success

- FR-01: Preflight MUST check broker config/password, Zigbee2MQTT config,
  backend MQTT values and the `Z2M_DEVICE` path before `start`, `rebuild` and
  `restart` mutate or launch containers; acceptance: AC-01, AC-02, AC-03, AC-04,
  AC-08.
- FR-02: Preflight MUST report all collected problems together and never print
  credential values; acceptance: AC-01, AC-02, AC-05, AC-09.
- FR-03: Preflight MUST use environment-over-root-`.env` precedence for
  `DATA_ROOT` and `Z2M_DEVICE`; acceptance: AC-06.
- FR-04: Preflight MUST include the setup command, device fix/candidates and
  ownership hint when relevant; acceptance: AC-01, AC-04, AC-05.
- NFR-01: No new dependency, no Compose/backend/frontend/API contract change,
  no secret output; acceptance: AC-02, AC-09.
- NFR-02: Existing lifecycle actions and dry-run paths remain compatible;
  acceptance: AC-03, AC-07, AC-08.
- SC-01: Mocked CLI suite and real Compose config suite pass; `bash -n` and
  shellcheck pass when available; docs updated.

## Entities and external interfaces

- `scripts/manage-stack.sh`: owns CLI parsing, validation, preflight and Compose
  invocation. New internal helpers read root `.env`/`backend/.env` without
  exporting secrets. No CLI options or container interfaces change.
- `docs/setup.md`: documents the preflight checks and remediation.
- `scripts/manage-stack.test.cjs`: mocked Docker tests; `scripts/manage-stack.compose.test.cjs`
  validates real Compose configuration only.
- `backend/scripts/setup-backend.sh`: unchanged; remains the explicit one-time
  generator for broker/Z2M configuration and `backend/.env` credentials.

## Questions and assumptions

- Q1 — Should `start` auto-run `setup-backend.sh` when files are missing?
  Resolved: no. Setup generates/rotates credentials and writes host/backend
  files; it stays explicit. Preflight fails fast with the exact command and
  ownership/device fixes.
- Assumption A1: Existing deployments with valid setup files and a real device
  path see no new failures; tests create valid fixture prerequisites.
- Assumption A2: `restart` should also check prerequisites because it can leave
  crash-looping containers after data was cleared; pull/build/status/etc. stay
  non-preflighted.
