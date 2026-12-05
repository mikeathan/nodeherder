# Tasks: Deployment hardening and health probes

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented
Tasks are ordered; dependent tasks must wait for their prerequisites.

## Decisions and contracts

- [x] T001 — Confirm readiness means the MQTT link only and that `/healthz`/`/readyz`
  stay public booleans; IDs: FR-02, AC-06–AC-09, Q1/Q2; done: plan/spec amended before
  code if this changes.
- [x] T002 — Confirm the pinned versions (`golang:1.26.11`, `eclipse-mosquitto:2.0.23`,
  `koenkk/zigbee2mqtt:2.14.4`, `nginx:1.31.10-alpine`) and the `nc -z` broker probe
  work with the shipped images; IDs: AC-13, Q5/Q6; done: record any adjustment.

## Backend image and probe

- [x] T003 — Add `var version` and `-X main.version` stamping; keep `APP_VERSION`
  precedence and log the version at startup; IDs: FR-01, AC-02; done: version unit test.
- [x] T004 — Add `healthcheck.go` with a bounded `/readyz` probe and `-healthcheck`
  flag handling before runtime initialisation; IDs: FR-01, AC-05; done: probe tests
  (200 → 0, 503/error/timeout → 1) and `go test .`.
- [x] T005 — Harden `backend/Dockerfile`: pinned builder matching `go.mod`, `-trimpath`,
  stripped `-ldflags`, distroless non-root runtime, explicit user and image healthcheck;
  IDs: AC-01–AC-03, AC-05; depends: T003/T004; done: CI image inspection.
- [x] T006 — Add `Collector.MQTTState(now)`; IDs: FR-02, AC-07; done: collector table
  test for connected/disconnected/unknown without calling other sources.

## Public HTTP routes

- [x] T007 — Add `internal/api/health.go` liveness/readiness handlers with fixed,
  no-store JSON bodies and no detail; IDs: FR-02, AC-06–AC-08, NFR-01/02; depends: T006;
  done: status matrix, body-size and no-detail tests.
- [x] T008 — Register both routes as `PublicGET` in `internal/hub.go`, using the existing
  health collector; IDs: FR-02, AC-06/07/09; depends: T007; done: router test proves no
  session is required and protected health remains unchanged.
- [x] T009 — Prove readiness recovers after an MQTT reconnect without restart; IDs:
  AC-09; depends: T006/T007; done: fake-source test.

## Compose, script and supply chain

- [x] T010 — Add backend and mqtt healthchecks, readiness `depends_on` conditions,
  explicit non-root user, pinned images, `${TZ:-UTC}` and the JSON logging anchor to both
  backend Compose files; IDs: FR-03/04, AC-10–AC-15; done: Compose model passes.
- [x] T011 — Apply the `TZ` default and logging anchor to the frontend Compose file;
  IDs: AC-14/15; done: Compose model.
- [x] T012 — Pin `nginx` in `frontend/Dockerfile` and mosquitto in
  `backend/scripts/setup-backend.sh`; IDs: AC-13; done: grep/CI checks.
- [x] T013 — Add `prepare_backend_storage` to `scripts/manage-stack.sh`: create the two
  writable dirs, enforce UID 65532 on Linux, skip on dry-run and print the exact chown
  command on failure; IDs: FR-06, AC-04; done: mocked pass/fail/dry-run tests.
- [x] T014 — Add root `.env.example` with `DATA_ROOT`, Zigbee variables, bind addresses
  and the `TZ` default/rollout note; IDs: AC-15, FR-07; done: review.

## nginx

- [x] T015 — Rework `frontend/config/nginx.conf`: upgrade map, `^~ /api/`, index
  no-cache, hashed `/assets/` only, WS/SSE timeouts, security-header inheritance;
  IDs: FR-05, AC-17–AC-21; done: `nginx -t` and config test.
- [x] T016 — Add `frontend/config/nginx.test.cjs` assertions for the routing/caching
  rules and run it in the stack-tools CI job; IDs: AC-17–AC-20; depends: T015; done:
  `node --test frontend/config/nginx.test.cjs`.

## CI and documentation

- [x] T017 — Compare the backend Dockerfile builder with `go.mod` in `workflow-lint`;
  IDs: AC-03/16; done: CI step added (execution pending CI).
- [x] T018 — Start the backend image without a broker in the container CI job and assert
  `/healthz` 200, `/readyz` 503, `-healthcheck` non-zero, non-root user and healthcheck
  test; IDs: AC-01/05–07, SC-01; depends: T005/T008; done: CI step added and the same commands passed locally against built images.
- [x] T019 — Update `docs/setup.md` (ownership, health URLs, probe, `TZ`, pins, upgrade
  and rollback) and `docs/ci.md` (probe, toolchain pin, nginx test); IDs: FR-07,
  AC-22/23; done: review.
- [x] T020 — Bump `frontend/package.json` and the lockfile to `2.0.0`; IDs: AC-24;
  done: `npm test`/`npm run build` and PR note. MAJOR covers the one-time ownership
  migration and `TZ` default change.
- [ ] T021 — After merge, update plan 05/README status for DEP-01/02/04/05; IDs:
  FR-07; done: status edit only after implementation lands.

## Verification

- [x] T022 — Backend: `go test ./... -count=1`, `go build ./...`, `go vet ./...`,
  `go test -race ./internal/api/... ./internal/systemhealth/...`.
- [x] T023 — Deployment: Compose model test with `NODEHERDER_COMPOSE_TESTS=1`, mocked
  manage-stack tests and nginx config test; the built-image started-container check is
  recorded under T018.
- [x] T024 — Frontend: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, and the desktop browser layout spec for the SPA fallback.
- [x] T025 — Record actual commands/results, unrun checks and limitations in the plan;
  keep the container-dependent status qualified until CI has run.
- [x] T026 — Review corrections: keyring `managed` directories at mode 0700; external
  `--connections` ownership docs; setup-script/image-tag and healthcheck-timing tests;
  owner-write mode check in `manage-stack.sh`; digest-pinned distroless runtime and exact
  Node builder; MAJOR version bump. Done: rebuilt image volume/perm check, docs, tests.
