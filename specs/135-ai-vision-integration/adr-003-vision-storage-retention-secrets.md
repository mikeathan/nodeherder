# ADR-003: Vision storage, media retention, and secret custody

Status: Proposed | Date: 2026-12-20
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: agent draft for maintainer review | Rules: NH-03, NH-04, NH-06, BE-04

## Context and options

Existing data uses bbolt databases and JSON configuration/recipes, with
snapshot backups, pruning, online compaction, low-disk reporting, and encrypted
AES-GCM records for integration/device-provider secrets. Metrics/spatial/
observation stores are separate bbolt files with bounded retention. Vision
events are more relational/high-volume than device metrics, media is large and
privacy-sensitive, and camera/provider credentials must never enter ordinary
settings/UI/logs.

Options:

1. Reuse `metrics.db`/settings JSON for events and secrets.
2. Add a relational database/server (SQLite/PostgreSQL) immediately.
3. Use a dedicated `vision.db` bbolt store for events/sessions/indexes, a
   separate quota/TTL-controlled media directory, and encrypted credential
   custody reusing/extracting the existing keyring/AES-GCM pattern.
4. Store all video continuously in default backups.

## Decision

Adopt **option 3**.

- **Structured data:** new `DATA_DIR/vision.db` with buckets for events,
  indexes (time/camera/session/etc.), exercise sessions/sets/reps, AI
  interpretations, retention indexes, and metadata as needed. Transactional
  writes update event+indexes together; prune in bounded batches; register with
  existing compaction/health/storage-usage/backup patterns.
- **Media:** `DATA_DIR/vision-media/` with content-addressed or bounded files,
  explicit TTL/quota, low-disk refusal/degradation, 0600/0700 permissions, and
  no inline images in DB rows/WS frames. Default: event snapshots/short clips
  only, no continuous recording; media excluded from default archives (optional
  explicit backup policy documented later).
- **Secrets:** camera credentials, provider API keys, and any future biometric
  embeddings use an encrypted store/keyring pattern (existing `repository`
  AES-GCM approach, extracted/reused where appropriate), separate from
  `settings.db`. API responses/WS/logs/backups exclude plaintext secrets;
  keyring custody/rotation/restore semantics documented and tested.
- **Event semantics:** canonical versioned envelope, UTC occurred/ingested
  timestamps, idempotency/dedupe keys, confidence/source/model/version, bounded
  payload, media references. No dense per-frame landmarks stored by default;
  only per-rep/set/session summaries/selected measurements.
- **Compatibility:** additive DB/settings/files; vision disabled by default;
  old binaries ignore/do not require new data; rollback leaves existing
  device/automation/data behavior intact. Deletion/purge scope and honest
  secure-erasure limits documented.
- **Defer SQLite:** only revisit if timeline/reporting joins demonstrably
  exceed bbolt's indexed-range capabilities; requires a separate ADR and
  backup/compaction/migration evidence.

## Consequences

- Requires new storage repository, indexes, retention/purge, backup include/
  exclude decisions, compaction registration, storage-usage/health updates, and
  tests (corruption, partial writes, restart, restore, low disk).
- bbolt remains single-writer per DB; keep vision writes batched and isolated
  from device/metrics DBs. Cross-DB atomicity is not assumed.
- Encrypted secrets cannot be recovered without original keyring; documentation
  and degraded startup messaging must fail closed.
- Media storage growth/backup semantics are explicit choices rather than
  accidental additions to existing archives.
