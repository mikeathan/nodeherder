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

## Follow-up addendum (2026-12-09): configs/automations recipe directory

Found during specs 104–105 work from a live report (“automations don't work;
enable/disable errors in the UI”): this spec's repair/check covered
`backend/data` and `backend/logs`, but the single-Compose stack also mounts
`./backend/configs` read-write, and automation recipes persist to
`configs/automations/*.json` (`JsonDiskStorage`). With that directory owned
by the host user (mode 775), UID 65532 gets `permission denied` creating the
atomic-write temp file, so **every** automation save fails — toggles,
enable/disable schedules and action edits included — while reads/loads at
startup still work, which made the breakage look like the automations
themselves. Reproduced directly: `docker run --user 65532:65532 -v
backend/configs:/backend/configs alpine touch configs/automations/probe`
→ `Permission denied`; after chown → succeeds.

Correction (supersedes the first-response chown expansion made the same
day): expanding this spec's allowlist to `configs/automations` was rejected
as whack-a-mole — the next writable path would break identically. The
structural fix is [spec 106](../106-automation-storage-data-dir/spec.md):
recipes move under `$DATA_DIR/automations` (inside the mount this spec
already gates), with a one-time copy-not-move migration from the legacy
`configs/automations`. The script/docs/compose ownership model therefore
stays exactly as this spec defined it (data + logs); affected installations
recover by deploying spec 106 (migration is read-only against the legacy
directory), or immediately by chowning `backend/configs/automations` to
65532 as a stopgap on pre-106 builds. Spec 109 removed the committed sample
recipes; an existing installation's own legacy directory is unaffected.
