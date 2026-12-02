# Spec: Quiet connection transitions

ID: 074 | Status: Implemented | Owner: engineering | Updated: 2026-12-02
Constitution: 1.0.0 (proposed) | Components: frontend

## Problem, scope, exclusions

The notification inbox records every sustained WebSocket outage as a “Hub connection lost” item and
then rewrites it to “Hub connection restored”. On a hub that reconnects frequently this fills the
inbox with routine transport noise, and the unread count competes with real device/automation
failures. The connection pill and the snapshot banner already tell the user the link is down and how
old the visible data is.

**In scope:** stop producing inbox items for connection transitions; remove legacy connection items
from persisted inboxes; remove the now-unused producer/domain/store code; keep the header connection
pill, the snapshot banner with Retry, logs, and all non-connection notifications.

**Out of scope:** connection detection/reconnect policy, snapshot banner copy, toast behaviour,
operation-failure notifications, backend or transport contracts.

This supersedes the connection-notification portion of spec 070 AC-06; operation failures and the
header/banner behaviour remain in force.

## Scenarios and acceptance

### US-01 — No inbox noise from reconnects (P1)

Independent verification: unit tests for the notification store; browser check that the header still
shows the connection state.

- AC-01: Given the transport moves connected → reconnecting/disconnected → connected, then the
  inbox gains no item and the unread count does not change.
- AC-02: Given a sustained outage, then the header pill and the snapshot banner still report it;
  Retry remains available.
- AC-03: Given an existing persisted `connection` item, then it is removed when the app loads while
  device/automation/system items are untouched.
- AC-04: Given an operation failure, then the existing error notification and inbox behaviour are
  unchanged.

### US-02 — No dead lifecycle code (P2)

- AC-05: Given the change, then no timer, store subscription or exported helper exists solely for
  connection notifications; the app shell does not mount a connection producer.

## Requirements and success

- FR-01: Connection transitions MUST NOT create or resolve inbox entries; AC-01/02.
- FR-02: Legacy connection rows MUST be purged at load; AC-03.
- FR-03: Other notification categories MUST keep their existing dedupe/read/persistence behaviour;
  AC-03/04.
- NFR-01: Remove the associated timers/subscriptions; no new dependency or polling.
- SC-01: Notification store tests, browser purge/reconnect cases, build, type-check and lint pass.

## Entities and external interfaces

No backend change. `nodeherder_notifications` storage keeps the same item shape; a one-time
`removeCategory('connection')` migration runs after Vuex hydration. The header status pill and
`StatusBanners` snapshot/Retry remain the connection UI.

## Implementation result (2026-12-02)

Removed `useNotificationProducers`, `domain/notifications`, the `resolveConnection` store action and
their unit tests. Added `notifications/removeCategory` and purge legacy connection rows after store
hydration. AppShell no longer starts a connection producer.
