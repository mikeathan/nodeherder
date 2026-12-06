# ADR 001: Backup archive format and restore boundary

Status: Proposed | Spec: [spec.md](spec.md) | Date: 2026-12-06

## Context

The hub persists household state across seven bbolt databases, JSON configuration files
and two managed keyring volumes. A backup must be consistent, restorable by a non-expert
operator, and usable both from an authenticated HTTP session and from a host without a
session token. Restore is destructive and must be safe when the archive is wrong.

## Decision

1. Archive is a gzip-compressed tar, versioned by `manifest.json`
   (`archive_version: 1`). Entries are rooted at `data/`, `configs/` and optional `keys/`.
2. The live endpoint streams one bbolt read transaction per database, sized from
   `Tx.Size()` so no temporary files or in-memory buffering are needed. Snapshots are
   opened before the first byte, so a pre-stream failure can still return 503.
3. The manager path runs the same archive writer through `nodeherder -backup` while the
   backend is stopped. The endpoint remains the stop-free path; the CLI does not store or
   request a session token.
4. Restore is offline. It validates every entry, version and manifest before swapping
   contents, keeps the previous contents in a timestamped rollback directory, and restores
   owner/mode expected by the non-root container. Managed keyrings are restored only from
   an archive that contains them; external key files are never written.
5. Backups are per-database consistent, not globally atomic. Last-known device state is
   memory-only and is rebuilt from MQTT, so it is not an archive source.

## Alternatives considered

- **Single-file tar copy while running:** rejected; bbolt copy-on-write pages change during
  a plain file copy, producing an inconsistent database.
- **Global quiesce for a transactionally consistent archive:** rejected; it couples every
  repository to a backup lock and adds user-visible stalls for a benefit that configuration
  and append-only history do not require.
- **Zip with streaming data descriptors:** viable, but tar matches operator expectations
  (`tar -tzf`) and `Tx.Size` removes the size problem.
- **Browser-only restore:** rejected; replacing mounted directories from a browser needs a
  privileged restart path and increases the destructive surface.
- **Include keyrings by default:** rejected under NH-03; the encrypted databases are not
  useful without keys, so the trade-off is documented and key inclusion is explicit.

## Consequences

- Operators must keep the matching keyring when excluding keys; without it, integration and
  provider rows restore but cannot decrypt (the binary reports that state).
- A backup can be large for long metrics retention; it streams rather than buffers, but the
  HTTP client and disk need room for the archive.
- Restore downtime equals the archive extraction and verification time.
- The rollback directory consumes disk until removed; docs explain when it is safe to
  delete.
