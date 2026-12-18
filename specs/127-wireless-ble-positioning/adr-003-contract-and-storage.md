# ADR-003: Version the wireless contract and separate configuration from live state

Status: proposed | Date: 2026-12-17
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: none recorded |
Rules: NH-03, NH-04, NH-06, BE-04, FE-02, FE-05.

## Context and options

The redesigned feature changes the snapshot shape for the current one-proxy increment
(sources/diagnostics, stable identities, per-source readings/range bands, rotating summaries) and
adds calibration/range settings actions. Future map/anchor/position fields are optional seams,
not current scope. The current `observations` WS event and `observation-summaries.db` are already
consumed by the browser and history cleanup; a careless rename would break an existing contract
and could orphan decisions/config.

Options:

1. **Mutate the existing `observations` event in place.** Least code, but silently changes meaning
   for old consumers and makes rollback/compatibility hard.
2. **Keep `observations` as a compatibility projection and add a versioned `wireless` event.**
   Old clients continue receiving a bounded subset; new page consumes the richer payload. More
   serialization code and a transition period.
3. **Replace the event with a versioned payload under the same event name and coordinate a MAJOR
   release.** Single clean contract after migration; requires coordinated backend/frontend
   deployment and explicit old-client rejection/rollback path.

## Decision and consequences

Choose **option 3 with an additive compatibility window where practical**, recorded as one
versioned contract revision in the plan (final choice depends on maintainer's release preference;
do not ship silently breaking changes):

- Add an explicit contract revision on the wireless snapshot/action messages. Browser ingress
  validates every field and rejects malformed/oversized payloads before changing store state.
- If the event/field is renamed or removed, mark the PR **MAJOR** under the repository versioning
  rule and document coordinated update (static frontend served with backend) and rollback.
  Additive optional fields may use **MINOR**; this plan does not claim a bump before review.
- **Configuration** for the current increment (validated tx power/path-loss/source receiver
  offset) is stored through the existing settings/config persistence with validation and
  backup/restore; it survives restart. A later map/calibration extension can add a versioned
  map/anchor record in a dedicated bucket/store without changing this config path. **Live state**
  (readings, range windows, rotating summaries, and future positions/trails) is memory-only with
  bounded sizes and is never restored as current.
- **Existing data**: keep `observation-summaries.db` rows harmless; stable identity keys keep
  working; family-key rows are not applied to new identities and age out under the existing
  30-day retention (or a documented one-time cleanup). Decisions for stable keys persist; no raw
  advertisement payloads enter logs/storage.
- **Security/lifecycle**: no new public route; use existing authenticated WS/HTTP/settings
  patterns. Any future IRK storage needs encrypted-at-rest handling and its own ADR before use.

Verification: contract parser tests for old/new/malformed payloads; store tests for versioned
config, backup/restore and legacy rows; race tests for ingest/solver/config updates; migration
and rollback notes in the plan.
