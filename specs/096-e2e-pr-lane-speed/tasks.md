# Tasks: Fast, focused PR browser lane

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implementation complete (CI verification pending)

Each task maps to requirement/acceptance IDs or a constitutional gate and records local evidence.
CI wall-clock evidence remains pending until a PR/nightly run.

## Preparation

- [x] T001 — Resolve Q1 (smoke set), Q2 (shard totals) and Q3 (`--only-changed`) in `spec.md`; inspect `npx playwright test --help`; IDs: NH-01, Q1–Q3; done: 14 smoke cases, desktop 4/mobile 2 shards, Playwright 1.56.1 flags confirmed.
- [x] T002 — Check the parent/frontend rules and the plan's Constitution Check; IDs: NH-01…NH-06, FE-01…FE-05; depends: T001; done: plan checked; no exception requested.

## Coverage and implementation

- [x] T003 — Tag every viewport/layout/touch case `@responsive`, the core flows `@smoke`, and the deliberate soak work `@slow`; IDs: AC-02, FR-02, NFR-02; depends: T001; done: desktop 241 / mobile 87 `--list`; audit table in `plan.md`.
- [x] T004 — Filter the projects and PR commands (`grep`/`grepInvert`, `E2E_INCLUDE_SLOW`); IDs: AC-01/03, FR-01; depends: T003; done: `--list` shows desktop 241 / mobile 87; mobile 87 passed in 3.7 min.
- [x] T005 — Split the leak check into a 5-cycle PR case and a 50-cycle `@slow` case sharing one helper; IDs: AC-06, FR-03; depends: T004; done: 5-cycle passes desktop+mobile; 50-cycle `@slow` passes desktop 28.0 s / mobile 28.7 s.
- [x] T006 — Add `.github/workflows/e2e-nightly.yml` with schedule/dispatch, `@slow|@quarantine`, and one-issue failure reporting; IDs: AC-07, FR-04; depends: T005; done: actionlint passes; UNRUN: `workflow_dispatch` run.
- [x] T007 — Replace the Cartesian shard matrix with per-project includes and matching `--shard=n/total`; IDs: AC-04, AC-05, FR-01; depends: T004; done: desktop 4 / mobile 2; PR CI run 48165075084 green; E2E jobs 1m40s–2m29s (slowest 2m29s ≤2.5 min).
- [x] T008 — Lower the default timeout to 15 s and add `test.slow()` reasons where needed; IDs: AC-09, FR-05; depends: T003; done: 15 s default; desktop 232 passed/9 skipped and mobile 87 passed.
- [x] T009 — Document the `@quarantine` contract and the `failOnFlakyTests` trigger; IDs: AC-10, AC-12, FR-06; depends: T008; done: `docs/ci.md` flake-policy section.
- [x] T010 — Rerun NotificationBell, StatusBanners, PanelDeviceSheet and ESPHome management; record fixed/reproducible/quarantined; IDs: AC-11; depends: T008; done: desktop full suite 232 passed/9 skipped; all four scenarios pass; no quarantine.
- [x] T011 — Add `test:e2e:desktop`, `test:e2e:mobile`, `test:e2e:changed`, `test:e2e:failed` and document scope; IDs: AC-13/14, FR-07; depends: T004; done: scripts added; `--only-changed`/`--last-failed` confirmed; docs updated.
- [x] T012 — Update `docs/ci.md` and `frontend/README.md` for tags, slow lane, shards, flake policy and local commands; IDs: AC-05/07/10/13; done: docs updated.

## Handoff

- [x] T013 — Run `npm run type-check:e2e`, `npm run lint` and `npm run build`; IDs: SC-01; done: e2e tsc, lint (0 errors, 109 pre-existing warnings), `vue-tsc` and production build pass.
- [x] T014 — Run the full desktop suite; IDs: AC-01/02, SC-01; depends: T003–T008; done: 232 passed, 9 phone-only skips, 6.2 min.
- [x] T015 — Run the full mobile suite; IDs: AC-01/02/03, SC-01; depends: T003–T008; done: 87 passed, 3.7 min.
- [x] T016 — Run the slow lane locally for both projects; IDs: AC-06/07; depends: T005; done: 50-cycle `@slow` desktop 28.0 s, mobile 28.7 s.
- [x] T017 — Review the final diff, tag audit, `--list` counts and rule checks; IDs: all; done: actionlint clean, no fixed waits, zero quarantined, PATCH note recorded; PR CI green (run 48165075084); nightly dispatch pending.
