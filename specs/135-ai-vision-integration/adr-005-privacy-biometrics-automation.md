# ADR-005: Privacy, biometrics, and automation trust boundary

Status: Proposed | Date: 2026-12-20
Spec/plan: [spec.md](spec.md) / [plan.md](plan.md) | Owner/review: agent draft for maintainer review | Rules: NH-02, NH-03, NH-04, BE-02, BE-05, FE-03, FE-05

## Context and options

Cameras introduce household video/images, occupancy patterns, and potentially
biometric data. Existing NodeHerder is single-household, trusted-LAN-oriented,
with no roles/scopes beyond session/service tokens. Automations may command
physical devices, and spec 068 strictly limits which updates may start actions.
AI output is unreliable/untrusted and must not create unsafe control paths.

Options:

1. Treat vision events as ordinary telemetry and add immediate broad triggers/
   MQTT publication/face recognition.
2. Keep privacy local-first, default vision to minimum capability, expose
   bounded read-only derived entities for early automation, and gate richer
   capabilities behind explicit opt-in/specs/ADRs.

## Decision

Adopt **option 2**.

- **Local-first, fail-closed defaults:** vision disabled unless configured;
  local CV default; cloud AI off; face recognition/biometrics absent; no
  audio retention/upload; no continuous recording; media short TTL/quota; no
  vision events on MQTT by default. Camera credentials/provider keys encrypted
  and write-only.
- **Consent and minimization:** cloud image interpretation requires explicit
  per-feature/camera enablement and shows what class of data leaves the hub.
  Future face enrollment requires explicit consent, separate encrypted
  biometric storage, unknown-person non-enrollment, deletion/export controls,
  and privacy/legal review (DPIA as applicable). Never log images/identities/
  keys; sanitize names/errors in alerts/metrics.
- **Automation boundary for MVP:** project only debounced, bounded read-only
  derived device entities (e.g. presence/last-activity/last-exercise summary)
  via the existing device/dashboard/automation condition path. Vision/LLM
  outputs never write physical device state directly and never start actions.
  LLM text is advisory interpretation attached to an event/session.
- **Future first-class triggers:** any `vision` trigger/condition type must be
  specified separately, modeled on the integration trigger publication observer
  (`AffectedBy=false`, primary/publication/manual run only), fail closed on
  missing/stale data, and reviewed against spec 068 before implementation.
- **Access/security:** camera/vision/stream routes require the established
  protected auth + CSRF/Origin on browser mutations; no published sidecar
  port; stream grants are short-lived and scoped. Because service tokens
  currently share user-equivalent access, exposing faces/recordings requires an
  explicit access-control decision (possibly roles/scopes follow-up).
- **Lifecycle/retention:** configurable prune/purge with clear scope/
  confirmation (NH-06), low-disk refusal before exhaustion, documented backup/
  restore/deletion semantics, and honest secure-erasure limitations.

## Consequences

- Initial automations are limited to derived entity/notification surfaces
  until the event model is stable; richer event triggers are follow-up work.
- Face recognition, multi-camera identity correlation, recording/NVR and MQTT
  output require separate specs/decisions and are not delivered by this MVP.
- Privacy documentation, consent UI, deletion semantics, and security review
  add product work but keep the deployment defensible on a shared home server.
- If roles/scopes are added later, camera/vision/media access policies should
  be revisited and migrated explicitly.
