# ADR-001: Inbound listener for camera notifications

Status: proposed | Date: 2026-12-24
Spec/plan: [spec](spec.md), [plan](plan.md) | Owner/review: listener accepted by the maintainer in chat; written review pending | Rules: NH-03, NH-04, BE-03, BE-05

## Context and options

The lab page listens on loopback behind a password. ONVIF push needs the camera to open
a connection to the lab, over plain HTTP and without being able to sign in.

| Option | Assessment |
| --- | --- |
| PullPoint (lab polls the camera) | No inbound port. Does not work on the tested firmware, with or without WS-Addressing headers. |
| Reuse the page's listener | Would expose the page to the LAN and need an exception to its sign-in. |
| Separate listener for notifications only | Smallest exposure that works with push. |
| Stay with pixel detection | No exposure and no saving. Remains the default. |

## Decision and consequences

Open a separate listener, only when the
operator selects `shadow` or `onvif`:

- bound to the one local address that routes to the camera;
- one `POST` route with a random token, renewed at each subscription start;
- camera source address, content type, 256 KiB body, timeouts and concurrency checked;
- no read access, no page or API routes, and token redacted from logs and status.

Remaining risk: the token travels unencrypted, so someone able to read or spoof LAN
traffic could inject false camera signals. The effect is limited to lab events,
presence and, for trusted labels, skipped local checks. No signal operates a device.
Reconsider before any use in NodeHerder itself, where such signals could reach
automations.

Verification: rejection, redaction and shutdown tests; a check that nothing listens in
`pixel` mode. Recovery: set the mode back to `pixel`.

## Supersession

None.
