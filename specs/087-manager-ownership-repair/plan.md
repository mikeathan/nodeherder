# Plan: Manager ownership repair

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed)

## Context and design

`prepare_backend_storage` currently checks `backend/data`/`backend/logs` owner UID/mode
and exits with the chown/chmod command. The keyring volumes are documented separately.
The v2.1.0 upgrade exposed this as a manual multi-step operation.

Design:

1. Add `--fix-ownership` parsing (default false). Reject it for actions other than
   `start`/`rebuild` before the Docker preflight.
2. Extend `prepare_backend_storage`:
   - dry-run prints the exact helper commands and returns without creating dirs;
   - otherwise creates the two host dirs, runs a root `alpine:3.24` helper with both
     bind mounts to `chown -R 65532:65532` and ensure logs/data are directories;
   - obtains the Compose project name via `docker compose config`/`COMPOSE_PROJECT_NAME`,
     skips missing managed volumes, and repairs existing keyring volumes with a helper
     that chowns and sets `managed` mode 0700;
   - never touches configured external keyring files; prints a manual warning.
   - then runs the existing owner/mode checks (so a failed repair cannot silently pass).
3. If the helper image or a Docker operation fails, emit the manual commands and fail
   before containers mutate.
4. Update usage/docs and tests.

Alternatives: implicit chown on every start (rejected; privileged silent mutation);
host `sudo chown` inside the manager (rejected; unnecessary and less portable);
repairing arbitrary paths from settings (rejected; scope/security).

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; behavior/acceptance explicit | PASS (artifacts) | PASS (local) |
| NH-02 | No device behavior | N/A | N/A |
| NH-03 | Explicit opt-in; bounded managed paths; external keys untouched | PASS (design) | PASS (local) |
| NH-04 | Manager flag documented; no new runtime service | PASS (design) | PASS (local) |
| NH-05 | Manager tests and manual/dry-run evidence | PASS (plan) | PASS (local) |
| NH-06 | No data writes except ownership; missing volume skipped; failure hint | PASS (design) | PASS (local) |
| BE-01…BE-05 | Deployment tooling only | N/A | N/A |
| FE-01…FE-05 | No UI change | N/A | N/A |

## Contracts, data, rollout

CLI: `manage-stack.sh start|rebuild [all|backend|frontend] --fix-ownership`.
Helper image `alpine:3.24`, only on explicit flag. Ownership target UID/GID 65532.
No Compose/runtime contract change. Rollback: omit flag/restore previous manager.

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| AC-01…AC-07 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | flag/action/dry-run/command-shape tests; manual Linux repair | PASS (local) |
| FR-03 | `docs/setup.md`, usage text | docs review | PASS (local) |

Run manager tests, shellcheck, actionlint, Compose model; no household device.

## Debt, risks, exceptions

- Helper image must be pullable; offline hosts fall back to manual commands.
- Rootless Docker may map ownership differently; the post-repair check still reports.
- External keyrings remain manual by design.
- No exceptions; constitutions proposed.

## Completion

Implemented on `fix/manage-stack-ownership`.

- `node --test scripts/manage-stack.test.cjs` — 65 passed, including bind/volume repair
  commands, dry-run preview with no Docker, and flag/action validation.
- `NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs` — 21
  passed.
- `bash -n`, `shellcheck`, `actionlint` — pass.
- The repair helper is bounded to `backend/data`, `backend/logs` and existing
  `${project}_integration-secrets` / `${project}_device-provider-secrets` volumes; external
  keyring paths remain manual.
- Unrun: real Docker ownership repair on the Linux host; the manager tests exercise the
  command shape and dry-run, not a privileged host filesystem.
