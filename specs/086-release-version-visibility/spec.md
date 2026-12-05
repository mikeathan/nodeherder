# Spec: Release image version visibility and upgrade safety

ID: 086 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: deployment, frontend build, CI

## Problem, scope, exclusions

A deployment built from tag `v2.0.0` showed `v1.2.0` in the sidebar. Investigation
proved the tag's `frontend/package.json` is `2.0.0`, `get-version.cjs` returns `2.0.0` on
that tag, and a build from the tag embeds `2.0.0`. The served bundle therefore came from
an older frontend image or browser cache, not from the tag source. The local image name
is fixed (`nodeherder-frontend:local`), `manage-stack start` only builds missing images,
and images carry no version label, so an old image can be reused without a visible
signal.

In scope: version-stamped image tags, image labels, manager version propagation on
`start`/`build`/`rebuild`, CI label assertion, diagnostics/docs. Out of scope: tag
creation/moving, registry publishing (DEP-06/CI-07), and changing the build-time version
contract.

## Scenarios and acceptance

- AC-01: Given a tag checkout, `manage-stack.sh start|build|rebuild` resolves the same
  version as `get-version.cjs` and uses versioned local image tags
  (`nodeherder-{backend,frontend}:<version>`), not the fixed `:local` tag. A
  semver build-metadata `+` is sanitized to `_` for the Docker tag while `APP_VERSION`
  retains the exact label value.
- AC-02: Given backend and frontend images, their `org.opencontainers.image.version`
  label equals the build `APP_VERSION`; CI asserts this for both images.
- AC-03: Given `start` on a clean checkout with an old `:local` image present, the stack
  builds/uses the versioned image rather than silently reusing `:local`.
- AC-04: Given a running deployment, operators can inspect the image version with a
  documented `docker image inspect` command and compare it with `frontend/package.json`.
- AC-05: `status`, `logs`, `stop`, `down`, `restart` and `validate` keep their current
  behavior; no new rebuild is forced by those actions.
- AC-06: Docs explain `rebuild` for upgrades, hard-refresh/browser cache, and the fact
  that `index.html` is no-cache.

## Requirements and success

- FR-01: add OCI version labels to both images.
- FR-02: manager computes/exports `APP_VERSION` for start/build/rebuild and Compose uses
  a versioned default image tag with `APP_VERSION`.
- FR-03: CI checks labels; docs add diagnostics/upgrade guidance.
- NFR-01: no change to build output/version source; no registry/tag automation here.
- NFR-02: no behavior change for non-build lifecycle actions.
- SC-01: tag checkout reports 2.0.0 in image label and UI bundle; a stale `:local` image
  cannot be selected by default.

## Entities and external interfaces

Compose image defaults:

```
nodeherder-backend:${APP_VERSION:-local}
nodeherder-frontend:${APP_VERSION:-local}
```

Build args `APP_VERSION` feed the Dockerfiles. `NODEHERDER_*_IMAGE` overrides remain.
Labels are diagnostic only; no runtime behavior depends on them.

## Questions and assumptions

- Q1 — Root cause. Assumption: deployment reused an old `:local` image (start does not
  rebuild) or served a cached old bundle. Proven: tag source/helper/build all produce
  2.0.0. Consequence: versioned tags prevent silent reuse; browser cache remains a
  separate hard-refresh note.
- Q2 — Release. Keep the PR's MINOR bump (2.1.0) because the MCP feature is additive; this
  fix is included in the same release.
