# Spec: Automation recipes move under DATA_DIR (single writable root)

ID: 106 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend

## Problem, scope, exclusions

Live regression reported 2026-12-09: “automations don't work — enabling/
disabling errors about permissions in the UI; the dial (time on/off +
brightness) automation does nothing, while the motion sensor works.”

Root cause (reproduced): automation recipes persist via `JsonDiskStorage`
to the CWD-relative `configs/automations/` on the read-oriented `configs`
bind mount. The backend container runs as UID 65532 (specs 083/087), but
that host directory is typically owned by the human user (here uid 1001,
mode 775) — the ownership check/repair from spec 087 covered only
`backend/data` and `backend/logs`, never the third writable path. Creating
the atomic-write temp file fails with `permission denied`, so **every**
recipe save (toggle, schedule edit, action edit) fails and rolls back,
while recipes already on disk still load and run — exactly the reported
symptom split (motion sensor yes, newly-edited dial recipe no).

Expanding the chown allowlist was considered and rejected as a hack: it is
the same enumerate-every-writable-path pattern that missed this path, and
the next writable mount/subtree would break the same way. NH-04/NH-06
point the other way: mutable state has **one** owner-gated root.

In scope: engine storage root moves to `$DATA_DIR/automations` (the
already-gated writable root); one-time copy-not-move migration from legacy
`configs/automations` at production startup (`hub.Register`), marker-gated
so deleted recipes never resurrect; live backups include the automations
directory (offline backups already walk all of `data/`); the spec-087
script/docs changes made mid-investigation are reverted to the two-mount
model with the migration documented instead.

Out of scope: moving any other state (audit shows `configs/` then has no
backend writers — definitions are read-only inputs); making the configs
mount read-only in Compose (offline `-restore` writes there via its own
root containers; revisit separately if desired); deleting legacy copies
(retained for downgrade + recovery); renaming `JsonDiskStorage` users
(automations are its only consumer).

## Scenarios and acceptance

### US-01 — Saves work wherever DATA_DIR is correctly owned (priority P1)

Independent verification: engine/storage tests in temp DATA_DIRs; manual
container probe as UID 65532 against both old and new locations.

- AC-01: Given the backend running as UID 65532 with a correctly owned
  DATA_DIR (the gate spec 087 already enforces), when an automation is
  created/edited/toggled in the UI, then the save succeeds without the
  `configs/` tree needing any particular ownership.
- AC-02: Given the legacy `configs/automations` directory is read-only to
  the backend, when the hub starts, then existing recipes are migrated
  (copied) and run — no recipe is silently dropped.

### US-02 — Migration is one-time and lossless (priority P1)

Independent verification: migration unit tests (temp dirs).

- AC-03: Given legacy recipes and an empty/missing target, when startup
  migration runs, then every legacy `*.json` recipe is copied byte-for-byte
  into `$DATA_DIR/automations`
  , a `.migrated` marker is written, and legacy files are left untouched.
- AC-04: Given the marker (or an existing target that the migration marks
  as authoritative), when startup runs again — including after the user
  deletes every automation — then no legacy recipe is copied again (no
  resurrection).
- AC-05: Given a backup taken by the new version (live or offline),
  when it is restored onto a fresh DATA_DIR, then automations are present
  from the backup itself; given an *old* backup (recipes only under
  `configs/automations`), when restored and booted, then AC-02 migration
  repopulates them.

### US-03 — No behaviour change beyond location (priority P2)

Independent verification: full backend suite + automations/settings e2e.

- AC-06: Given the migration, when automations load/run/edit/delete, then
  semantics are identical to before (same serializer, same publish
  rollback rules); only the on-disk root changed.

## Requirements and success

- FR-01: Engine storage root is `filepath.Join(utils.GetDataDir(),
  "automations")`, resolved per `NewEngine` (DATA_DIR env, existing
  meaning in every deployment mode). The CWD-relative `configs/automations`
  constant survives only as the legacy migration source.
- FR-02: `MigrateLegacyAutomations(legacyDir, targetDir) (int, error)` in
  `internal/automations`: marker/non-empty-target gating, sorted
  copy-not-move of regular `*.json` files via temp+rename in the target,
  marker written last; a partial failure rolls back this run's copies and
  returns `0` plus the error (retry next boot), while a failure after a
  complete copy (directory sync) returns the copied count for diagnostics. Called once from
  `hub.Register` before the controller/engine exist; failures log loudly
  and never block startup (legacy files remain for manual recovery).
- FR-03: Live backup includes `data/automations/` via a directory `Source`
  (buildEntries expands directory sources with the existing walk helpers,
  skipping atomic-write transients but keeping the migration marker);
  offline backups already include it via the whole-`data/` walk.
- FR-04: `manage-stack.sh`, `compose.yml`, `docs/setup.md` and
  `docs/operations.md` return to the two-writable-mounts model
  (data/logs) with the DATA_DIR automations move documented; spec 087
  gains a correction addendum pointing here.
- NFR-01: No new writable host path is introduced anywhere (NH-06): the
  only backend-writable roots remain the spec-087-gated DATA_DIR and logs.
- SC-01: On this host, as UID 65532: legacy location write fails (shown),
  `$DATA_DIR/automations` write succeeds; migration test suite green.

## Entities and external interfaces

- **On-disk:** recipes `$DATA_DIR/automations/<id>.json` (same bytes/
  serializer). Legacy `configs/automations/*.json` retained untouched.
  Marker `$DATA_DIR/automations/.migrated` (empty file; not a recipe —
  the storage walk only loads `*.json`).
- **Backup archive:** entries `data/automations/<id>.json` (+ marker) in
  live and offline archives; restore staging already swaps the whole
  `data/` tree, so AC-05 needs no restore-format change (v1 unchanged).
- **Compatibility:** additive/relocating (PATCH-level fix bundled in the
  104/105 MINOR). Downgrade to a pre-106 binary reads the stale legacy
  copies — documented; upgrade re-migrates only when target is empty and
  unmarked, so post-upgrade edits in the new location are never
  overwritten by legacy files.

## Questions and assumptions

- Q1 — Why not just chown `configs/automations` in the script (done
  mid-investigation, then reverted)? Resolution: rejected above — it
  preserves the enumerate-writable-paths failure mode and keeps mutable
  state in a tracked-inputs tree. ADR-001 records this.
- Q2 — Migration placement. Resolution: `hub.Register` (production
  composition root) only — the e2e hub harness builds its engine through
  the controller directly with temp DATA_DIRs, so test fixtures can never
  copy the developer checkout's real recipes into isolated workers.
- Q3 — Copy vs move. Resolution: copy. Move would break downgrade and
  destroy the recovery source if the target is later wiped.
