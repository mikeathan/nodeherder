# Plan: Automation operations polish, cleanup truth and accessibility

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-14
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

Observed paths:

- History recorder/store/engine: `backend/internal/automations/{run_history.go,run_history_store.go,engine.go,inventory.go}`.
- Controller/WS/API: `backend/internal/controllers/hub-controller.go`,
  `backend/internal/ws/eventhub.go`, `backend/internal/api/maintenance.go`,
  `backend/internal/hub.go`.
- Frontend: `frontend/src/types/automation.type.ts`,
  `frontend/src/domain/automation-history.ts`,
  `frontend/src/store/modules/{automation,ws}/index.ts`,
  `frontend/src/components/automations/AutomationList.vue`,
  `frontend/src/components/hub/settings/CleanupSection.vue`,
  `frontend/e2e/{automations,Settings,layout}.spec.ts`, `frontend/tools/server/{routes,ws,state}.mjs`.

Design:

1. `RunHistory`: add `AutomationRunSummary{Total,Failures,LastAt,LastOutcome,Generation,Recent}`
   (Recent bounded to compact real `{id,outcome,at}` entries) and `Summary(id)` scanning
   retained records under the lock; add `ClearAllSnapshot() AutomationHistoryClearResult`
   returning runs/automations/generations plus always-serialized `clearedThrough` watermark,
   incrementing generations for existing ids and persisting via existing reset; keep
   `ClearAll()` delegating for compatibility. Engine interface gains
   `ClearAllHistorySnapshot()`; `GetInventory` attaches `Run` when total > 0;
   `AutomationInventory.MarshalJSON` adds `run` only when non-nil.
2. Controller method `ClearAllAutomationHistory()` calls the engine and broadcasts
   `ws.AutomationHistoryCleared` (`{runs, automations, generations, clearedThrough}`) to
   converge open dialogs. API `NewClearAutomationHistoryHandler` and the additive protected
   `GET /api/automations/history/summary` (`NewAutomationHistorySummaryHandler`) in
   `maintenance.go` (tests in `maintenance_test.go`) return authoritative `{runs, automations}`
   totals across all retained records, including recipes omitted from the inventory; clear
   maps unavailable/nil to 503, persistence errors to bounded 500, and is rate-limited 1/10 s.
3. Frontend validation/domain: add guard/summary helpers in `domain/automation-history.ts`;
   strip `run` from recipe payloads (`contracts/automations.ts`); store run summaries
   separately with a bounded compact outcome ring built from real per-run IDs/outcomes
   returned additively in the inventory summary (no synthetic ordering; exact failures after
   cap eviction), update from live `automationRun` while closed, reconcile on snapshots, and
   process cleared snapshots/broadcasts even for closed views, retaining generation fencing
   across dialog close. Clear snapshots/events carry a `clearedThrough` run-id watermark
   (including zero) so a newer-generation run that races ahead survives.
   Malformed run frames (non-positive/non-integer IDs or negative generations) are rejected at
   ingress; live newer-generation runs advance fencing and invalidate stale open detail caches,
   with an open dialog reloading its snapshot;
   open clear reconciliation preserves closed-ring entries and never lowers the last-id
   fence. Inventory reconciliation is per-id and generation/watermark aware so a stale
   inventory snapshot cannot discard live summaries or resurrect cleared/higher-ID history.
   Reconnect reset clears summaries/rings/last-id fences for a new hub history epoch and
   resets inventory initialization so the loader re-requests automations/summaries;
   malformed or watermark-less clear-all frames, non-boolean `cleared` values and malformed
   snapshot generations are ignored rather than wiping local state or poisoning fencing.
   `automationHistoryCleared` WS event commits the clear-all mutation.
4. `AutomationList.vue`: compact failure/run indicator button with accessible label opens
   `AutomationHistoryDialog`; responsive styles reuse chips/tokens.
5. `CleanupSection.vue`: keep browser card; add Hub maintenance card with saved-run counts
   loaded from the hub summary endpoint (not derived from visible inventory), refreshed on
   live `automationRun`, clear-all, single-clear snapshots and committed inventory/delete
   mutations and before confirmation, with unmount request invalidation;
   confirmed `POST automations/history/clear`, inline success/error,
   loading/error/offline/busy states; replace roadmap note with `RouterLink`s to Storage &
   retention and Logs & diagnostics.
   Update Node mock route/state for summary and clear-all parity; keep clear enabled when the
   summary cannot load so an operator can still request a hub-side clear.
6. Accessibility: add `@axe-core/playwright` devDependency; add desktop-only axe scan in
   `e2e/layout.spec.ts` over main routes, failing only on serious/critical violations;
   triage/fix findings and record any justified exclusions.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 117 scenarios and Q-01/02 before edits | PASS | PASS |
| NH-02 | No automation execution/timing changes; clearing history is observational only | PASS | PASS (execution tests unchanged) |
| NH-03 | Clear-all protected/rate-limited; summary/response contain counts/timestamps only; no new public route or scope | PASS | PASS (handler/route auth tests) |
| NH-04 | Existing recorder/controller/API/WS/Vuex boundaries; additive fields/route/event documented | PASS | PASS (OpenAPI/WS catalogue/mocks updated) |
| NH-05 | RunHistory/API/controller tests, Jest, Playwright automations/settings/layout/axe, commands recorded | PASS | PASS (commands below) |
| NH-06 | Clear-all scope explained, confirmed and count-confirmed; records cleared via existing persistence reset; no automation state changes | PASS | PASS (round-trip reset + browser flow) |
| BE-01 | Engine/controller own rules; API validates auth/limit and delegates; store tests isolated | PASS | PASS |
| BE-03 | Summary/clear under RunHistory mutex; broadcast after unlock/flush; race tests on automations/controllers/api/ws | PASS | PASS (`-race` affected packages) |
| BE-04 | No storage schema change; reset preserves monotonic next-id; clear metadata tested | PASS | PASS (persistent reset test) |
| BE-05 | Route auth/response/errors documented in OpenAPI/README/WS catalogue | PASS | PASS |
| FE-01 | Vuex automation module/composable patterns preserved; no new transport duplication | PASS | PASS |
| FE-02 | Types/guards/contracts updated; Node mock updated for new route/event | PASS | PASS |
| FE-03 | Requested vs confirmed state shown; offline/busy/error/success states specified; no optimistic clear | PASS | PASS (browser cleanup flow) |
| FE-04 | Accessible button/dialog names, keyboard focus, mobile no-overflow; axe serious/critical clean | PASS | PASS (axe serial/critical scan clean; desktop/mobile Playwright) |
| FE-05 | No secrets/household data added to bundles/storage/logs; summary counts only | PASS | PASS |

## Contracts, data, rollout

- Additive `run` field on automation inventory (bounded counts plus compact `generation`
  and real `recent` ids/outcomes/timestamps capped at 100); additive protected
  `GET /api/automations/history/summary` and `POST /api/automations/history/clear`, plus
  `automationHistoryCleared` WS event. Clear snapshot events always serialize numeric
  `clearedThrough` (including 0; generations already additive); existing history load/clear
  shapes remain compatible additive fields.
- No schema migration; clear-all uses the existing reset path and writes next-id metadata.
- Version: PR already carries its single MINOR bump (`3.8.0`, spec 114).
- Rollback: revert UI/store/route/event; persisted data remains compatible (reset writes
  empty entries).

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01/AC-01..03 | `internal/automations/{run_history,engine,inventory}.go` | `TestRunHistorySummaryAndClearAllSnapshot`, `TestEngineInventoryIncludesBoundedRunSummary`, persistent reset tests | PASS |
| FR-02/AC-04,05 | `controllers/hub-controller.go`, `api/maintenance.go`, `hub.go`, `ws/eventhub.go` | `TestClearAutomationHistoryReturnsCounts`, `TestClearAutomationHistoryRateLimitsAndBoundsErrors`, `TestAutomationHistorySummaryReturnsAuthoritativeCounts`, `TestEngineHistoryTotalsIncludeOmittedRecipes`, `TestHubControllerClearAllAutomationHistoryBroadcasts`, `TestClearAutomationHistoryRouteRequiresAuthentication`; race suite | PASS |
| FR-02/03/AC-06 | frontend automation store/types/domain, `CleanupSection.vue`, Node mock | Jest store/domain tests (187 suites/1301 tests); closed-view clear/fencing, reconnect reset, malformed-clear ignore, live generation stale-inventory rejection, open-clear ring/watermark preservation, clear-watermark race, exact cap summaries, authoritative summary refresh; Playwright cleanup flow with authoritative summary intercept desktop+mobile | PASS |
| FR-04/AC-07,08 | `e2e/layout.spec.ts`, `package.json` | desktop axe scan clean for serious/critical across all main routes + all 10 settings sections; Playwright layout/DevicesLens/DeviceDashboard/panel/Settings desktop; mobile automations/Settings/DevicesLens; lint/type-check/build | PASS |
| NFR-01..02, SC-01 | all above | full checks recorded below | PASS |

Commands actually run:

- Backend (`backend/`): `go test ./internal/automations/... ./internal/api/... ./internal/controllers/... ./internal/ws/... -count=1`; `go test -race ./internal/automations/... ./internal/controllers/... ./internal/api/... ./internal/ws/... -count=1`; `go vet` and targeted `go build` — PASS.
- Frontend (`frontend/`, Node 24 Docker): `npm test -- --runInBand` — 187 suites / 1301 tests PASS; `npm run lint` — 0 errors (116 pre-existing warnings); `npm run type-check:e2e`, `npm run build`, `npm run build:e2e` — PASS.
- Playwright desktop: `automations.spec.ts`, `Settings.spec.ts`, `DevicesLens.spec.ts`, `DeviceDashboard.spec.ts`, `panel.spec.ts`, `PanelButton.spec.ts`, `PanelDeviceSheet.spec.ts`, `layout.spec.ts` — all PASS; post-review affected rerun `automations.spec.ts`+`Settings.spec.ts` desktop 16 passed / mobile 9 passed.
- Full desktop/mobile matrix and OpenAPI lint are recorded in spec 120 plan/tasks; live deployment scrape remains UNRUN.

## Debt, risks, exceptions

- Axe checks exclude third-party/canvas internals only if triaged and documented; no
  exemption for serious/critical issues in project markup.
- Full WCAG/mobile axe remains outside FEUI-08 scope.
