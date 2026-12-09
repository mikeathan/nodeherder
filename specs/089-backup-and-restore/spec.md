# Spec: Consistent backup and restore

ID: 089 | Status: Implemented | Owner: engineering | Updated: 2026-12-06
Constitution: 1.0.0 (proposed) | Components: backend, deployment tooling, CI

## Problem, scope, exclusions

`backend/data` and `backend/configs` hold settings, assistant conversations, metrics,
spatial history, observation summaries, encrypted integration/provider state and automation
files, but the repository ships no backup or restore path. A host failure, a bad upgrade or
a mistaken purge can lose household history and configuration that cannot be regenerated.
Copying a running bbolt file is not a consistent snapshot, and copying encrypted databases
without their keyring produces an archive that cannot be decrypted.

Current evidence (read 2026-12-06):

- `DATA_DIR` contains `settings.db`, `assistant.db`, `metrics.db`, `spatial.db`,
  `observation-summaries.db`, `integrations.db`, `device-providers/integrations.db` and
  `revoked-sessions.json`; `CONFIGS` holds automations and integration configuration
  (`store/initialiser.go`, `internal/observations/summaries/store.go`,
  `internal/spatialhistory/store.go`, `repository/integrations.go`,
  `internal/automations/engine.go`).
- `KeyValueDatabase` has no snapshot method; only `Close`, reads, writes and prune.
- The integrations and device-provider databases are AES-GCM encrypted and require the
  managed keyring (`repository/integrations.go`, `internal/deviceproviders/enrollment_bootstrap.go`).
- `scripts/manage-stack.sh` has no backup, restore or archive handling.

In scope: a stop-free authenticated HTTP archive, an offline one-shot used by the manager,
manager `backup`/`restore`, archive validation, managed keyring opt-in, a CI restore drill,
tests and docs. Out of scope: cloud/object storage, scheduled backups, point-in-time or
cross-database transactional consistency, a browser restore action, external keyring files
(operator-owned), and backups of logs.

## Scenarios and acceptance

### US-01 — Download a consistent archive without stopping the hub (P1)

Independent verification: handler and backup-package tests.

- AC-01: `GET /api/system/backup` is protected by the existing session middleware; an
  unauthenticated request receives the normal auth failure and no archive bytes.
- AC-02: An authenticated request receives a gzip-compressed tar with `manifest.json`
  first, then the seven database snapshots and `configs/` entries. Each database entry is
  produced from one bbolt read transaction, so it is internally consistent.
- AC-03: The manifest records `archive_version`, application version and RFC3339 creation
  time; it contains no keys, paths outside the hub, device payloads or secrets.
- AC-04: A second concurrent backup receives `409 Conflict` with a retry message; the
  first continues unaffected.
- AC-05: If any snapshot or config read fails before streaming begins, the response is a
  classified `503` and no partial archive is presented as a successful download.
- AC-06: A failure after streaming begins aborts the response; the handler logs the
  failure. A truncated archive never contains a success manifest for missing sources
  because sources are opened before the first byte is written.

### US-02 — Back up and restore an offline deployment (P1)

Independent verification: manager tests, backend restore tests and the CI smoke drill.

- AC-07: `manage-stack.sh backup --to DIR` stops the backend, writes
  `DIR/nodeherder-<version>-<UTC timestamp>.tar.gz` with the same layout and manifest,
  restarts the backend if it was running, and leaves the archive readable by the invoking
  user.
- AC-08: `manage-stack.sh restore --from ARCHIVE` stops the backend, validates the archive
  and manifest, replaces `data/` and `configs/` contents, restores managed keyrings only
  when the archive contains them, restarts the backend, and leaves the previous contents
  in a timestamped rollback directory.
- AC-09: Restore rejects absolute paths, `..` entries, unsupported archive versions and
  malformed manifest before mutating hub data. A rejected archive leaves the current data
  and configuration untouched.
- AC-10: Backups exclude managed keyring volumes by default. `--include-keys` includes
  them and records that in the manifest; restore restores them only when present. External
  `INTEGRATION_KEYRING_FILE`/`DEVICE_PROVIDER_KEYRING_FILE` paths are never written.
- AC-11: `--dry-run` prints the stop, archive and restart commands without Docker or
  filesystem mutation. Missing Docker fails before any mutation.
- AC-12: The CI real-stack smoke job performs backup → delete data → restore → health and
  auth-mode probes, proving the archive is usable rather than merely well-formed.

### US-03 — Operators understand scope and recovery (P2)

- AC-13: Docs state that last-known device/bridge state is memory-only and is rebuilt from
  MQTT after restore, that snapshots are per-database rather than cross-database atomic,
  that archives contain household data, and that external keyring files are not included.
- AC-14: Docs give the restore drill, rollback directory and archive permissions.

## Requirements and success

- FR-01: Add a storage snapshot capability (`Size` plus streaming `WriteTo` plus `Close`)
  implemented by bbolt read transactions, and expose it from metrics, settings, assistant,
  spatial, summaries, integrations and device-provider repositories.
- FR-02: Build the archive from named sources in a single writer shared by the live
  endpoint and the offline command.
- FR-03: Add `GET /api/system/backup` with session auth and single-flight protection.
- FR-04: Add `nodeherder -backup <file>` and `nodeherder -restore <file>` one-shots.
- FR-05: Add manager `backup`/`restore` with stop/start ordering, ownership repair,
  keyring opt-in, validation and rollback directories.
- FR-06: Extend the CI smoke job with a restore drill.
- NFR-01: A backup must not buffer database contents in memory or write temp snapshots;
  bbolt `Tx.Size` lets the tar header precede the streamed database.
- NFR-02: Concurrent snapshots are limited to one archive; each open read transaction is
  closed after its entry is written.
- NFR-03: Restore is destructive only after full validation; the rollback directory is
  retained until the operator removes it.
- SC-01: In CI, the smoke stack backs up, removes `backend/data`, restores, and passes
  `/healthz`, `/readyz` and the auth-mode probe with the same database contents.

## Entities and external interfaces

Archive layout (v1):

```
manifest.json
data/settings.db
data/assistant.db
data/metrics.db
data/spatial.db
data/observation-summaries.db
data/integrations.db
data/device-providers/integrations.db
data/revoked-sessions.json        (when present)
configs/**                        (automations and integration files)
keys/integration/**               (only with --include-keys)
keys/device-provider/**           (only with --include-keys)
```

`manifest.json` fields: `archive_version` (integer 1), `app_version`, `created_at`,
`include_keys` (boolean), `sources` (names).

- HTTP: `GET /api/system/backup`, session-authenticated, `Content-Type:
  application/gzip`, attachment filename. 409 for a concurrent request, 503 for a
  pre-stream failure.
- CLI: `-backup <path>`, `-restore <path>`, both offline and requiring the server stopped.
- Manager: `backup [backend|all] --to DIR [--include-keys] [--dry-run]`,
  `restore [backend|all] --from FILE [--dry-run]`.
- Compatibility: additive endpoint and commands; no database format change. Restore of a
  newer `archive_version` is refused rather than guessed.

## Questions and assumptions

- Q1 — Cross-database consistency. Decision: backups are per-database consistent, not a
  household-wide transaction. Writes between snapshots can produce a config/readings skew;
  docs state this and restore remains usable. A global quiesce is out of scope.
- Q2 — Keyring security. Decision: excluded by default (NH-03); `--include-keys` is an
  explicit operator choice for the managed Docker volumes. External key files remain the
  operator's responsibility.
- Q3 — Device state. Decision: none is persisted today (`BEC-11`), so restore relies on
  MQTT/Zigbee2MQTT to repopulate last-known state. This is stated, not silently implied.
  *Superseded in part by spec 102 (FEAT-04): device snapshots now persist in
  `devices.db`, are included in archives, and restore as `unknown` last-known state.
  Browser restore now exists via spec 103 staged-on-restart; see its ADR-001.*
- Q4 — Why an offline manager path as well as the endpoint. Decision: the manager has no
  session credential and must not store one; stopping the backend for its backup is
  consistent and keeps the CLI usable. The endpoint is the stop-free path for UI/API
  clients.
