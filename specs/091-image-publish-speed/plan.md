# Plan: Fast published images and a tag-only tag job

Spec: [spec.md](spec.md) | Status: Implemented | Updated: 2026-12-06
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed)

## Context

Run 47641236681 (`v2.2.0`) spent 18m33s in `Tag Build`: 6m14s backend and 11m25s
frontend, sequential. BuildKit ran every stage for the target platform, so arm64
`npm ci` (375.5s), `npm run build` (252.3s) and `go build` (274.3s) executed under QEMU.
Only `apk upgrade` (8.5s) actually needs target-architecture binaries.

## Design

1. Backend Dockerfile: `FROM --platform=$BUILDPLATFORM golang:1.26.11 AS builder`, declare
   `TARGETOS`/`TARGETARCH`, and build with `GOOS=${TARGETOS} GOARCH=${TARGETARCH:-$(go env GOARCH)}`.
   The distroless stage contains no `RUN`, so arm64 needs no emulation at all.
2. Frontend Dockerfile: `FROM --platform=$BUILDPLATFORM node:24.23.0-alpine AS builder`;
   the nginx stage stays per-platform. Declare `APP_VERSION` after `npm ci` so a version
   change does not invalidate the shared dependency layer. Replace `RUN rm default.conf`
   with a `COPY` that overwrites the file. Keep `apk upgrade` and therefore QEMU for the
   frontend entry only.
3. Workflow: `tag` keeps checkout, Node setup and `tag_build.sh`; add step outputs
   `version`/`owner`; remove QEMU, Buildx, login and both publish steps; reduce its
   timeout to 5 minutes and permissions to `contents: write`.
4. New `publish` job: `needs: tag`, same main-push guard, `contents: read` +
   `packages: write`, `timeout-minutes: 12`, matrix over backend/frontend with
   `fail-fast: false`. Checkout once per entry; QEMU only when `matrix.component ==
   'frontend'`; Buildx, GHCR login, then one `build-push-action` with per-component
   context, build args and `gha` cache scope. Publishing starts as soon as the tag exists,
   in parallel with the other component.
5. Docs: describe the tag-only job and parallel publish job; state that image tags are
   `<X.Y.Z>` while the git tag is `v<X.Y.Z>`; mark spec 090's tag spelling as superseded
   and align the manager tests with the documented tag form.

Expected warm time: backend ≈ 2–3 min (cross-compile ~30–60s plus export/cache) and
frontend ≈ 2–3 min (native npm ~80s plus arm64 `apk upgrade` ~10s plus export/cache),
run concurrently → ~3–4 minutes wall clock. Cold caches add one native dependency install.

## Constitution Check

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; artifact contract unchanged | PASS (artifacts) | PASS |
| NH-02 | No device/runtime behavior touched | PASS (design) | PASS |
| NH-03 | Same session/auth surface; registry uses short-lived token | PASS (design) | PASS |
| NH-04 | Workflow/image contract and tag spelling documented | PASS (design) | PASS |
| NH-05 | Local cross-build, actionlint, manager tests, CI container/smoke matrix | PASS (plan) | PARTIAL: Docker builds unrun locally |
| NH-06 | Failure/timeout/rollback behavior recorded | PASS (design) | PASS |

## Traceability and verification

| IDs | Paths | Procedure | Result |
| --- | --- | --- | --- |
| AC-01/02/06 | `.github/workflows/ci.yml` | review job graph, permissions, timeout; actionlint | PASS (local): actionlint clean |
| AC-03 | `backend/Dockerfile`, `frontend/Dockerfile` | local `GOOS=linux GOARCH=arm64 go build`; Dockerfile review | PASS (local): 5.6s cross-compile; Docker build unrun (daemon unavailable) |
| AC-04/05 | `.github/workflows/ci.yml` | review matrix, QEMU condition, platforms/attestations | PASS (local review); UNRUN: first GH Actions publish |
| AC-07 | `docs/setup.md`, `docs/ci.md`, spec 090, `scripts/manage-stack.test.cjs` | check image examples use `X.Y.Z`; supersession note; manager tests | PASS |
| AC-08 | workflow runs | measure next main-push publish | UNRUN: needs a merge |
| AC-09 | all | `go build ./...`, `go test ./...`, `node --test scripts/manage-stack.test.cjs`, actionlint | PASS |

## Debt, risks, exceptions

- The first publish after this change rebuilds cache keys once (builder platform change);
  expect one slower run.
- The backend runtime stage must stay `RUN`-free; adding one would reintroduce QEMU (and
  fail loudly because the backend publish entry does not install it).
- Frontend arm64 still runs `apk upgrade` under QEMU (~10s measured). Removing it would
  save seconds but regress the CVE fix that Trivy gates on.
- If one matrix entry fails after the other pushes, `latest` may momentarily reference the
  mixed pair; version tags stay correct and re-running the failed entry fixes it.
- `manage-stack.sh backup/restore/compact` still resolve a local image tag on
  published-image hosts (spec 090 review finding); out of scope here.
- No arm64 runtime smoke; only build-time proof.
