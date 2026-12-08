# Tasks: Native deployment templates and upgrade runbook

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented (local; review pending)

- [x] T001 — Write the spec, plan and task set with DEP-08/09 traceability and constitution
  checks; IDs: all; done: `spec.md`, `plan.md`, this file.
- [x] T002 — Replace the native systemd examples with `nodeherder-backend.service`,
  `nodeherder.target`, `nodeherder.env.example` and `docs/service/README.md`; remove the
  duplicate single-service and npm frontend units; IDs: AC-01…AC-05.
- [x] T003 — Replace `docs/nginx/nodeherder_config` with a static-root SPA example and
  `/api/`, MCP SSE and `/ws` proxies; IDs: AC-06…AC-09.
- [x] T004 — Replace the root `makefile` with working development targets and update
  `backend/README.md`/`docs/setup.md` names; IDs: AC-10…AC-12.
- [x] T005 — Add `docs/upgrade.md` covering backup, pinned bump, ordering, Zigbee2MQTT
  majors, rollback and verification; IDs: AC-13…AC-16.
- [x] T006 — Link the runbook/templates from setup, README, repository map and the
  deployment plan/index; IDs: AC-17.
- [x] T007 — Run `systemd-analyze verify` (actual and staged-copy), `nginx -t` in a temporary
  wrapper, `make -n` for every target, `make help`, `make build-backend`, `git diff --check`,
  and relative-link/anchor checks; record results and UNRUN items in `plan.md`; gate: NH-05.
- [x] T008 — Review the final diff for personal paths/secrets, stale target names, broken
  links and route mismatches; gates: NH-01/03/04/05; done: no remaining findings; runtime
  host checks remain UNRUN as recorded.

Remaining review items (not tasks completed by this change):

- Host install/runtime verification of the systemd sandbox and nginx reload (UNRUN).
- A real Zigbee2MQTT major upgrade / rollback drill (UNRUN; runbook only).
- CI link checking remains DOC-02/CI-07 follow-up.
