# Spec: Integration signals in automation triggers, conditions and notifications

ID: 131 | Status: Draft | Owner: agent draft for maintainer review | Updated: 2026-12-19
Constitution: 1.0.0 (proposed) | Components: both (backend + frontend)
Follows: [032](../032-external-integrations/spec.md),
[035](../035-home-signal-integrations/spec.md),
[068](../068-automation-feedback-loop-guard/spec.md),
[104](../104-sun-based-triggers/spec.md),
[105](../105-outbound-notifications/spec.md),
[123](../123-device-automation-editor-usability/spec.md).

This spec states outcomes. It does not claim ratification, reviewer approval or implementation
authorization.

## Problem, scope, exclusions

### Problem

NodeHerder's integration runtime now publishes validated, provider-independent resources for
weather, air quality, weather alerts, fuel prices, waste collections and the wireless observation
census. Those values appear in Integrations, Home and read-only MCP, but they cannot drive an
automation:

- `backend/internal/automations/trigger.go` registers only `deviceTrigger` and `sun`;
  enable/disable schedules are not content triggers.
- `backend/internal/automations/condition.go` registers only `expose` and `time`.
- `backend/internal/automations/action.go` supports device commands and a static-text `notify`
  action; `notify_action.go` does not interpolate any values.
- [Spec 032 task T019](../032-external-integrations/tasks.md) ("Add one scoped integration
  automation/recipe path") is still open, and [spec 035](../035-home-signal-integrations/spec.md)
  explicitly leaves integration values as automation triggers or conditions out of scope.

A household can therefore display “air quality poor”, a weather warning or a fuel price, but cannot
say “notify me when air quality becomes poor”, “only run this if a weather warning is active”, or
include the observed value in the notification. The automation editor's sentence builder also has
no way to express such a rule.

### Outcome

Using the existing device-hosted automation editor, an operator can:

- start an automation when a capability-owned signal from a configured integration changes
  (for example air-quality category/index, weather condition/temperature, severe-warning status
  or severity, or a cheapest fuel price);
- add integration-value conditions alongside device-value and time-window conditions;
- include bounded integration signal values in a notification's title or message; and
- trust that missing, stale, unavailable or unknown integration data never silently satisfies a
  condition or fires an action, that a restart does not replay old values, and that the recipe,
  run history and error feedback state what actually happened.

### Scope

In scope:

- A capability-owned **signal catalog**: each supported integration capability declares stable
  scalar signal descriptors and extracts typed values from its projected resource. Initial
  capabilities: `weather_forecast/v1`, `air_quality/v1`, `weather_alerts/v1` and
  `fuel_prices/v1` (the concrete v1 signals are fixed by FR-01).
- An authenticated read of configured instances and their available signals for the editor,
  containing descriptors, status/freshness and current projected scalar values only.
- A runtime publication notification hook after a successful committed snapshot publication, with
  a bounded per-instance FIFO dispatcher for automation evaluation.
- An additive `integration` trigger type and `integration` condition type in the existing
  device-hosted automation recipe model, with publish-time validation, freshness rules,
  first-observation baseline (no restart replay), manual-run support and run-history attribution.
- Bounded placeholder interpolation for the existing `notify` action.
- Frontend automation types/contracts, signal catalog client and ingress validation, sentence
  builder trigger/condition/notification controls, summaries, validation, run-history labels,
  mock-server routes and browser coverage.
- Documentation and contract updates: OpenAPI, WS event catalogue, architecture automation routing,
  spec-068 addendum, spec index and a MINOR version bump.

Exclusions (deferred or out of scope):

- Standalone/device-less automations. Automations remain keyed by a host device id, as in spec 104
  and the deferred spec 071 identity decision; an integration trigger lives inside that device's
  automation and the host still supplies identity, host exposes and the manual-run path.
- Time-relative or calendar signals, such as “bin collection is tomorrow”, weather daily rollover
  without a publication, or countdowns. Only values derived from a newly published projected
  snapshot are evaluated in v1; no new timer re-evaluates integrations.
- Signals from `waste_schedule/v1` and local providers such as `observation_census/v1` in v1.
- Integration write actions, automation-driven refresh/setup, device control from an integration
  capability, or replacing integrations' external-provider boundaries.
- Generic JSON paths, JSONata/JQ expressions, user-defined computed signals, cross-instance
  aggregates, trend/rate calculations, historical signal queries or signal history persistence.
- Per-signal subscriptions or arbitrary polling. Refresh cadence and provider I/O stay owned by
  the integration runtime and spec 037 scheduler.
- New notification channels, delivery retries/history, or per-automation channel selection.
- Raw advertisement/provider payload access or advertising-payload decryption.

## Current-code evidence (observed facts)

- `backend/internal/integrations/capabilities/registry.go` registers capability handlers and
  already uses an optional capability interface pattern (`SourceProvider`) for domain-owned
  projections.
- `backend/internal/integrations/runtime/publication_result.go` (`finishSnapshot`) is the single
  successful stored-snapshot publication path for provider operations; previews use `owner.test`
  and do not create a saved instance snapshot. `finishUnchanged` handles HTTP 304 without new
  content.
- `backend/internal/integrations/runtime/service.go` (`instanceDTO`) projects stored resources on
  read with the capability's `Project` method; freshness is derived there, never in the browser.
- `backend/internal/automations/sun_handler.go` and `handler.go` show the existing handler
  integration model and per-trigger ownership; `device.go` records run origins and binds
  observers; `operationPublication` in runtime currently returns only `next/deadline`.
- `frontend/src/types/automation.type.ts`, `contracts/automations.ts`, `domain/automation.ts`,
  `components/automations/editor/{TriggerCard,ConditionRow,actions/NotifyAction}.vue` implement
  the current device/sun/expose/time/notify sentence builder.
- `frontend/src/types/integrations/index.ts` and `contracts/integrations/` hold existing
  capability contracts; integration API routes are protected and every browser ingress payload is
  validated in `contracts/`.
- `frontend/src/domain/automation-history.ts` currently whitelists run origins `device`, `manual`
  and `sun`; new origin frames must be accepted explicitly.

## Scenarios and acceptance

### US-01 — Build an integration-driven automation (priority P1)

Independent verification: Jest domain/contract tests; browser `frontend/e2e/automations.spec.ts`
with the fixture/mock server; backend engine/trigger/condition/route tests.

- AC-01: Given a configured integration instance, when the operator creates an automation and
  chooses the integration WHEN option, then the editor lists the configured instances and only
  capability-declared signals with their labels, value kind, unit and enum options; choosing an
  instance and signal lets the operator save a recipe that reopens with the same plain-language
  summary. Disabled, stale or error instances remain selectable but are clearly labelled as not
  currently producing fresh values.
- AC-02: Given an unknown instance, unknown signal, unsupported operator, or a value whose JSON
  type does not match the signal descriptor, when the recipe is validated in the editor or saved
  to the hub, then the editor shows an inline error and the hub rejects the save before changing
  published state. A previously stored recipe whose instance or signal was later removed remains
  visible and editable, is reported as unready with a bounded issue, and does not execute until
  the reference is corrected (AC-15).
- AC-03: Given an enabled recipe with an integration trigger whose signal changes in a newly
  committed fresh publication and whose conditions permit execution, when the publication
  dispatcher evaluates it, then the actions run exactly once. A publication where the selected
  signal value is unchanged (including an HTTP 304), a failed refresh, a stale/unknown resource, a
  disabled automation or a disabled/deleted integration instance does not run actions.
- AC-04: Given an integration condition on a trigger, when a run evaluates it, then it reads the
  projected snapshot for the referenced enabled instance and requires fresh, present data. Null,
  missing, stale, unknown, unavailable, disabled or failed data evaluates false and never passes
  as zero/false/empty. Integration, device-value and time-window conditions can be combined, and
  all must pass.
- AC-05: Given a newly saved or newly loaded recipe with an integration trigger, when the first
  fresh publication for its instance arrives, then that observation establishes the trigger's
  baseline without firing. A later change fires normally; restarting the hub does not replay a
  previously seen value as a change. The existing manual-run path
  (`POST /api/automation/trigger`; editor “Run now” where the existing manual-run eligibility
  still offers it) remains an explicit execution path and records its outcome, regardless of
  whether a publication happened.
- AC-06: Given any device payload, when device telemetry is routed, then an integration trigger
  is never selected or executed by it (`AffectedBy` is always false and its names are excluded from
  the device dependency index). Existing device-trigger feedback-loop rules in spec 068 and
  architecture are unchanged; an integration trigger starts actions only from its own
  publication event or a manual run.

### US-02 — Capability-owned signals are truthful and typed (priority P1)

Independent verification: backend adapter/table tests and registry tests; contract tests for the
editor catalog DTO; route authorization tests.

- AC-07: Given a supported capability's projected resource, the capability resolves each declared
  signal to a typed scalar or `unavailable`; missing/null values are never coerced to zero or an
  empty string, enums match the resource vocabulary exactly, and finite numeric values retain
  their descriptor unit. Signals are derived only from the valid projected resource, never from a
  provider's raw response.
- AC-08: Given a signal descriptor, numeric signals support `=`, `<`, `<=`, `>`, `>=`; unordered
  enum signals support `=` only; ordered enums (weather-alert severity and level) also support
  ordered comparisons using descriptor ranks, and an unranked option such as `unknown` never
  satisfies an ordered comparison. Unsupported operators or cross-kind values are rejected at
  publish and evaluate false if encountered in a stored recipe.
- AC-09: Given the authenticated signal catalog route or a bounded automation error, then it never
  exposes credentials, provider setup inputs, raw provider responses, raw resource JSON or device
  payloads. Catalog entries contain only instance identity/name/status/freshness and capability
  signal descriptors plus their projected scalar values. Logs and run history contain no signal
  values or secrets.
- AC-10: Given a failed refresh or stale resource, when the integration runtime preserves last-good
  data, then that data stays visible in the integration UI as before but is marked stale/unavailable
  to signal evaluation: it neither fires an integration trigger nor satisfies an integration
  condition. No provider request is made by the catalog route, automation evaluation, condition
  checks or notification rendering.

### US-03 — Include integration values in notifications (priority P2)

Independent verification: backend notify-action/template tests; Jest template/validation tests;
browser editor flow with intercepted/mock catalog.

- AC-11: Given a notify action, when the operator inserts a signal placeholder in the title or
  message (or types the documented syntax), then the editor validates the placeholder grammar and
  that its instance/signal exists in the catalog; the action saves with its authored template and
  reopens identically. Notify actions with no placeholders behave and save exactly as before.
- AC-12: Given a notify action with placeholders, when it executes, then each placeholder resolves
  from the triggering publication's projected snapshot (for the triggering instance) or the
  current fresh projected resource (for any other referenced instance) and renders a readable
  plain-text value using the descriptor labels/units. Missing, stale, disabled, unknown or removed
  references, malformed placeholders or a rendered title over 120 characters/message over 1000
  characters fail the action with a bounded error and send nothing; partial substitution never
  sends.
- AC-13: Given notification text and signal values, then output is plain text only (no HTML,
  script or link evaluation); no device-command or step/preset action accepts integration
  placeholders or integration value operands, and no automation can write to an integration
  provider.

### US-04 — Editor, summaries, history and accessibility are truthful (priority P1)

Independent verification: Jest summary/validation/history tests; Playwright automations cases at
desktop and mobile widths; axe/keyboard checks on changed editor controls.

- AC-14: Given an integration trigger or condition, the rule summary and automation list card
  state it in plain language using the instance name and signal label (falling back to stable ids
  if missing), never a fabricated value. Notify templates are shown as authored. The trigger kind
  picker, signal/instance/operator/value controls, condition row and placeholder picker have
  accessible names, keyboard operation and visible focus, do not rely on colour alone, and do not
  overflow horizontally at 390 px or 1280 px.
- AC-15: Given a recipe whose integration instance no longer exists, when the inventory loads or
  the editor opens, then the recipe still opens truthfully, shows a bounded “integration missing”
  or “signal unavailable” issue, and cannot execute; correcting the reference and saving restores
  normal readiness. Existing missing-host device handling is unchanged.
- AC-16: Given a publication-started integration run, run history records a new `integration`
  origin alongside device/manual/sun, the bounded trigger name and success/failure; manual runs of
  the same trigger remain `manual`. The history dialog and list cards label and reconcile the new
  origin through the existing runtime guard. Failure frames reuse the existing failure inbox and
  no duplicate run is recorded for one publication.

### US-05 — Compatibility, lifecycle and rollout are explicit (priority P2)

Independent verification: runtime observer tests; race tests; WS/mock contract tests; docs/link
checks.

- AC-17: Given a successful committed snapshot publication by a non-local provider, the runtime
  invokes the observation hook after commit; setup previews/tests, HTTP 304 unchanged checks,
  failed or fenced responses, deleted/disabled instances and local providers (`isLocal`) emit no
  automation publication event. Dispatch is FIFO per instance, bounded, owned by the hub lifetime,
  and drained/cancelled on shutdown without leaking queues/goroutines; rejected dispatch is logged
  and counted/visible rather than blocking the provider worker or vanishing silently.
- AC-18: All changes are additive and remain readable by this release's backend/frontend as one
  set: existing recipes, trigger/condition/action kinds and notify text load and execute unchanged;
  no database migration or new persistent store is added (baselines and dispatch queues are
  memory-only). Rollback note: older binaries reject unknown `integration` trigger/condition
  types at load, and older frontends reject the new `integration` run origin; an operator must
  remove integration recipe parts or stay on this release when downgrading. The change is a MINOR
  version bump.

## Requirements and success

- FR-01: Capability signal interface (capability-owned descriptors plus typed extraction from a
  projected `model.Resource`), exposed through the capability registry and implemented for the
  v1 signal table:

  | Capability | v1 signals |
  | --- | --- |
  | `weather_forecast/v1` | `current.condition` (enum), `current.temperature` (°C), `current.feels_like` (°C), `current.humidity` (%), `current.wind` (km/h), `current.gust` (km/h), `current.direction` (degrees), `current.precipitation_probability` (%), `current.precipitation` (mm), `current.uv` (UV index) |
  | `air_quality/v1` | `category` (enum), `index` (number), `dominant` (enum), `pm2_5`, `pm10`, `ozone`, `nitrogen_dioxide`, `sulphur_dioxide`, `carbon_monoxide` (µg/m³), `pollen.alder`, `pollen.birch`, `pollen.grass`, `pollen.mugwort`, `pollen.olive`, `pollen.ragweed` (grains/m³) |
  | `weather_alerts/v1` | `status` (enum: active/none), `warning_count` (number), `highest_severity` (ordered enum: none < minor < moderate < severe < extreme; unknown unranked), `highest_level` (ordered enum: none < yellow < amber < red; unknown unranked) |
  | `fuel_prices/v1` | `station_count` (number), `cheapest.e10`, `cheapest.e5`, `cheapest.b7`, `cheapest.b10`, `cheapest.hvo`, `cheapest.other` (pence per litre) |

  Signal descriptors carry stable id, display label, kind (`number` or `enum`), unit, enum options
  with labels/optional rank and whether the enum is ordered; nullable resource fields return
  unavailable, never invented defaults. Acceptance: AC-07, AC-08.
- FR-02: Runtime signal reads and catalog: the runtime resolves configured instances against
  compiled capability descriptors, projects saved resources without provider I/O, and exposes (a)
  an authenticated catalog for the editor with instance id/name/provider/status/freshness and
  signal descriptors/current projected scalar value/availability, and (b) a bounded
  `ReadSignal(instanceID, signal)` for evaluation that returns a typed value only when the
  instance exists, is enabled, is ready, its definition/capability is installed and the projected
  resource is fresh; otherwise it returns a bounded reason (`not_found`, `disabled`, `stale`,
  `unavailable`, `unknown_signal`). No credentials, inputs or raw payloads are included.
  Acceptance: AC-01, AC-04, AC-07, AC-09, AC-10.
- FR-03: Publication observation: the runtime exposes a narrow post-commit publication hook with
  instance id, contract version, resource/revision and timestamp. `finishSnapshot` populates the
  publication result only for a committed non-preview snapshot; `execute`/callers invoke the
  observer after the write succeeds and outside service locks. Hub wiring registers one observer
  and serializes evaluation per instance through a bounded owned lane/FIFO (queued tasks rejected
  when full with log and visible counter; shutdown stops intake, cancels/joins cleanup). Preview,
  failed, stale, fenced, unchanged-304, disabled/deleted and local publications emit nothing.
  Acceptance: AC-03, AC-17.
- FR-04: Wire model for integration triggers: additive trigger object
  `{type:"integration", name:"<instanceId>/<signal>", instanceId:"<uuid>", signal:"<descriptor-id>",
  conditions:[…], actions:[…]}`; `name` is the stable composite key used by run history and manual
  trigger matching; instance id must be bounded/non-empty and signal must be a declared descriptor
  id. `AffectedBy` always returns false, the device dependency index skips integration triggers like
  sun triggers, `validateRecipeHost`/re-target skips their non-device primary name, and
  `Process` uses the shared condition gate with `allowWithoutConditions: true` and
  `requireValueChange: false` (like a timer/scheduled run, because the publication is the primary
  input and no device state is written by this trigger). The existing manual-trigger endpoint
  (`POST /api/automation/trigger`) continues to match by `triggerName` (the composite key) and
  evaluates conditions through the same gate; no new trigger kind changes the editor's existing
  manual-run eligibility rules. Deployment-saved recipes with invalid integration fields remain
  non-executable and visible as unready. Acceptance: AC-01..AC-06, AC-15.
- FR-05: Wire model for integration conditions: additive condition object
  `{type:"integration", instanceId:"<uuid>", signal:"<descriptor-id>", equality:"=|<|<=|>|>=",
  value:<number|string>}`. Publish-time validation resolves the descriptor, checks value kind,
  allowed operator, finite numbers and enum membership/order; evaluation resolves the current
  projected snapshot through the run context, requires fresh present data and returns false for
  any unavailable/stale/unknown/mismatch instead of passing. `DependsOn` returns false for device
  dependency routing; `HasValueChanged` returns true (not the device value-change guard). An
  integration trigger's inline WHEN comparison in the editor is stored as a matching integration
  condition in the same array, mirroring the device-trigger sentence-builder convention; the
  engine does not require such a condition to exist. Acceptance: AC-01..AC-04, AC-08.
- FR-06: Engine evaluation and history: engine publication handling selects enabled published
  automations with a matching integration trigger, extracts the triggering signal from the event's
  projected snapshot, requires fresh data, compares typed values with a per-trigger memory
  baseline, seeds a missing baseline without firing, updates it on change, and executes matching
  triggers in recipe order once (conditions permitting). Device/sun/manual paths are unchanged;
  manual runs evaluate integration conditions against current fresh snapshots using the bound
  signal reader. Run history gains origin `integration`; failures join normally, no values are
  stored in history, and disabled/unready automations never run. Baseline map size is bounded by
  configured trigger count and cleared on engine replacement/instance removal; it is not
  persisted. Acceptance: AC-03..AC-06, AC-16.
- FR-07: Notify interpolation: `NotifyAction` retains its existing fields and plain text when no
  placeholders are present. Placeholder grammar is
  `{{integration:<instanceId>:<signal>}}` with an exact UUID-ish/bounded instance token and a
  declared signal id; parsing/validation rejects malformed reserved `{{integration:...`
  placeholders, unknown instance/signal or oversized templates at publish, while non-integration
  double-brace text remains literal plain text so existing recipes load unchanged (AC-18).
  Execution resolves each placeholder from the run context's projected snapshot (triggering
  instance overlay or current fresh runtime read), formats numbers with descriptor unit/label and
  enums with descriptor option label as bounded plain text, rejects unresolved/stale/disabled
  references with a bounded error without sending, enforces rendered title ≤120 and message
  ≤1000 runes, and never evaluates HTML/markdown/script. Acceptance: AC-11..AC-13.
- FR-08: Editor catalog transport and frontend: protected authenticated
  `GET /api/automations/integration-signals` (or an equivalent documented protected route named in
  plan) returns the sanitized catalog; a frontend service/contract parser validates it at ingress;
  editor loads it lazily without provider I/O and exposes integration trigger/condition controls,
  inline WHEN comparison, placeholder insertion/validation, summaries, unready/missing states and
  accessibility. Existing device/sun/expose/time/notify behaviour and types remain additive.
  Mock server implements the route and synthetic fixtures. Acceptance: AC-01, AC-02, AC-11,
  AC-14, AC-15.
- FR-09: Ops and docs: OpenAPI documents the new route and recipe schemas; WS catalogue documents
  additive trigger/condition/origin fields; `backend/docs/architecture.md#automation-routing` gains
  the publication-primary integration path; spec 068 gains an addendum for the publication-primary
  trigger (no `AffectedBy` widening, no device payload path); README/feature docs and
  `specs/README.md` index are updated; mock fixtures remain synthetic. Acceptance: AC-14..AC-18.
- NFR-01: Bounded resources: at most one publication observation per committed snapshot; dispatch
  queue capacity bounded per instance; baseline storage O(configured integration triggers); signal
  catalog bounded by configured instances × descriptors; no signal history or per-signal timer;
  payload/time limits for templates and formatted values; no provider I/O during evaluation.
  Acceptance: AC-03, AC-12, AC-17.
- NFR-02: Security/privacy: all new routes sit behind existing authenticated session middleware
  (NH-03); catalog/recipe/error/run-history payloads expose no credentials, provider inputs, raw
  provider bodies, raw payload bytes or device values beyond the explicit scalar signal need;
  notification output is plain text and fail-closed; provider workers are never blocked by
  automation actions. Acceptance: AC-09, AC-12, AC-13, AC-17.
- NFR-03: Concurrency/lifecycle: per-instance FIFO ordering, engine baseline synchronization,
  handler/engine publish race safety, observer callback non-blocking, shutdown stop/join and race
  tests on automations/runtime. Acceptance: AC-03, AC-17.
- NFR-04: Compatibility/accessibility: additive contract and MINOR version; no persistence migration;
  editor controls keyboard/accessible at 390/1280 px; stale/unknown/disabled states never rely on
  colour alone; existing recipes and run history remain readable. Acceptance: AC-02, AC-14..AC-18.
- SC-01: All new acceptance cases and existing backend/frontend suites pass without a live provider
  or household device; race checks pass for affected Go packages; browser automation flows pass on
  desktop and mobile; docs links and mocked contract parity checks pass.

## Entities and external interfaces

- **Integration signal descriptor (internal + catalog response):** stable `id` (dot-separated,
  bounded), `label`, `kind` (`number|enum`), optional `unit`, ordered `options` (`value`, `label`,
  optional `rank`), `ordered` flag. Descriptor definitions are static per capability version and
  owned by the capability package; projected values are resolved only from the capability's
  validated/indexed resource.
- **Editor catalog (authenticated HTTP):** proposed `GET /api/automations/integration-signals` →
  `200 {instances:[{id,name,providerKey,status,enabled,freshness,capability,signals:[{descriptor…,
  available,value?,updatedAt?}]}]}`; failures return the existing bounded JSON error envelope.
  It contains no provider credentials/inputs/raw payloads. Producers: integration runtime →
  backend handler; consumers: automation editor service/composable. Existing protected routes are
  unchanged.
- **Automation recipe wire additions (WS `saveAutomation`, HTTP/WS load):**
  - trigger `{type:"integration", name:"<instanceId>/<signal>", instanceId, signal, conditions,
    actions}`;
  - condition `{type:"integration", instanceId, signal, equality, value}`;
  - `NotifyAction.title`/`message` may contain `{{integration:<instanceId>:<signal>}}` placeholders;
  - run history origin `{origin:"integration"}`.
  Older binaries reject unknown trigger/condition types at recipe load; this release accepts all
  existing recipes unchanged. Version: additive → MINOR.
- **Runtime publication hook (internal):** post-commit event `{instanceId, contractVersion,
  revision, resource, at}`; observer contract non-blocking with bounded dispatch owned by hub.
  No new WS broadcast is required in v1; the editor reads the catalog on open/refresh.
- **Freshness/lifecycle semantics:** fresh only; stale/unknown/disabled/unavailable/not_found never
  fires or passes; no restart replay; manual run explicit; failed refresh leaves last-good
  integration data intact but ineligible for signals. No persistence format change: recipes remain
  JSON under `DATA_DIR/automations`; run history keeps its existing store with a new bounded origin
  value; backups need no migration.

## Questions and assumptions

- Q1 — Initial signal capability scope. Proposed (owner: maintainer): weather, air quality,
  alerts and fuel; exclude waste/observation because their useful signals are date/time-relative
  or live-read-only. Consequence if rejected: add capability adapters/tests and time-bound
  evaluation in a follow-up or widen this spec before implementation.
- Q2 — Host-device identity. Proposed: accept the same limitation as spec 104 Q3 — integration
  triggers live inside an existing device automation; no standalone automations. Consequence:
  event timing/conditions still depend on an existing host device; changing the identity model
  remains spec 071's decision.
- Q3 — Recipe shape. Proposed: integration trigger carries `instanceId` + `signal` with
  `name="<instanceId>/<signal>"`; inline WHEN comparison is stored as a matching integration
  condition like the existing device trigger convention. Consequence: manual-run matching and
  run-history trigger names use the composite key; no condition is required for the engine to
  fire on signal change.
- Q4 — Freshness and replay. Proposed: only fresh projected values evaluate; first observation
  seeds baseline without firing; stale/unknown/missing never satisfies; baselines are memory-only.
  Consequence: a warning already active across hub downtime is not re-notified until the signal
  changes again; operators can run manually.
- Q5 — Notification placeholder contract. Proposed: `{{integration:<instanceId>:<signal>}}`,
  strict publish validation, runtime fail-closed resolution, plain text, no partial sends.
  Consequence: removing/renaming an integration leaves recipes unready and notification runs fail
  visibly until corrected; no nested/escaped expressions in v1.
- Q6 — Dispatch loss behavior. Proposed: bounded in-memory per-instance FIFO lane with
  log/visible rejection counter; no durable event replay. Consequence: under extreme overload a
  refresh transition can be missed; manual refresh yields another transition opportunity and the
  counter makes loss observable.
- Q7 — Does notification interpolation ship in this spec or a later one? Proposed: same spec,
  implemented as Phase 2 after trigger/condition evaluation (tasks may split phases); the catalog
  and run-context seams are shared. Consequence: larger diff; can be descoped to a follow-up spec
  without changing trigger/condition behavior.
