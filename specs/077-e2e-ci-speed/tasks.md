# Tasks: Faster E2E CI (built bundle and cached dependencies)

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: complete

## Preparation

- [x] T001 — Confirm current server/build setup and measured overhead; IDs: FR-01..05; done: plan
  context from plan 10 and `ci.yml`.
- [x] T002 — Check NH/FE rules in `plan.md`; IDs: gate; done: PASS.

## Coverage and implementation

- [x] T003 — Add `build:e2e`, `preview:e2e`, `test:e2e:built` scripts; IDs: AC-01, AC-02;
  paths: `frontend/package.json`; done: local run.
- [x] T004 — Default Playwright to `vite preview`, keep `E2E_DEV_SERVER=1`, support
  `E2E_HUB_BINARY`; IDs: AC-01, AC-02, AC-12; paths: `frontend/playwright.config.ts`;
  done: dev-server auth spec and binary automations spec pass.
- [x] T005 — Remove route warm-up fixture and e2e `server.warmup`; IDs: AC-03;
  paths: `frontend/e2e/support/fixtures.ts`, `frontend/vite.config.js`,
  `frontend/e2e/{auth,layout,panel}.spec.ts` (lazy-module matcher for both server modes);
  done: full suite.
- [x] T006 — Add cached dependency restore (`actions/cache`, key includes `.nvmrc` and the
  lockfile) and per-shard bundle/fixture builds; IDs: AC-05..AC-08;
  paths: `.github/workflows/ci.yml`; done: actionlint clean, paths reviewed. A shared
  `e2e-prepare` job was prototyped, found to serialize all shards, and removed.
- [x] T007 — Update `docs/ci.md` E2E sections; IDs: NH-04; done: review.
- [x] T008 — Update plan 10 status and improvement-plan index; IDs: NH-01; done: links.

## Handoff

- [x] T009 — `npm run type-check:e2e`, `npm run build:e2e`, `npm run lint`;
  IDs: AC-09; done: all pass (0 lint errors).
- [x] T010 — Full desktop Playwright run on the built bundle; IDs: AC-11, SC-01;
  done: desktop 226 passed + 9 skipped in 4.4 min (was 5.1 min on the dev server); mobile 235 passed in 4.8 min. Both rerun after the review fixes.
- [x] T011 — `actionlint` and a targeted `E2E_HUB_BINARY` automation run; IDs: AC-10, AC-12;
  done: actionlint v1.7.12 clean; `automations.spec.ts` + `home.spec.ts` 19/19 pass from
  `backend/e2e-hub.test` with `E2E_HUB_BINARY=./e2e-hub.test`.
- [x] T012 — Final diff review against the frontend rules; record timings and unrun checks;
  gate: NH-04/05; done: CI-only changes, no product source touched; CI shard timings remain
  unrun until a PR run.
