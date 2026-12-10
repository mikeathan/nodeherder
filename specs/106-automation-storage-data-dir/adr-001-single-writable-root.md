# ADR-001: Mutable state lives under DATA_DIR only

Spec/plan: [spec.md](spec.md) | Owner/review: engineering; maintainer review pending | Rules: NH-04, NH-06, BE-01, BE-04

## Context

Spec 087 (manager ownership repair) gated the two writable bind mounts it
knew about (`backend/data`, `backend/logs`) for the UID-65532 backend. The
single-Compose stack (spec 084) also mounts `./backend/configs` writable,
and the automation engine — the only backend writer under `configs/` —
persisted recipes there via a CWD-relative path. That third writable path
was missed, every recipe save failed `permission denied` in production,
and the UI symptom (toggle/schedule/brightness edits silently rolling
back) took a live report to surface. Mid-investigation the chown list was
extended to cover `configs/automations`; the maintainer rejected that as
a hack: the allowlist pattern guarantees the next writable path breaks
the same way.

## Decision

1. Automation recipes move to `$DATA_DIR/automations` — inside the single
   writable root the deployment gate already owns and checks. No new
   writable host path is introduced; `configs/` becomes read-only inputs
   (definitions) for the backend.
2. Migration is copy-not-move, marker-gated, at production startup only
   (`hub.Register`), so test harnesses with temp DATA_DIRs never ingest
   legacy recipes present in a checkout. Legacy files stay for downgrade and
   recovery; post-migration edits in the new location are never
   overwritten (marker + non-empty target both gate).
3. Backups: live archives include `data/automations/` via directory
   sources; offline archives already walk all of `data/`. Old backups
   (recipes under `configs/`) restore sets up AC-05's migration path.

## Alternatives considered

- Extend the chown/check allowlist to `configs/automations`: rejected —
  preserves the failure mode (enumerate every writable path forever) and
  keeps mutable state inside a tracked-inputs tree, CWD-relative.
- Run the backend as the host user: rejected — reverses the spec-083
  nonroot hardening for one subtree's convenience.
- Per-subtree ownership inside the backend (chown/chmod on boot):
  rejected — the backend lacks privilege and ownership is a deployment
  boundary, not app logic.

## Consequences

- One writable root to gate (DATA_DIR) plus logs; adding future mutable
  state under DATA_DIR needs no deployment change.
- Downgrades read stale legacy recipe copies (documented in the spec).
- The `configs` bind mount could later become read-only for the backend
  service (offline restore uses its own root containers and is unaffected).
