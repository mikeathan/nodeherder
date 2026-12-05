# Plan: Release image version visibility and upgrade safety

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-05
Constitutions: parent 1.0.0 (proposed); backend 1.0.0, frontend 1.0.0 (proposed)

## Context and design

Proven investigation (2026-12-05): `v2.0.0` points at the merge commit, its
`frontend/package.json` is `2.0.0`, `frontend/scripts/get-version.cjs` prints `2.0.0` in a
detached tag checkout, and a local tag build embeds `"2.0.0"`. The displayed `v1.2.0`
therefore came from an older served bundle. `compose.yml` names local images
`nodeherder-*:local`; `manage-stack.sh start` only builds missing images and does not
invalidate a same-named old image; images have no version label. Browser cache is a
secondary possibility, mitigated by the existing no-cache `index.html`.

Design:

1. `compose.yml` image defaults become
   `nodeherder-backend:${APP_VERSION:-local}` and
   `nodeherder-frontend:${APP_VERSION:-local}`; both build services declare
   `build.args.APP_VERSION: ${APP_VERSION:-}`.
2. `manage-stack.sh` computes `VERSION` for `start`, `build` and `rebuild` (not only
   build/rebuild), exports `APP_VERSION="$VERSION"`, and keeps the existing explicit
   `APP_VERSION` override/validation. `start` then builds a missing versioned image and
   cannot reuse an old `:local` image by default.
3. The manager converts a semver `+` to `_` for `NODEHERDER_IMAGE_TAG` while
   `APP_VERSION` keeps the exact value; `nodeherder-*` image defaults use that tag.
4. Dockerfiles add `LABEL org.opencontainers.image.version=${APP_VERSION}`; frontend’s
   final nginx stage needs its own `ARG APP_VERSION`.
5. CI container job asserts both labels equal `ci-<sha>`. Smoke builds pass `ci-smoke`
   and are unaffected.
6. Docs: upgrade uses `rebuild`, inspect commands, hard-refresh note; `.env.example`
   documents `APP_VERSION` override.

Alternatives: force `start` to rebuild every time (rejected; changes lifecycle cost);
delete old images (destructive); depend on git tags at build (already fallback but stale
image selection remains); no label (diagnosis remains guesswork).

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; version contract unchanged | PASS (artifacts) | PASS (local) |
| NH-02 | No device behavior change | N/A | N/A |
| NH-03 | Labels contain version only; no secrets | PASS (design) | PASS (local) |
| NH-04 | Image name/label contract documented; no registry change | PASS (design) | PASS (local) |
| NH-05 | Manager tests, Compose model, CI label check, tag build evidence | PASS (plan) | PASS (local) |
| NH-06 | No data change; rollback by image tag | PASS (design) | PASS (local) |
| BE-01…BE-05 | No backend behavior change | N/A / PASS | PASS (local) |
| FE-02 | Build-time version contract unchanged | PASS (design) | PASS (local) |
| FE-05 | No secrets in labels | PASS (design) | PASS (local) |

## Contracts, data, rollout

Local image tags become versioned by default; `NODEHERDER_*_IMAGE` still overrides.
Build arg/label are additive. No storage/data change. Rollback: previous image tag or
restore manager/compose files. Release: included in 2.1.0.

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| FR-01, AC-02 | Dockerfiles, `.github/workflows/ci.yml` | image label inspection in CI/local | PASS (local) |
| FR-02, AC-01/03/05 | `compose.yml`, `scripts/manage-stack.sh`, tests | start/build/rebuild args and versioned image assertions; status/logs unchanged | PASS (local) |
| FR-04, AC-04/06 | docs, `.env.example` | docs review; tag build/manual inspect | PASS (local) |

Full backend/frontend tests plus Compose/manager suites; no devices.

## Debt, risks, exceptions

- Existing `:local` images become unused; operators may remove them manually.
- Browser cache can still show an old bundle until refresh; no-cache index helps only
  after the new frontend is served.
- Registry publishing remains DEP-06/CI-07.
- No exceptions; constitutions proposed.

## Completion

Implemented on the same branch. The tag/source evidence is recorded above: v2.0.0 has
package version 2.0.0, the helper prints 2.0.0, and a tag build embeds 2.0.0. The stale
v1.2.0 display was an old image/browser bundle, not a tag-source regression.

Local checks: Compose model confirms default `:local` and
`APP_VERSION=2.1.0` image tags/args; images built with `APP_VERSION=2.1.0` carry the
matching OCI version label; manager/Compose tests pass. CI asserts the label for both
container images. Docs now include rebuild/image-inspect/hard-refresh steps.

Unrun: GitHub Actions confirmation for the new label step (the next PR run) and a
maintainer's deployed image inspection. No existing `:local` image is automatically
deleted; remove it manually if desired.
