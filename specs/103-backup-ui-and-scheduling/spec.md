# Spec: Backup download, scheduled backups and staged restore in the UI

ID: 103 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-09
Constitution: 1.0.0 (proposed) | Components: backend, frontend

## Problem, scope, exclusions

Spec 089 shipped backup as a live `GET /api/system/backup` endpoint and an
offline CLI (`-backup`/`-restore` via `manage-stack.sh`), explicitly deferring a
browser restore action and scheduled backups (spec 089 out-of-scope; ADR-001
there rejected browser restore because replacing mounted directories needs a
privileged restart path). No frontend code calls the backup endpoint today;
Settings → Storage offers retention, purge, compaction and usage only
(`StorageSettings.vue`). FEAT-05 (plan 09 rank 5) asks for download, restore
from file, and scheduled daily backups with retention from that page.

In scope: a Storage-settings **Backup** card (download via the existing live
endpoint with busy/error states; scheduled backups every 24 h to
`DATA_DIR/backups/` with keep-last-N retention and a validated on/off + count
setting; restore from file as **upload → validate → confirm → stage**, applied
on the next backend restart before any database opens, with discard and status
surfacing); a backup status endpoint; docs/OpenAPI updates.

Out of scope: restoring keys from the browser (live archives never include
keyrings — spec 089; key-bearing archives stay CLI-only and a staged archive
declaring `include_keys` is rejected with guidance); live (no-restart) restore
and any restart endpoint (ADR-001 here adopts the staged-on-boot path instead);
off-host backup targets (rsync/object storage remain operator tooling);
changing the archive format (v1) or the offline CLI flows.

## Scenarios and acceptance

### US-01 — Download a backup from the UI (priority P1)

Independent verification: `StorageSettings` browser flow against the live
endpoint and a busy (409) stub.

- AC-01: Given an authenticated session, when the user chooses "Download backup",
  then the browser saves `nodeherder-backup-<version>-<UTC>.tar.gz` produced by
  the existing single-flight live endpoint, with no page navigation.
- AC-02: Given a backup already in progress, when download is requested, then the
  card shows a busy error (409) inline and offers retry; a prepare failure (503)
  likewise surfaces inline with no partial file saved in the page flow.
- AC-03: Given the hub is unreachable, when download is requested, then an error
  is shown and no device/settings state is assumed changed.

### US-02 — Scheduled local backups with retention (priority P1)

Independent verification: scheduler tests with a mock clock and temp dir;
settings save/backfill tests; status endpoint test.

- AC-04: Given scheduled backups enabled in Settings → Storage, when the
  interval elapses, then a live backup is written atomically (temp file, sync,
  rename, dir sync, mode 0600) under `DATA_DIR/backups/` using the standard
  archive filename, without stopping the hub.
- AC-05: Given more archives than the configured retention count (validated
  1–30, default 7) in the backups directory, when a scheduled backup succeeds,
  then only the newest N with our filename pattern remain; other files are
  never deleted.
- AC-06: Given a scheduled run fails (including busy because a download or
  compaction snapshot is open), when it fails, then the failure and time are
  recorded for the status endpoint/UI, the next run is scheduled one interval
  later, and ordinary hub operation is unaffected.
- AC-07: Given settings saved with scheduling off, when the hub restarts, then
  no scheduled backups run and existing files are left alone; legacy settings
  without the new section load with scheduling disabled (no surprise writes).

### US-03 — Restore from file via staged-on-restart (priority P1)

Independent verification: upload/validate/stage handler tests; boot-path test
with a staged archive; Storage-settings browser flow with intercepted endpoints.

- AC-08: Given a chosen archive file, when the user asks to use it, then the hub
  validates it server-side (manifest-first, version 1, entry safety, size
  accounting — the spec-089 rules, without extracting) and returns /
  displays its manifest summary (created_at, app version, include_keys) before
  any staging; an invalid or key-bearing archive is rejected with a bounded
  error and nothing is staged.
- AC-09: Given a validated archive and explicit danger confirmation describing
  scope (databases + configs replaced on next restart; previous contents kept
  under `.restore-old-*`), when the user confirms, then the archive is staged
  atomically at `DATA_DIR/backups/staged-restore.tar.gz` and the UI states the
  restart requirement and how to discard it.
- AC-10: Given a staged restore, when the backend next starts, then before any
  database is opened the staged archive is applied through the existing
  spec-089 `Restore` path (validation, staging extraction, swap with rollback
  dirs); on success the staged file is removed and the hub starts normally on
  the restored data.
- AC-11: Given a staged restore that fails at boot *before any swap*, when
  startup continues, then existing data is untouched (Restore validates before
  touching anything and keeps rollback copies), the staged file is moved aside
  as `staged-restore.failed-<timestamp>.tar.gz` with a loud boot log, and the
  status endpoint/UI reports the failed staged restore. Given a failure *after
  a swap* whose rollback fully succeeds, the same quarantine-and-continue
  behaviour applies. Given a failure whose rollback itself fails (mixed old/new
  directories may exist), startup MUST NOT serve that mixed state: it exits
  with a loud boot log naming the rollback directories for manual repair;
  this is the deliberate exception to "never block startup" (see ADR-001).
- AC-12: Given a staged restore, when the user discards it in the UI, then the
  staged file is removed and a subsequent restart performs no restore.
- AC-13: Given the offline `-restore` CLI path, when it runs, then its behaviour
  is unchanged, and a CLI restore takes precedence over a staged file for that
  boot (the staged file remains for the next boot and the boot log says so).

## Requirements and success

- FR-01: Frontend backup service (`frontend/src/services/backup.service.ts`):
  download (blob via authenticated fetch, bounded errors), validate-upload,
  stage-upload, discard-staged, status; typed results, no JSON forcing on binary
  download/upload.
- FR-02: Backend `POST /api/system/backup/restore/validate` streams the upload
  to a temp file under a dedicated size cap (2 GiB), runs full archive
  validation, returns the manifest summary, deletes the temp file.
- FR-03: Backend `POST /api/system/backup/restore/stage` repeats validation and
  atomically stages the archive; `DELETE /api/system/backup/restore/staged`
  discards it. Both under the protected session middleware like compact/purge.
- FR-04: Boot path in `prepareRuntime` applies a staged restore before
  `store.Create`, through the shared roots helper used by the CLI; failure
  handling per AC-11.
- FR-05: `backup.ValidateArchive(path) (Manifest, bool, error)` exported (bool =
  key-bearing), sharing the spec-089 validation core with `Restore` (no
  duplicated entry rules).
- FR-06: `HubConfig.Backup` (`enabled`, `retentionCount`) with defaults
  (off, 7), validation (1–30), backfill for legacy records, clone support, and a
  save path (`SaveBackupConfig`) following the history-config pattern.
- FR-07: Backup scheduler component owned by the backup service/`internal/backup`
  with `utils.Clock`: 24 h interval from enable/start, single-flight with
  downloads (shared `Service`), last/next/error state, clean `Stop` on shutdown.
- FR-08: `GET /api/system/backup/status` returns schedule state (enabled,
  retention, last/next run, last error) and staged/failed restore presence —
  never paths or secrets.
- FR-09: Storage settings Backup card: download, schedule toggle + retention
  count + save, status line, restore file flow with validate → danger confirm →
  stage, staged banner with discard, restart guidance; busy/error/empty states.
- FR-10: OpenAPI (`docs/api/openapi.yaml`) and operations docs describe the new
  routes, the staged-restore lifecycle and the backups directory.
- NFR-01: Uploads stream to disk (no whole-archive memory buffering server-side);
  validation reads the tar stream once; oversize uploads abort with bounded 413.
- NFR-02: Scheduled writes never overwrite an existing archive path and are
  0600; pruning touches only our filename pattern and regular files.
- NFR-03: No new unauthenticated surface (NH-03): all routes sit behind the
  existing protected middleware; auth strength is unchanged from spec 089/075
  (full-access session, no roles — SEC-03 was dropped by the maintainer).
- SC-01: Full flow: stage a backup taken from hub A, restart hub B (temp dirs),
  hub B serves hub A's data; discard path leaves data unchanged.
- SC-02: Backend + frontend suites, lint/build and desktop browser specs for
  Storage settings pass.

## Entities and external interfaces

- **Archive:** unchanged spec-089 v1 format/manifest. `include_keys:true`
  archives are rejected for staging (AC-08) — keys stay an offline-CLI concern.
- **HTTP (all protected, session or service token):**
  `GET /api/system/backup` (existing, 200/409/503);
  `GET /api/system/backup/status`;
  `POST /api/system/backup/restore/validate` (raw `application/gzip` body →
  manifest summary or bounded error);
  `POST /api/system/backup/restore/stage` (same → staged summary);
  `DELETE /api/system/backup/restore/staged`;
  `POST /api/system/backup/config {enabled, retentionCount}`.
  Upload routes bypass the global 1 MiB `LimitRequestBody` by registration
  outside that wrapper, with their own `MaxBytesReader` cap.
- **Settings:** `hub.backup` in the settings store (sibling of `hub.history`),
  persisted by the existing settings repo; scheduler reads via a provider func.
- **Filesystem:** `DATA_DIR/backups/` — scheduled archives
  (`nodeherder-backup-*.tar.gz`), `staged-restore.tar.gz`,
  `staged-restore.failed-*.tar.gz`. Compose already mounts `DATA_DIR`, so no new
  mount is introduced (this resolves the explorer's destination warning: backup
  sources enumerate DB files explicitly, so scheduled archives are never
  recursively included).
- **Compatibility:** additive routes/config (MINOR). Older binaries ignore
  `hub.backup` and the backups directory. ADR-001 adopts staged-on-boot and
  supersedes the "no browser restore" stance of spec 089's ADR-001.

## Questions and assumptions

- Q1 — Restore mechanism. Resolution (maintainer-chosen 2026-12-09): staged
  archive applied at the next start before DBs open; no live swap, no restart
  endpoint. The operator restarts the backend (Compose/systemd) themselves.
  Rollback-failure exception: a restore that cannot roll back a partial swap
  is fatal at boot rather than serving mixed data (NH-06 integrity over
  availability; AC-11); agents must not treat this as approval of an
  unauthorised violation — it is recorded in ADR-001 for maintainer review.
- Q2 — "Daily" semantics. Resolution: fixed 24 h interval from enable/start
  (integrations-scheduler precedent), labelled honestly in the UI as
  "every 24 hours". A wall-clock daily time (hub timezone/DST) is a follow-up
  if users ask; the interval model avoids inventing a daily-at scheduler.
- Q3 — Download transport. Resolution: authenticated fetch → blob (keeps
  409/503 inline errors, matches logs-download precedent). Whole-archive browser
  memory is a known limitation; streaming-to-disk via anchor navigation loses
  error UX and is rejected for now.
- Q4 — Upload format. Resolution: raw gzip body (no multipart anywhere in the
  codebase today); the file input carries bytes directly. Size cap 2 GiB
  (restore's 32 GiB extraction ceiling stays the integrity bound; the cap is a
  transport bound recorded here).
- Q5 — Admin gating. Resolution: none beyond existing full-access auth (SEC-03
  roles dropped, spec 075). The danger confirmation + validation + rollback dirs
  are the NH-06 controls, consistent with purge/compact precedents.
- Q6 — Scheduled dir inside `DATA_DIR`. Resolution: accepted (see Entities).
  Restore's swap moves unlisted top-level entries (including `backups/`) into
  the `.restore-old-*` rollback tree, so pre-restore scheduled archives remain
  recoverable there rather than beside new ones; post-restore scheduled backups
  start a fresh `backups/` directory. Documented in operations.md.
