# Specs

Index of the specification directories under `specs/`. Each spec is the authoritative
outcome record for its change; plans, tasks, contracts and ADRs sit beside it. Status
is copied from the spec header and may lag the implementation; verify code and checks
before treating a spec as complete. See the [SDD workflow](../docs/sdd/README.md) and
the [improvement plans](../docs/improvement-plans/README.md) for programme context.

Generated from 148 spec directories on 2026-12-26.

| ID | Spec | Status |
| --- | --- | --- |
| 001 | [Stack manager](001-stack-manager/spec.md) | Implemented; deployment verification pending |
| 002 | [Pre-merge verification](002-ci-verification/spec.md) | Implemented; baseline failures block green CI |
| 003 | [Scoped CI repair](003-backend-race-repair/spec.md) | See spec |
| 005 | [Ordered device message processing](005-device-message-ordering/spec.md) | Draft |
| 006 | [Event processing hardening](006-event-processing-hardening/spec.md) | Draft for review |
| 007 | [Frontend redesign and customisable design system](007-frontend-redesign/spec.md) | Main redesign merged; follow-up design proposed |
| 008 | [Session reliability and local sign-in](008-session-reliability/spec.md) | Implemented |
| 009 | [Stable authentication page handoff](009-auth-page-flicker/spec.md) | Implemented |
| 010 | [Presence recovery and truthful connection notices](010-presence-and-connection-recovery/spec.md) | Implemented |
| 011 | [Default view on this browser](011-default-view/spec.md) | Complete |
| 012 | [Meaningful sensor reporting and automation routing](012-sensor-reporting/spec.md) | Complete |
| 013 | [Local development launcher](013-local-dev-launcher/spec.md) | Complete |
| 014 | [Category-based live reporting](014-category-reporting/spec.md) | Complete |
| 015 | [Reporting build boundary and review fixes](015-reporting-build-boundary/spec.md) | Complete |
| 016 | [Device service retirement and launcher CI coverage](016-device-service-cleanup/spec.md) | Complete |
| 017 | [Target distance measurement classification](017-target-distance-measurement/spec.md) | Complete |
| 018 | [Clear reporting settings and device category overrides](018-reporting-settings-usability/spec.md) | Complete |
| 019 | [Recent activity device search](019-activity-device-filter/spec.md) | Complete |
| 020 | [HTTP ordering regression at queue capacity](020-http-ordering-test-boundary/spec.md) | Complete |
| 021 | [Compact panel toolbar](021-compact-panel-toolbar/spec.md) | Complete |
| 022 | [Panel navigation reliability](022-panel-navigation-reliability/spec.md) | Complete |
| 023 | [Faster CI and cleaner device controls](023-ci-and-device-controls/spec.md) | Implemented locally; CI rollout pending |
| 024 | [Runtime security and resource lifecycle](024-runtime-security-and-resource-lifecycle/spec.md) | Review fixes verified locally; deployment validation pending |
| 025 | [Restore automation toggle commands](025-automation-toggle/spec.md) | Implemented |
| 026 | [Automatic proxy trust for local sign-in](026-docker-proxy-allowlist/spec.md) | Implemented |
| 027 | [Fast, deterministic browser E2E jobs](027-fast-e2e-jobs/spec.md) | Implemented |
| 028 | [Reliable proxy peer discovery for local sign-in](028-proxy-peer-discovery/spec.md) | Implemented |
| 029 | [History, charts and mobile shell](029-history-and-mobile-ux/spec.md) | Implemented; manual verification pending |
| 030 | [Compact history controls and mobile navigation](030-compact-mobile-history/spec.md) | Implemented; automated checks passed |
| 031 | [History preset, sidebar simplification and appearance palette](031-history-preset-nav-and-palette/spec.md) | Draft |
| 032 | [Responsive binary history chart](032-binary-state-history/spec.md) | Implemented; automated checks passed; manual Safari review pending |
| 032 | [Configurable external integrations](032-external-integrations/spec.md) | M1 implemented and verified locally; Integrations board implemented and verified locally; later milestones deferred |
| 033 | [Individual Home cards and shared panel layout](033-home-integrations-design/spec.md) | Implemented and verified |
| 034 | [Weather integration](034-weather-integration/spec.md) | Implemented; final verification in progress |
| 035 | [Home signal integrations and scalable integration UI](035-home-signal-integrations/spec.md) | Draft — revised after specs 037/038 |
| 036 | [Weather near-now fallback and unit formatting](036-weather-current-expiry/spec.md) | Implemented; checks passed |
| 037 | [Integration refresh scheduler](037-integration-scheduler/spec.md) | Implemented; automated checks passed; browser check unrun |
| 038 | [Extensible IoT control center](038-iot-control-center/spec.md) | Implemented (merged); release and reconciliation gates open |
| 039 | [Home picker native selection under live reports](039-home-picker-native-selection/spec.md) | Implemented; verification recorded in tasks.md |
| 040 | [Spatial live tracking](040-spatial-live-tracking/spec.md) | Implemented (unreviewed) |
| 041 | [Presence signals for automations](041-presence-signals/spec.md) | Implemented (unreviewed) |
| 042 | [Firmware zone write-back](042-zone-writeback/spec.md) | Implemented (unreviewed) |
| 043 | [Paired-point spatial calibration](043-spatial-calibration/spec.md) | Implemented (unreviewed) |
| 044 | [Spatial replay and persisted zone history](044-spatial-replay-history/spec.md) | Implemented (unreviewed) |
| 045 | [Spatial diagnostics](045-spatial-diagnostics/spec.md) | Implemented (unreviewed) |
| 046 | [Home presence block](046-home-presence-block/spec.md) | Implemented (unreviewed) |
| 047 | [Multi-sensor presence fusion (presentation)](047-multi-sensor-fusion/spec.md) | Implemented (unreviewed) |
| 048 | [Decode Home presence cards](048-home-presence-parse/spec.md) | Fixed (unreviewed) |
| 049 | [Spatial view switching, replay position and calibration capture](049-spatial-view-ux-fixes/spec.md) | Implemented (unreviewed) |
| 050 | [Remote logger hook shutdown race](050-logger-remote-hook-shutdown/spec.md) | Fixed (unreviewed) |
| 051 | [Calibration slots from retained positions](051-calibration-recent-slots/spec.md) | Fixed (unreviewed) |
| 052 | [Calibration lists configured slots](052-calibration-slot-list/spec.md) | Fixed (unreviewed) |
| 053 | [Calibration guidance and semantics](053-calibration-guidance/spec.md) | Implemented (unreviewed) |
| 054 | [Replay starts on recorded positions](054-replay-recorded-start/spec.md) | Fixed (unreviewed) |
| 056 | [Spatial history recorder and recordings UI](056-spatial-history/spec.md) | Implemented (unreviewed) |
| 057 | [Positions viewer layout and playback legibility](057-positions-viewer-ux/spec.md) | Implemented (unreviewed) |
| 058 | [Compact connection status instead of stacked notices](058-connection-status-notices/spec.md) | Implemented (unreviewed) |
| 059 | [Consolidated, consistent settings](059-settings-consolidation/spec.md) | Draft |
| 060 | [Distance-to-target labels in the spatial viewer](060-spatial-target-distance/spec.md) | Draft |
| 061 | [Device configuration help and defaults](061-device-entity-help/spec.md) | Draft |
| 062 | [Spatial view parity and presence card states](062-spatial-view-parity/spec.md) | Draft |
| 063 | [Entity dialog opens during a hub-state refresh](063-entity-dialog-click-race/spec.md) | Draft |
| 064 | [Wireless observation sources](064-wireless-observations/spec.md) | Draft |
| 065 | [Behavioural classification for wireless observations](065-observation-classification/spec.md) | Draft |
| 066 | [Wireless viewer legibility — class filter, stable order, unified list](066-wireless-viewer-legibility/spec.md) | Draft |
| 067 | [Positions player — continuous playback across recordings](067-positions-player-continuous/spec.md) | Draft |
| 068 | [Automation feedback-loop guard](068-automation-feedback-loop-guard/spec.md) | Implemented (unreviewed) |
| 069 | [WebSocket broadcast resilience](069-websocket-broadcast-resilience/spec.md) | Implemented (unreviewed) |
| 070 | [UI trust and daily surfaces](070-ui-trust-and-surfaces/spec.md) | Draft |
| 071 | [Automation run history and duplication](071-automation-run-history/spec.md) | Implemented (local checks; maintainer review pending) |
| 072 | [Home surface consolidation](072-home-surface-consolidation/spec.md) | Implemented (review recorded) |
| 073 | [Panel device access](073-panel-device-access/spec.md) | Implemented (direction B selected) |
| 074 | [Quiet connection transitions](074-quiet-connection-transitions/spec.md) | Implemented |
| 075 | [Security and backend correctness hardening](075-security-backend-hardening/spec.md) | Implemented |
| 076 | [Correlated WebSocket request replies](076-correlated-ws-replies/spec.md) | Implemented |
| 077 | [Faster E2E CI (built bundle and cached dependencies)](077-e2e-ci-speed/spec.md) | Implemented |
| 078 | [CI static analysis and vulnerability scanning](078-ci-static-analysis-and-vuln-scan/spec.md) | Implemented |
| 079 | [Entity tile footer shows only report age](079-entity-tile-footer/spec.md) | Implemented |
| 080 | [Deterministic browser tests](080-deterministic-browser-tests/spec.md) | Implemented |
| 081 | [CI supply chain and coverage](081-ci-supply-chain-and-coverage/spec.md) | Implemented |
| 082 | [System health and status page](082-system-health/spec.md) | Implemented |
| 083 | [Deployment hardening and health probes](083-deployment-hardening/spec.md) | Implemented |
| 084 | [Single Compose project and real-stack smoke](084-single-compose-project/spec.md) | Implemented |
| 085 | [Read-only integrations over MCP](085-mcp-integrations/spec.md) | Implemented |
| 086 | [Release image version visibility and upgrade safety](086-release-version-visibility/spec.md) | Implemented |
| 087 | [Manager ownership repair](087-manager-ownership-repair/spec.md) | Implemented |
| 088 | [Bounded metrics prune and offline compaction](088-metrics-prune-and-compaction/spec.md) | Implemented |
| 089 | [Consistent backup and restore](089-backup-and-restore/spec.md) | Implemented |
| 090 | [Published multi-arch images and pull-to-deploy](090-published-images/spec.md) | Implemented |
| 091 | [Fast published images and a tag-only tag job](091-image-publish-speed/spec.md) | Implemented |
| 092 | [Hub settings and performance hygiene](092-hub-settings-and-perf-hygiene/spec.md) | Implemented (local checks; review follow-ups recorded) |
| 093 | [Remote-logger test payload repair](093-remote-logger-test-payload/spec.md) | Complete |
| 094 | [Performance foundation — baselines, batched metrics, hub-state snapshots and storage v2](094-performance-foundation/spec.md) | Implemented (local checks; GitHub Actions and mobile browser project unrun) |
| 095 | [Long-range history rollups](095-long-range-history-rollups/spec.md) | Implemented (local checks pass; maintainer review pending) |
| 096 | [Fast, focused PR browser lane](096-e2e-pr-lane-speed/spec.md) | Implemented (local + PR CI checks green; 2.5 min target partial; nightly dispatch pending) |
| 098 | [Native deployment templates and upgrade runbook](098-native-deployment-templates/spec.md) | Implemented (local; review pending) |
| 099 | [GitHub Release notes on main merges](099-release-notes/spec.md) | Implemented (local checks; live run UNRUN) |
| 100 | [WebSocket startup readiness](100-ws-startup-readiness/spec.md) | Implemented (local checks; PR and main CI green) |
| 101 | [Per-worker browser isolation and performance follow-ups](101-perf-followups-and-e2e-isolation/spec.md) | Implemented (local checks; first two-worker CI run pending) |
| 102 | [Persisted last-known device state](102-last-known-device-state/spec.md) | Implemented (local checks; maintainer review pending) |
| 103 | [Backup download, scheduled backups and staged restore in the UI](103-backup-ui-and-scheduling/spec.md) | Implemented (local checks; maintainer review pending) |
| 104 | [Sun-based automation triggers with a place-picked hub location](104-sun-based-triggers/spec.md) | Implemented (local checks; maintainer review pending) |
| 105 | [Outbound notifications (ntfy) from automations and system health](105-outbound-notifications/spec.md) | Implemented (local checks; maintainer review pending) |
| 106 | [Automation recipes move under DATA_DIR (single writable root)](106-automation-storage-data-dir/spec.md) | Implemented (local checks; maintainer review pending) |
| 107 | [Orphaned automation recovery and re-targeting](107-orphaned-automation-recovery/spec.md) | Implemented (local checks; maintainer review pending) |
| 108 | [HTTPS out of the box (TLS profile)](108-https-tls-profile/spec.md) | Implemented (local checks; maintainer review pending) |
| 109 | [Remove committed household data and syntheticise test fixtures](109-household-data-cleanup/spec.md) | Implemented (local checks; maintainer review pending) |
| 110 | [Panel kiosk controls](110-panel-kiosk/spec.md) | Implemented (local checks; maintainer review pending) |
| 111 | [Restored and offline device presentation](111-restored-device-availability/spec.md) | Implemented (local checks; maintainer review pending) |
| 112 | [Compact offline and restored indication](112-compact-offline-indication/spec.md) | Implemented (local checks; automated review passed; maintainer review pending) |
| 113 | [ESPHome client hardening](113-esphome-client-hardening/spec.md) | First increment implemented (unknown message types); dialer seam, independent Noise fixture and encrypted-frame validation implemented by spec 119 |
| 114 | [Storage maintenance and log responsiveness](114-storage-maintenance-and-log-responsiveness/spec.md) | Implemented (local checks; maintainer review pending) |
| 115 | [Persistent automation run history and failure inbox](115-automation-run-history-persistence/spec.md) | Implemented (local checks; maintainer review pending) |
| 116 | [Storage compaction completion and operator metrics](116-storage-compaction-and-operator-metrics/spec.md) | Implemented (local checks; maintainer review pending) |
| 117 | [Automation operations polish, cleanup truth and accessibility](117-automation-operations-and-accessibility/spec.md) | Implemented (local checks; maintainer review pending) |
| 118 | [Online compaction for encrypted integration and provider databases](118-encrypted-database-online-compaction/spec.md) | Implemented (local checks; maintainer review pending) |
| 119 | [ESPHome transport hardening and ignored-frame diagnostics](119-esphome-transport-hardening/spec.md) | Implemented (local checks; maintainer review pending) |
| 120 | [Verification, CI contract gate and rollout readiness](120-verification-and-rollout-readiness/spec.md) | Implemented (local checks; external rollout/review gates pending) |
| 121 | [Automation list responsive card layout](121-automation-list-layout/spec.md) | Implemented (local checks; maintainer review pending) |
| 122 | [Automation list compact card grid](122-automation-card-grid/spec.md) | Implemented (local checks; maintainer review pending) |
| 123 | [Device automation editor usability (sentence builder)](123-device-automation-editor-usability/spec.md) | Implemented (local checks; maintainer review pending) |
| 124 | [Integrations inventory layout and two-step setup](124-integrations-inventory-layout/spec.md) | Implemented (local checks passed; maintainer review pending) |
| 126 | [Usable BLE observation classification, tracking and visualisation](126-wireless-observations-usability/spec.md) | Draft — implemented locally; verification recorded; maintainer review pending |
| 127 | [Working one-proxy BLE detection, identity and range](127-wireless-ble-positioning/spec.md) | Draft — one-proxy detection/range/UI + T011 calibration/stable-only/coalescing implemented locally; 3x ESP32-S3 map deferred |
| 128 | [Wireless device detail page and distinguishing identifiers](128-wireless-device-detail-and-identifiers/spec.md) | Draft — implemented locally; checks recorded; review pending |
| 129 | [Wireless operator-label draft survives live snapshots](129-wireless-label-draft-stability/spec.md) | Draft — implemented locally; checks recorded; review pending |
| 130 | [Spatial firmware drafts survive live device updates](130-spatial-firmware-draft-stability/spec.md) | Draft — implemented locally; checks recorded; review pending |
| 131 | [Integration signals in automation triggers, conditions and notifications](131-integration-signals-in-automations/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 132 | [Automation view switcher (Cards, List, Compact)](132-automation-view-switcher/spec.md) | Implemented (local checks; maintainer review pending) |
| 133 | [Device availability liveness from Zigbee2MQTT](133-device-availability-liveness/spec.md) | Implemented (local checks; maintainer review pending) |
| 134 | [Device attention alerts for low battery and offline recovery](134-device-attention-alerts/spec.md) | Implemented (local checks; maintainer review pending) |
| 135 | [AI vision integration — camera platform, event-gated CV, exercise analysis, selective AI](135-ai-vision-integration/spec.md) | Draft — planning and research gates only |
| 136 | [Global search and command palette](136-global-search-command-palette/spec.md) | Implemented (local checks; maintainer review pending) |
| 137 | [Zigbee mesh network map and diagnostics](137-zigbee-mesh-network-map/spec.md) | Implemented (local checks; maintainer review pending) |
| 138 | [Browser log stream follows the hub log level](138-browser-log-stream-level/spec.md) | Implemented (local checks; maintainer review pending) |
| 139 | [Restored device liveness authority and card header layout](139-liveness-authority-and-card-header/spec.md) | Implemented (local checks; maintainer review pending) |
| 140 | [Device groups for filtering and reusable room/group views](140-device-groups/spec.md) | Implemented (local checks; maintainer review pending) |
| 141 | [Single contextual entry point for device group management](141-groups-entry-placement/spec.md) | Implemented (local checks; maintainer review pending) |
| 142 | [Zigbee mesh map zoom, pan and centre controls](142-zigbee-map-zoom-pan/spec.md) | Implemented (local checks; maintainer review pending) |
| 143 | [Zigbee mesh map readability and focus](143-zigbee-map-readability/spec.md) | Implemented (local checks; maintainer review pending) |
| 144 | [Declutter the All devices toolbar and place configuration controls](144-devices-toolbar-placement/spec.md) | Implemented (local checks; maintainer review pending) |
| 145 | [Grouped settings navigation with section tabs](145-grouped-settings-navigation/spec.md) | Implemented (local checks; maintainer review pending) |
| 146 | [Clear stack-start prerequisite preflight](146-stack-prerequisite-preflight/spec.md) | Implemented (local checks; maintainer review pending) |
| 147 | [Camera lab ONVIF events and PTZ support](147-camera-lab-onvif-events/spec.md) | Implemented in the lab, fake-camera tests only; live checks pending |
| 149 | [Power consumption overview](149-power-consumption-overview/spec.md) | Implemented (local checks; maintainer review pending) |
| 150 | [Power lens summary clarity for sources and recorded periods](150-power-lens-summary-clarity/spec.md) | Implemented (local checks; maintainer review pending) |
| 151 | [Integrations list/card views and reusable inventory entries](151-integrations-view-switcher/spec.md) | Implemented (local checks; maintainer review pending) |
| 152 | [Positions history clarity, mobile layout and heatmap truth](152-positions-history-clarity/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 153 | [Energy tariff settings and Power-lens cost estimates](153-energy-tariff-and-power-cost/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 154 | [Automation template gallery and portable import/export](154-automation-templates-portability/spec.md) | Implemented (local checks; maintainer review pending) |
| 156 | [Zigbee firmware/OTA overview and manual update checks](156-zigbee-firmware-ota-overview/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 157 | [Zigbee firmware update install and abort](157-zigbee-firmware-install-abort/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 158 | [Authoritative permit-join countdown and placement](158-permit-join-state-and-placement/spec.md) | Draft — implemented locally; checks recorded; maintainer review pending |
| 159 | [Replace public ntfy.sh notifications with free providers (Telegram and similar)](159-replace-ntfy-notifications/spec.md) | Draft — handover/planning only (not implemented) |
| 162 | [Camera lab detection quality follow-up](162-camera-lab-detection-quality/spec.md) | Implemented in the lab; live checks pending |

## Notes

- Duplicate numeric IDs: 032 (032-binary-state-history, 032-external-integrations).
- No spec directory for: 004, 055, 097.
- A missing number is not a reserved placeholder; the next new spec takes a new unique directory name.
- Completed specs stay in place as history. New work gets a new spec directory; do not reopen an unrelated completed spec.
