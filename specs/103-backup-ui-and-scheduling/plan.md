# Plan: Backup UI, scheduling and staged restore

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-09
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Observed facts (2026-12-09 code read):

- Live backup exists: `GET /api/system/backup` (`internal/api/system_backup.go`,
  single-flight `backup.Service.Prepare` → 409 busy / 503 prepare-fail, streams
  gzip tar v1 manifest-first, `internal/backup/archive.go`). No restore/upload
  route; `Restore` (`restore.go`) demands stopped DBs (`verifyStopped`) and
  validates manifest-first/version/entry-safety/size before extracting to
  staging and swapping with `.restore-old-*` rollback dirs. CLI twin in
  `maintenance.go` (roots via `configRoot()`/data dir/key dirs) is the boot-path
  precedent; `main.go` runs maintenance before `hub.Register`.
- Every route sits under `LimitRequestBody` (1 MiB, `internal/api/middleware.go`,
  applied in `routes.go`) — upload routes need registration outside it plus their
  own streaming cap. No multipart/FormData exists anywhere yet.
- Settings: `HubConfig` pointer sections (`HistoryConfig` pattern,
  `models/settings/config.go`, clone in `cache.go`, backfill normalisation,
  `SaveHistoryConfig` analogue). Schedulers: `settings.Task` interface,
  `MetricsCleanupTask` (`store/tasks.go`, `clock.AfterFunc`), integrations
  runtime scheduler (richest state pattern), `utils.Clock` for tests. Backup
  service is assembled late in `hub.Register` (`hub.go:355-368` from
  `store.BackupSources()`), so the scheduler is constructed there, not in
  `store.Create`.
- Frontend Storage settings (`StorageSettings.vue`) uses REST `get/post` inline
  for usage/purge/compact and the custom `useConfirm` danger dialog; WS saves
  for retention fields. Download precedent: blob + object-URL in
  `services/logs.ts`. Upload precedent: hidden file input + size guard +
  confirm in Home layout import (`services/home/export.ts`,
  `useHomeLayoutFiles.ts`). E2E: `StorageSettings.spec.ts` intercepts via
  `page.route`; compact has no mock stub — backup e2e follows the same pattern.

Design (ADR-001 for staged restore):

1. **Validation core:** extract the entry/manifest validation from
   `restore.go` into `ValidateArchive(path) (Manifest, error)` streaming the tar
   once (no extraction), reused by `Restore` and the validate endpoint.
   `include_keys` manifests validate fine for CLI restore but are rejected by
   the HTTP staging layer.
2. **Upload handlers** (`internal/api/system_backup.go` siblings): stream body
   via `MaxBytesReader` (2 GiB) to a 0600 temp file in the backups dir, validate,
   then either delete (validate) or fsync + atomic rename to
   `staged-restore.tar.gz` (stage). Errors bounded: 413 oversize, 400 invalid
   archive (fixed message, no internal detail), 409 keys-bearing. Routes
   registered outside the 1 MiB wrapper; still behind protected middleware.
3. **Boot application:** shared `maintenanceRoots()` helper (data root, configs
   root, key dirs — extracted from `maintenance.go`). In `prepareRuntime`
   (before `store.Create`, after CLI-flag handling so `-restore` wins per AC-13):
   if `staged-restore.tar.gz` exists, log + `backup.Restore`; success → delete
   staged file; failure → rename to `staged-restore.failed-< UTC ts >.tar.gz`,
   log error, continue. Never fail startup for a staged restore.
4. **Config:** `BackupConfig{Enabled, RetentionCount}` under `HubConfig.Backup`
   with `DefaultBackupConfig()` (false/7), clone + backfill, validation 1–30
   (`SaveBackupConfig` in settings cache, mirroring `SaveHistoryConfig`).
   `POST /api/system/backup/config` validates and persists; scheduler notified.
5. **Scheduler** (`internal/backup/scheduler.go`): owns `Clock`, provider funcs
   for config + archive writer (shared live `Service`), backups dir, interval
   24 h. `Start(ctx)` schedules `AfterFunc(interval)`; on fire: `Prepare` →
   stream to temp in backups dir → sync → rename (refusing overwrite) → prune to
   retention (our pattern, regular files, newest by name/modtime) → record
   state; busy/failure records error + reschedules one interval out. `Stop`
   cancels timer, bounded by ctx. State guarded by mutex, exposed read-only.
6. **Status:** `GET /api/system/backup/status` merges scheduler state (when
   wiring present) with staged/failed file presence (stat only): no paths.
7. **Wiring** (`hub.Register`): build scheduler from the same `backup.Service`
   and settings cache after `WithBackup`; start with the hub ctx alongside
   `systemhealth.Monitor`; stop on shutdown. Config changes re-arm the timer
   (disable cancels; enable schedules from now).
8. **Frontend:** `services/backup.service.ts` (download blob with error parsing,
   validate/stage uploaders streaming `File` as body, discard, status, config
   save) + companion Jest tests mocking fetch; Backup card in
   `StorageSettings.vue` (download busy/error, schedule toggle + retention
   number, status line incl. last error/epoch formatting via hub-timezone
   helpers, file input → validate → `useConfirm` danger with manifest details →
   stage → staged banner + discard). Contracts types live in the service module.
9. **E2E:** extend `StorageSettings.spec.ts` with `page.route` intercepts for
   status/config/validate/stage + download event assertion; cases: download
   success filename, 409 inline error, schedule save payload, validate→confirm
   →staged banner, discard.

Rejected: multipart upload (new transport convention for one route);
anchor-navigation download (loses 409/503 UX, Q3); wall-clock daily scheduler
(Q2); staging via settings DB (a file the boot path can consume before any DB
opens is the point); auto-restart (no restart mechanism exists; out of scope).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md AC-01…13, Q1–Q6 resolved (Q1 maintainer-chosen) | PASS (design) | pending |
| NH-02 | No device semantics involved; restore replaces stored state wholesale with rollback, never commands devices | PASS (design) | pending |
| NH-03 | All routes behind existing protected middleware; uploads validated before staging; no secrets in status/errors; keys-bearing archives rejected | PASS (design) | pending |
| NH-04 | Reuses backup/settings/scheduler boundaries; staged-boot decision in ADR-001; archive format unchanged | PASS (design) | pending |
| NH-05 | Handler, scheduler (mock clock), boot-path and browser tests planned; synthetic archives only | PASS (design) | pending |
| NH-06 | Validate-before-stage, atomic publish (0600, sync, rename), rollback dirs, failed-stage quarantine, retention deletes only owned pattern | PASS (design) | pending |
| BE-01 | Handlers delegate to backup service/settings cache; scheduler in backup pkg | PASS (design) | pending |
| BE-02 | N/A — no device-lifetime change (restore swaps stores at boot before services start) | PASS (design) | pending |
| BE-03 | Scheduler goroutine/timer owned with Stop(ctx); clock-injected tests; race run | PASS (design) | pending |
| BE-04 | `hub.backup` backfill default-disabled; archive v1 unchanged; upload cap documented | PASS (design) | pending |
| BE-05 | New routes documented in OpenAPI + operations.md with auth/errors (FR-10) | PASS (design) | pending |
| FE-01 | Card inside existing settings section; transport in new service module, not component | PASS (design) | pending |
| FE-02 | Manifest/status types in service contracts; mock intercepts mirror payloads | PASS (design) | pending |
| FE-03 | Busy/error/offline states inline; staged ≠ restored wording ("applies on restart") | PASS (design) | pending |
| FE-04 | Danger confirm via shared dialog; labelled inputs/buttons; status not colour-alone | PASS (design) | pending |
| FE-05 | No browser persistence of archive/status beyond the flow; file stays on hub | PASS (design) | pending |

## Contracts, data, rollout

- HTTP additions listed in spec Entities; download unchanged. Upload cap 2 GiB
  is a new transport bound (documented in OpenAPI).
- Persistence: `hub.backup` section (backfilled off/7); `DATA_DIR/backups/`
  directory created on first scheduled run/stage under the existing data mount.
- Compatibility: stock spec-089 archives from any version round-trip; older
  binaries ignore new config/dir. Rollback: revert binary; staged file is inert
  to older builds (boot path absent) — operators should discard or CLI-restore.
- Ship together with spec 102 as MINOR 3.3.0.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-08/13, FR-02/03/05 | `internal/backup/restore.go`, `archive.go` tests | ValidateArchive table (valid, traversal, version, keys-manifest accepted by core) + handler tests (413/400/409-keys) | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-10/11, SC-01 | `maintenance.go`/boot, `main` wiring test or backup integration test | Stage archive from fixture A → boot on B temp roots → data served; corrupt staged → quarantined, boot proceeds | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-04…07, FR-06/07 | `internal/backup/scheduler.go`, `system_backup_test.go`, `cache_test.go` | Mock-clock runs: publish+prune pattern-only, busy records error, disabled = no writes, backfill defaults | PASS (local checks 2026-12-09; evidence in Completion) |
| AC-01…03/09/12, FR-01/09 | `services/backup.service.ts` + Jest; `StorageSettings.spec.ts` | Service tests (blob/error mapping); browser: download event, 409 inline, validate→confirm→banner, discard | PASS (local checks 2026-12-09; evidence in Completion) |
| FR-08/10, NFR-03 | `system_backup.go`, `docs/api/openapi.yaml`, `docs/operations.md` | Status payload has no paths; docs match handlers | PASS (local checks 2026-12-09; evidence in Completion) |
| SC-02 | backend/ + frontend/ | `go test ./...` (+race backup/settings), build/vet; npm test/lint/build/type-check:e2e; desktop+mobile StorageSettings specs | PASS (local checks 2026-12-09; evidence in Completion) |

## Debt, risks, exceptions

- Browser blob download buffers the archive in memory (Q3) — large hubs may
  strain low-memory tablets; follow-up could stream via anchor after a
  preflight endpoint.
- Staged restore applies only when an operator restarts the backend; the UI
  must say so plainly (AC-09). Compose `restart` policies make this one command.
- Scheduled archives accumulate in `DATA_DIR/backups` on the data mount —
  disk-full is the operator's existing low-disk signal (health page); pruning
  bounds count, not bytes.
- No exceptions requested.

## Completion

Implemented 2026-12-09 (local checks; maintainer review pending). Evidence:
same backend/frontend suites as spec 102 plan; new coverage in
`backup` (ValidateArchive + scheduler), `api` (upload/config/status handlers),
root `maintenance_test.go` (boot apply/quarantine), Jest backup-service tests,
and desktop `StorageSettings` browser flows (download, busy, schedule save,
validate→confirm→stage→discard) plus mobile `@responsive` subset. Docs
updated: OpenAPI backup routes + `BackupManifestSummary` schema,
`docs/operations.md` staged-restore lifecycle, spec 089 pointer note, plan 09
FEAT-05 status, `specs/README.md` 103 row, `TODO.md` FEAT-05 line removed.
Version bump: MINOR 3.3.0 in `frontend/package.json` (shared with spec 102).
