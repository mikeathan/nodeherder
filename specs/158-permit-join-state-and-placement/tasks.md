# Tasks: Permit join state, countdown and placement

Spec: [spec.md](spec.md) | Plan: [plan.md](plan.md) | Status: Implemented locally — checks recorded; maintainer review pending | Updated: 2026-12-29

- [x] T001 Persist optional `permitJoinEndsAt` on BridgeConfig; add SaveBridgePermitJoinState and deadline from request callback.
- [x] T002 Allow-list and consume `bridge/info` as authoritative permit join state/expiry; sync local active timer; emit bridgeConfig only on change.
- [x] T003 Refactor frontend permit join tracking/countdown to use absolute endsAt with backward-compatible fallback; add composable tests.
- [x] T004 Move start/stop control from navigation to Settings → Zigbee network card; keep active sticky banner + Stop across pages/panel; mock fixtures/tests.
- [x] T005 Update layout/permit-join browser tests, docs, spec index and verification notes.
