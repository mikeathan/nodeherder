# Device automation editor — investigation and concepts

**Status:** concept A selected by the owner (2026-12-16) and implemented frontend-only by
[spec 123](../../specs/123-device-automation-editor-usability/spec.md). Original
investigation was exploration only; mocks are static HTML.
**Companion mock:** [`mocks/device-automation-editor.html`](mocks/device-automation-editor.html)
(full-page capture: [`mocks/shots-automation-editor/overview.png`](mocks/shots-automation-editor/overview.png)).
**Scope:** the per-device automation editor (`/editor/:id`), its settings and
configuration flow, plus additive integration sources. Not the automations list
(specs 121–122). Mocks use synthetic labels only.
**Reviewed against:** current `frontend/src` and `backend/internal/automations`
on branch `fix/automation-card-grid`.

---

## 1. The short version

The editor is functionally complete but is still organised as a long technical
form: every trigger is fully expanded, common actions start as raw “set values”
rows, settings are split across three surfaces (main cards, side rail, save bar),
and validation explains the hub's no-conditions rule only after the user has
built a trigger that cannot run.

The bigger design constraint is **identity**: an automation is keyed by a host
device, and only that device's exposes can trigger it or be compared in its
conditions. Sun triggers already live inside a host automation. Integrations
(weather, air quality, alerts, bins, fuel) are read-only snapshot resources with
no automation signal type or engine hook, so “allow integrations” needs a small
backend contract addition, not just a new dropdown.

Recommended direction: **A · Sentence builder**, borrowing B's source palette
for integrations and C's compact settings/history patterns. Ship it in two
stages:

1. **Editor UX (UI-only, existing payload):** sentence-style trigger and action
   quick picks, auto-created matching condition, one Rule settings sheet, inline
   validation/status, settings/history/run actions, mobile shape.
2. **Integration sources (additive backend):** typed integration signals as
   trigger/condition sources, with a decision on standalone/device-less rules
   before exposing “Another device” or integration-only triggers.

---

## 2. What exists today

### Frontend

`AutomationEditor.vue` (`frontend/src/components/automations/editor/AutomationEditor.vue`)
is keyed by device id and renders:

| Area | Control | Evidence |
| --- | --- | --- |
| Header | Device name, “Started by” device link, missing-source card | lines 109–136 |
| Details | Only a Description textarea | lines 138–142 |
| Trigger cards | “Trigger N” header + summary, open by default | `TriggerCard.vue` |
| WHEN | Kind select (device property / sun), or sun event + offset; device trigger shows fixed host-device chip + property select | `TriggerCard.vue` 119–155 |
| IF | Value condition rows (`property / comparison / value`) or time rows; AND-only | `ConditionRow.vue` |
| THEN | Action cards: action type select (set values / change by steps / cycle presets / notification), target device select, then type-specific editor | `ActionCard.vue`, `actions/` |
| Side rail | “Check” error summary, “On or off” toggle + daily enable/disable times, raw JSON | `AutomationEditor.vue` 163–177, `ScheduleCard.vue` |
| Save bar | Sticky Dirty / Delete / Discard / Save | `AutomationEditor.vue` 179–188 |
| Entry points | `/viewer` list, `/creator` device picker, direct `/editor/:id`; no automation entry point on the device page | router, `AutomationCreator.vue`, `DevicePage.vue` |

### Backend model (constraints that shape the UI)

- An automation is `type:"device"`, `id = host device id`; `Configure` requires
  that device to exist (`backend/internal/automations/device.go:241–260`).
  Actions can target other devices, but triggers and expose conditions are read
  from the host device snapshot (`DeviceEvent.runContext`,
  `condition.go:135–144`).
- Trigger registry has only `deviceTrigger` and `sun` (`trigger.go:24–34`,
  `automation.go:15–20`). Sun triggers are timer-primary, embedded in a host
  automation, and explicitly never affected by device payloads
  (`sun.go:196–218`, spec 104 ADR-001).
- Condition registry has only `expose` and `time` (`condition.go:12–20`).
- Action registry has device set-values, step/arithmetic, preset cycling and
  notification (`action.go:35–51`). Notifications are hub-level and have no
  device target (`notify_action.go`).
- Device-triggered runs without conditions are blocked (manual runs excepted):
  `trigger.go:224–228`; the editor mirrors this as a warning only
  (`domain/automation.ts:261–264`). Each condition also requires a value change
  (`HasValueChanged`, `trigger.go:236–238`), which is why the common
  “occupancy becomes Active” case repeats property + value as a condition today.
- Integrations are separate snapshot resources (weather forecast, air quality,
  alerts, waste schedule, fuel prices, observation census), refreshed by their
  own scheduler/providers (`frontend/src/types/integrations/index.ts`,
  `contracts/integrations/*`). They are not devices, and no engine trigger or
  condition reads them.

---

## 3. Findings

### F1 — The page shows every control at once · Medium–High

Multiple triggers each render the complete WHEN/IF/THEN flow open; each action
shows wait and publish-mode options even for one simple “turn on”. The side rail
repeats status, schedule and debug JSON beside the form. On desktop this creates
a tall page with several competing “save/settings” areas; on mobile it becomes a
very long stack.

### F2 — Common rules take too many clicks · High

For “When occupancy becomes active, between 22:00–06:00, turn on the hall
light” today the user must:

1. choose trigger kind, then property (`occupancy`);
2. add a value condition, choose `occupancy` again, comparison and `true`;
3. add a time condition and enter two times;
4. add an action, keep the action type as “Set values” (or pick it), choose the
   target device, choose the target property (`state`), choose the on value;
5. optionally discover that Save is blocked/warned until conditions exist.

The trigger event itself already implies “occupancy is Active”; selecting the
event value should create the required condition. The same applies to actions:
“Turn on” is a plain-language label over existing `state = ON`.

### F3 — Trigger sources are constrained by the host-device identity · High for flexibility

The WHEN source is fixed to the automation's host device (plus sun). The mock's
“Another device” and integration trigger tabs therefore need engine identity /
source work; UI-only changes cannot make them execute. Any plan that says
“allow integrations” must decide between:

- **Host-anchored (small):** integration trigger/condition types embedded in an
  existing device automation, like sun. Works immediately, awkward for rules
  that have nothing to do with that device.
- **Standalone/typed sources (larger):** generated automation ids with per-trigger
  sources (`device`, `sun`, later `integration`), preserving legacy
  `type:"device"` recipes. This is the durable model for integration-only rules
  and multiple source devices; it touches manual runs, retargeting, list
  identity/icons, export and run history, so it needs its own spec/ADR.

### F4 — Action and condition vocabulary is technical · High

“Set values”, “Change a number by steps”, “Cycle through presets”, “publish
mode”, “wait” and formula help (`New brightness = …`) are exposed up front.
Value inputs are good (typed from the expose), but the user has to understand
the action taxonomy before picking the obvious outcome. Conditions are AND-only
and labelled by kind; integration conditions will need enum/number/time/horizon
types and freshness wording.

### F5 — Rule settings are scattered · Medium

Description is a main card; on/off and daily enable/disable are in the side
“On or off” card; delete/discard/save are in the save bar; raw payload is in a
side disclosure. Changing a schedule can also reset enabled state on publish
(`handler.go:272–283`), which is easy to misread when the toggle and schedule
live apart. There is no quick link to history/test from the editor except “Run
now” on a saved, clean, ready trigger.

### F6 — Integration data has no automation-safe surface · High for integrations

Integration resources are snapshots with nullable fields, forecast horizons,
revision, `evaluated_at`, `freshness` and provider status. Treating them like an
expose would be untruthful: a forecast update is not a device change, stale
data must not actuate devices, and some values are derived over a horizon
(“today's rain chance”, “collection tomorrow”). They need a typed signal
descriptor (source/instance, signal key, value type/unit, operator, freshness
guard) rather than arbitrary JSON path picking.

### F7 — Entry points do not meet the user at the device · Low–Medium

The editor is keyed by device and linked from the automations list/creator, but
the device page has no automation summary or “Automate this device” action (the
device page only has Controls/Presence/History/Settings/About tabs). A quick
“Device automation” card/tab or header action would remove a search step and
make the one-automation-per-device rule visible.

---

## 4. Concepts for approval

All three share the same fundamentals:

- one **Rule settings** surface for description, on/off, daily schedule,
  move/retarget, delete and raw payload;
- **event-first device trigger** (property + “becomes” value creates the matching
  expose condition) with validation explaining the hub rule;
- **action quick picks** over existing action types, with wait/publish mode/
  formula under a closed Advanced disclosure;
- **one typed source picker** (this device, other device when supported, sun &
  time, integrations) with search, icons and live/freshness context;
- inline errors, readiness/last-run/history next to the rule rather than a
  separate Check card;
- mobile as a first-class stacked layout with anchored Save.

### Concept A — Sentence builder (recommended default)

One main column reads as a sentence: `When [source] [property] [becomes] [value]`,
`Only if` condition pills, `Then` action rows. Plain-language quick picks replace
the action-type dropdown. A single right rail holds Rule settings, Health
(Run now / History) and an `Advanced & payload` disclosure. Phone shape is the
same blocks stacked with a header settings sheet.

- **Strengths:** lowest learning curve; fewest visible controls; keeps existing
  WHEN/IF/THEN mental model; common rule is ~3 interactions; UI-only stage fits
  current payload; easy to add integration pills later in the same place.
- **Tradeoffs:** long rules with many triggers/conditions still grow vertically;
  multiple triggers repeat sentence cards; two-column rail collapses on tablet.
- **Best for:** the default experience and the phase-1 implementation.

### Concept B — Flow blocks + source palette

A WHEN → IF → THEN rail of compact block cards. “Add source” opens an inline
searchable palette with Devices / Sun & time / Integrations groups (weather,
alerts, bins, air quality, fuel). Clicking a block opens a focused inspector on
the right showing fields for that block; status/run/settings live in cards or
a header sheet.

- **Strengths:** visually communicates order and extensibility; integrates new
  sources visibly; handles multiple triggers and integration blocks naturally;
  closest to existing trigger-card structure while much more compact.
- **Tradeoffs:** palette + inspector is more chrome and more interaction states;
  integration blocks are misleading until backend support lands unless clearly
  marked planned; mobile needs a block list + drill-in inspector.
- **Best for:** if integrations and multi-trigger rules become a primary use
  case; a good second phase or the interaction model once backend supports
  multiple sources.

### Concept C — Outline + searchable focus editor

Left outline lists every WHEN/IF/THEN line; selecting one edits only that step
in the right pane. A command-palette (`⌘K`/search) picks devices, properties,
sun events or integration signals in one place, e.g. typing “rain” surfaces
Weather · Rain chance and Current condition.

- **Strengths:** shortest page; fastest for power users; search scales to many
  devices/integrations; settings/status fit in the header.
- **Tradeoffs:** biggest departure from the current editor; selected-step
  inspector adds navigation; mobile requires drill-in; discoverability depends
  on a visible “Add…” button, not only keyboard.
- **Best for:** advanced rules and as an optional “command palette” overlay
  borrowed into A/B rather than the default page.

### Comparison

| Criterion | A Sentence builder | B Flow blocks | C Outline + search |
| --- | --- | --- | --- |
| Fewest steps for a common rule | Best | Good | Good |
| Friendly to non-technical users | Best | Good | Fair |
| Scales to many triggers/actions | Fair–Good | Best | Best |
| Integration source discoverability | Good (tabs/chips) | Best (palette) | Best (search) |
| Visual change from current editor | Medium | Medium | High |
| UI-only phase possible | Yes | Mostly (block summaries) | Mostly |
| Mobile fit | Best | Good | Fair |

**Recommendation:** build **A** as the default editor; borrow B's grouped
source-picker layout (as a sheet/dialog instead of an always-open palette) for
device/time/integration sources and C's compact settings/history patterns.
Keep the outline/focus model as a later option if complex rules demand it.

---

## 5. Integration path (what "allow integrations" needs)

The integrations currently present are weather, air quality, weather alerts,
bins (waste collection), fuel prices and wireless observation. All are
read-only resources. Most useful automation inputs:

- **Weather / Air quality:** current value or today's forecast value (rain
  probability, temperature, index, pollen) compared above/below/equals.
- **Weather alerts:** active warning present, highest level/severity.
- **Bins:** collection today / tomorrow / within N hours for a named service.
- **Fuel:** selected station/grade price below/above a threshold on fresh update.
- **Wireless observation:** probably not a rule source initially; counts/census
  are operational telemetry.

Additive design (needs a spec, engine/types, UI descriptor registry, OpenAPI/
docs if routes/WS payloads change):

1. Define **typed signals** per integration type (stable key, label, value
   type/unit, enum options, horizon semantics) published by the hub alongside
   existing resources, not invented independently in the browser.
2. Add an engine **integration signal source** that emits an event only when a
   freshly accepted resource changes (revision/new `evaluated_at`), with a
   freshness guard and explicit unavailable/stale behaviour — never fire on
   stale snapshots or repeated polls.
3. Add additive condition/trigger types (`integration`/signal reference) with
   evaluation against the latest accepted resource + freshness; keep spec 068
   feedback-loop guard untouched (integration inputs are read-only and cannot
   be written by actions, so they cannot form device control loops).
4. Decide identity (host-anchored first vs standalone recipes) before exposing
   device-less or integration-only rules. See §6–§7 for the risk comparison;
   legacy `type:"device"` recipes must keep working unchanged in either case.
5. Actions: keep device actions + notification for now. Optional later: message
   templates with signal values (e.g. “Bins tomorrow: {{signal}}”) and
   “refresh integration” — both separate contract work.
6. Registry-driven UI: new integration types add signal descriptors, not new
   Vue components; the source picker groups them under Integrations.

---

## 6. Should we simplify the backend automation structure?

**Verdict: not now.** A broad backend simplification/rewrite is a large, risky
job with little direct UX payoff. Freeze the backend contracts for the editor
redesign and make later backend work additive and narrowly scoped. If
integration triggers are required, a small additive signal extension is the
lowest-risk backend step; a generic standalone-rule identity is a separate,
higher-risk project to defer until the requirement is proven.

| Option | Risk | UX/value payoff | Verdict |
| --- | --- | --- | --- |
| Rewrite/simplify engine, actions, identity or persistence first | **High** | Indirect/none | Reject for now |
| Frontend editor redesign over the existing payload | **Low** | **High** | **Do first** |
| Additive integration signal trigger/condition, host-anchored | Medium | High for integrations | Separate spec, only if approved |
| Generic standalone identity + multi-source routing | High | Unlocks integration-only/multi-device/multiple rules | Defer to dedicated ADR/spec |

Why the backend is risky to reshape:

- **Size and test surface:** `backend/internal/automations/` is ~12.9k lines
  (~7.5k lines of 169 tests plus scenarios and the shared hub harness). The
  tests encode safety and ordering invariants, not just happy paths.
- **Concurrency/lifecycle complexity:** generation publication is transactional
  across `Prepare/Activate/Rollback/Complete`; scheduler and sun handlers own
  timers; engine updates are serialised; delayed actions can be cancelled;
  run history is persisted write-behind. Replacing these mechanisms risks
  subtle timer/ordering bugs that the UI cannot compensate for.
- **Safety rules live in subtle selection logic:** spec 068 separates selection
  for evaluation from permission to execute actions; dependency-only changes
  may cancel pending actions but never start them. Touching `AffectedBy`,
  condition evaluation or engine routing can reintroduce control loops.
- **Persistence and compatibility:** recipes are plain JSON files keyed by
  `<device-id>.json` (spec 106) with legacy migration, orphan status and
  retargeting (spec 107). The serializer is reflection/registry-based and
  rejects unknown trigger/condition/action types at load, so older binaries
  fail to load a whole recipe that contains a newer type (the spec 104
  downgrade caveat). Any wire/storage change needs migration and downgrade
  handling.
- **Wide contract touchpoints:** WS save/delete/retarget/load/history events,
  HTTP manual trigger, browser export envelope, `DeviceLifetimeService` routing,
  device lanes for manual runs, MCP/integration read surfaces and frontend
  deep-equal payload tests (`spec 007 AC-14`) all assume one recipe per device
  id. Changing identity ripples across all of them.
- **The backend is not what users experience as broken.** The editor can
  deliver the event-first trigger, quick actions, settings sheet and mobile
  improvements using the existing payload. A backend rewrite would delay that
  value and add regression risk without changing the visible flow.

### What “additive” should mean if integrations proceed

Do not generalise or replace the existing model. Add to it:

1. A capability/descriptor surface (hub advertises supported typed integration
   signals; UI hides integration options when the hub does not advertise them).
2. New trigger/condition implementations registered alongside `deviceTrigger`,
   `sun`, `expose`, `time`; old recipe JSON stays byte-compatible.
3. An integration publication hook that emits a signal event only **after** a
   snapshot transaction commits, without blocking the transaction, and only for
   a new/changed revision on fresh data.
4. A freshness guard and explicit stale/unavailable behaviour in evaluation;
   actions remain device/notification only at first.
5. A documented downgrade note and minor-version bump; existing spec-068 rules
   stay untouched (integration inputs are read-only and cannot be written by
   actions).

Do **not** touch the action execution model, delayed-action cancellation,
run-history storage, orphan/retarget flow or handler lifecycle in that spec
unless a test proves it is required.

---

## 7. Three risk-minimised designs

These are delivery/architecture designs over the UI concepts in §4. The UI
mock's “Another device” and integration blocks are future-state illustrations;
they are hidden or disabled unless the selected design provides hub support.

### Design 1 — Frontend-only sentence builder (recommended first step)

- **Build:** concept A (optionally B's grouped sheet) over the current wire
  format. A pure frontend adapter/presentation layer converts between the
  stored automation JSON and a friendly editor model; the existing store,
  WS events and engine remain untouched.
- **How event-first triggers stay lossless:** choosing “occupancy becomes
  Active” creates the matching `expose` condition with the same property/value
  in the draft; opening an existing automation never rewrites its payload.
  Unchanged save remains deep-equal (`spec 007 AC-14`), and legacy/complex
  recipes (step actions, multiple conditions, unknown future fields) open with
  an Advanced/raw view and round-trip unchanged.
- **Scope:** sentence builder, quick action labels, Rule settings sheet,
  inline validation/health/history, responsive layout, device-page shortcut.
  Integration/other-device options are not shown until a hub advertises them.
- **Risk:** low. No API, WS, storage, backend or data migration changes; no
  recipe can be altered on disk by deploying/reverting the frontend.
- **Tradeoff:** no integration triggers or device-less/multi-source rules yet.
- **Verification:** pure domain/adapter Jest tests (round-trip, condition
  synthesis, validation, special action types), existing Playwright automation
  specs updated intentionally for new labels/selectors while keeping payload
  assertions, `npm run lint`, `npm run build`, `npm run type-check:e2e`,
  desktop + mobile automation specs.

### Design 2 — Frontend UX + additive host-anchored integration signals (second step)

- **Build:** Design 1 plus a separate, additive backend spec: typed signal
  descriptors and new integration trigger/condition types embedded in a host
  device automation (same identity model and caveat as sun triggers). No
  change to recipe identity, storage layout, action engine or history.
- **Unlocks:** weather/air-quality/alerts/bins/fuel inputs as triggers or
  conditions; integration rules still belong to a host device automation
  (the device supplies context/manual-run path), so a truly device-less rule
  is not possible.
- **Risk:** medium, contained. Main hazards are snapshot freshness semantics,
  emitting after commit without blocking the integration worker, unknown-type
  downgrade behaviour, and keeping spec 068 untouched.
- **Prerequisite:** separate spec/plan/ADR with tests for stale data, duplicate
  polls, delete/disable integration, hub restart, race with recipe reload, and
  downgrade notes.
- **Tradeoff:** “Another device” triggers and multiple rules per device remain
  unavailable.

### Design 3 — Generic standalone rule model (defer; clean long-term)

- **Build:** new additive automation type with generated ids and explicit
  per-trigger sources (`device`, `sun`, `integration`), keeping legacy
  `type:"device"` recipes readable and executable unchanged. Routing becomes
  source-indexed rather than “automation id = device id”; update list icon/
  label resolution, manual-run lane, retargeting, export, history identity and
  frontend drafts.
- **Unlocks:** integration-only rules, triggers from multiple devices, more
  than one rule per device, duplication/import.
- **Risk:** high and cross-cutting. Requires migration/compatibility design,
  careful update/rollback discipline and a new ADR; touches scheduling,
  history, orphan recovery and persisted identity. It is a product/architecture
  project, not an editor polish task.
- **When to consider:** after Design 1 ships and only if real use cases require
  multi-device or device-less automations. Do not bundle it with the UX
  redesign or call it “simplification”: it expands the model rather than
  shrinking it.

---

## 8. Best plan of action (minimum risk)

1. **Approve UI direction and scope boundaries.** Pick concept A (recommended)
   or a mix with B/C. Explicitly defer backend refactoring and integration
   sources; hide not-yet-supported source choices in the production UI.
2. **Write the frontend-only spec/plan/tasks** (current branch's next spec) for
   Design 1. Make lossless payload round-tripping and preserving safety/status
   copy acceptance criteria, not afterthoughts. Include the device-page entry
   point only if it needs no backend change.
3. **Implement behind the existing route and store contracts.** Add pure
   adapter/domain modules with companion Jest tests; migrate components in
   cohesive slices (trigger event UI → quick actions → settings/health →
   responsive polish). Never write a converted payload back to the hub until
   the user saves an edit.
4. **Verify and roll out.** Run frontend unit/lint/build/type-check and both
   desktop/mobile automation Playwright flows (including unchanged round-trip,
   sun+notify, orphan/retarget, dial scenario). No backend or migration check
   is needed for this phase; rollback is reverting the frontend change.
5. **Decide integrations as a separate gate.** If still required, write the
   Design 2 additive spec with capability discovery, typed signals, freshness
   rules, post-commit publication hook and downgrade notes. Only if the product
   owner confirms device-less/multi-device rules are required, start Design 3
   as its own ADR/spec; otherwise leave the legacy identity model frozen.

---

## 9. Questions for approval

1. **Concept choice:** A (recommended), B, C, or a mix — e.g. A's default
   layout with B's grouped source sheet and C's search?
2. **Frontend first:** confirm Design 1 as the next spec with no backend/data
   changes, and hide integration/“another device” controls until hub support
   exists?
3. **Integration priority:** if integrations are a must-have now, accept
   Design 2's host-anchored limitation (one host device per rule, no
   integration-only rules) or wait for Design 3 (larger dedicated project)?
4. **Integration scope:** trigger/condition inputs only first, or also
   notification message templates carrying integration values?
5. **Scheduling semantics:** should Rule settings present schedule as a clear
   mode (`Off` / `Always on` / `Scheduled hours`) while still writing the
   existing `schedules` array and explaining the reset-on-schedule-change rule?
6. **Test affordance:** phase 1 keeps the existing truthful “Run now” (it executes
   real actions; save first if dirty). Is a true dry-run/simulation needed later,
   given it would require a new backend contract?
