# Plan: Home card footer age, cleaner group headers and binary readouts

Spec: [spec.md](spec.md) | Tasks: [tasks.md](tasks.md) | Status: Complete (local checks; maintainer review pending) | Updated: 2026-12-31
Constitutions: parent 1.0.0; frontend 1.0.0

## Context and design

- `frontend/src/components/home/QuietReadingCard.vue`: move the existing `showAge` element out of
  `.q-head` into a `.q-foot` line after the chart/row; style only with muted text/clock icon,
  no pill. Remove the `q-alert-action` button and its CSS; keep `isAlert` tone/cue/aria and the
  existing card click. No padding, font, grid or control changes.
- `frontend/src/components/home/QuietSections.vue`: delete stale-count state/imports and the
  `.q-section-right` markup/CSS (stale badge + chevron). Keep header layout, heading/count and the
  existing overlay Focus trigger.
- `frontend/src/domain/exposes.ts`: update `BINARY_WORDS` for Smoke (`Detected`/`Clear`), add Gas
  (`Detected`/`Clear`) and Water leak alarm (`Leak`/`Dry`). Existing unknown handling stays.
- Tests/docs: update `exposes.test.ts`, `EntityTile.spec.ts`, `home.spec.ts`; keep all other mock
  layout untouched and remove only the assertions tied to removed elements. Add binary-state
  assertions for water leak Leak and no `Open` action.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks capture the three approved changes and exclusions. | PASS | PASS |
| NH-02 | Device commands, toggles, alert semantics and state rules unchanged; only display copy/UI. | PASS | PASS |
| NH-03 | No network/auth/persistence changes. | PASS | PASS |
| NH-04 | No contract/storage changes; binary labels stay in domain formatter. | PASS | PASS |
| NH-05 | Unit + desktop/mobile Playwright + axe/lint/build/type-check planned. | PASS | PASS |
| NH-06 | Missing/unknown states never become ok; stale values remain last-known with explicit label. | PASS | PASS |
| FE-01 | Existing components/domain ownership only. | PASS | PASS |
| FE-02 | No payload shape changes. | PASS | PASS |
| FE-03 | Fresh/stale/offline distinctions unchanged; history/ring gating untouched. | PASS | PASS |
| FE-04 | Footer text + clock (not color alone), accessible Stale label kept; header trigger stays keyboard accessible. | PASS | PASS |
| FE-05 | No sensitive/persistence changes. | PASS | PASS |

## Contracts, data, rollout

None. Frontend-only display/copy cleanup; rollback is revert. This cleanup alone would use the
normal patch increment, while the bundled spec 167 user-visible Humidity/CO₂ sparklines require
the branch MINOR bump (`3.41.0`).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01/AC-02 | `QuietReadingCard.vue`, `EntityTile.spec.ts`, `home.spec.ts` | Footer placement/no header chip/fresh-card no footer; contrast/axe | PASS: EntityTile + Option 1 tests; axe route checks |
| AC-03 | `QuietSections.vue`, `home.spec.ts` | No stale badge/chevron; header click/keyboard Focus | PASS: Option 1 asserts no badge/hint and header Focus click/keyboard |
| AC-04/AC-05 | `exposes.ts`, `QuietReadingCard.vue`, unit + e2e | Binary label table; active water leak shows Leak, no Open button | PASS: exposes test 13 semantics; Option 1 water leak Leak/no action/not clipped |
| NFR-01 | above | lint/build/type-check/build:e2e + affected desktop/mobile Playwright + axe routes | PASS: see tasks.md evidence; full suites/physical soak unrun |

## Debt, risks, exceptions

- Existing card footer adds one compact line to stale cards only; fresh cards and row spans are
  unchanged, while auto grid rows can grow to fit the footer (accepted and covered by geometry
  assertions). No approved exceptions.
- `Open` removal drops a visible button but preserves whole-card click and `aria-label` details;
  update tests/accessibility checks accordingly.
