# Tasks: Clear stack-start prerequisite preflight

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Complete

## Preparation

- [x] T001 — Review `scripts/manage-stack.sh`, setup script, docs and existing mocked/compose tests; IDs: FR-01…FR-04, AC-01…AC-09; done: design confirmed against current code.
- [x] T002 — Add fixture prerequisites and regression cases in `scripts/manage-stack.test.cjs` for missing/partial files, secret safety, env precedence, bad/placeholder device, combined errors, restart and bypasses; IDs: AC-01…AC-08; depends: T001; done: 10 new prerequisite tests plus valid fixture defaults added.
- [x] T003 — Implement `check_stack_prerequisites` and wiring in `scripts/manage-stack.sh`, update usage text; IDs: FR-01…FR-04, NFR-02; depends: T002; done: preflight runs for start/rebuild/restart after Compose/Docker validation and before pull/build/up; bypasses preserved.
- [x] T004 — Update `docs/setup.md` preflight/remediation documentation; IDs: AC-09; depends: T003; done: setup guide describes checks, remediation and bypassed actions.

## Verification

- [x] T005 — Run `node --test scripts/manage-stack.test.cjs`, `NODEHERDER_COMPOSE_TESTS=1 node --test scripts/manage-stack.compose.test.cjs`, `bash -n scripts/manage-stack.sh`, shellcheck if available, and review diff; IDs: SC-01, NH-05; depends: T002…T004; done: CLI 101/101, Compose 24/24, `bash -n` passed; shellcheck unavailable locally; evidence recorded in `plan.md`.
- [x] T006 — Update spec/plan status and PR/commit evidence after checks; IDs: NH-01; depends: T005; done: spec/plan statuses and traceability updated; commit/PR pending in this step.
