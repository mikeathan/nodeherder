# Tasks: GitHub Release notes on main merges

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

Each task maps to a spec acceptance ID and records actual evidence.

## Preparation

- [x] T001 — Record the current tag/publish behaviour and CI-07 gap in `spec.md`;
  IDs: AC-01…AC-08; done: spec evidence read from `ci.yml`, `docs/ci.md` and plan 06.

## Coverage and implementation

- [x] T002 — Add the `release` job after `publish` in `.github/workflows/ci.yml` with
  `needs: [tag, publish]`, main-push guard, job-scoped `contents: write`, `GITHUB_TOKEN`,
  `gh release create --verify-tag --generate-notes --title`, and the edit-on-rerun path;
  IDs: AC-01…AC-06; done: job present and YAML-parsed.
- [x] T003 — Document the job, permissions, tag safety, inspect/rerun steps and the
  UNRUN live run in `docs/ci.md`; IDs: AC-08; done: table row, prose, rerun and CLI
  sections updated.
- [x] T004 — Update CI-07 status, design and traceability in
  `docs/improvement-plans/06-ci-tooling.md` and the index in
  `docs/improvement-plans/README.md`; IDs: AC-08; done: spec 099 linked, image
  publishing and release notes separated, live run marked UNRUN.

## Handoff

- [x] T005 — Run checks and record results: `/tmp/opencode/bin/actionlint
  .github/workflows/ci.yml` (exit 0), `bash -n` on the extracted release step (exit 0),
  `git diff --check` (exit 0), YAML parse of the release job (needs `[tag, publish]`, job
  `contents: write`); IDs: AC-07; gate: NH-05. Local `shellcheck` is unavailable, so the
  inline block was not shellchecked here.
- [ ] T006 — UNRUN: observe the release job on the next `main` merge and confirm
  `gh release view vX.Y.Z` shows generated notes and the version title; IDs: SC-01.
