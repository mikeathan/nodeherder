# Plan: Consistent backup and restore

Spec: [spec.md](spec.md) | ADR: [adr-001](adr-001-archive-and-restore.md) | Status: Implemented | Updated: 2026-12-06
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

Seven bbolt databases and two managed keyring volumes carry state that cannot be rebuilt.
The archive must be internally consistent without stopping the hub, while the host manager
cannot hold a session token. One archive writer therefore serves both paths: the HTTP
endpoint streams live snapshots; the manager stops the backend and runs an offline
one-shot with the same layout.

Design:

1. `utils/storage`: add a `Snapshot` value (`Size`, `WriteTo`, `Close`) and a
   `Snapshotter` interface to `KeyValueDatabase`. `BoltKeyValueDatabase.Snapshot` opens a
   read transaction, captures `tx.Size()`, streams `tx.WriteTo`, and rolls back in `Close`;
   double-close is safe. GoDoc warns that the transaction is held until Close.
2. Repositories expose `Snapshot() (storage.Snapshot, error)` by delegation:
   `domain.Repository` (metrics), `settings.Repository`, `assistant.Repository`,
   `spatialhistory.Store`, `summaries.Store`, `repository.IntegrationRepository` (raw
   bbolt), and `deviceproviders.EnrollmentRepository`.
3. `internal/backup`: one `Service` with named sources, config root and app version.
   `Prepare()` opens every source and lists config/revoked-session files, returning an
   `Archive`; nothing is written until it succeeds. `Archive.WriteTo` writes manifest,
   database entries (`data/…`), config files (`configs/…`) and `data/revoked-sessions.json`
   then closes snapshots. A `sync.Mutex`/`TryLock` single-flights backups.
   `backup.FileSource` provides offline file entries (regular files only, symlinks
   refused). Shared helper writes a tar header from an existing size; gzip uses
   `BestSpeed` to bound Pi CPU.
4. `internal/api/system_backup.go`: `GET /api/system/backup` returns 409 while busy, 503
   when `Prepare` fails, otherwise headers plus `Archive.WriteTo`. It logs post-stream
   failures because the status is already sent.
5. Hub wiring: `store.Create` builds sources for settings/assistant/metrics and exposes
   them through `AppStore.BackupSources()`. `hub.Register` adds spatial, summaries,
   integrations (`Service.Snapshot`) and providers (`Manager.Snapshot`), then injects the
   service through a `WithBackup` option into the router. The config root is `./configs`
   (or `INTEGRATIONS_CONFIG_DIR` parent? keep `configs` and document).
6. One-shots: `-backup <path>` walks `DATA_DIR` and `CONFIGS` and writes the same archive;
   `-restore <path>` validates and extracts to staging directories inside the mounts,
   swaps top-level entries, records `.restore-old-<timestamp>`, and chowns to the target
   root owner. Both refuse to run while another process holds a database lock and print
   the path/error.
7. Manager: `backup` resolves the version, stops backend, runs the one-shot with the
   read-only project mount and a writable `--to` mount, chowns the archive to the invoking
   UID, then starts backend. `restore` validates the archive on the host (tar listing,
   manifest), stops backend, runs `-restore`, starts backend. `--include-keys` mounts the
   managed volumes read-only for backup and lets restore write only those mounts. External
   keyring env values disable key restore with a warning.
8. Tests: storage snapshot size/content; backup package manifest/entries, busy and
   pre-stream failure; handler auth/409/503; restore validation, traversal rejection,
   swap rollback, key exclusion; manager ordering, ownership, dry-run and missing archive.
9. CI: extend the real-stack smoke job with backup → remove data → restore → probe.
10. Docs: setup backup/restore/keys/rollback, history archive scope and recovery notes.
11. Version: MINOR bump (new capability), recorded in the PR.

Alternatives: see ADR-001. The rejected global-quiesce and browser-restore options are
recorded there.

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks/ADR; behavior and recovery specified | PASS (artifacts) | PASS (local) |
| NH-02 | No device state is persisted; restore does not actuate devices | PASS (design) | PASS (local) |
| NH-03 | Session auth, keyrings excluded by default, no secrets in manifest/logs | PASS (design) | PASS (local) |
| NH-04 | Archive/API/CLI contracts and producers/consumers listed; ADR | PASS (artifacts) | PASS (local) |
| NH-05 | Package, handler, restore and manager tests; CI drill | PASS (plan) | PASS (local) |
| NH-06 | Per-DB consistency stated, pre-stream validation, rollback dir, key caveat | PASS (design) | PASS (local) |
| BE-01 | Snapshot capability in storage; sources injected from owners | PASS (design) | PASS (local) |
| BE-03 | Read transactions closed per entry; single-flight; no goroutines | PASS (design) | PASS (local) |
| BE-04 | No query/schema change; restore compatibility validated by version | PASS (design) | PASS (local) |
| BE-05 | Route documents auth, 409/503, payload and success | PASS (design) | PASS (local) |

## Contracts, data, rollout

- New `GET /api/system/backup` and `-backup`/`-restore` modes; archive v1.
- Restore refuses newer archive versions. Older binaries can read restored bbolt files
  because no storage format changes.
- Keys: excluded by default; `--include-keys` covers only the two managed volumes.
- Rollback: retain `.restore-old-<timestamp>`; restore it manually if the new data fails.

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| AC-01…AC-06 | `internal/api/system_backup.go`, `internal/backup`, routes, handler tests | 401, 200 tar/manifest, 409, 503, stream failure | PASS (local): backup package and handler tests; route auth is exercised by existing router middleware tests, not a new 401 case |
| AC-07/08/11 | `scripts/manage-stack.sh`, tests | stop/run/start order, archive chown, dry-run, missing Docker | PASS (local): manager suite (77 tests) |
| AC-09/10 | `internal/backup/restore.go`, tests | traversal, version, rollback dir, keys, external key warnings | PASS (local): restore tests; external-key warning is main-only and not unit-tested |
| AC-12 | `.github/workflows/ci.yml` smoke job | real backup/wipe/restore/probe | UNRUN: workflow step added; needs the next CI run |
| AC-13/14 | `docs/setup.md`, `docs/history.md` | docs review | PASS (local): `docs/setup.md`, `docs/history.md`, `docs/ci.md` |

Commands: `go test ./...`, `go test -race ./internal/backup/... ./utils/storage/...`,
`go build ./...`, `node --test scripts/manage-stack.test.cjs`,
`npm test -- --runInBand`, `npm run lint`, `npm run build`, and the full desktop browser
suite if any frontend file changes.

## Debt, risks, exceptions

- Backups are not globally atomic; documented.
- A slow HTTP client holds one read transaction per database until the stream ends, so
  bbolt cannot reuse those pages during the download. The database may grow temporarily;
  the process does not buffer the archive.
- Backup excludes external keyring files; an operator who uses them must back them up.
- A very large metrics archive can exceed a browser download limit; the CLI path is the
  documented fallback.
- Windows hosts are not supported by the manager (existing constraint).
- No scheduled backups; operator-triggered only.
- Stream-failure behaviour (mid-download abort) is reviewed; handler tests cover the
  pre-stream 401/409/503 paths, not a truncated response.
- External-key warnings are emitted by the one-shot and manager path; they are not
  unit-tested because they depend on container environment variables.
- No exceptions; constitutions are proposals.

## Completion

Implemented on the same branch. Local checks: `go build ./...`, `go vet ./...`,
`go test ./...`, `go test -race ./internal/backup/... ./utils/storage/...`,
`node --test scripts/manage-stack.test.cjs` (77 tests), `npm test -- --runInBand`,
`npm run lint` and `npm run build`. A local one-shot smoke started the binary against
empty temp directories, wrote an offline archive, wiped `data/`/`configs/`, restored it
and compared `settings.db` byte-for-byte. The CI workflow now runs backup → wipe →
restore → health/auth in the real-stack smoke job. A review pass added manifest-first
validation before any staging directory, file-handle cleanup on archive-walk errors,
per-file sync before the swap, and directory syncs after it. Unrun: that workflow, and an operator restore
drill against a deployed household archive.
