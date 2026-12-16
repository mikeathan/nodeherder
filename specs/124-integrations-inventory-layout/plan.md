# Plan: Integrations inventory layout and two-step setup

Spec: [spec.md](spec.md) | Status: Implemented (local checks passed; maintainer review pending) | Author: NodeHerder contributors | Updated: 2026-12-16
Constitutions: parent proposed 1.0.0; frontend proposed 1.0.0

## Context and design

Current page ownership:
- `frontend/src/components/integrations/connections/ConnectionsPage.vue` owns page header/actions, filters, empty/error feedback, layout save/cancel/hide/restore and the board.
- `ConnectionBoard.vue` groups filtered entries by integration type and renders `IntegrationEntry.vue`.
- `IntegrationEntry.vue` renders a card with widget summary, schedule, `IntegrationStatus` and actions.
- `ConnectionCatalogDialog.vue` + `IntegrationCatalog.vue` own catalog discovery/provider choice and currently also list hidden integrations.
- `useConnectionBoardLayout.ts` owns the draft and save/restore calls; `connection-board.ts` owns reconcile/move/status/search.
- `UiDialog.vue` owns modal focus trapping/close; it has no optional back action yet.

Design from the approved mock:
1. Add display-only domain helpers in `domain/integrations/connection-board.ts`: `connectionEntryState()` (disabled > error > pending > stale > ready), derive coarse `connectionEntryStatus()` from it, and add a deterministic attention-detail helper. Expand `connectionMatchesQuery()` to include catalogue provider display names. Add/update domain tests.
2. Add optional draft unhide (`show`) to `useConnectionBoardLayout.ts` so Hidden restore updates a draft during edit mode; normal-mode restore keeps the existing immediate save. Extend composable tests.
3. Rework `ConnectionsPage.vue`:
   - Header subtitle from visible counts; attention section with Review; edit note; actions remain page-owned.
   - Containerized split layout (`container-type: inline-size` on page root): desktop type rail with counts/attention markers + Hidden control; inventory pane with desktop search/status chips and meta, mobile search/Type+Status selects/Hidden button (shown by container query at `<= 900px`).
   - Hidden panel with Show on page; hidden-only/no-results/no-integrations empty states; keep existing ConnectionFeedback/catalog availability error.
   - Pass filtered entries to `ConnectionBoard`; handle clear filters, filter counts and type filter reset when a type disappears.
   - Wire mobile select/status/hidden controls to the same reactive state; keep keyboard/focus behavior and `data-board-*` edit action focus hooks.
4. Rework `ConnectionBoard.vue` to render the inventory table: visual column header, type group rows and `IntegrationEntry` rows, no collapse state; emits unchanged.
5. Rework `IntegrationEntry.vue` to render an inventory row/card: name/link, provider/postcode subtitle (with type label shown only in narrow layout unless type-filtered), result row + schedule, status pill with icon+text, optional error reason and checked label, consistent settings/refresh/retry/check-status actions, edit-mode move/Hide actions. Use `connectionEntryState()` for labels/tones; preserve destination link behavior and continuous/disabled action rules.
6. Add optional back affordance to `UiDialog.vue` (`backLabel`, `back` emit); update `ConnectionCatalogDialog.vue` to own selected type, change title to `<Type> · choose a provider`, reset on close, and pass selection into `IntegrationCatalog.vue`; remove hidden props/restore from dialog/catalog.
7. Rework `IntegrationCatalog.vue` into the two-step flow: step 1 search + type card grid; step 2 search + provider rows (metadata, Unavailable disabled label, Set up, Configure operations for non-local); `IntegrationTypeCard.vue` becomes a plain selection action without pressed/selected styling. Keep Reload providers footer and existing catalog error/empty copy.
8. Put responsive layout/table/row styling in the owning components using shared `--nh-*` tokens and the page container query; keep light/dark tokens unchanged. Avoid new dependencies or contracts.
9. Update `frontend/e2e/ConnectionsPage.spec.ts` and `frontend/e2e/support/ui.ts` where selectors/flows intentionally changed, and add browser assertions for new mobile/filter/hidden/two-step behavior. Record any discovered follow-up in this plan.

Alternatives considered: keep card grid with CSS-only restyle (rejected: approved direction is Option C inventory), add a new UI library/table dependency (rejected: no need and governance cost), change backend board DTO or add relative timestamps (rejected: display-only change can derive from existing widget/instance state).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | This spec defines outcomes/ACs before code; mock linked | PASS (planning) | PASS after checks |
| NH-02 | No device/automation/command semantics changed; status is display-only | PASS (design) | PASS after diff review |
| NH-03 | No new routes/credentials/storage; existing auth and API helpers reused | PASS (design) | PASS after diff review |
| NH-04 | No HTTP/WS/MQTT/MCP/storage schema change; existing boundaries retained | PASS (design) | PASS after type/lint/build |
| NH-05 | Each FR/AC maps to unit/domain/E2E/check evidence below | PASS (planned mapping) | PASS with actual results |
| NH-06 | Existing persistence/error recovery retained; no data migration; no destructive change | PASS (design) | PASS after layout tests |
| FE-01 | Presentation stays in components; state remains in existing composables/store | PASS (design) | PASS after diff review |
| FE-02 | No contract change; existing types/parsers untouched | PASS (design) | PASS after build/tests |
| FE-03 | Busy/error states remain visible; draft saved/cancelled distinctly; no duplicated command semantics | PASS (design) | PASS after E2E |
| FE-04 | Keyboard labels, focus rings, icon+text status, 44px narrow controls, container responsive layout | PASS (design) | PASS after browser checks |
| FE-05 | No secrets/household data; icon-only buttons retain labels; no raw HTML injection | PASS (design) | PASS after review |

## Contracts, data, rollout

No HTTP/WS/MQTT/MCP contract, configuration, persistence schema or migration changes. Existing board PUT/read payloads and restore calls are reused. Rollout is frontend-only; rollback reverts the UI components/styles/tests and leaves saved board data valid.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01 / AC-01–03 | `domain/integrations/connection-board.ts`, `ConnectionsPage.vue` | Domain unit tests + Connections E2E (`page summary...`) | Pass: Jest 187/187 suites; E2E desktop 31/31 in ConnectionsPage |
| FR-02 / AC-04–07 | `ConnectionsPage.vue`, `ConnectionBoard.vue`, `IntegrationEntry.vue` | E2E desktop board/refresh/open/edit checks | Pass: full desktop E2E 288 passed, 9 skipped (slow/quarantine) |
| FR-03 / AC-08–10 | `ConnectionsPage.vue`, `ConnectionBoard.vue`, `IntegrationEntry.vue` | E2E mobile viewport/overflow checks; narrow layouts 320/390/736 | Pass: full mobile E2E 113 passed; no overflow/44 px checks in ConnectionsPage |
| FR-04 / AC-11–14 | `connection-board.ts`, `ConnectionsPage.vue` | Domain search test + E2E search/empty/hidden-only | Pass: `connection-board.test.ts` and page summary/mobile/hidden flows |
| FR-05 / AC-15–18 | `useConnectionBoardLayout.ts`, `ConnectionsPage.vue` | Composable tests + E2E hide/save/cancel/restore/conflict | Pass: `useConnectionBoardLayout.test.ts`; ConnectionsPage desktop/mobile |
| FR-06 / AC-19–22 | `UiDialog.vue`, `ConnectionCatalogDialog.vue`, `IntegrationCatalog.vue`, `IntegrationTypeCard.vue` | E2E catalog setup/back/hidden-absence + type-check | Pass: `add integration uses type then provider steps`; desktop/mobile suites; `npm run type-check:e2e` passed |
| FR-07 / NFR-01–02 / SC-01 | All changed files | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, `npm run test:e2e:desktop`, `npm run test:e2e:mobile` (Node v24.24.0) | Pass: 1317 Jest tests, lint 0 errors/116 pre-existing warnings, build passed, E2E desktop 288 passed/9 skipped, mobile 113 passed |

## Debt, risks, exceptions

- Checked timestamps remain capability `checked` strings rather than relative ages; no new freshness model in scope.
- E2E selectors changed from card classes to inventory classes; `ui.integrations` helpers and `ConnectionsPage.spec.ts` were updated and full desktop/mobile suites passed.
- No exceptions or unapproved rule departures identified.

## Completion

Acceptance evidence is recorded in the traceability table above. Documentation links the approved design mock; provider/board contracts are unchanged. Version bumped MINOR from `3.9.0` to `3.10.0` in `frontend/package.json` and lockfile for the user-visible inventory redesign. Final self-review found no blocking findings; the pre-existing lint warnings (116, 0 errors) remain outside this change. Maintainer review/approval is still required before merge.
