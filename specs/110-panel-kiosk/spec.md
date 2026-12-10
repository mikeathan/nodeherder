# Spec: Panel kiosk controls

ID: 110 | Status: Implemented (local checks; maintainer review pending) | Owner: engineering | Updated: 2026-12-10
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

Panel mode (`/panel`) is designed for a wall tablet, but it has no kiosk-specific
controls: the screen can sleep, a tap on the logo or the Exit dock leaves the panel by
accident, the manifest has no PNG/maskable icons, and a brief network drop reloads to
the browser's offline page instead of the app shell. The 2026-12 review recorded
FEUI-06/FEAT-11 for these gaps.

**In scope:** a browser-local kiosk settings dialog (wake lock, exit PIN), exit
confirmation, screen wake lock lifecycle, PNG/maskable icons, and a minimal static
app-shell cache for production builds.

**Out of scope:** authentication/authorization changes, server-enforced kiosk mode,
multi-user PINs, push notifications, offline API data, offline automation/device
control, and native kiosk/browser configuration. The exit PIN is a local deterrent,
not account security; clearing site data removes it.

## Scenarios and acceptance

### US-01 — The wall panel stays awake while it is in use (P1)

- AC-01: Given wake lock is enabled, when Panel mode is visible, then the browser is
  asked for a `screen` wake lock.
- AC-02: Given the document becomes visible again after a tab hide, when Panel mode is
  still open, then the wake lock is requested again.
- AC-03: Given the user disables wake lock or leaves Panel mode, when the component
  updates, then any held wake lock is released.
- AC-04: Given the browser has no Wake Lock API or rejects the request, when Panel mode
  opens, then the panel remains usable and the settings dialog reports the unsupported
  state or the rejection reason.

### US-02 — Leaving the panel can require a local PIN (P1)

- AC-05: Given no exit PIN is set, when the logo or Exit dock is activated, then the
  panel navigates to its return target immediately.
- AC-06: Given an exit PIN is set, when exit is requested through the logo/dock, an
  internal link or browser back, then a PIN dialog appears and every in-app navigation
  is blocked until a correct PIN is submitted; a hard reload, tab close or typed URL
  shows the browser's leave prompt as the only available local deterrent.
- AC-07: Given a wrong PIN, when submitted, then the dialog shows an error and stays
  open; a correct PIN navigates to the same target as AC-05.
- AC-08: Given the PIN is saved, when stored in the browser, then only a digest is
  stored; the PIN is never sent to the hub or logged.
- AC-09: Given the user sets 4–8 digits, when saved, then the exit lock is active after
  a reload; invalid lengths/non-digits are rejected with a clear message.
- AC-10: The exit PIN can be replaced or removed from the same settings dialog, but
  only after entering the current PIN when one is set.

### US-03 — Installable and resilient on the wall (P2)

- AC-11: The manifest offers 192×192 and 512×512 PNG icons with an additional maskable
  512×512 icon, and the document exposes an Apple touch icon.
- AC-12: A production build registers a service worker that caches same-origin static
  assets and navigation HTML only; `/api/*`, `/ws` and test-only `/__*` requests are
  never cached.
- AC-13: Given the app was loaded once, when the network drops and the panel reloads,
  then the cached app shell loads instead of the browser offline page.
- AC-14: The service worker is absent in development and in the normal browser-test
  bundle; the offline test opts in explicitly and does not affect other suites.
- AC-15: Cached data contains no device values, household names, tokens or API
  responses (NH-03/FE-05).
- AC-16: Given five wrong exit-PIN attempts, when another PIN is submitted, then the
  dialog reports a short retry delay instead of accepting immediate retries; the
  documented local recovery remains clearing site data.

## Requirements and success

- FR-01: Wake-lock lifecycle and graceful degradation; acceptance: AC-01…AC-04.
- FR-02: Local kiosk settings and exit-PIN flow; acceptance: AC-05…AC-10.
- FR-03: Manifest/icons; acceptance: AC-11.
- FR-04: Static-only service worker with opt-in e2e registration; acceptance:
  AC-12…AC-15.
- NFR-01: Settings and dialogs are keyboard accessible and labelled; acceptance:
  AC-06/AC-09 plus the existing dialog focus-trap.
- NFR-02: No change to device, automation, API, WS or storage contracts; acceptance:
  existing suites and diff review.
- SC-01: All acceptance IDs map to a unit/e2e/manual check; the panel suite and new
  kiosk cases pass.

## Entities and external interfaces

- Browser-local storage: `nodeherder_panel_kiosk` (`{ wakeLock: boolean, exitPinHash }`).
  This joins the existing presentation-only panel preferences; no household data.
- Browser APIs: Screen Wake Lock (`navigator.wakeLock`), Service Worker Cache API.
- `frontend/public/manifest.webmanifest`, `frontend/public/icons/*`,
  `frontend/public/sw.js`, `frontend/index.html`.
- No backend or external interface changes.

## Questions and assumptions

- Q1 — Is a local PIN sufficient? Decision: yes for FEAT-11's stated purpose (prevent
  accidental exit). It MUST NOT be described as authentication. Owner: maintainer.
- Q2 — Should the service worker be enabled in e2e? Decision: only with `?sw=1`, so
  other suites keep deterministic networking. Owner: maintainer.
- Q3 — Default wake lock on or off? Decision: on, because the panel is a wall device;
  the setting can turn it off. Owner: maintainer.
