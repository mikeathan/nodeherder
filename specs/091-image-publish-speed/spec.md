# Spec: Fast published images and a tag-only tag job

ID: 091 | Status: Implemented | Owner: engineering | Updated: 2026-12-06
Constitution: 1.0.0 (proposed) | Components: deployment, CI

## Problem, scope, exclusions

The first release publish (v2.2.0, run 47641236681) took **18m33s** inside the
`Tag Build` job. Multi-arch emulation, not compilation, was the cost:

| Step | amd64 (native) | arm64 (QEMU) |
| --- | --- | --- |
| frontend `npm ci` | 58.6s | 375.5s |
| frontend `npm run build` | 19.5s | 252.3s |
| backend `go build` | ~30s | 274.3s |
| frontend `apk upgrade` | 3.1s | 8.5s |

Both image builds ran sequentially in the same job as the tag, so the release pipeline
paid the emulated time twice over. This is unacceptable for a routine merge.

In scope: build stages run on the build platform and cross-compile for the target;
backend and frontend publish in parallel jobs after a tag-only job; QEMU limited to the
one step that needs it; bounded publish timeout; documentation of the image tag spelling.

Out of scope: changing when releases happen (still every `main` merge), arm64 runtime
smoke, dropping multi-arch publishing, registry mirrors, and release notes (CI-07).

## Scenarios and acceptance

- AC-01: `Tag Build` only creates and pushes the git tag; it does not build, log in to a
  registry, or require `packages: write`.
- AC-02: A separate `Publish` job depends on the tag and runs backend and frontend as
  parallel matrix entries; one component's failure does not cancel the other.
- AC-03: Backend and frontend builder stages run on `$BUILDPLATFORM`; only the target
  runtime stage is per-platform. The Go binary is built with `GOOS`/`GOARCH` from the
  target platform, so no emulation is needed for compilation.
- AC-04: QEMU is installed only for the frontend publish entry, because its final-stage
  `apk upgrade` executes target-architecture binaries.
- AC-05: Multi-arch `linux/amd64,linux/arm64`, SBOM and provenance remain unchanged.
- AC-06: The publish job has a bounded timeout; a hung registry/build fails instead of
  extending the workflow indefinitely.
- AC-07: Image tags are the unprefixed release version (`2.2.0`), matching the existing
  v2.2.0 artifacts and local image tags; docs use `X.Y.Z` and spec 090 records the
  supersession.
- AC-08: A cold publish stays under the timeout; the baseline is recorded in the plan and
  the next main push records the warm time (`UNRUN` until then).
- AC-09: `go build`, backend tests, manager tests, `actionlint` and the existing image
  verification jobs remain green.

## Requirements and success

- FR-01: Pin builder stages with `FROM --platform=$BUILDPLATFORM` and pass the target
  architecture to the compile step.
- FR-02: Split `publish` from `tag`; keep the same main-push guard and `needs: test`
  chain through `tag`.
- FR-03: Keep per-component GHCR cache scopes so the per-platform layers are reused.
- NFR-01: Published-image time budget: target under 6 minutes warm and under the job
  timeout cold; today's baseline is 18m33s.
- NFR-02: No change to the published artifact contents, platforms, attestations or
  registry permissions.
- Compatibility: additive workflow/Dockerfile change; existing deployments and image
  names are unchanged. Rollback is the previous workflow/Dockerfile.

## Entities and external interfaces

- `Publish backend image` and `Publish frontend image` status names come from one `publish`
  job with backend/frontend matrix entries; each entry `needs: tag` and has
  `permissions: contents: read, packages: write`.
- Builder stages: `golang:1.26.11` and `node:24.23.0-alpine` on `$BUILDPLATFORM`.
- Published tags: `ghcr.io/<owner>/nodeherder-{backend,frontend}:<X.Y.Z>` and `:latest`;
  the git tag remains `vX.Y.Z`.

## Questions and assumptions

- Q1 — Why not drop arm64. Decision: keep multi-arch; cross-compilation removes the
  cost without losing Raspberry Pi support.
- Q2 — Why keep QEMU for the frontend. Decision: `apk upgrade` installs target packages
  and must execute arm64 binaries; measured at 8.5s, so it is not the bottleneck.
- Q3 — Why not publish on tags only. Decision: the tag is created in the same workflow
  and a `GITHUB_TOKEN` tag push does not trigger another run; parallel jobs after `tag`
  keep the existing release cadence.
- Q4 — Can a failed publish be retried. Decision: yes; re-run failed jobs in GitHub now
  retries `publish` without re-running the tag script (the tag already exists).
