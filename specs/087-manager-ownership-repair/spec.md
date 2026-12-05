# Spec: Manager ownership repair

ID: 087 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: deployment tooling

## Problem, scope, exclusions

Upgrading to the non-root image fails at `manage-stack.sh rebuild` when the existing
`backend/data`/`backend/logs` directories are root-owned. Operators must manually chown
the bind mounts and the two named keyring volumes before retrying. The manager already
prints the correct command, but a release upgrade still requires several manual steps.

Add an explicit `--fix-ownership` option to `start`/`rebuild` that repairs the managed
storage and keyring volume ownership using a short-lived root helper container, then
continues the normal lifecycle. Do not run it implicitly; ownership changes require an
explicit operator choice. Out of scope: backups, registry publishing, arbitrary host
paths, and external `--connections` keyring files (never chowned automatically).

## Scenarios and acceptance

- AC-01: `manage-stack.sh start|rebuild backend|frontend|all --fix-ownership` repairs:
  `backend/data`, `backend/logs`, and existing managed keyring volumes to UID/GID 65532
  (managed key directories mode 0700), then proceeds with the normal action.
- AC-02: When ownership is already correct, the flag is a no-op and the normal check
  passes.
- AC-03: `--fix-ownership` on any other action fails before Docker mutation with a clear
  error.
- AC-04: `--dry-run --fix-ownership` prints the helper commands and does not create,
  chown or run anything.
- AC-05: External `INTEGRATION_KEYRING_FILE`/`DEVICE_PROVIDER_KEYRING_FILE` paths are
  reported as manual/untouched; `--connections` remains a host-managed directory.
- AC-06: Missing managed volumes are skipped (new installs inherit correct ownership
  from the image), and a missing helper image/volume reports a bounded error with the
  normal manual chown hint.
- AC-07: Normal `start`/`rebuild` without the flag keeps the current fail-with-hint
  behavior; `stop`/`down`/`restart`/`status`/`logs`/`validate` are unchanged.

## Requirements and success

- FR-01: parse the new flag, validate action scope, and route repair before the ownership
  check.
- FR-02: use an explicit pinned Alpine helper to chown the two bind mounts and existing
  `${project}_integration-secrets` / `${project}_device-provider-secrets` volumes.
- FR-03: keep the existing manual command as the fallback and document the new command.
- NFR-01: no silent ownership changes; only with the flag.
- NFR-02: repair is bounded to those managed paths/volumes; no glob/arbitrary chown.
- NFR-03: dry-run never invokes Docker.
- SC-01: manager tests cover flag validation, dry-run output and repair command shape;
  docs include the upgrade command.

## Questions and assumptions

- Q1 — Flag name/scope: `--fix-ownership` on `start`/`rebuild`; explicit opt-in because
  chown is privileged. Consequence: `restart` cannot repair; docs use rebuild.
- Q2 — Helper image: `alpine:3.24` used only when the flag is requested; no new runtime
  service. If unavailable, report the manual commands.
- Q3 — External keys: never touched; operator owns those paths.
