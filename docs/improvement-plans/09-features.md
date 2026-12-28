# Plan: New features

Status: Draft; FEAT-01 implemented by [spec 082](../../specs/082-system-health/spec.md); FEAT-02 by [spec 092](../../specs/092-hub-settings-and-perf-hygiene/spec.md); FEAT-08 by [spec 095](../../specs/095-long-range-history-rollups/spec.md) (local checks; maintainer review pending); FEAT-04 by [spec 102](../../specs/102-last-known-device-state/spec.md) and FEAT-05 by [spec 103](../../specs/103-backup-ui-and-scheduling/spec.md) (local checks; maintainer review pending); FEAT-06 by [spec 104](../../specs/104-sun-based-triggers/spec.md), FEAT-07 (ntfy-only v1) by [spec 105](../../specs/105-outbound-notifications/spec.md), FEAT-09 by [spec 108](../../specs/108-https-tls-profile/spec.md), FEAT-11 by [spec 110](../../specs/110-panel-kiosk/spec.md) and FEAT-10 by [spec 116](../../specs/116-storage-compaction-and-operator-metrics/spec.md) (local checks; maintainer review pending); automation recipes moved under `DATA_DIR/automations` by [spec 106](../../specs/106-automation-storage-data-dir/spec.md); spec 071 and spec 107 implemented locally (2026-12-10); persistent history/failure inbox by spec 115 and operations/accessibility polish by spec 117 (local checks; maintainer review pending); follow-up review 2026-12-26 added FEAT-12 (implemented by spec 149, local checks; maintainer review pending) and FEAT-13 | Updated: 2026-12-26
Source: codebase review of 2026-12-03 ([index](README.md)) | Area: Features (FEAT)
Constitutions: parent v1.0.0 (proposed); backend v1.0.0, frontend v1.0.0 (proposed)

## Goal

Ranked new capabilities that build on the existing architecture. Each feature is a separate spec
when picked up (NH-01); this plan fixes scope boundaries, dependencies and the main design choices.
Features that overlap a fix plan reuse that plan's design instead of duplicating it.

## Ranking

Value = user benefit for a self-hosted household; effort per the index scale.

| Rank | ID | Feature | Value | Effort | Depends / overlaps |
| --- | --- | --- | --- | --- | --- |
| 1 | FEAT-01 | System health & status page | High | M | DEP-02, BEC-04, FEUI-10 |
| 2 | FEAT-02 | Hub settings: timezone, Zigbee2MQTT base topic, MQTT TLS (implemented: spec 092) | High | M | BEC-06, PERF-05 |
| 3 | FEAT-03 | Users & roles (viewer/admin), per-user assistant history | High | L | SEC-03 |
| 4 | FEAT-04 | Last-known device state persisted across restarts (implemented: spec 102) | High | M | BEC-11, PERF-02 |
| 5 | FEAT-05 | Backup & restore in the UI, scheduled local backups (implemented: spec 103) | High | M | DEP-07 |
| 6 | FEAT-06 | Sun-based automation triggers (sunrise/sunset ± offset) (implemented: spec 104) | Med | M | FEAT-02 (location/timezone) |
| 7 | FEAT-07 | Outbound notifications (ntfy, Pushover, Telegram, Web Push) (implemented ntfy-only v1: spec 105) | Med | M | FEAT-01 |
| 8 | FEAT-08 | Fast long-range history (rollups) (implemented locally: spec 095) | Med | L | PERF-06 |
| 9 | FEAT-09 | HTTPS out of the box (implemented: spec 108) | Med | M | SEC-08, DEP-03 |
| 10 | FEAT-10 | Prometheus `/metrics` for operators (implemented: spec 116) | Low | S | PERF-00 |
| 11 | FEAT-11 | Panel kiosk: wake lock, exit lock, offline shell (implemented: spec 110) | Med | M | FEUI-06 |
| 12 | FEAT-12 | Generic power consumption overview (Home → Power lens; implemented: [spec 149](../../specs/149-power-consumption-overview/spec.md), local checks) | High | M | FEAT-08, FEUI-10 |
| 13 | FEAT-13 | Multiple automations per device / standalone trigger sources | High | L | specs 071/107 identity ADR |
| 14 | FEAT-14 | Energy tariff settings and Power-lens cost estimates (implemented: [spec 153](../../specs/153-energy-tariff-and-power-cost/spec.md), local checks) | High | M | FEAT-12 |

Already planned elsewhere (not duplicated): automation run history and duplicate —
[spec 071](../../specs/071-automation-run-history/spec.md) (implemented locally: WS
request/event, no duplicate; durable persistence added by spec 115; maintainer review
pending), orphaned automation recovery and
re-targeting — [spec 107](../../specs/107-orphaned-automation-recovery/spec.md) (implemented
locally; maintainer review pending); manual-override latch (Option B) needs its own spec per
AGENTS.md.

## Feature outlines

**FEAT-01 System health.** Backend aggregates: MQTT state (connected, last error, reconnects), Z2M
bridge state (`bridge/state`, last `bridge/devices`), DB sizes and last prune/compaction, lane queue
depths/rejections (`lanes.Executor`), WS `Diagnostics()`, integration scheduler status, version/uptime.
Exposed as authenticated `GET /api/system/health` and a WS `systemHealth` event on change. UI: Settings →
System page plus a header indicator when degraded. Acceptance: broker stop shows "MQTT disconnected"
within one keepalive; no household values in the payload (NH-03).

**FEAT-02 Hub settings.** `hub.timezone` (BEC-06), `mqtt.baseTopic` (default `zigbee2mqtt`; replaces the
`baseTopic` const in `internal/mqtt/mqtt.go`), MQTT `ssl://` with CA/cert paths from env (secrets stay
in env/keyring, not settings JSON). Changing base topic requires reconnect; UI warns. Optional hub
location (lat/lon) for FEAT-06, reusing integrations' location search if suitable (*needs check*).

**FEAT-03 Users & roles.** UI for SEC-03: list known users (from sign-ins), assign role; viewer UI hides
mutating controls and the backend enforces (never UI-only). Assistant conversations get an owner;
existing conversations assigned to the first admin (migration with fixture, BE-04).

**FEAT-04 Last-known state.** Persist device snapshots (coalesced, PERF-02 style) so dashboards render
real values immediately after restart, marked "last known at <time>" until the first live report
(NH-02/FE-03: stale ≠ confirmed). Availability starts `unknown`/`offline` until Z2M reports.

**FEAT-05 Backup & restore UI.** Settings → Storage: "Download backup", "Restore from file"
(admin, confirmation describing scope, NH-06), scheduled daily backup with retention count to
`DATA_DIR/backups`. Uses DEP-07 endpoint/format.

**FEAT-06 Sun triggers.** New trigger type `sun` with `event: sunrise|sunset|dawn|dusk`, `offset`
(±minutes); computed locally (NOAA algorithm, no network) from hub location/timezone; scheduled like
existing time schedules (scheduler owns timers, BE-03). Must respect the spec-068 feedback-loop guard:
a sun trigger is a primary trigger, conditions behave as today. Editor UI addition + summary sentence.

**FEAT-07 Notifications out.** (Implemented ntfy-only by spec 105: v1 has no token auth, so the topic is stored in authenticated settings and treated as the capability — see its ADR-001; a keyring slot remains the recorded home for future tokens.) Channel definitions (ntfy URL/topic, Pushover token, Telegram bot) stored
with secrets in the existing integration keyring (not settings JSON). Sources: automation action
`notify`, system health degradations, device battery low. Rate-limited, deduplicated; failures visible
in health. Assistant text never auto-sent (FE-05).

**FEAT-08 Long-range history.** UI selects rollup resolution automatically by range (PERF-06), shows
min/max band + mean, labels aggregated data clearly (NH-06: no fabricated samples; gaps stay gaps).

**FEAT-09 HTTPS.** Implemented by [spec 108](../../specs/108-https-tls-profile/spec.md):
Compose `tls` profile with Caddy, internal CA by default or public ACME, HTTPS origins and
Secure cookies, HSTS only for ACME, and a manager command to export the root certificate
for device trust.

**FEAT-10 Prometheus.** Implemented by [spec 116](../../specs/116-storage-compaction-and-operator-metrics/spec.md):
protected `GET /metrics` exposing process, lane, WS, MQTT, storage and notification counters;
no device values or names (NH-03). Existing session/bearer auth is reused because roles/scopes
were descoped in spec 075.

**FEAT-11 Panel kiosk.** Implements FEUI-06 as a user-facing feature with settings (wake lock on/off,
exit PIN, dim schedule tie-in with the existing ambient-light night mode).

### Follow-up review (2026-12-26)

Read-only investigation of the current tree added the following features. The existing
programme remains the source for FEAT-01…11; evidence below was verified on 2026-12-26.
FEAT-03 remains unshipped and the plan index records it as dropped with SEC-03; it is not
revived by this follow-up. FEUI findings from the same review are recorded in
[plan 04](04-frontend-ui.md#follow-up-review-2026-12-26).

**FEAT-12 Generic power consumption overview.** Implemented by
[spec 149](../../specs/149-power-consumption-overview/spec.md) (local checks; maintainer
review pending). Read-only Home `Power` lens at `/groupdashboard?lens=power` (`/power`
redirect), with generic unit-based discovery for power, energy, current, voltage,
frequency, power factor, apparent/reactive power; adaptive radial gauges (totals vs
averages, signed negative scales for generation/export); period consumption from
cumulative energy counters with reset/gap/partial/zero semantics; bar and contribution
charts; on-demand sensor history; sensor-level include/exclude and selected-period
preferences stored as browser-local references/settings only; command-palette Pages entry;
reuse of existing per-device history contract/queue with bounded batches and cancellation.
Cost/tariff and a server aggregate endpoint remain out of scope/deferred debt.

**FEAT-14 Energy tariff and Power-lens cost estimates.** Implemented locally by
[spec 153](../../specs/153-energy-tariff-and-power-cost/spec.md) (local checks; maintainer
review pending). Adds a hub-level electricity tariff under Settings → Hub → Energy tariff
(manual flat/time-of-use rates or editable dated Ofgem price-cap estimates by region/payment
method) and estimated period/per-sensor cost on Home → Power with explicit partial and
mixed-price disclosure. Supplier API fetching (e.g. Octopus), historical tariff versions,
export payments and gas/backend cost aggregation remain deferred; the source model leaves room
for provider adapters.

**FEAT-13 Multiple automations per device / standalone trigger sources.** The current
automation identity model keys one recipe by the host device ID, which limits a device
to one automation and keeps triggers device-bound. The design review (`docs/design/device-automation-editor-review.md`,
F3) and [spec 071](../../specs/071-automation-run-history/spec.md) Q-03 /
[spec 107](../../specs/107-orphaned-automation-recovery/adr-001-retarget-identity.md)
explicitly deferred generated automation IDs and source-indexed triggers. This is a
high-value strategic feature, but needs its own ADR/spec covering storage-key
migration, run-history/retarget identity, device-page context, WS/HTTP/MCP contracts and
automation feedback-loop compatibility (spec 068). Not started.

## Constitution check (programme level; each spec repeats it in detail)

| Rule | Evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | One spec per picked-up feature; this plan is the outline; FEAT-12 implemented by spec 149; FEAT-13 deferred pending ADR | PASS (plan) | pending |
| NH-02 | FEAT-04 distinguishes last-known vs confirmed; FEAT-06 obeys spec 068 guard; FEAT-07 never actuates devices; FEAT-12 is read-only and issues no commands; FEAT-13 must preserve spec 068 | PASS (design) | pending |
| NH-03 | FEAT-01/10 exclude household values; FEAT-07 secrets in keyring; FEAT-03 enforces server-side; FEAT-12 uses existing authenticated history and stores only excluded `(deviceId, expose)` references locally | PASS (design) | pending |
| NH-04 | New routes/events/settings documented; ADRs for roles (FEAT-03) and storage (FEAT-04/08); FEAT-12 adds no backend contract; FEAT-13 requires identity ADR | PASS (design) | pending |
| NH-05 | Each spec maps acceptance to tests; e2e for new UI on desktop + mobile; FEAT-12 spec/plan map domain, queue and browser checks | PASS (design) | pending |
| NH-06 | Backups, migrations, rollups define recovery and missing-data semantics; FEAT-12 keeps gaps/stale/partial distinct from measured zero and defines counter reset behavior | PASS (design) | pending |
| BE-01…05 | Applied per feature spec (scheduler lifecycle for FEAT-06, query meaning for FEAT-08) | PASS (design) | pending |
| FE-01…05 | Applied per feature spec (status states, accessibility, sensitive data) | PASS (design) | pending |

## Versioning

Each feature is a MINOR bump (`X.Y.0` in `frontend/package.json`) per AGENTS.md; FEAT-03 may become
MAJOR if role enforcement changes access for existing service clients without a compatibility window.
FEAT-12 is a frontend-only MINOR bump; FEAT-13 will require its own compatibility/versioning assessment.
