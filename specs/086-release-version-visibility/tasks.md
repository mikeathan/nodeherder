# Tasks: Release image version visibility and upgrade safety

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

- [x] T001 — Confirm tag helper/package/build evidence; IDs: Q1.
- [x] T002 — Version local Compose image defaults and add `build.args.APP_VERSION`.
- [x] T003 — Propagate `APP_VERSION` for start/build/rebuild in the manager.
- [x] T004 — Add OCI version labels to both Dockerfiles and CI assertions.
- [x] T005 — Update manager/Compose tests for versioned tags and unchanged lifecycle.
- [x] T006 — Document upgrade, inspect and cache diagnostics; `.env.example`.
- [x] T007 — Run backend/frontend/deployment checks and record results.
