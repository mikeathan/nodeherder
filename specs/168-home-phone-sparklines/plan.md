# Plan: Show Quiet card sparklines on phone Home

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md) | Status: Complete (local checks; maintainer review pending) | Updated: 2026-12-31
Constitutions: parent 1.0.0; frontend 1.0.0

## Design

- `frontend/src/components/home/QuietSectionCards.vue`: remove the phone-only `chartEnabled`
  prop and `.q-chart { display: none; }` phone rule; keep all grid/column/touch overrides.
- `frontend/src/components/home/QuietReadingCard.vue`: remove the now-unused `chartEnabled`
  prop/gate; existing sparkline rendering bases remain unchanged.
- `frontend/e2e/home.spec.ts`: update phone layout test to expect eligible charts/requests and
  row-height growth while preserving two-column compact widths and 320 px containment; update
  Option 1 phone section to assert charts/requests instead of zero.
- `frontend/package.json`: MINOR bump to `3.42.0`; add spec 168 evidence.
- No backend, history contract, cache, or persistence changes.

## Constitution Check

| Rule | Evidence | Before impl | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks record approved phone chart change. | PASS | PASS |
| NH-02 | Presentation/history only; commands/state semantics unchanged. | PASS | PASS |
| NH-03 | No new network/auth/persistence; existing bounded history reads. | PASS | PASS |
| NH-04 | No contracts/storage changes. | PASS | PASS |
| NH-05 | Browser tests + focused Jest/lint/build/type-check/e2e/axe executed and recorded in tasks.md. | PASS | PASS |
| NH-06 | Existing empty/failed history value-only behavior; no fake charts. | PASS | PASS |
| FE-01..05 | Existing composable/component patterns, hidden-tab gates and accessibles remain. | PASS | PASS |

## Verification

Focused Jest, lint, build, `build:e2e`, `type-check:e2e`, desktop/mobile `home.spec.ts` +
`EntityTile.spec.ts`; record actual results in tasks.md.
