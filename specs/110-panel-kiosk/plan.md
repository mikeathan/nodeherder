# Plan: Panel kiosk controls

Spec: [spec.md](spec.md) | Status: Implemented (local checks; maintainer review pending) | Author: engineering | Updated: 2026-12-10
Constitutions: parent 1.0.0 (proposed); frontend 1.0.0 (proposed); backend N/A (no backend change)

## Context and design

Panel mode already owns one browser-local preference store (`usePanelEssentials`) and a
night/ambient preference. Kiosk settings follow the same pattern so the panel and its
dialog observe one value.

Design:

1. **Domain** (`frontend/src/domain/panel-kiosk.ts`): parse/validate stored settings,
   accept 4–8 digit PINs, hash with SubtleCrypto SHA-256 when available and a small
   FNV-1a fallback otherwise, and verify with a constant-time string comparison. The
   digest is prefixed (`sha256:`/`fnv:`) so verification uses the same algorithm.
2. **Composables**: `usePanelKiosk` persists `{ wakeLock, exitPinHash }` through
   `safeStorage`; `useWakeLock` owns request/release, visibility re-acquisition and
   unmount cleanup. Both swallow unsupported/rejected browser APIs.
3. **UI**: `PanelKioskDialog` (wake-lock toggle, set/replace/remove PIN) and
   `PanelExitDialog` (PIN prompt with inline error) use the existing accessible
   `UiDialog`. Panel mode adds a lock button and routes both exit affordances through
   `requestExit`.
4. **Assets**: generate 192/512 PNG icons and a 512 maskable icon from the existing
   `nodeherder.svg` geometry; update the manifest and Apple touch icon.
5. **Offline shell** (`frontend/public/sw.js`): precache the shell, network-first for
   navigations with cached fallback, cache-first for other same-origin static assets,
   and explicitly bypass `/api/`, `/ws` and `/__`. Register only in production and in
   e2e with `?sw=1` (`frontend/src/utils/service-worker.ts`).

Alternatives considered:

- Extend `PanelEssentialsDialog` with kiosk fields. Rejected: essentials are content
  choices; kiosk settings affect the whole view and need their own accessible labels.
- Add a PWA build plugin. Rejected: a ~40-line runtime cache is enough for the shell
  and avoids a new build dependency and precache manifest.
- Store the PIN in plaintext. Rejected: a digest is cheap and avoids casual exposure.
- Enable the service worker in every e2e run. Rejected: cached bundles can race test
  navigation; the dedicated `?sw=1` test keeps the rest deterministic.

Versioning: FEAT-11 is a new user-visible capability → **MINOR** bump. The household
cleanup in spec 109 is a patch; the combined PR takes the MINOR bump (3.7.0).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec defines outcomes, exclusions and resolved Q1–Q3 | PASS (design) | pending |
| NH-02 | No device command, state, event or automation semantics change; wake lock/cache only affect presentation | PASS (design) | pending |
| NH-03 | SW bypasses API/WS/test routes and caches only static shell; PIN digest stays local; no household data cached | PASS (design) | pending |
| NH-04 | No API/WS/MQTT/MCP/persistence contract change; new browser-local preference is documented in the spec | PASS (design) | pending |
| NH-05 | Traceability below maps AC-01…AC-15 to unit, e2e or manual checks | PASS (design) | pending |
| NH-06 | No metrics/automation semantics change; cache is disposable and clearing site data restores defaults | PASS (design) | pending |
| FE-01/02 | Uses the existing panel store pattern and `safeStorage`; no new server state | PASS (design) | pending |
| FE-03 | Wake-lock and PIN failures are visible in the dialog; no silent retry of commands | PASS (design) | pending |
| FE-04 | UiDialog focus trap, labelled inputs, keyboard submit; desktop panel viewport retained | PASS (design) | pending |
| FE-05 | Only presentation settings stored; no device/household values in storage or cache | PASS (design) | pending |
| BE-01…05 | No backend source change | N/A | pending |

## Contracts, data, rollout

- New browser-local preference `nodeherder_panel_kiosk`; no migration needed (absent
  values default to wake lock on and no PIN).
- New service worker at `/sw.js`; production registration after mount. Rollback is
  removing the registration/SW and clearing the cache.
- Existing deployments need no configuration. HTTPS (spec 108) is recommended for the
  Wake Lock API; the panel degrades cleanly without it.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| AC-01…AC-04 | `useWakeLock.ts`, `PanelMode.vue` | Jest/Playwright wake-lock stub; release on exit; unsupported path review | PASS: request/re-acquire/release and unsupported e2e cases |
| AC-05…AC-10, AC-16 | `panel-kiosk.ts`, `usePanelKiosk.ts`, dialogs, `PanelMode.vue` | `panel-kiosk.test.ts`; panel e2e PIN flow; reload persistence; retry delay review | PASS: domain 4/4; current-PIN, replace/remove and browser-back e2e; 5-attempt cooldown |
| AC-11 | manifest, `frontend/public/icons/*`, `index.html` | Manifest inspection; icon files and sizes; `npm run build` | PASS: 192/512/any/maskable/180 icons; build copies them |
| AC-12…AC-15 | `frontend/public/sw.js`, `service-worker.ts`, `main.ts` | Playwright offline reload with `?sw=1`; static review of bypass list | PASS: offline reload; API cache assertion; versioned cache |
| NFR-01 | dialogs | Keyboard/Tab/Escape via existing `UiDialog`; e2e labels | PASS: labelled inputs, focus trap, Enter submit |
| NFR-02 | whole diff | Existing Jest/build/e2e suites; diff review | PASS: Jest 184/1271; build/type-check/lint pass |
| SC-01 | all | `npm test -- --runInBand`, `npm run lint`, `npm run build`, `npm run type-check:e2e`, `npm run test:e2e:desktop` | PASS 2026-12-10 (Node 24): Jest 184/1271, lint 0 errors, build/type-check pass, desktop 250 passed / 9 skipped, mobile 95 passed |

Executed 2026-12-10; details are in [tasks.md](tasks.md#results-2026-12-10). The
physical tablet wake-lock check and installed-PWA update remain unrun.

## Debt, risks, exceptions

- Wake Lock support varies by browser and secure context; the UI states the limitation
  and never blocks the panel.
- The exit PIN is a deterrent, not security. A user with site-data access can clear it;
  this is documented in the dialog and spec.
- The service worker is intentionally minimal. It does not provide offline device
  control or queue commands (NH-02), and cached shell HTML must stay free of data.
- No constitutional exception is requested or implied.

## Completion

Acceptance evidence is recorded in `tasks.md` and the PR after the checks run. Docs:
spec index, this plan and the repository map are updated; no separate user guide is
required because the dialog explains the controls in place.
