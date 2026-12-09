# ADR-001: Browser restore staged for the next boot, never applied live

Status: proposed | Date: 2026-12-09
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending (scope chosen by maintainer 2026-12-09) | Rules: NH-03, NH-04, NH-06, BE-04, BE-05

## Context and options

Spec 089's ADR-001 rejected browser restore: "replacing mounted directories from
a browser needs a privileged restart path", and `Restore` requires stopped
databases. FEAT-05 nevertheless asks for "Restore from file" in the UI. Options:

1. **Live swap after quiescing services** — no quiesce/restart machinery exists;
   stopping lanes, schedulers and DB handles from an HTTP handler is a large,
   risky lifecycle change.
2. **Upload → validate → stage file → apply at next boot before DBs open**
   (chosen) — reuses spec-089 `Restore` unchanged at the one moment its
   stopped-DBs precondition is naturally true. Cost: an operator restart step,
   communicated in the UI; a staged file is inert until then and discardable.
3. **Upload-validate only, restore stays CLI** — safest, but leaves the FEAT-05
   outline's restore item undelivered.
4. **Restart endpoint added** — process supervision differs across Compose,
   systemd and bare-metal installs; an HTTP-triggered self-restart is fragile
   and enlarges the trust boundary. Rejected.

## Decision and consequences

Adopt option 2. The archive is fully validated at upload time (same core as
`Restore`), staged atomically under `DATA_DIR/backups/`, and applied before
`store.Create` (after CLI maintenance modes have exited). Failures that can be
rolled back cleanly quarantine the staged file and never block startup;
rollback copies (`.restore-old-*`) come from spec 089. If a post-swap failure
cannot be rolled back, `applyStagedRestore` reports fatal and `main` exits
before serving: NH-06 integrity forbids serving mixed old/new directories, so
availability is traded for data integrity. This is an explicit, reviewable
design decision recorded in spec 103 AC-11 (not an exception request). The
non-fatal path has a boot test (TestApplyStagedRestoreFailureReturnsNonFatal);
the fatal path is fenced by a single errors.Is check on ErrRollbackFailed.
The operator repairs from the logged
`.restore-old-*` directories and restarts. Keys-bearing archives are rejected
for staging (live archives never carry keys; the CLI remains the keyed path).
This supersedes spec 089 ADR-001's rejection
of browser restore in part: its stated reason (no privileged restart path) is
answered by the boot path, while its other decisions (format, safety rules,
offline CLI) stand. Reconsider if a supervised restart mechanism lands.

## Supersession

Partially supersedes `specs/089-backup-and-restore/adr-001-archive-and-restore.md`
(browser-restore rejection only). Archive format and restore safety rules from
089 remain in force.
