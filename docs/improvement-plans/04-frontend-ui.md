# Plan: Frontend and UI

Status: Draft; FEUI-01 implemented by [spec 075](../../specs/075-security-backend-hardening/spec.md); FEUI-04 implemented with [spec 081](../../specs/081-ci-supply-chain-and-coverage/spec.md); FEUI-06 by [spec 110](../../specs/110-panel-kiosk/spec.md) (local checks; maintainer review pending); FEUI-07 by [spec 092](../../specs/092-hub-settings-and-perf-hygiene/spec.md); FEUI-08 by [spec 117](../../specs/117-automation-operations-and-accessibility/spec.md), and FEUI-10 global search by [spec 136](../../specs/136-global-search-command-palette/spec.md) (local checks; maintainer review pending); FEUI-10 system health by [spec 082](../../specs/082-system-health/spec.md); bulk device actions remain open; follow-up review 2026-12-26 added FEUI-11…19 (planning only) | Updated: 2026-12-26
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Frontend/UI (FEUI)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Make the UI recover by itself, tell the user when a command was not sent, remove dead weight, and
improve wall-panel and accessibility behaviour, within FE-01…FE-05.

## Current behaviour (verified unless marked)

- WS reconnect gives up after `maxRetries = 10` (backoff 1,2,4…30 s ≈ 3 min) and sets
  `disconnected` ([store/modules/ws/index.ts:15,34-46](../../frontend/src/store/modules/ws/index.ts)).
  Afterwards only `online`, `focus`, `visibilitychange` or a manual Retry reconnect
  ([composables/useHubConnection.ts:116-121](../../frontend/src/composables/useHubConnection.ts),
  [components/shell/ConnectionStatus.vue:44](../../frontend/src/components/shell/ConnectionStatus.vue),
  [StatusBanners.vue:36](../../frontend/src/components/shell/StatusBanners.vue)). A wall panel receives none of those
  events. Spec 074 left reconnect policy out of scope.
- `sendMessage` drops the frame with `console.error` when the socket is not open (ws/index.ts:199); the user is not told.
- `operationFailed` has no correlation and is shown on every tab (see PERF-01).
- Dead code: `components/device/LastSeen.vue` has no importers; it is the only user of
  `modules/time-elapsed.js`, the only user of `moment`, `moment-timezone` and `timeago.js`.
- Dependencies: tooling packages in `dependencies` (`express`, `express-ws`, `cors` for the mock server,
  `eslint-plugin-import`); unused `@vue/babel-plugin-jsx`, `@types/vue` (v1 stub), `vue-class-component`
  (Vue-2-era beta), `@popperjs/core`; legacy `eslintConfig` block beside `eslint.config.js`
  ([package.json:83,112](../../frontend/package.json)). `dotenv` and `serve` are used by `npm start` (keep).
  `primeflex` is used (CSS import) but deprecated upstream; `@primevue/themes` naming (*needs check* vs PrimeVue version).
- Panel: no Screen Wake Lock; manifest has only an SVG icon marked `any maskable`
  ([public/manifest.webmanifest](../../frontend/public/manifest.webmanifest)); no service worker.
- No i18n; formatting assumes en-GB/Europe/London.
- Accessibility: broad `aria-*` use (417 occurrences) and few clickable non-buttons (4); no automated axe checks.

## Workstreams

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| FEUI-01 | Reconnect without a retry ceiling (capped backoff + jitter + periodic probe) | H | S | — |
| FEUI-02 | Visible feedback for commands that could not be sent | M | S | — |
| FEUI-03 | Remove `LastSeen.vue`/`time-elapsed.js` and their libraries | L | S | — |
| FEUI-04 | Dependency hygiene and ESLint config cleanup | L | S | — |
| FEUI-05 | Correlated request handling in the WS store | M | M | PERF-01 |
| FEUI-06 | Panel/kiosk: wake lock, exit lock, PNG/maskable icons, offline shell | M | M | — |
| FEUI-07 | Hub timezone and locale-aware formatting | M | M | BEC-06 |
| FEUI-08 | Automated accessibility checks (axe) on main routes | M | S | E2E-02 |
| FEUI-09 | ADR: Vuex→Pinia and Jest→Vitest evaluation (decision only) | L | S | — |
| FEUI-10 | UX additions: System health page, global search, bulk device actions | M | M–L | FEAT-01 |

## Design

**FEUI-01.** Remove the terminal `disconnected` transition from automatic retry: keep exponential backoff
capped at 30 s with ±20 % jitter, continue indefinitely while authenticated; status pill shows
"Reconnecting (attempt n)". After 10 attempts slow to 60 s and also probe `GET /api/auth/me` so an
expired session routes to sign-in instead of looping (FE-03 offline/reconnect behaviour). Keep the
manual Retry. Tests use fake timers (Jest) and the existing `useHubConnection` tests.

**FEUI-02.** `emit` returns a result; when the socket is not open, commands (`deviceSetValue` etc.)
show an error toast "Not connected — not sent" and clear the pending-command state (NH-02: no queued
replay, so no surprise actuation after reconnect). Read-only requests (loads) are re-issued on
reconnect by the existing snapshot path.

**FEUI-03.** Delete the two files and `moment`, `moment-timezone`, `timeago.js`. If relative time is
needed later, use `Intl.RelativeTimeFormat` with `composables/useClock.ts` (`useNow`) — one shared ticker.

**FEUI-04.** Move mock-server packages to `devDependencies`; remove unused packages; delete the
`eslintConfig` block. Verify with `npm ci`, `npm run build`, `npm run test-server` and the Docker build.
Evaluate `primeflex` replacement separately (utility classes are widely used; *needs check* of count).

**FEUI-05.** Implements the browser side of PERF-01: pending-request map keyed by `id`, per-request
timeout, rejection on disconnect, results routed to the caller; existing Vuex actions keep their
signatures (FE-01).

**FEUI-06.** `navigator.wakeLock.request('screen')` while panel mode is visible, re-acquired on
`visibilitychange`, with a setting to disable; optional PIN/long-press to exit panel mode;
192/512 PNG icons + separate maskable icon + `apple-touch-icon`; minimal service worker caching the
app shell (no API responses — household data must not be persisted, FE-05).

**FEUI-07.** Read `hub.timezone` from app config; centralise `Intl.DateTimeFormat` creation in
`domain/history/format.ts`-style helpers with zone + browser locale; units already go through
`utils/units.ts`. Full i18n (`vue-i18n`) only if a second language is requested — record as a decision.

**FEUI-08.** Add `@axe-core/playwright` checks for the main routes in `layout.spec.ts` (desktop only),
failing on serious/critical violations; triage existing violations first.

**FEUI-09.** ADR comparing staying on Vuex/Jest vs Pinia/Vitest: migration cost (12 store modules,
177 test files), risk, benefits (types, ESM, speed). FE-01 and the vue-engineer rules require this
decision before any migration; no migration is planned here.

**FEUI-10.** System health page fed by FEAT-01; global search (devices, automations, settings) as a
command palette (global search implemented locally by [spec 136](../../specs/136-global-search-command-palette/spec.md),
including integrations; bulk actions remain open); bulk enable/disable/assign-area in the Devices lens.
Each is its own spec with FE-04 keyboard/viewport verification.

### Follow-up review (2026-12-26)

Read-only review of the current v3.27.1 tree after specs 121–148. The original
programme workstreams above are unchanged; these candidates are new workstreams.
Each behaviour-changing candidate still needs its own spec/plan/tasks (NH-01).

| ID | Workstream | Sev | Effort | Depends |
| --- | --- | --- | --- | --- |
| FEUI-10 (open) | Bulk device actions in the Devices lens (existing workstream; still absent) | M | M–L | — |
| FEUI-11 | Cross-signal "Needs a look" verdict and ranked list | M | M | spec 115/117/134/082 |
| FEUI-12 | Actionable failed-automation notifications | M | S | FEUI-11 |
| FEUI-13 | Automation search across flows and status filters | M | S | — |
| FEUI-14 | Related automations on the device page | M | M | FEUI-13, FEAT-13 |
| FEUI-15 | Unified Add device onboarding (Zigbee + ESPHome) | M | M | — |
| FEUI-16 | Configurable Panel night window | L | S | — |
| FEUI-17 | Per-area health summary on Home | L | S | FEUI-11 |
| FEUI-18 | Command palette actions | M | M | — |
| FEUI-19 | Assistant stop/cancel and conversation search | L | S | — |

**Evidence (verified 2026-12-26).**

- **FEUI-10:** `components/home/DevicesLens.vue` has search/filter/sort/layout but no
  selection; `components/device/DeviceActions.vue` is per-row. Device settings already
  support `disabled` and `metricsEnabled` (`DeviceConfigurationSettings.vue`). A bulk
  flow needs count-aware confirmation, clear partial-failure feedback and no queued
  commands while offline.
- **FEUI-11:** `domain/overview.ts` ranks device issues only; `components/home/HomeAttention.vue`
  can show "Everything looks fine" while `components/overview/NotificationDigest.vue`
  contains a failed automation or `ConnectionsPage.vue` shows an integration needing
  attention; system health is only in `SystemHealthIndicator`/Settings. Unify the
  verdict/list by reading existing summaries (automation run failures already in the
  inventory/run-history summary, integration attention from the loaded board,
  `hub/systemHealth`) without adding polling, and keep device ranking primary.
- **FEUI-12:** `store/modules/ws/index.ts` creates the failed-run inbox item but points
  its action at the generic `RouteName.Viewer` list; a failed automation should open
  that automation's editor/history with a fallback when the recipe no longer exists.
- **FEUI-13:** `components/automations/AutomationList.vue` searches only
  `friendlyname` and `description`; add matching over rendered WHEN/THEN device and
  trigger names plus status filters (unready, failed history, enabled/disabled) while
  preserving the existing `?view=` contract and URL state.
- **FEUI-14:** `components/device/DevicePage.vue` tabs are Controls/Presence/History/
  Settings/About (`domain/devices/page.ts`); `DeviceActions.vue` only has bridge
  actions. Show the device's automation and last run (today one automation per device
  ID; FEAT-13 makes this a list) with Edit/Create links and empty state.
- **FEUI-15:** Zigbee `Permit join` lives in `NavSidebar.vue` footer and the banner;
  ESPHome add lives under Settings → Devices → ESPHome devices
  (`ESPHomeDevicesSection.vue`); `DevicesLens.vue` empty state only mentions pairing
  and has no CTA. Add a unified additive entry point/empty-state flow covering both
  existing paths and discovery status; keep the decluttered devices toolbar (spec 144).
- **FEUI-16:** `components/panel/PanelMode.vue` hard-codes night start/end at 22:30 and
  06:30 while ambient-light night triggering and night essentials are configurable
  (`PanelEssentialsDialog.vue`, `usePanelAmbient.ts`, `usePanelKiosk.ts`). Expose the
  night window with the current values as defaults in Panel settings.
- **FEUI-17:** `components/home/AreaCard.vue` renders only the title, tiles and edit
  actions; it has no per-area problem summary. Derive a compact count/label from the
  devices actually shown in that area (cards/placements, not unplaced group devices)
  and link to the filtered devices lens; status must not depend on colour alone.
- **FEUI-18:** The header button is labelled "Command palette" but
  `domain/global-search.ts`/`composables/useGlobalSearch.ts` only return navigation
  candidates for devices, automations, integrations and settings. Add an Actions group
  for safe existing operations (open Panel, start/stop Permit join with confirmation,
  create automation, run an eligible automation, open settings sections) with existing
  permissions/confirmations, truthful command feedback and no queued actions offline.
- **FEUI-19:** `composables/useAssistant.ts` has request cancellation plumbing but the
  composer is disabled while loading with no stop control; `HistoryList.vue` has no
  search/rename. Add stop/cancel for an in-flight request (verify backend cancellation
  semantics) and local conversation filtering; renaming needs its own conversation
  metadata API decision and is out of immediate scope.

**Follow-up design checks.** These are candidate directions, not approved specs.
FEUI-11/12/14/18 only read existing hub/automation/run-history state and must not widen
automation execution or device commands (NH-02/spec 068); FEUI-15 reuses existing
pairing/ESPHome endpoints and must show failure/retry states; FEUI-16 stays a
browser-local Panel preference; FEUI-17 reads existing device presentation truth;
FEUI-18 actions must not queue when disconnected and must explain/confirm scope
(FE-03/FE-04); FEUI-19 cancellation must not claim server rollback unless the backend
supports it. Every picked-up item needs its own FE-04 desktop/mobile keyboard/axe
checks and NH-05 traceability before implementation; no implementation or approval is
recorded here. `FEAT-12` (Power consumption overview) is the selected follow-up and is
recorded in [plan 09](09-features.md#follow-up-review-2026-12-26) /
[spec 149](../../specs/149-power-consumption-overview/spec.md).

## Constitution check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Specs for FEUI-01/02/05/06/07/10; FEUI-03/04 lightweight | PASS (plan) | pending |
| NH-02 | FEUI-02 refuses to queue commands; confirmation semantics unchanged | PASS (design) | pending |
| NH-03 | Service worker never caches API data; kiosk lock is local UI only | PASS (design) | pending |
| NH-04 | WS request contract shared with PERF-01; FEUI-09 ADR | PASS (design) | pending |
| NH-05 | Jest + Playwright coverage listed below | PASS (design) | pending |
| NH-06 | Reconnect is bounded in rate, unbounded in time; failures visible | PASS (design) | pending |
| FE-01 | Changes stay in Vuex modules/composables | PASS (design) | pending |
| FE-02 | Envelope types in `src/contracts`; mock updated | PASS (design) | pending |
| FE-03 | Offline/reconnect/error states specified per workstream | PASS (design) | pending |
| FE-04 | Axe checks, keyboard paths for new UI, mobile/desktop widths | PASS (design) | pending |
| FE-05 | No household data in service-worker caches or storage | PASS (design) | pending |

## Contracts, data, rollout

No backend contract change except via PERF-01. Dependency removals verified by build + Docker image build.

## Traceability and verification

| IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FEUI-01 | store/modules/ws, composables/useHubConnection.ts | `src/__tests__/store/modules/ws/index.test.ts`: >10 failures keeps retrying; `useHubConnection.test.ts`; `e2e/StatusBanners.spec.ts` | pending |
| FEUI-02 | store/modules/ws, domain/commands.ts | unit test for closed socket; e2e toggle while hub stopped | pending |
| FEUI-03/04 | package.json, src/modules, src/components/device | `npm ci`, `npm run lint`, `npm run build`, container build | PASS (spec 081): test-only packages moved to devDependencies, unused packages removed, legacy eslintConfig deleted; `npm ci`, lint, Jest and build green |
| FEUI-06 | components/panel, public/ | `e2e/panel.spec.ts` (wake-lock stub), manual tablet check | pending |
| FEUI-07 | domain formatting helpers | Jest with `TZ` variations | PASS by spec 092: history calendar boundaries, daily buckets, custom ranges, panel/spatial/status clocks, chart ticks and console formatting use `hub.timezone` with browser fallback; non-hub browser zone covered by Playwright. |
| FEUI-08 | e2e/layout.spec.ts | axe report clean for serious/critical | PASS by spec 117: desktop scan over all main routes and key settings sections is clean for serious/critical violations; fixed shared contrast tokens, nav/settings active states, device/panel accessible names and appearance custom-accent ARIA. |

Commands: `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`,
`npm run test:e2e -- --project=desktop` (+ `--project=mobile` for FEUI-06/08 layout work).
