# Tasks: Fast published images and a tag-only tag job

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

- [x] T001 Pin backend builder to `$BUILDPLATFORM` and cross-compile with `TARGETOS`/`TARGETARCH`.
- [x] T002 Pin frontend builder to `$BUILDPLATFORM`; overwrite the default nginx config with `COPY`
  instead of a target-stage `RUN rm`.
- [x] T003 Make `tag` tag-only (checkout, Node, tag script, outputs); drop publish permissions
  and steps; reduce timeout.
- [x] T004 Add parallel `publish` matrix job after `tag`, with per-component context, args,
  cache scope, QEMU only for frontend, and a 12-minute timeout.
- [x] T005 Update `docs/ci.md` and `docs/setup.md`; correct the image tag spelling in spec 090.
- [x] T006 Verify `actionlint`, `go build ./...`, `go test ./...`, manager tests and the local
  arm64 cross-build; record unrun Docker/registry checks.
