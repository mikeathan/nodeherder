# ADR-001: Coalesced bbolt device snapshots behind the repository interface

Status: proposed | Date: 2026-12-09
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: engineering; maintainer review pending | Rules: NH-02, NH-04, NH-06, BE-01, BE-02, BE-04

## Context and options

Devices are memory-only (spec 075 deleted the unused file repo and deferred
FEAT-04). Options:

1. **JSON file per device / whole-store JSON rewrite** — simple, but rewrite cost
   grows with device count and torn-write risk needs its own atomic-rename care.
2. **bbolt via `utils/storage`, coalesced latest-wins flush** (chosen) — same
   substrate and durability story as settings/metrics (spec 094 PERF-02);
   one-batch-per-flush gives all-or-nothing snapshots; snapshot-for-backup comes
   free via the existing `Snapshot()` capability.
3. **Persist inside `DeviceLifetimeService.Update`** — captures debounced values
   sooner, but duplicates the `StoreDevice` funnel and risks BE-02 ordering
   (automation must read fresh state before any output callback).
4. **Do nothing / rely on Z2M retained replay** — status quo; battery devices
   stay blank for hours after restart.

Hook point within option 2: the `StoreDevice` funnel plus availability-change
scheduling. Hydration preloads the repository directly (never `Seed`), so no
automation, metrics or broadcast fires from restore; the first real report seeds
normally and the publisher primes from restored values.

## Decision and consequences

Adopt option 2 with the `StoreDevice` funnel. Consequences: ≤1 s snapshot loss on
unclean shutdown (same window as metrics); debounced values reach disk at the
next emitted update; restored devices load as `unknown` with values visible but
uncommandable; automation conditions may read restored values on `unknown`
devices (commands stay `online`-gated, as with today's offline devices);
`devices.db` joins spec-089 backups; bridge inventory stays memory-only.
Reconsider if ghost devices or condition reads on restored state cause harm —
both are recorded follow-ups in the spec, not silent behaviour.

## Supersession

None. Amends the factual note in spec 089 ("none is persisted today") via a
pointer added on completion; spec 089's archive format is unchanged.
