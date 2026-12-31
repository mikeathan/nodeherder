# Always-on tablet kiosk (Fully Kiosk Browser)

Operational notes for running NodeHerder on a wall tablet all day. Checked against the current
frontend shell, service worker, WebSocket reconnect logic and Panel mode. **No physical tablet
was available for long-run testing**, so the 24–72 hour checks below are recommendations, not
measured results.

## What the app already does for you

- **PWA shell + service worker** (`public/manifest.webmanifest`, `public/sw.js`): start URL is
  `/groupdashboard`; hashed static assets and navigation HTML are cached for brief network drops.
  `/api/*`, `/ws` and `/__*` are never cached. Cache version changes with the app version.
- **WebSocket reconnect**: retries with backoff and jitter during fast attempts, then keeps probing
  every ~60 s indefinitely; it reloads the accepted hub snapshot after reconnect. A reconnect
  banner is shown instead of pretending data is live.
- **Hidden-page pausing**: Home projection polling (`useHomeLayout`) pauses while
  `document.hidden`, and resumes on `focus` / `visibilitychange`. Presence previews do the same.
- **Panel mode** (`/panel`): fullscreen wall layout, local wake-lock preference, and optional exit
  PIN stored as a salted hash. Wake lock is requested only while visible and re-acquired after
  visibility changes when the browser grants it.
- **Quiet Grid/Focus** cards request hourly 24 h sparklines for visible Power, Temperature,
  Humidity and CO₂ readings (except horizontal `wide` cards) through the shared bounded history
  queue; starting/not-reporting cards keep a last-known trend within the 24 h window, while
  offline/disabled/unknown/missing cards do not fetch. Rings, state dots and footer ages use live
  store values; one 429 retry absorbs the four-per-second history limit. While a card is visible,
  its 24 h window refreshes every 15 minutes using one shared `useNow` clock per interval; hidden
  tabs skip the refresh and fetch when visible again. No per-card interval exists, and refresh
  failures keep the previous chart.

## Likely kiosk problems and how to avoid them

| Risk | Why it happens on always-on tablets | Mitigation |
|---|---|---|
| Screen sleeps or dims | WebView timers/JS pause when the screen turns off; wake lock may be unsupported or overridden | Use **Fully Kiosk → Keep Screen On / Keep Awake while charging** as the primary keep-awake. Leave Panel mode wake lock on as a backup or turn it off to avoid two competing mechanisms. Plugin the tablet. |
| WebView memory grows over days | Long-lived SPA keeps JS heap, cached views and chart state; Fully Kiosk/WebView does not reclaim like a fresh visit | Use Fully Kiosk **Auto Reload on Idle** after a long quiet window (e.g. 6–24 h, ideally overnight) or a daily scheduled reload. Avoid 30–60 s idle reloads: they recreate WebSockets/API traffic and make the wall display blink. |
| Stale page after a deploy | Service worker keeps old hashed chunks until a reload; old cache versions are only removed after activation | Reload after updates; Fully Kiosk **Auto Reload on Page Load Error** yes. A daily reload is enough. Do not rely on cache-clearing as a fix; hashed assets are versioned. |
| Blank/stuck page after Wi-Fi drop or hub restart | A half-open WebSocket/WebView can stay on an old page; reconnect backoff can wait up to ~60 s | Fully Kiosk **Auto Reload when Network Reconnects** and **Auto Reload on Page Load Error** on. Keep the tablet on a stable 5 GHz SSID; reserve a DHCP lease. Test hub restart and Wi-Fi drop. |
| `nodeherder.local` does not resolve | Android mDNS support varies by OEM/WebView/Fully Kiosk version; `.local` can be slow or flaky | Prefer a DHCP-reserved IP in Fully Kiosk's Start URL, or configure local DNS. Keep `.local` as fallback. |
| HTTPS/certificate errors | Android WebView rejects self-signed certs; "ignore SSL errors" weakens security | Use HTTP only on a trusted isolated LAN, or HTTPS with a locally trusted CA installed on the tablet. Avoid pinning to a changing IP with a mismatched certificate. |
| Signed out / login page after hub restart | The kiosk holds a browser session; logout or expiry lands on Login, which Fully Kiosk cannot fill | Do not use Sign out on the tablet browser profile; keep its session valid. Have a way to sign in on the tablet (Fully Kiosk admin gesture/PIN or temporary exit). |
| Burn-in / glare | Bright static dashboard pixels on LCD/OLED for months | Use a dark theme (Fleece/Graphite/Fjord dark), moderate brightness, night dimming, and Fully Kiosk screensaver (black/dim clock + motion wake). |
| Animations/background effects cost on low-end tablets | Dot-grid background, shadows and transitions run continuously | In NodeHerder Appearance turn **Effects** off if the tablet is slow; Fully Kiosk/Android developer option "Animator duration scale: off" also respects reduced motion. |

## Sidebar vs fullscreen on the tablet

The desktop sidebar now has a subtle collapse button beside the logo. Collapsing it hides the
navigation column and reveals the existing header menu button to expand it again; the preference
is stored locally in the browser (`nodeherder_nav_collapsed`). The mobile drawer is unchanged.
For an always-on kiosk this is the better choice than adding an in-app fullscreen button: Fully
Kiosk already owns true fullscreen/lockdown, while the collapsed sidebar gives the Quiet Grid more
width without adding another header icon. Leave Effects off and consider the dark theme on slow
tablets.

## Suggested Fully Kiosk settings

Start URL: `http://nodeherder.local/groupdashboard` (or `/panel` if you want the minimal wall panel
without the main app header; the Quiet Grid redesign lives in `/groupdashboard`).

- **Kiosk Mode / Lockdown**: on, hide status/navigation bars, fullscreen, disable volume/power
  menu and other apps.
- **Start on Boot / Autostart**: on; reload on crash; keep in foreground.
- **Keep Screen On / Keep Awake while charging**: on. Set Android battery optimisation exemption
  for Fully Kiosk; set "Stay awake while charging" as a backup if available.
- **Web Auto Reload**:
  - Page load error: on.
  - Network reconnect: on.
  - Idle: long interval (e.g. 6–24 h) or scheduled nightly reload; not a short interval.
  - Screen on / screensaver stop: off unless you need it after wake; it causes a visible reload
    every time someone approaches the tablet.
- **Screensaver**: on, dark/black background, long timeout or motion wake; dim/brightness schedule
  for night.
- **Remote Admin**: optional, password-protected, LAN only; allows restart/reload via Home
  Assistant or `adb` instead of walking to the tablet.
- **Clear cache on reload**: optional only if a stale page persists; ordinary updates already get
  new hashed assets.

## Verification to run on the tablet (not yet done here)

1. Cold boot → Fully Kiosk autostarts → NodeHerder loads and reconnects without touch.
2. 24–72 h soak with screen kept on: watch memory (Fully Kiosk device info / `adb shell dumpsys
   meminfo`), page responsiveness and CPU/battery temperature. Compare with/without a daily reload.
3. Pull Wi-Fi for 2 minutes, bring it back: app should reload or reconnect and show fresh values;
   no manual refresh.
4. Restart the hub: WebSocket banner appears, then clears; values converge; no duplicate commands.
5. Deploy a new frontend version: reload picks up new assets; cache version updates.
6. Theme switch to dark + Effects off on the slowest tablet; confirm 60 fps-ish scroll or no
   visible jank.
7. Verify the tablet's Fully Kiosk wake lock keeps the screen on with Panel mode wake lock disabled,
   then re-enable Panel mode wake lock as backup if desired.
