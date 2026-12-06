# Spec: Published multi-arch images and pull-to-deploy

> Superseded in part by [spec 091](../091-image-publish-speed/spec.md): published image
> tags are `X.Y.Z` (no `v` prefix); the git tag remains `vX.Y.Z`. Publishing now runs in
> parallel jobs after a tag-only job, and builders run on the build platform.

ID: 090 | Status: Implemented | Owner: engineering | Updated: 2026-12-06
Constitution: 1.0.0 (proposed) | Components: deployment, CI

## Problem, scope, exclusions

Every host builds the application images from source. CI builds amd64 images but never
publishes them, so `manage-stack.sh pull` only refreshes third-party services and a
Raspberry Pi must run a full Go/Vite build. There is no signed-by-CI artifact to roll back
to and no arm64 image to pull.

Current evidence (read 2026-12-06):

- `.github/workflows/ci.yml` builds `nodeherder-{backend,frontend}:ci` with Buildx,
  `push: false`, `platforms: linux/amd64`; the `tag` job only creates and pushes a git tag
  with the default `GITHUB_TOKEN` (`ci.yml:368-450,584-607`).
- Tag pushes made by `GITHUB_TOKEN` do not trigger another workflow run, so a separate
  `on: push: tags` workflow would never fire for the automatic release tag.
- `compose.yml` accepts `NODEHERDER_{BACKEND,FRONTEND}_IMAGE` overrides and the manager
  already exports a versioned `NODEHERDER_IMAGE_TAG`;
  `scripts/manage-stack.sh pull` uses `--ignore-buildable`, which skips the two services
  that have a `build:` section.
- Images carry `org.opencontainers.image.version` (spec 086); no SBOM or provenance is
  published.

In scope: publishing both images to GHCR from the existing tag job, multi-arch
(`linux/amd64,linux/arm64`), SBOM and provenance attestations, manager
`--image-tag`/`--registry` pull mode, tests and docs. Out of scope: CI-07 release notes,
signing (cosign) policy, arm64 QEMU runtime smoke, registry mirrors, and changing the
default local-build workflow.

## Scenarios and acceptance

### US-01 — A release publishes runnable multi-arch images (P1)

Independent verification: workflow review plus a `workflow_dispatch` dry run on a fork.

- AC-01: When the `tag` job creates `vX.Y.Z` on `main`, it logs in to GHCR, builds both
  images for `linux/amd64` and `linux/arm64`, and pushes
  `ghcr.io/<owner>/nodeherder-{backend,frontend}:vX.Y.Z`.
- AC-02: Published images carry the spec 086 `org.opencontainers.image.version` label
  equal to `X.Y.Z`, plus SBOM and provenance attestations.
- AC-03: The workflow uses the repository's existing pinned action versions and
  `GITHUB_TOKEN` with `packages: write`; no long-lived registry secret is added.
- AC-04: A failed test job prevents publishing because the tag job still `needs: test`.

### US-02 — Operators can deploy a published image without building (P1)

Independent verification: manager tests, Compose model and dry-run.

- AC-05: `manage-stack.sh start backend --image-tag vX.Y.Z --registry ghcr.io/<owner>`
  sets both image names to the registry paths and runs `up --no-build`; it does not build
  from source.
- AC-06: `manage-stack.sh pull --image-tag vX.Y.Z --registry ghcr.io/<owner>` pulls both
  application images and third-party services, including the services that have a
  `build:` section, without rebuilding them.
- AC-07: Without `--image-tag`, `start`/`pull`/`rebuild` keep their current behavior and
  local-build defaults.
- AC-08: Invalid tag/registry values or `--image-tag` on an unsupported action fail before
  Docker mutation. `rebuild` rejects `--image-tag`.
- AC-09: `--dry-run` prints the resolved image names and commands without Docker.
- AC-10: Docs explain pull deployment, rollback by tag, and that `rebuild` remains the
  local-build path.

## Requirements and success

- FR-01: Publish both images from the tag job with Buildx multi-arch and GHCR login.
- FR-02: Add SBOM and provenance to the build-push step.
- FR-03: Add manager `--image-tag` and `--registry` handling for `start` and `pull`.
- FR-04: Make `pull` include buildable services when an image tag/registry is supplied.
- FR-05: Document pull deployment and rollback.
- NFR-01: No change to the default local-build lifecycle or version source.
- NFR-02: Publishing uses short-lived `GITHUB_TOKEN`; no new secret is committed.
- NFR-03: Published image tags are the same `vX.Y.Z` git tags, so rollback is a tag
  change plus `pull` and `up`.
- SC-01: On the next merge, the workflow publishes both images for two architectures and
  a host can `pull`/`start` them with no Go or Node toolchain.

## Entities and external interfaces

- Registry: `ghcr.io/<owner>/nodeherder-backend` and `…/nodeherder-frontend`, tags
  `vX.Y.Z` (and `latest` on the release tag).
- Compose already consumes `NODEHERDER_BACKEND_IMAGE`/`NODEHERDER_FRONTEND_IMAGE` and
  `NODEHERDER_IMAGE_TAG`; the manager sets them for image mode.
- Workflow permissions: `contents: write` (tag), `packages: write` (GHCR).
- Compatibility: additive; local builds and existing deployments are unchanged.

## Questions and assumptions

- Q1 — Why publish from the tag job. Decision: automatic tags are pushed with
  `GITHUB_TOKEN`, which does not start another workflow run. Publishing in the same job
  after the tag script is reliable and keeps the test dependency.
- Q2 — arm64 runtime proof. Decision: multi-arch build is verified by Buildx; an arm64
  QEMU runtime smoke is deferred (recorded as unrun) to keep the release job within the
  time budget.
- Q3 — Registry owner. Decision: the workflow uses `github.repository_owner`; the manager
  requires an explicit `--registry` or `NODEHERDER_IMAGE_REGISTRY` because it does not
  parse git remotes for identity.
