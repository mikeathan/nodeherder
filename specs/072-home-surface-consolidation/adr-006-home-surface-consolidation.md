# ADR-006: Consolidate Overview, Home, Devices and Panel into one Home surface

Status: accepted | Date: 2026-12-02
Spec/plan: [spec.md](spec.md), [plan.md](plan.md) | Owner/review: product owner selected A on
2026-12-02; engineering review recorded 2026-12-02 | Rules: NH-01, NH-04, FE-01, FE-04

## Context and options

The app exposes four entry points for one household: Overview (`/overview`), Home
(`/groupdashboard`), Devices (`/devicedashboard` + `/devicelist`) and Panel (`/panel`). Overview
and Home derive the same issue list; the two device routes are the same inventory in two layouts;
Panel already renders the Home layout at wall scale. The duplication forces users to learn which
page owns which question and makes nine routes pinnable as a start view.

Options:

1. **A — One Home, three lenses.** One landing with Rooms, All devices and Needs a look (tab count),
   and Panel mode as the wall-tablet display. Removes three destinations from the primary model.
2. **B — Pulse rail.** Keep Home and Devices as pages; replace Overview with a persistent rail.
   Lowest risk, but permanently costs room width and repeats Home's status line.
3. **C — Room-first.** Rooms become navigation and a room view replaces Home's tile grid.
   Strongest spatial model, but adds room routes and one click to every tile.
4. **Keep the current boundary** (“Home controls, Overview judges”, spec 070). Coherent but keeps
   two status surfaces and two device layouts.

Evidence: selection mocks were reviewed and removed after the decision.

## Decision and consequences

Adopt **A**. The household opens on Home; the Needs a look tab carries the count, and the lens
shows the all-clear or verdict. Devices and attention switch without leaving the page. Panel remains `/panel` and is labelled "Panel mode";
it is launched from Home and is no longer a primary navigation destination or a duplicate default
view. `/groupdashboard` remains the canonical Home path (with `/home` as an alias) so existing
bookmarks and the deferred-shell route identity keep working; `/overview`, `/devicedashboard` and
`/devicelist` redirect to the equivalent lens and preserve filters. Panel mode exits to the Home lens
that opened it through a validated `returnTo`.

Consequences and costs:

- One page must compose three lenses without mounting heavy hidden content; lenses are conditional
  subtrees, and no lens switch triggers network traffic.
- Edit layout applies only to Rooms; the devices lens owns add/manage ESPHome actions.
- Old URLs and the stored `nodeherder_default_view` require a documented migration. Device detail
  and `/panel` bookmarks stay valid.
- Tests that assert the old routes and titles must be updated in the same change.
- The wall-scale identity of Panel (night, essentials, target sizes) is preserved; Panel mode must not
  become "desktop on a tablet".

Verification: spec 072 AC-01–AC-22, the affected Playwright suites (overview, devices, panel, home,
layout) at desktop and mobile, and the route-migration unit tests. Recovery: revert the route/shell
commit; old routes return and unknown stored start views fall back to Home.

Reconsider if the three lenses make the single page too heavy, if device discovery suffers, or if
rooms become the dominant model (then revisit C as a separate ADR).

## Supersession

None. Supersedes the navigation/IA assumption in spec 070's “Home ↔ Overview boundary” only for
this surface set; 070's freshness, notification and panel night work remain in force.
