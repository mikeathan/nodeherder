# Plan: Authoritative permit-join countdown and placement

Spec: [spec.md](spec.md) | Status: Implemented locally — checks recorded; maintainer review pending | Updated: 2026-12-29
Constitutions: parent 1.0.0 (proposed); backend 1.0.0 (proposed); frontend 1.0.0 (proposed)

## Context and design

### Observed facts

- `backend/internal/mqtt/mqtt.go` allows bridge topics but not `bridge/info`.
- `hub-controller.go` `OnBridgePermitJoin` persists only the bool through
  `AppConfigCache.SaveBridgePermitJoin`; `hub/requests.go` + `ws/handlers.go`
  own an `ActiveStateTimer` that is not synchronized with external Z2M changes.
- `frontend/src/composables/usePermitJoin.ts` starts its countdown from the
  moment the watch sees `permitJoin: true`, resetting on remount/reload and
  lacking an authoritative end.
- `NavSidebar.vue` hosts the start/stop button; `StatusBanners.vue` renders the
  active countdown/Stop banner globally (normal shell + Panel hp-notices), but
  the normal-shell banner scrolls away with content. `ZigbeeNetworkSection.vue`
  currently hosts only the mesh map.

### Backend

- `models/settings/config.go`: `BridgeConfig.PermitJoinEndsAt` optional JSON
  string (UTC RFC3339) preserved by clones.
- `models/settings/cache.go`: `SaveBridgePermitJoinState(enabled, endsAt)`;
  legacy `SaveBridgePermitJoin(enabled)` delegates clearing expiry.
- `controllers/hub-controller.go`: request callback computes `endsAt` from the
  validated requested duration (`now + maxTimeAllowed`) when enabling and clears
  it when disabling; nil/negative/over-254 durations rejected.
- `controllers/handlers.go`: `bridgeInfoHandler` validates bounded `bridge/info`
  (`permit_join` bool, `permit_join_end` epoch seconds), treats expired active
  windows as closed, syncs `hub.Context().SyncPermitJoin(active)`, saves only on
  change and emits `bridgeConfig`.
- `models/hub/requests.go` + `internal/ws/handlers.go` + `utils/timer.go`:
  `Context.SyncPermitJoin(active)` and `ActiveStateTimer.Sync(active)` stop
  stale local timers or mark externally active windows without callbacks.
- `internal/mqtt/mqtt.go`: allow-list `bridge/info`; controller response handler
  case registers `newBridgeInfoHandler(store.AppConfig(), eventHub)`.

### Frontend

- `types/settings.type.ts`: optional `permitJoinEndsAt`.
- `composables/usePermitJoin.ts`: shared tracker refresh on permitJoin/endsAt
  changes; countdown from absolute deadline (`ceil((end-now)/1000)`), legacy
  fallback for missing endsAt; active requires remaining > 0; one shared ticker
  per tracking scope.
- Move control out of `NavSidebar.vue`; add `components/zigbee/PermitJoinCard.vue`
  rendered at the top of `ZigbeeNetworkSection.vue` with status badge, countdown,
  confirm-start, stop, disconnected explanation.
- `StatusBanners.vue` stays global; AppShell makes `.nh-banners` sticky below the
  header so the active Stop/countdown remains visible when scrolling; Panel mode
  already renders StatusBanners in `.hp-notices`.
- Mock server: `runPermitJoin` writes `permitJoinEndsAt` and sends `bridgeConfig`
  (not appConfig); `resetPermitJoin` restores fixtures on reset.
- Tests: backend cache/timer/handler/mqtt; composable absolute/fallback tests;
  Playwright `PermitJoin.spec.ts` (placement, confirm, navigation, reload, Panel,
  Stop, disconnected) and updated layout navigation expectation.

## Constitution check

- NH-01/05: spec/plan/tasks + tests below.
- NH-02: server/bridge truth (bridge/info) drives state; pending start remains
  report-driven; no optimistic confirmation claims.
- NH-03: existing WS auth; bounded validated MQTT payload; no raw payload logs.
- NH-04: additive optional JSON field, existing WS events/handlers; no new deps
  or public exposure.
- NH-06: timers stopped/synced, bounded payload, state recovers from reconnect
  via retained bridge/info; malformed input preserves last known state.
- BE-01..05/FE-01..05: controller/service boundaries, no new goroutine leaks,
  Vuex single bridge truth, accessible controls, responsive checks.

## Verification (actual, 2026-12-29)

- `go test ./models/settings ./utils ./internal/mqtt ./internal/controllers ./internal/ws` — pass.
- `go test -race` affected backend packages — pass.
- Frontend targeted Jest (`contracts/firmware`, `domain/zigbee/firmware`,
  `services/zigbee-firmware.service`, `store/modules/hub-state`, sections,
  `usePermitJoin`) — pass; `npm run lint` 0 errors; `npm run build`/type-check pass.
- Playwright desktop: `PermitJoin.spec.ts`, `ZigbeeFirmware.spec.ts` (8 tests) +
  existing `StatusBanners.spec.ts` — pass; mobile responsive cases pass;
  Settings/mesh map/layout checks rerun after placement change.

## Debt/risks

- Older hubs omit `permitJoinEndsAt`; fallback countdown remains approximate.
- External Zigbee2MQTT outage without a final `permit_join:false` can leave the
  UI counting down; backend timer/bridge/info recover on reconnect.
