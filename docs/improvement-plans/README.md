# Improvement plans (2026-12 review)

Programme-level plans produced from the 2026-12-03 review of the backend, frontend, deployment,
CI, tests and documentation. Each file groups one area into **workstreams** with stable IDs,
evidence, a proposed design, constitution checks and proposed verification.

These are plans, not authorisation. Under [NH-01](../../.specify/memory/constitution.md) and the
[SDD workflow](../sdd/README.md), a behaviour-changing workstream gets its own
`specs/<id>-<name>/` spec → plan → tasks when it is picked up; the workstream text here is
that spec's starting point. Documentation-only and mechanical workstreams may use NH-01's
lightweight path. Nothing here records approval, ratification or an exception.

## Plans

| # | Plan | Prefix | Focus |
| --- | --- | --- | --- |
| 01 | [Security](01-security.md) | SEC | Public routes, secrets in git, auth hardening, exposed ports (implemented: spec 075; optional TLS profile: spec 108; current-tree household-data cleanup: spec 109) |
| 02 | [Backend correctness](02-backend-correctness.md) | BEC | Concrete bugs: caches, MQTT, shutdown, timezone, status codes (implemented: spec 075) |
| 03 | [Performance](03-performance.md) | PERF | WS fan-out, metrics storage, write amplification, hub-state cache (implemented: PERF-01 spec 076; PERF-03 spec 088; PERF-05/07/09 and PERF-08 round-trip spec 092; online compaction and registry topics spec 101; complete online compaction spec 116/118; log responsiveness spec 114) |
| 04 | [Frontend and UI](04-frontend-ui.md) | FEUI | Reconnect, command feedback, dead code, dependencies, panel/PWA (implemented: FEUI-07 spec 092; FEUI-08 axe checks and automation operations spec 117; follow-up 2026-12-26 adds FEUI-11…19) |
| 05 | [Deployment](05-deployment.md) | DEP | Images, Compose, nginx, health, backups, multi-arch (implemented: spec 083–084; DEP-06/07 specs 089–090; DEP-08/09 spec 098, local checks; review pending) |
| 06 | [CI and tooling](06-ci-tooling.md) | CI | Linting, vulnerability scanning, pinning, releases (implemented: CI-01/02 spec 078; CI-07 release notes spec 099, live run UNRUN) |
| 07 | [Test coverage](07-test-coverage.md) | TST | Regression tests for the findings, smoke stack |
| 08 | [Documentation](08-documentation.md) | DOC | Stale docs, missing references, repository hygiene (implemented locally: DOC-02…DOC-09, OpenAPI CI lint spec 120; TODO issue creation and DOC-01 deferred) |
| 09 | [Features](09-features.md) | FEAT | New capabilities ranked by value for effort (implemented: FEAT-01 spec 082; FEAT-02 spec 092; FEAT-09 spec 108; FEAT-10 spec 116; FEAT-12 spec 149 local checks; follow-up 2026-12-26 also adds FEAT-13) |
| 10 | [E2E speed and reliability](10-e2e-speed-and-reliability.md) | E2E | Faster, deterministic browser tests (implemented: E2E-01 spec 075; E2E-02/08 spec 077; E2E-06/07/08/10/11 spec 096; E2E-09 spec 101, local checks) |

## Suggested order

1. **Done:** plans 01/02 (spec 075), FEUI-01…03, E2E-01, PERF-01 (spec 076), E2E-02 and the
   dependency-cache/per-shard-build part of E2E-08 (spec 077), CI-01 and CI-02 (spec 078).
2. **Done (specs 080–081):** E2E-03…E2E-05, CI-03, CI-04 (range scan; maintainer still owns
   rotation), CI-08 and FEUI-04.
3. **Done (specs 088–090):** PERF-03, DEP-06, DEP-07.
4. **Done (spec 092):** FEAT-02, FEUI-07, PERF-05, PERF-07, the PERF-08 round-trip and
   PERF-09, including hub-zone history calendar boundaries, daily buckets, custom ranges, panel/
   spatial/status clocks and chart ticks, plus MCP explicit `from`/`to` ranges. **Done (spec 094):**
   PERF-00, PERF-02, PERF-04, PERF-06 and the PERF-08 level policy. **Implemented (spec 095):**
   FEAT-08 history rollups (local checks; maintainer review pending). **Implemented (spec 099):**
   CI-07 GitHub Release notes (local checks; live run UNRUN). **Implemented (spec 098):**
   DEP-08/DEP-09 native templates and upgrade runbook (local checks). **Implemented (spec 101):**
   E2E-09 per-worker isolation, online metrics compaction and the registry-backed MQTT
   authority (local checks; first two-worker CI run pending). **Done (docs, local checks):**
   DOC-02…DOC-09; DOC-01 remains deferred to SEC-01/maintainer action.
5. **Features:** FEAT-01 (health), FEAT-02 (hub settings), FEAT-08 (history rollups, spec 095),
   FEAT-04 (last-known device state, spec 102) and FEAT-05 (backup UI/scheduling/staged restore,
   spec 103) are implemented locally; FEAT-06 (spec 104) and FEAT-07 ntfy-only v1
   (spec 105), plus the spec-106 recipe-storage move their live testing exposed,
   are implemented locally; FEAT-09 (spec 108) HTTPS and FEAT-11 panel kiosk
   (spec 110) are implemented locally; FEAT-10 Prometheus `/metrics` is implemented by spec 116;
   FEAT-03 was dropped with SEC-03. Automation follow-ups are implemented locally: run history (spec 071),
   orphaned-recipe recovery/re-targeting (spec 107), persistent run history/failure inbox
   (spec 115), and row failure visibility/cleanup/accessibility operations (spec 117);
   ESPHome transport hardening and ignored-frame diagnostics are in spec 119; OpenAPI
   CI lint and verification rollout checks are in spec 120 (local checks; external rollout
   gates and maintainer review remain). FEUI-10 global search/command palette is implemented
   locally by [spec 136](../../specs/136-global-search-command-palette/spec.md) (local
   checks; bulk device actions remain open).
6. **Follow-up (2026-12-26):** [plan 04](04-frontend-ui.md#follow-up-review-2026-12-26)
   adds FEUI-11…19 from the current-tree UI/UX review (cross-signal attention,
   actionable automation failures, automation search/context, add-device onboarding,
   panel night window, area health, palette actions and assistant control);
   [plan 09](09-features.md#follow-up-review-2026-12-26) adds FEAT-12 (Power
   consumption overview, implemented locally by [spec 149](../../specs/149-power-consumption-overview/spec.md)
   in the Home `Power` lens) and FEAT-13 (multiple automations per device / standalone
   trigger sources). FEAT-14 (energy tariff settings and Power-lens cost estimates) is
   implemented locally by [spec 153](../../specs/153-energy-tariff-and-power-cost/spec.md).
   FEUI-10 bulk device actions remains open.

Cross-plan dependencies are listed in each workstream's *Depends* column.

## Status keys

- **Severity**: H (security, data loss, outage), M (wrong behaviour, noticeable cost), L (hygiene).
- **Effort**: S (≤1 day), M (2–5 days), L (>1 week).
- **Evidence**: *verified* = read in code/CI data on 2026-12-03; *needs check* = inferred, confirm
  first when the spec is written.

## Not reviewed in depth

Observations, integrations runtime, spatial/presence engine, automation engine internals,
ESPHome provider and most Vue screens were only skimmed. `.env*` files were not read.
govulncheck, `npm audit` and bundle analysis were not run.
