# Plan: Integration signals in automation triggers, conditions and notifications

Spec: [spec.md](spec.md) | Status: Draft — implemented locally; reviewer corrections applied; maintainer review pending | Author: agent draft for maintainer review | Updated: 2026-12-19
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed), frontend 1.0.0 (proposed)
ADR: [ADR-001 capability-owned signal boundary](adr-001-integration-signal-boundary.md)

## Context and design

Observed current behavior:

- Capabilities implement optional domain interfaces in
  `backend/internal/integrations/capabilities/registry.go` (`SourceProvider` is the existing
  example); resources are `models/integrations.Resource` JSON with capability-owned projections in
  `backend/internal/integrations/capabilities/{weather,airquality,alerts,fuel}`.
- `backend/internal/integrations/runtime/publication_result.go` (`finishSnapshot`) stores a
  validated normalized resource inside the repository transaction; `response.go` handles previews
  (`owner.test`) and unchanged 304 checks (`finishUnchanged`); `service.go` (`instanceDTO`) projects
  on read; local providers resolve on read and have no stored publication event.
- `backend/internal/automations` registers trigger/condition/action types through reflect-based
  registries in `trigger.go`, `condition.go`, `action.go`. Recipes are cloned/validated/rebuilt on
  publish in `engine.go`/`device.go`; `sun.go`/`sun_handler.go` are the precedent for a second
  primary input that never selects from device payloads. `notify_action.go` is bound to the
  hub's notifier at publish.
- `backend/internal/controllers/hub-controller.go` owns the engine, handlers, lanes, event-hub
  wiring and shutdown. `backend/internal/hub.go` wires the integration service, automation
  handlers, notifier and routes before serving.
- Frontend automation types live in `frontend/src/types/automation.type.ts`, wire helpers/guards
  in `frontend/src/contracts/automations.ts`, sentence/validation logic in
  `frontend/src/domain/automation.ts`, history origin guard in
  `frontend/src/domain/automation-history.ts`. The sentence-builder components are in
  `frontend/src/components/automations/editor/` (`TriggerCard.vue`, `ConditionRow.vue`,
  `actions/NotifyAction.vue`). Integration contracts/services follow
  `frontend/src/contracts/integrations/`, `frontend/src/services/integrations.service.ts`, and
  the mock server in `frontend/tools/server/routes.mjs`/`ws.mjs`.

Design (smallest suitable design; ADR-001 owns the boundary decision):

### 1. Capability signal model and adapters (Phase 1)

- Add `backend/models/integrations/signal.go` with value types shared by capabilities, runtime,
  automations and the API DTO:
  - `SignalKind` (`number`, `enum`), `SignalOption{Value, Label, Rank *int}`, and
  - `SignalDescriptor{ID, Label, Kind, Unit, Ordered, Options}`;
  - `SignalValue{Kind, Number *float64, Text string}` with explicit availability/absence
    semantics (a missing/null field is represented as absent, never a zero value).
- Extend `capabilities.Registry` with optional `SignalProvider` (beside `SourceProvider`):
  descriptors for a capability version plus `ReadSignal(projectedResource, signalID)` returning a
  typed value or a bounded error/unavailable result. Registry methods must reject unknown/removed
  capabilities and unknown signal IDs without decoding provider payloads in callers.
- Implement `signals.go` in `internal/integrations/capabilities/{weather,airquality,alerts,fuel}`
  for the v1 signal table in spec FR-01. Each adapter reads only its own concrete model type after
  `Validate`/projection, preserves nullability, uses declared units/vocabularies and derives
  alert severity/level ordering (unranked `unknown` never satisfies ordered comparisons). Waste
  and observation expose no signals in v1. No frontend capability branches are added.

### 2. Runtime signal reads and publication hook (Phase 1)

- Add `backend/internal/integrations/runtime/signals.go` (types may reuse
  `models/integrations` descriptors and a sanitized DTO in `runtime/dto.go`):
  - `SignalCatalog() ([]SignalInstanceDTO, error)` enumerates configured instances from the
    repository without provider I/O, resolves the compiled capability/definition (including
    local/disabled/error records where possible), projects saved resources with existing
    `projectResource`/`instanceDTO` rules, and returns sanitized descriptors, current typed
    scalar values, availability, freshness, status and enabled flag. It never returns inputs,
    credentials, raw JSON or provider bodies.
  - `ReadSignal(instanceID, signalID) (model.SignalValue, error)` (used by condition evaluation
    and notifications) requires a ready, enabled instance with a fresh projected resource and a
    known descriptor; otherwise return bounded reasons (`not_found`, `disabled`, `stale`,
    `unavailable`, `unknown_signal`) safe for logs/tests. `ReadResourceSignal(instanceID,
    resource, signal)` revalidates instance existence/enabled/ready/failure state and re-projects
    the committed publication with `s.clock.Now()` at evaluation time, so a queued event cannot
    fire after deletion/disable/failure or TTL expiry. Projection happens under the existing
    service lock using `s.clock.Now()`; no network I/O.
  - Add a post-commit signal-configuration observer (`SetSignalConfigObserver`) invoked after
    instance update/removal and successful definition changes outside the service lock; hub wires
    it to engine revalidation and baseline cleanup.
- Add `PublicationEvent{InstanceID, ContractVersion, Revision, Resource, At}` and a mutex-guarded
  observer registration on `runtime.Service` (e.g. `SetPublicationObserver`/option) called by hub
  wiring before serving. Extend `operationPublication` with an optional publication capture;
  `finishSnapshot` fills it with the stored projected resource/revision/instance id (not for
  previews). In `execute`, after `repo.Update` returns nil and the service mutex is released,
  invoke the observer with the event. Observer invocation must be non-blocking by contract and
  isolated from provider workers; `finishUnchanged`, failed/fenced operations, setup previews,
  `publishLocal`/local read-time projection and lifecycle state changes emit nothing. Add a
  bounded counter/log for observer/lane rejections.

### 3. Automations model, validation, evaluation and dispatch (Phase 1)

- Add `backend/internal/automations/integration.go` with:
  - `IntegrationTriggerType = "integration"` registered in `triggerTypeRegistry`; struct
    `IntegrationTrigger{BaseTrigger; InstanceID, Signal string}` with custom `UnmarshalJSON`
    mirroring `SunTrigger`. `NewIntegrationTrigger` builds the default editor shape. `Name` is
    the stable composite key `<instanceId>/<signal>`; static validation checks bounds/non-empty
    format and name consistency. `AffectedBy` always returns false (spec 068 boundary);
    `Process` validates descriptor-aware fields through the run context and uses the shared
    condition gate with `allowWithoutConditions: true`, `requireValueChange: false`.
  - `IntegrationConditionType = "integration"` registered in `conditionTypeRegistry`; struct
    `IntegrationCondition{BaseCondition; InstanceID, Signal string; Value any}` with
    descriptor-aware operator/value validation and evaluation through the run context's signal
    reader. `DependsOn` returns false; `HasValueChanged` returns true; unavailable/stale/wrong
    type/unsupported operator evaluates false. Shared pure comparison helper supports numeric
    operators (`=`, `<`, `<=`, `>`, `>=`) and enum equality/ordered rank comparisons, with table
    tests.
  - Bounded placeholder template parser/formatter for notify actions (below).
- Bind the signal service into published generations the same way as notifier/run observer:
  add an engine option (e.g. `WithIntegrationSignals`) and a small consumer interface in
  `internal/automations` implemented by an adapter over `runtime.Service` (`ReadSignal`,
  `SignalCatalog`/descriptor resolution). `AutomationEngine` stores it and validates integration
  references/placeholders after `Configure` before publication (defense in depth for WS saves and
  reloads); `Device` receives the bound reader so every run context (device, sun, manual,
  integration) exposes a signal reader plus an optional triggering-snapshot overlay. Preserve
  `NewRunContext` signature for existing tests; add a functional option/new constructor for the
  integration reader.
- Update `trigger_dependencies.go` to skip `IntegrationTrigger` primary names like `SunTrigger`
  (conditions still indexed only for device routing; integration conditions `DependsOn` false);
  update `validateRecipeHost` in `engine.go` to skip integration trigger names when validating a
  replacement device, while still validating expose conditions. Add `AutomationOriginIntegration
  = "integration"` in `run_history.go`; record it for publication-started runs in the new
  evaluation path; manual runs stay `AutomationOriginManual`.
- Publication evaluation (`engine.go`/`integration.go`):
  - controller registers one observer that submits each `PublicationEvent` to an owned
    `lanes.Executor` keyed by instance id (bounded capacity, name e.g. `integration automations`),
    wired on the hub lifetime context and shut down/joined with the hub. Rejected submissions are
    logged and counted (reuse/extend system health lane diagnostics if practical); no blocking of
    the integration worker. Shutdown stops intake; accepted tasks finish or are cancelled by the
    existing lane shutdown policy; no leaked goroutines.
  - engine handles an event by selecting published, enabled automations whose integration triggers
    reference that instance/signal, using a derived index or bounded scan over `ready`. For each
    matching trigger it extracts the typed signal from the event's projected snapshot, requires
    fresh availability, seeds a missing baseline without firing, updates the baseline on change,
    and only on a typed change evaluates conditions and executes matching triggers once in recipe
    order. Baseline map is mutex-protected, bounded by configured integration triggers, reset on
    engine reload/publication replacement for changed/removed triggers, and never persisted.
  - Integration instance removal/change and provider definition changes trigger engine reference
    revalidation: affected ready recipes become rejected/unready with a bounded issue without
    changing stored JSON, rejected recipes retry when references return, and removed-instance
    baselines clear. `validAutomationOrigin` accepts the new `integration` origin on restore.
  - Run context for integration events overlays the triggering instance's event snapshot over the
    live signal reader so conditions/interpolation see the publication that caused the run while
    other referenced instances read current fresh snapshots. Stale/missing/unknown/disabled/failed
    reads evaluate false. Host device exposes are looked up fresh at run time like sun triggers;
    the existing `Device.EvaluateTrigger`/`HandleManual` path remains the manual entry point.
  - Existing `Device.Evaluate`, `EvaluateScheduledTrigger`, spec-068 dependency-only behavior and
    sun timers remain untouched.

### 4. Notify interpolation (Phase 2, same spec)

- Extend `backend/internal/automations/notify_action.go`:
  - `Configure` keeps raw length/rune checks and additionally parses placeholders. Valid grammar:
    `{{integration:<instanceId>:<signal>}}`; instance/signal tokens are bounded, non-whitespace,
    descriptor-validated; malformed or unknown reserved `{{integration:...` placeholders fail save
    with bounded errors. Other double-brace text remains literal plain text so existing recipes
    load/execute unchanged (AC-18); only the reserved `{{integration:` syntax is parsed.
  - `Execute` resolves each placeholder through the run context's signal reader (trigger overlay
    or current fresh snapshot), formats numbers with descriptor unit/label and enums with option
    labels as bounded plain text, rejects unavailable/stale/disabled/removed references with a
    bounded error before sending, and enforces rendered title ≤120/message ≤1000 runes. It calls
    the existing sender once with resolved plain text; no HTML/script evaluation and no device
    command/step/preset changes.
- Add a pure template parse/format helper in `integration.go` (or companion source with matching
  `_test.go`) used by both `Configure`/`Execute` and tests.

### 5. Protected catalog transport and hub wiring (Phase 1)

- Add a narrow handler in `backend/internal/api/automation_signals.go` exposing
  `GET /api/automations/integration-signals` through the existing authenticated router in
  `backend/internal/hub.go` (registered beside the automation trigger/history routes). The
  handler delegates to a small `automationSignalCatalog` interface implemented by the integration
  service adapter; it never imports runtime internals beyond the sanitized DTO and returns the
  existing JSON error envelope on unavailable storage. Add OpenAPI schema/path.
- In `hub.Register`, after the controller/engine is constructed, bind the integration signal
  adapter and register the runtime publication observer with the controller's dispatcher. Wiring
  must be safe if connections are degraded/nil; existing hub tests without connections keep
  working (no integration triggers resolve -> no execution).

### 6. Frontend editor, contracts and mock (Phase 1 + Phase 2)

- Types/contracts/domain:
  - `frontend/src/types/automation.type.ts`: add `IntegrationTrigger` (`type: 'integration'`,
    `instanceId`, `signal`, composite `name`), `IntegrationCondition`, `TriggerTypes`/
    `ConditionTypes` additions, `IntegrationOrigin` in `AutomationOrigin`; narrow type guards
    (`isIntegrationTrigger`, `isIntegrationCondition`).
  - `frontend/src/contracts/automations.ts`: create/inspect helpers, payload cleanup, summary/
    validation integration; maintain existing `isSunTrigger` and action guards. New
    `frontend/src/contracts/integration-signals.ts` parses the catalog response (instance fields,
    descriptor kinds/options/units/ranks, nullable current values) and rejects malformed data.
  - `frontend/src/domain/automation.ts`: extend summaries/`describeCondition`/`describeTrigger`/
    `describeTriggerParts` and validation. Generalize the matching-event-condition helper so an
    integration trigger's inline WHEN comparison is stored as a matching `IntegrationCondition`
    and removed from Only-if rows (mirroring `setDeviceTriggerProperty`), while preserving device
    behavior. Add template validation/token extraction helpers; reuse existing `utils/units.ts`
    `formatWithUnit` for any unit-bearing previews (no ad-hoc unit concatenation).
  - `frontend/src/domain/automation-history.ts`: accept/label `integration` origin in runtime
    guard and origin labels.
- Services/composable:
  - `frontend/src/services/automation-signals.service.ts` calls the protected route through
    `src/contracts/api.ts` `fetchWithAuth` (no `VITE_*` secrets) and parses via the new contract.
  - `frontend/src/composables/useIntegrationSignals.ts` lazily loads/caches the catalog for the
    editor page (abort/stale guard, loading/empty/error state, refresh on page focus if needed),
    exposing instances/signals/current availability and helper lookup for descriptors. No
    competing device/integration truth.
- Editor UI:
  - Add shared `frontend/src/components/automations/editor/IntegrationSignalFields.vue`
    (instance, signal, operator, enum/numeric value with unit/option labels, missing/disabled/stale
    explanation) used by `TriggerCard.vue` and `ConditionRow.vue`.
  - `TriggerCard.vue`: add third WHEN kind (“An integration changes”); choosing an instance/signal
    updates `name`/matching integration condition via domain helper; keeps actions/conditions when
    switching kinds as today. `ConditionRow.vue`: add integration condition kind and add-condition
    menu button. `actions/NotifyAction.vue`: placeholder insertion controls (choose instance +
    signal, insert token) plus help and validation error display; keep plain textarea/title
    behavior unchanged when no tokens.
  - `AutomationEditor.vue`/`useAutomationDraft`: load catalog via composable; pass dropdown data
    and issue context; show integration-missing/unavailable warnings; no provider I/O. Update
    `AutomationList.vue`/`AutomationHistoryDialog.vue` labels via domain helpers.
  - Paragraph/help copy states host-device scope, fresh-only semantics, no replay, and that
    notifications send the literal template if unresolved? (Correction: unresolved fails, so copy
    says missing values fail the action visibly). Ensure accessible names for new controls,
    keyboard operation, status not colour alone, and no overflow at 390/1280.
- Mock/tooling:
  - `frontend/tools/server/routes.mjs` adds `GET /api/automations/integration-signals` with
    synthetic instances covering weather, air quality, alerts and fuel (plus one disabled/stale
    case), and updates `routes.test.mjs`; `ws.mjs` saveAutomation already round-trips arbitrary
    recipe JSON, but test fixtures/helpers must accept new trigger/condition shapes.
  - Do not add real household/provider data; reuse synthetic IDs/labels.

### 7. Documentation and contracts

- `docs/api/openapi.yaml`: add `/api/automations/integration-signals` (auth, response schema,
  errors) and document additive automation recipe trigger/condition/origin/template fields where
  automation schemas are described.
- `docs/api/websocket-events.md`: update automation recipe/save/load notes and `automationRun`
  origin values; no new WS event.
- `backend/docs/architecture.md#automation-routing`: add the integration-publication primary
  path, freshness/baseline/no-replay rules, per-instance FIFO lane and device-index exclusion.
- `specs/068-automation-feedback-loop-guard/spec.md`: additive addendum recording the
  publication-primary integration trigger (no `AffectedBy` widening, no device payload path),
  matching the spec-104 addendum style; update its plan if the plan carries the invariant.
- `specs/README.md`: add 131 row; update README feature wording if appropriate; keep `TODO.md`
  pointer-only.

## Constitution Check

Results are design checks only; execution evidence is recorded during implementation.

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | spec.md states outcome/scope/acceptance, resolved/proposed Q1–Q7 recorded with consequences; ADR-001 records boundary choice | PASS (design) | PASS (local checks; maintainer review pending) |
| NH-02 | Integration trigger is a primary publication input (`AffectedBy` false, device index excludes); stale/missing never passes; baseline no replay; actions fail loudly; existing device feedback guard unchanged; spec-068 addendum | PASS (design) | PASS (local checks; maintainer review pending) |
| NH-03 | New route protected by established session middleware; catalog/errors/history exclude credentials, inputs, raw payloads; plain-text fail-closed notifications; no provider I/O in reads | PASS (design) | PASS (local checks; maintainer review pending) |
| NH-04 | Capability-owned signals via optional registry interface; runtime/automations/frontend narrow boundaries; additive wire contract; ADR-001; OpenAPI/WS/architecture updates | PASS (design) | PASS (local checks; maintainer review pending) |
| NH-05 | Acceptance mapped below to adapter/runtime/automation/route/Jest/Playwright tests; failures/boundaries (stale/missing/removed/disabled/oversized) included; synthetic fixtures only | PASS (design) | PASS (local checks; maintainer review pending) |
| NH-06 | Fresh-only semantics; no zero-coercion; baseline/dispatch memory-only and bounded; shutdown cleanup; failure feedback via run history/inbox; rollback documented | PASS (design) | PASS (local checks; maintainer review pending) |
| BE-01 | Signal descriptors/extraction in capability packages; runtime projects/reads; automations domain independent of transports; handler delegates; tests use fakes/httptest | PASS (design) | PASS (local checks; maintainer review pending) |
| BE-02 | No DeviceLifetimeService change; device/sun/manual paths unchanged; dependency index/re-target changes tested; no device payload can select integration trigger | PASS (design) | PASS (local checks; maintainer review pending) |
| BE-03 | Owned hub-lifetime lane with bounded queue, FIFO per instance, shutdown stop/join; mutex baseline; observer non-blocking; race tests on automations/runtime | PASS (design) | PASS (local checks; maintainer review pending) |
| BE-04 | No storage schema/query change; recipes JSON additive; history origin additive; no migration; existing fixtures cover old recipes | PASS (design) | PASS (local checks; maintainer review pending) |
| BE-05 | New protected route documented in OpenAPI with errors/success; WS recipe contract documented; MCP unchanged | PASS (design) | PASS (local checks; maintainer review pending) |
| FE-01 | Types/contracts/domain helpers/services/composable own reusable behavior; editor components remain presentation; no new state library | PASS (design) | PASS (local checks; maintainer review pending) |
| FE-02 | Backend catalog/recipe payloads mirrored in `types/` and validated at ingress in `contracts/`; mock route/fixtures updated; existing recipe compatibility checked | PASS (design) | PASS (local checks; maintainer review pending) |
| FE-03 | Catalog loading/empty/error/offline states; stale/disabled/missing shown truthfully; no optimistic command/state; no silent retries/provider calls | PASS (design) | PASS (local checks; maintainer review pending) |
| FE-04 | New controls labelled/keyboard/focus-visible; errors inline; status not colour-only; 390/1280 browser checks and axe/keyboard coverage planned | PASS (design) | PASS (local checks; maintainer review pending) |
| FE-05 | No secrets/household values in browser storage/logs/bundles; auth via existing helpers; notification templates plain text; mock data synthetic | PASS (design) | PASS (local checks; maintainer review pending) |

## Contracts, data, rollout

- **Capability interface (internal):** optional `SignalProvider` exposes descriptors and typed
  extraction from a projected `model.Resource`; capabilities without it contribute no signals.
  Registry methods fail closed for unknown signals/capabilities. `models/integrations/signal.go`
  is the shared Go type; catalog DTO is a new sanitized runtime DTO.
- **Runtime observer (internal):** post-commit `PublicationEvent` emitted after successful
  non-local snapshot publication, outside service locks; observer must return promptly and is
  responsible for enqueueing to its bounded lane. No external WS broadcast in v1.
- **HTTP:** additive protected `GET /api/automations/integration-signals`; response schema in
  OpenAPI; all existing routes/auth unchanged.
- **Automation recipes (WS `saveAutomation`/load):** additive `integration` trigger and condition
  shapes and composite trigger name; existing trigger/condition/action objects serialize and
  deserialize unchanged. Notify title/message placeholders are optional strings; no new fields on
  `NotifyAction`.
- **Run history:** additive `origin:"integration"`; existing origins remain; old stored history
  with old origins stays readable. Old frontends that do not know `integration` reject/skip such
  live frames until updated; new frontend accepts all four.
- **Persistence/deployment:** no DB/storage migration; baseline/dispatch memory-only; recipes are
  existing JSON files under `DATA_DIR/automations`; backend/frontend deploy together as the normal
  image set. Rollback note: remove integration recipe parts before downgrading, or stay on this
  release; older binaries reject unknown trigger/condition types at load. Version bump: MINOR
  (additive user-visible capability/contract). Recovery: failed refresh keeps integration
  last-good data (existing behavior) while signal reads fail closed; operator can correct a
  removed reference or run manually after a fresh publication.

## Traceability and verification

Planned tests use only synthetic fixtures/fake clocks/fakes/httptest; no household device or live
provider checks.

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-07/08/10 | `models/integrations/signal.go`, `capabilities/{weather,airquality,alerts,fuel}/signals.go`, `capabilities/registry.go` | Companion Go tests: descriptor table/unit/options/rank; null/missing -> unavailable; typed extraction; ordered/unordered comparison rules; registry unknown capability/signal; adapter projections | PASS (local checks; maintainer review pending) |
| FR-02, AC-01/04/09/10 | `internal/integrations/runtime/signals.go`, `internal/api/automation_signals.go`, `internal/hub.go` | `runtime/signals_test.go`: catalog sanitization with no provider inputs or secrets; fresh/stale/disabled/missing reasons; delayed TTL/removed/disabled/failed-publication evaluation-time rejection and config observer; handler tests auth/envelope/errors; mock parity | PASS (reviewer correction round) |
| FR-03, AC-03/17 | `runtime/{publication_result.go,publication_observer.go,coordinator.go,response.go,service.go}`, `controllers/hub-controller.go`, `controllers/hub-controller_internal_test.go` | Runtime tests: observer only after committed non-preview publication; none for 304/failure/fenced/disabled/deleted/local; per-instance FIFO, bounded rejection counter, shutdown stop/join; race on runtime/automations | PASS (local checks; maintainer review pending) |
| FR-04/05, AC-01/02/04/06/08 | `automations/integration.go`, `trigger.go`, `condition.go`, `trigger_dependencies.go`, `engine.go` | Companion `integration_test.go`/`trigger_test.go`/`condition_test.go`/`trigger_dependencies_test.go`/`engine_test.go`: wire round-trip/validation/name key, operator/type/rank matrix, stale/missing false, `AffectedBy` false, device-index exclusion including IntegrationCondition, retarget skip, publish validation/unready | PASS (reviewer correction round) |
| FR-06, AC-03..AC-06/AC-15/16 | `automations/{engine.go,device.go,context.go,run_history.go,integration.go}`, `automations/{engine,device,run_history,run_history_store}_test.go`, `controllers/hub-controller.go`, `controllers/hub-controller_internal_test.go` | `engine_test.go`/`device_test.go`/`run_history_test.go`/`run_history_store_test.go`: first publication baseline/no fire; changed value fires once; unchanged/disabled/stale never; manual run; origin integration persisted across restart; live reference revalidation demotes/recovers recipes and clears baselines; controller change delegation; failure joined/recorded | PASS (reviewer correction round) |
| FR-07, AC-11..AC-13 | `automations/integration.go`, `notify_action.go` | `integration_test.go`/`notify_action_test.go`: parser rejects malformed reserved/oversized tokens while literal braces load unchanged; interpolation from trigger overlay/current fresh snapshot with units/labels; missing/stale/disabled fails without send; rendered length limits; plain text; no-placeholder regression | PASS (reviewer correction round) |
| FR-08, AC-01/02/11/14/15 | `frontend/src/types/automation.type.ts`, `contracts/automations.ts`, `contracts/integration-signals.ts`, `domain/automation.ts`, `domain/automation-history.ts`, `services/automation-signals.service.ts`, `composables/useIntegrationSignals.ts`, editor components | Jest 7 suites/72 tests: contracts, domain/template literal compatibility, service, composable loading/error/retry/abort, summaries/validation/history; Playwright `automations.spec.ts` create/save/reopen, disabled/stale notice, missing-signal then missing-instance visible enum preservation + save rejection/local issues/no send, desktop+mobile layout/keyboard (22/22) | PASS (reviewer correction round) |
| FR-09, AC-14..AC-18 | docs/OpenAPI/WS/architecture/spec 068 addendum, `specs/README.md`, mock server | Redocly lint valid (127 warnings, 0 errors); OpenAPI additive trigger/condition/notify/origin schemas; spec index count/date; mock route exercised by Playwright; existing automation/device/sun/notify e2e regressions; review rollback wording and version bump | PASS (reviewer correction round) |

Commands (planned, to record actual results at handoff):

- Backend from `backend/`: `go test ./...`, `go build ./...`, `go vet ./...`,
  `go test -race ./internal/automations/... ./internal/integrations/... ./internal/controllers/... ./internal/api/...`
  (target affected packages; no real-device/proxy checks).
- Frontend from `frontend/`: `npm test -- --runInBand`, `npm run lint`, `npm run build`,
  `npm run type-check:e2e`, targeted Playwright
  `npm run test:e2e -- --project=desktop --grep ...` and mobile for `@responsive` automation
  specs, plus existing device/sun/notify automation cases. Note any pre-existing suite/environment
  failures separately rather than masking them.
- Docs: YAML parse/OpenAPI lint if available, `git diff --check`, link checks.

## Debt, risks, exceptions

- Host-device identity limitation: an integration trigger is only usable inside an existing device
  automation; no standalone automations (same accepted limitation as spec 104 Q3; own spec 071
  decision).
- No time-relative signals or background freshness/day-rollover re-evaluation in v1; waste and
  local observation providers expose no signals. A date-before-collection reminder or daily
  forecast signal needs a separately designed scheduled evaluation spec.
- In-memory baselines and bounded dispatch mean restart/overload can skip a transition; no replay
  is intentional (avoids stale actuation) and rejection is observable, not silent. There is no
  durable signal event log.
- Condition evaluation during one run may read a newer current snapshot for another instance than
  the exact triggering publication; the triggering instance uses the event overlay. No provider
  I/O is performed during evaluation, and no provider values are cached beyond existing runtime
  projections.
- No exceptions requested; proposed Q resolutions in spec.md remain for maintainer review.

## Completion

Implemented locally on 2026-12-19 with `spec.md`, `plan.md`, `tasks.md`,
`adr-001-integration-signal-boundary.md`, application changes and documentation updates.
Evidence is recorded in `tasks.md` and the traceability table above. Residual gaps: package-wide
`go test ./...`/`go build ./...` patterns hit pre-existing permission-denied
`backend/data/device-providers`; explicit package sweeps/build/vet/race pass. Full Jest has six
pre-existing Node-18/locale/File environment failures (186 suites/1362 tests pass); the Node
mock route unit test requires Node 24's global WebSocket, while the browser flow exercises the
route and passes. OpenAPI lint is valid with existing warnings. Maintainer review decisions for
Q1–Q7 and final diff review remain pending; no approvals are claimed and no exceptions were
requested. Version bump: MINOR 3.16.0 (additive capability/contract/UI).

## Reviewer correction round (2026-12-19)

An independent review identified and this round fixed: persisted `integration` run-history origin
restore; evaluation-time revalidation of queued publication overlays and last-good data after
disable/delete/failure/TTL expiry; live instance/definition observer driving engine revalidation
and baseline cleanup; pollen descriptor unit alignment with existing air-quality contracts
(`grains/m³`); device dependency index for integration conditions; frontend unavailable enum/
selector value preservation; OpenAPI schema and spec-index completeness; test ownership split into
companion test files plus composable/E2E missing-reference coverage; and literal double-brace
compatibility. Final local checks after corrections: explicit Go package sweep, build and vet pass;
targeted `-race` packages pass; frontend lint 0 errors (112 pre-existing warnings),
`type-check:e2e`, production build pass; full Jest 187 suites/1,365 tests pass with the same six
pre-existing Node-18 environment failures; Playwright automations desktop+mobile 22/22 pass;
OpenAPI YAML/Redocly valid. No real-device tests run; maintainer review/approval not claimed.
