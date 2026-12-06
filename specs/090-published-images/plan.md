# Plan: Published multi-arch images and pull-to-deploy

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-06
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context and design

The `tag` job runs after all verification on `main` and pushes `vX.Y.Z` with
`GITHUB_TOKEN`; tag-triggered workflows will not run for that push. Publishing in the
same job is the only reliable hook without adding a second token. Compose already accepts
explicit image names, so pull-to-deploy is a manager change, not a topology change.

Design:

1. `ci.yml` `tag` job: add `packages: write`; install QEMU and Buildx; resolve the new
   tag with `git tag --points-at HEAD` (the tag script pushes before this); login to
   `ghcr.io` with `${{ github.actor }}`/`${{ secrets.GITHUB_TOKEN }}`; build both
   Dockerfiles with `platforms: linux/amd64,linux/arm64`, `push: true`,
   `provenance: true`, `sbom: true`, `tags: ghcr.io/${{ github.repository_owner }}/…:vX.Y.Z`
   and `:latest`.
2. Keep `needs: test` and the existing tag creation ordering; a failure after the tag is
   pushed is visible as a red job and does not move the tag.
3. `manage-stack.sh`:
   - `--image-tag TAG` and `--registry REGISTRY` (or `NODEHERDER_IMAGE_REGISTRY`) for
     `start` and `pull`; `rebuild`/`build` reject them because they are local build paths.
   - Validate tag with the existing image-tag character class and registry as
     `host[/namespace]`; export `NODEHERDER_IMAGE_TAG` and both
     `NODEHERDER_{BACKEND,FRONTEND}_IMAGE`.
   - `start` pulls the selected services then adds `--no-build`; `pull` omits
     `--ignore-buildable` so backend/frontend are pulled too; other actions unchanged.
   - Dry-run prints the resolved image names.
4. Tests: manager fixture asserts env names, `--no-build`, pull without
   `--ignore-buildable`, rejects on rebuild/build/other actions, dry-run, invalid values.
5. Docs: `docs/setup.md` pull/rollback section and the `NODEHERDER_IMAGE_REGISTRY`
   shell override; `docs/ci.md` publish job.
6. Version: MINOR bump; release notes record image names.

Alternatives: separate tag-triggered workflow (unreliable with `GITHUB_TOKEN`); a PAT/App
token (new long-lived secret, rejected); always build on host (current, slow); push only
amd64 (rejected: Pi hosts are arm64).

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; additive deployment capability | PASS (artifacts) | PASS (local) |
| NH-02 | No device behavior change | N/A | N/A |
| NH-03 | Short-lived workflow token; registry paths public; no secrets in tags | PASS (design) | PASS (local) |
| NH-04 | Image/tag contract and rollback documented | PASS (design) | PASS (local) |
| NH-05 | Manager tests, Compose model, workflow review; arm64 runtime smoke unrun | PASS (plan) | PASS (local) |
| NH-06 | Rollback by tag; no data format change | PASS (design) | PASS (local) |
| BE-04 | No startup/config default change | N/A | N/A |

## Contracts, data, rollout

- New GHCR image names/tags; local image defaults unchanged.
- `--image-tag`/`--registry` are additive; without them existing commands behave as before.
- Rollback: set the previous tag, `pull`, `start`; data stays compatible.
- Publishing happens on every merge (the workflow auto-increments patch); storage and
  build minutes are recorded as a cost in the PR.

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| AC-01…AC-04 | `.github/workflows/ci.yml` | actionlint, workflow review, next-merge run | PASS (local): actionlint clean; UNRUN: GHCR publish |
| AC-05…AC-09 | `scripts/manage-stack.sh`, `scripts/manage-stack.test.cjs` | manager tests, dry-run, Compose model | PASS (local): 77 manager tests and Compose model (21 tests) |
| AC-10 | `docs/setup.md`, `docs/ci.md`, `.env.example` | docs review | PASS (local): `docs/setup.md`, `docs/ci.md` |

Commands: `node --test scripts/manage-stack.test.cjs`, `npm run lint`,
`node --test scripts/manage-stack.compose.test.cjs`, `go test ./...` if any backend
contract changes, and the next GitHub Actions run for publication.

## Debt, risks, exceptions

- arm64 runtime is not exercised by CI; Buildx proves architecture selection only.
- Publishing on every merge increases build minutes and creates registry artifacts; a
  retention policy is not implemented here.
- No image signing; CI-07 release notes and signing policy remain open.
- The tag job timeout was raised to 30 minutes for two multi-arch builds. A cold cache
  could still exceed it; the job fails visibly and the tag remains published.
- No exceptions; constitutions are proposals.

## Completion

Implemented on the same branch. Local checks: `actionlint` clean,
`node --test scripts/manage-stack.test.cjs` (77 tests), the real Compose model suite
(21 tests with the standalone Compose adapter), `npm run lint`, `npm test -- --runInBand`
and `npm run build`. Unrun: the next `main` push that publishes images, an arm64 host
pull, and registry retention.
