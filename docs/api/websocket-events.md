# WebSocket event catalogue

The browser hub socket is `GET /ws` (protected by the `session` cookie). Frames are JSON
with one envelope in both directions:

```json
{ "type": "<event>", "payload": <value>, "id": "<request-id>" }
{ "type": "<event>", "payload": <value>, "replyTo": "<request-id>" }
```

`id` and `replyTo` are optional. A request with an `id` receives per-socket replies tagged
with `replyTo`; shared state remains broadcast to every tab. A request without `id` keeps
the legacy broadcast reply, so older clients and mixed-version deployments keep working.

Correlation ids are opaque, bounded to 128 printable characters, never authorise a
request and are not echoed when invalid. The browser releases a pending request on
`replyTo` (or the first expected response type from an older hub) and raises one alert
after 30 seconds if the socket still reports connected.

Source of truth: `backend/internal/ws/eventhub.go` and `frontend/src/store/modules/ws/index.ts`.

## Client → hub requests

| Type | Payload | Expected reply | Notes |
| --- | --- | --- | --- |
| `loadAutomations` | `{}` | `automations` | Full automation list |
| `loadMetrics` | `{ id, expose?, from, to }` | `metrics` or `operationFailed` | `from`/`to` are Unix seconds (the handler calls `time.Unix`); metrics queries are bounded by the hub |
| `loadAppConfig` | `{}` | `appConfig` or `operationFailed` | Supported; the shell normally loads the snapshot over HTTP |
| `loadDashboardGroups` | `{}` | `dashboardGroups` or `operationFailed` | Full group map |
| `loadMCPStatus` | `{}` | `mcpStatus` or `operationFailed` | Also emitted automatically on connect |
| `loadSystemHealth` | `{}` | `systemHealth` or `operationFailed` | Also emitted automatically on connect |
| `saveAutomation` | Automation object | `operationSuccess` or `operationFailed` | Additive trigger types: `deviceTrigger`, `sun`, `integration` (`instanceId`, `signal`, composite `name`); conditions also accept `integration` and notify titles/messages accept `{{integration:<instanceId>:<signal>}}` placeholders (spec 131). Acknowledged only; the caller updates its local state |
| `deleteAutomation` | `{ id }` | `automations` or `operationFailed` | Broadcast result: every tab converges |
| `deleteAutomationTrigger` | `{ automationId, triggerName }` | `automationUpdated` or `operationFailed` | Broadcast result |
| `loadAutomationHistory` | `{ automationId }` | `automationHistory` or `operationFailed` | Bounded persisted run history (newest 100 per automation, 1,000 globally) |
| `clearAutomationHistory` | `{ automationId }` | `automationHistory` (broadcast, `cleared: true`) or `operationFailed` | Clears records and advances the generation; does not disable the automation |
| `retargetAutomation` | `{ fromId, automation }` | `automations` or `operationFailed` | Moves an orphaned recipe to a replacement host id |
| `deviceSetValue` | `{ id, name, value }` | No success ack | Confirmation arrives as `deviceUpdated`; a publish failure becomes `operationFailed` |
| `deviceRename` | `{ from, to }` | No success ack | Device state follows as `deviceUpdated` |
| `deviceRemove` | `{ id, force, block }` | No success ack | Device list/state follows |
| `deviceInterview` | `{ id }` | No success ack | Bridge/device state follows |
| `bridgePermitJoin` | `{ permitJoin, maxTimeAllowed: { value, unit } }` | No success ack | `bridgeConfig` follows; `unit` is normally `seconds` |
| `saveLoggerConfig` | `{ enableRemoteLogger, level }` | `operationSuccess` or `operationFailed` | |
| `saveHistoryConfig` | `{ sleepTimeout, expireAt }` | `operationSuccess` or `operationFailed` | Time intervals use the shared `{ value, unit }` shape |
| `saveHubSettings` | `{ timezone, baseTopic, location? }` — `location` is the picked hub place `{label, latitude, longitude}` (spec 104); omit to leave unchanged, empty label clears | `appConfig` (broadcast) or `operationFailed` | Shared settings converge every tab; a base-topic change needs a restart; timezone/location changes reload automations live |
| `saveAssistantConfig` | `{ url }` | `operationSuccess` or `operationFailed` | |
| `saveDeviceConfigOverride` | Device config object, optionally with `requestId` | `deviceConfigSaveResult` (correlated) or `operationSuccess` | With `requestId`, the result is targeted to the requesting tab and carries `requestId`/`deviceId` |
| `deleteDeviceConfigOverride` | `{ id }` | `operationSuccess` or `operationFailed` | |
| `saveObservationIdentity` | `{ key, decision }` | `operationSuccess` or `operationFailed` | Reuses the settings ack channel; stable identity keys only |
| `deleteObservationIdentity` | `{ key }` | `operationSuccess` or `operationFailed` | Supported by the hub; the current UI does not emit it |
| `saveObservationCalibration` | `{ txPowerAt1m, pathLossExponent, receiverOffsets? }` | `operationSuccess` or `operationFailed` | Validated against shared bounds; the next `observations` snapshot carries the active calibration (`resetObservationCalibration` restores defaults) |
| `resetObservationCalibration` | `{}` | `operationSuccess` or `operationFailed` | Restores the default range model and broadcasts it in the next snapshot |
| `saveDeviceConfigDefaults` | Device config object | `operationSuccess` or `operationFailed` | Shared defaults |
| `saveDashboardGroup` | Dashboard group object | `operationSuccess` or `operationFailed` | |
| `renameDashboardGroup` | `{ oldName, newName }` | `operationSuccess` or `operationFailed` | |
| `deleteDashboardGroup` | `{ groupName }` | `operationSuccess` or `operationFailed` | |
| `importDashboardGroups` | Group map | `dashboardGroups` (broadcast) or `operationFailed` | |
| `restartMCP` | `{}` | `mcpStatus` (broadcast) | |
| `stopMCP` | `{}` | `mcpStatus` (broadcast) | |
| `startMCP` | `{}` | `mcpStatus` (broadcast) | |
| `enableRemoteLogger` | `{ enabled }` | No reply | Emitted by the console store; the current hub switch has no case and ignores it (the console toggle is a no-op at the hub) |

Unknown types are logged locally and ignored. Malformed JSON is ignored; it does not
produce a reply.

## Hub → client events

| Type | Payload | When |
| --- | --- | --- |
| `automations` | Array of automation objects; each may include additive bounded `run: { total, failures, lastAt?, lastOutcome?, generation?, recent?: [{ id, outcome, at }] }` (recent capped at 100) when retained runs exist | Load or delete result; shared state |
| `automationUpdated` | Automation object | A trigger/automation changed |
| `automationHistory` | `{ automationId, records, generation, cleared?, clearedThrough }` | Reply to history load/clear; `clearedThrough` is always numeric (0 when no run has been assigned; highest cleared run id on clear) and cleared broadcasts go to every tab |
| `automationHistoryCleared` | `{ runs, automations, generations?, clearedThrough }` | Broadcast after `POST /api/automations/history/clear`; views clear records up to numeric `clearedThrough` (including 0) and preserve newer raced-ahead runs |
| `automationRun` | One `AutomationRun` record with generation; `origin` is `device`, `manual`, `sun` or `integration` (spec 131) | A trigger executed; failure frames also add a browser-local inbox notification and update the row summary |
| `deviceList` | Device snapshot list | Bridge/device list changed |
| `device` | Device object | One device reloaded |
| `deviceAdded` | Device object | A device joined/registered |
| `deviceUpdated` | Device update `{ id, last_seen, availability?, data, firmware? }` | Accepted state, availability or a confirmed command changed. Additive optional `firmware` carries the bounded Zigbee2MQTT OTA summary/check result (spec 156) and transient `updateRequest` install/abort overlay (spec 157); malformed firmware is ignored client-side |
| `spatialTargets` | Complete spatial target snapshot | Additive to `deviceUpdated` |
| `observations` | Complete bounded observation snapshot | Additive; independent of device state |
| `metrics` | `{ deviceId, exposes: [...] }` | Reply to `loadMetrics`; each expose may include `data` points and `from`/`to` |
| `appConfig` | App config (`hub`, `bridge`, `mqtt`) | Load or hub-settings save |
| `bridgeConfig` | Bridge settings (`permitJoin`, `maxTimeAllowed`, optional absolute `permitJoinEndsAt` UTC RFC3339 from bridge/info; spec 158) | Permit-join/state change |
| `dashboardGroups` | Group map | Load, import or save result |
| `mcpStatus` | MCP status (normally `{ enabled }`) | Load/start/stop/restart |
| `systemHealth` | Health snapshot | Load and operator-visible state changes |
| `zigbeeNetworkMap` | Validated map state (`status`, optional bounded `map`, `requestedAt`/`updatedAt` timestamps and bounded `error`; spec 137) | Requesting, success, failure and timeout changes |
| `operationSuccess` | `null` | Acknowledged mutation with no result payload |
| `operationFailed` | Error string | Rejected mutation; targeted when correlated |
| `deviceConfigSaveResult` | `{ requestId, deviceId, success, error? }` | Correlated device-settings save; targeted to the requester |
| `logger` | `{ level, message, timestamp }` | Remote log stream; entries at or above the hub's configured logger level while remote logging is enabled (spec 138) |

`operationFailed` and `deviceConfigSaveResult` are the only failure channels. A mutation
without a success ack (`deviceSetValue`, `deviceRename`, `deviceRemove`,
`deviceInterview`, `bridgePermitJoin`) is confirmed only by the resulting state event;
do not optimistically show it as confirmed.

## Ordering, reconnects and limits

- Messages for one device are processed in arrival order; replies and broadcasts to one
  session are serialised so a reply cannot overtake an earlier state frame.
- On reconnect the shell reloads the HTTP hub snapshot and re-requests MCP/system health;
  pending correlated requests are released without a false timeout.
- Reconnect backoff is exponential up to 30 seconds for ten fast attempts, then a
  60-second probe that first checks the session. It does not stop while the shell owns
  the socket.
- Commands that cannot be sent because the socket is closed are **not queued**; the user
  sees an error and can retry. Reads are re-issued by the reconnect snapshot.
- Shared state is broadcast; per-request results and failures are targeted when `id` is
  present. Do not use a correlation id as authorisation.
- The transport drops oversized frames and bounds per-session queues; health diagnostics
  expose session errors, client drops, dropped frames and oversized frames.

## Related

- [HTTP/OpenAPI reference](README.md)
- [Integrations and MCP](../integrations.md)
- [Runtime resource and session behavior](../runtime-reliability.md)
- [Spec 076 — correlated WebSocket replies](../../specs/076-correlated-ws-replies/spec.md)
