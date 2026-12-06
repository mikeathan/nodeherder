# Tasks: Published multi-arch images and pull-to-deploy

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

- [x] T001 — Add GHCR login and multi-arch push (SBOM/provenance) to the `tag` job with
  `packages: write`; IDs AC-01…AC-04.
- [x] T002 — Add manager `--image-tag`/`--registry` resolution and validation for `start`
  and `pull`; IDs AC-05, AC-06, AC-08, AC-09.
- [x] T003 — Keep `pull`/`start`/`rebuild` behavior unchanged without image mode; IDs
  AC-07.
- [x] T004 — Extend manager and Compose tests for image mode, dry-run and rejections;
  IDs AC-05…AC-09.
- [x] T005 — Document pull deployment, rollback and the registry shell override; IDs AC-10.
- [x] T006 — Run actionlint/manager/Compose checks and record the unrun registry publish.
