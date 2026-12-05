# Spec: Read-only integrations over MCP

ID: 085 | Status: Implemented | Owner: engineering | Updated: 2026-12-05
Constitution: 1.0.0 (proposed) | Components: backend (MCP/integrations)

## Problem, scope, exclusions

MCP exposes devices and the static system prompt, but configured integrations (weather,
waste collections, fuel prices, alerts, air quality) cannot be discovered or read by an
assistant. Their sanitized resources already exist in the integration runtime. This spec
adds a read-only MCP surface for them without exposing private setup inputs, credentials
or provider control.

In scope: `list_integrations`, `query_integration`, `nodeherder://integrations`, prompt
guidance, optional hub wiring, tests and docs. Out of scope: refresh/provider requests,
creating/editing/deleting integrations, setup wizards, credentials, schedules, run
history, and any write tool.

## Scenarios and acceptance

### US-01 — Discover configured integrations (P1)

- AC-01: Given configured integrations, `list_integrations` returns each ID, name, type,
  provider display name (when catalogued), status, enabled/continuous flags, updated time
  and resource IDs.
- AC-02: Given no integrations, the tool returns an empty success list, not an error.
- AC-03: Given an optional `type` filter, only matching integration types/provider prefixes
  are returned; unknown filters return an empty list.

### US-02 — Read one integration (P1)

Independent verification: adapter and MCP tool tests.

- AC-04: Given an exact ID or name, `query_integration` returns the sanitized detail with
  capability-specific `data` projections: waste services/next bin days, weather alerts,
  fuel stations/prices, weather/air-quality views, or a raw fallback for unknown contracts.
- AC-05: Given a fuzzy name matching multiple integrations, the tool returns
  `status:"ambiguous"` with bounded candidates and asks the caller to clarify.
- AC-06: Given no match, the tool returns a bounded `not_found` error; unavailable
  integrations return a sanitized error, never raw repository/provider text.
- AC-07: Given disabled/pending/error integrations, listing still reports them and their
  status; querying returns only saved sanitized data, never a refresh.

### US-03 — Discover integrations from context (P2)

- AC-08: `nodeherder://integrations` returns the same summary list as a JSON resource.
- AC-09: The system prompt names both tools and the resource, states the surface is
  read-only, and tells the model to report updated time/resource revision rather than
  presenting saved results as live measurements.

### US-04 — Privacy and boundaries (P1)

- AC-10: No tool/resource response contains saved search inputs/postcode, credentials,
  credential slot names, operation IDs, run history, schedule state, ETags or private
  provider request data.
- AC-11: The MCP surface calls only saved read methods (`Instances`/`Catalog` mapped to a
  narrow source); it never calls `Refresh`, setup, save or provider HTTP.
- AC-12: Existing MCP/device policy and HTTP/SSE auth/access rules are unchanged; a
  missing/degraded integration runtime omits the integration surface or returns a bounded
  unavailable error without breaking device tools.

## Requirements and success

- FR-01: add read-only integration adapter package with list/query and bounded candidates.
- FR-02: register both tools and the integrations resource; keep device tools unchanged.
- FR-03: wire the runtime source in the composition root only when available.
- FR-04: document tools, resource, privacy and read-only semantics; MINOR release bump.
- NFR-01: each call performs no provider I/O, refresh, write or background work.
- NFR-02: list responses contain summaries only; query resources remain bounded by the
  existing 2 MiB resource validation and instance count.
- NFR-03: responses use bounded, sanitized errors and never leak secrets/household inputs.
- NFR-04: disabled/error/pending states remain distinguishable from success.

## Entities and external interfaces

```
list_integrations {type?: string}
  -> {status:"success", data:{integrations:[{id,name,type,provider,provider_key,
      status,enabled,continuous,updated_at,resource_ids}]}}

query_integration {target_name: string}
  -> {status:"success", data:{integration:{...summary,sources,data:[
       {kind,contract_version,resource_id,revision,values}
     ],error?}}}
  -> {status:"ambiguous", candidates:[{id,name,type,score}]}
  -> {status:"error", error:{code,message}}

resource nodeherder://integrations -> same summary envelope (application/json)
```

Source boundary (MCP package): `Instances()`/`Providers()` read models; composition root
maps runtime `InstanceDTO`/`CatalogDTO` and drops postcode/credentials/runs/schedule.
`Enabled`, `Continuous`, `Status`, `UpdatedAt`, projected `Data`, safe `Sources` and
sanitized `Error` are retained.

## Questions and assumptions

- Q1 — Query semantics: exact ID/name first, then the existing token scorer with bounded
  ambiguity. Resolution is read-local against saved instances.
- Q2 — Resource payloads: decode known contracts into stable views (waste/next days,
  alerts, fuel stations, weather/air quality) and keep the original payload only as an
  unknown-contract fallback. Omit setup inputs/postcode/secrets.
- Q3 — Refresh: explicitly out of scope. A future refresh tool needs a separate spec and
  authorization/rate-limit review.
- Q4 — No integration runtime: omit tools/resource at construction (same as no source) or
  return unavailable; device tools must keep working.
