# ADR-001: Stable identities, not advertisement families, own devices

Status: proposed | Date: 2026-12-17
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: none recorded |
Rules: NH-02, NH-03, NH-04. Supersedes the family-key design in spec 126.

## Context and options

The current pipeline derives `Family` from a hash of AD type order, flags, manufacturer
prefix and service UUIDs, then stores evidence/classification/triage under `fam:<family>` for
rotating addresses. This was intended to make rotating phones visible, but it cannot establish
that two advertisements are the same device:

- an empty or flag-only advertisement produces the same signature for unrelated devices;
- Apple Continuity payloads share type/prefix even across different phones and neighbours;
- split advertisement/scan-response frames can produce different signatures for one device;
- a family decision (known/ignored) then hides or labels unrelated devices.

Options:

1. **Keep family grouping, improve the signature.** More heuristics/features, but still has no
   ground truth and risks false merges and privacy overreach; cannot name a phone correctly.
2. **Drop rotating traffic entirely.** Simple and honest for tracked devices, but hides useful
   nearby-traffic counts and still needs a place for discovery/diagnostics.
3. **Stable identity for devices, bounded anonymous summaries for the rest (chosen).** Only
   re-identifiable keys (public/static address, iBeacon payload, Eddystone payload, or a future
   explicitly enrolled IRK identity) own presence, triage, history and positions. Rotating
   advertisers are kept as bounded in-memory counts/type hints and explicitly transient entries;
   they never receive a permanent decision or share classification.

## Decision and consequences

Choose **option 3**.

- **Identity resolver** returns an identity with `Key`, `Kind`, `Stable`, and metadata. Keys are
  derived only from re-identifiable facts. `Family` is removed from evidence/triage semantics;
  any display grouping is a transient hint/type, not a device identity.
- **Metadata enrichment** is allowed per identity as packets arrive (vendor/name/services/tx
  power); a later richer packet updates the display metadata.
- **Rotating advertisements** are counted per source/time bucket and may be expandable as
  "nearby unidentified signals"; they do not appear in the map, do not get permanent evidence, and
  cannot inherit decisions. A future IRK resolver can turn an RPA into a stable identity without
  changing this rule; IRK storage/pairing is excluded pending security review.
- **Legacy data**: stable identity decisions remain; legacy `fam:` rows are not applied to
  identities and are left to existing retention or explicitly cleaned with a documented migration.
  Existing `observations` consumers must tolerate the changed identity set.

Verification: resolver unit tests for public/static/RPA, iBeacon/Eddystone, merged/split AD,
metadata enrichment and legacy decision isolation; contract tests for no-device/rotating summaries.
