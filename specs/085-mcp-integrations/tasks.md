# Tasks: Read-only integrations over MCP

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented

## Contract and adapter

- [x] T001 — Define the narrow MCP integration read model and source; no runtime DTO leak;
  IDs: FR-01, AC-10/11.
- [x] T002 — Implement list/filter/sort and exact/fuzzy/ambiguous query; IDs: AC-01–AC-07.
- [x] T003 — Add the composition adapter mapping runtime DTOs to the MCP model; IDs:
  FR-03, AC-10.
- [x] T004 — Add bounded response-size/behavior notes if resource growth needs a cap;
  IDs: NFR-02.

## MCP surface

- [x] T005 — Add functional `WithIntegrations` option and conditional registration of
  `list_integrations`/`query_integration`; IDs: FR-02.
- [x] T006 — Add `nodeherder://integrations` resource; IDs: AC-08.
- [x] T007 — Update the system prompt guidance; IDs: AC-09.
- [x] T008 — Wire the runtime source from `hub.go` only when available; IDs: FR-03,
  AC-12.

## Verification

- [x] T009 — Adapter tests for list/filter/provider mapping, exact/fuzzy/ambiguous/error,
  source failure and privacy; IDs: AC-01–AC-11.
- [x] T010 — Server tests for tool registration/calls and resource read, plus no-source
  behavior; IDs: AC-08/12.
- [x] T011 — Full backend tests/build/vet and race on MCP/integrations; record results.
- [x] T012 — Update `internal/mcp/README.md`, `docs/integrations.md` and
  `backend/docs/architecture.md`; IDs: FR-04.
- [x] T013 — Bump MINOR to 2.1.0 and record the release note; IDs: FR-04.
- [ ] T014 — After merge, update programme/status docs if needed.

## Review fixes

- [x] T015 — Keep no-source device MCP behavior covered by existing tests and verify
  degraded integrations do not remove device tools.
