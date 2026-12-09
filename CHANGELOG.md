# Changelog

NodeHerder uses **[GitHub Releases](https://github.com/mikeathan/nodeherder/releases)** as
the authoritative changelog. Each `vX.Y.Z` tag is created after the verification jobs pass
on `main`, and the `release` job publishes GitHub-generated notes for that tag. See the
[release workflow](docs/ci.md#enforce-before-merge) and
[spec 099](specs/099-release-notes/spec.md).

This file intentionally does not duplicate release notes, because two hand-maintained
copies drift. Read the release for a version, or use the tag list below as a quick index.

## Recent releases

| Version | Date | Notes |
| --- | --- | --- |
| [v3.2.0](https://github.com/mikeathan/nodeherder/releases/tag/v3.2.0) | 2026-12-09 | Latest tagged release in this checkout |
| [v3.1.3](https://github.com/mikeathan/nodeherder/releases/tag/v3.1.3) | 2026-12-09 | |
| [v3.1.2](https://github.com/mikeathan/nodeherder/releases/tag/v3.1.2) | 2026-12-09 | |
| [v3.1.1](https://github.com/mikeathan/nodeherder/releases/tag/v3.1.1) | 2026-12-08 | |
| [v3.1.0](https://github.com/mikeathan/nodeherder/releases/tag/v3.1.0) | 2026-12-08 | |
| [v3.0.0](https://github.com/mikeathan/nodeherder/releases/tag/v3.0.0) | 2026-12-07 | Metrics storage v2; read the upgrade runbook before rolling back across this tag |
| [v2.3.0](https://github.com/mikeathan/nodeherder/releases/tag/v2.3.0) | 2026-12-07 | |
| [v2.2.1](https://github.com/mikeathan/nodeherder/releases/tag/v2.2.1) | 2026-12-06 | |
| [v2.2.0](https://github.com/mikeathan/nodeherder/releases/tag/v2.2.0) | 2026-12-06 | |
| [v2.1.2](https://github.com/mikeathan/nodeherder/releases/tag/v2.1.2) | 2026-12-06 | |

The table is a convenience snapshot, not a second source of truth. For the complete list,
including older tags and their notes, use the releases page or `git tag --sort=-v:refname`.

## Unreleased

Changes on `main` after the latest tag are described by their specs and PRs; they receive
release notes when the next tag is published. Do not add a version heading here by hand.

## Maintenance

The release job is idempotent: rerunning it refreshes an existing release's title and
leaves manual note edits untouched. If a release is missing, re-run the failed `release`
job rather than creating or moving a tag from a PR.
