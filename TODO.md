# NodeHerder backlog

The actionable backlog lives in [GitHub Issues](https://github.com/mikeathan/nodeherder/issues).
This file is a pointer, not a second task list: an item should have one owner, one status and one
discussion thread.

Do not put credentials, tokens, LAN addresses, device dumps or household identifiers here or in an
issue. Security reports follow [SECURITY.md](SECURITY.md).

## Where to look

| Need | Start here |
| --- | --- |
| Open bugs and accepted work | [GitHub Issues](https://github.com/mikeathan/nodeherder/issues) |
| Programme-level remaining work | [Improvement plans](docs/improvement-plans/README.md) |
| Spec status and history | [Spec index](specs/README.md) |
| Release notes | [GitHub Releases](https://github.com/mikeathan/nodeherder/releases) |
| Security reports | [SECURITY.md](SECURITY.md) |

## Triage notes

The previous list mixed completed work, stale deployment notes and personal test commands. Items
that are still valid should be opened as issues and linked to the owning plan/spec:

- TLS/HTTPS out of the box — FEAT-09 (security headers exist; a TLS profile is not implemented).
- Persisted last-known device state — FEAT-04.
- Backup/restore from the UI and scheduled backups — FEAT-05.
- Sun-based automation triggers — FEAT-06.
- Outbound notifications — FEAT-07.
- Prometheus `/metrics` — FEAT-10.
- Panel kiosk/wake lock — FEAT-11/FEUI-06.
- HTTP polling devices and non-bridge registration — investigate before opening; the old note is
  unverified against the current controller/provider paths.
- Any remaining frontend/UI work — [plan 04](docs/improvement-plans/04-frontend-ui.md).

Completed items belong in git history and the [spec index](specs/README.md), not in this file.
