# Research: BLE detection, identity and indoor positioning

Date: 2026-12-17 | Scope: planning evidence for [spec.md](spec.md) and [plan.md](plan.md)

This note records what was checked before choosing the redesign. Production systems and
peer-reviewed work were read as references; NodeHerder is not adding any of them as a runtime
dependency.

## 1. Physical limits of BLE RSSI

- RSSI is a noisy range observation, not a bearing. The log-distance model
  `d = 10^((RSSI@1m - RSSI) / (10 * n))` needs both the transmitter's 1 m reference and the
  environment's path-loss/attenuation factor. Receiver hardware, antenna orientation, enclosures,
  walls, furniture, body blockage and multipath change the reading.
- A controlled study, Ramiro Ramirez et al., *A Practice of BLE RSSI Measurement for Indoor
  Positioning*, Sensors 2021, 21(15), 5181, found ~8–10 cm accuracy only when beacons and scanner
  were on the same horizontal plane in a low-noise environment; accuracy dropped to metre-scale
  in a three-dimensional/complex environment. The same study measured roughly 19 dB difference
  between face-to-face and back-to-back antenna orientations and showed individual beacon
  coefficients differed, so per-transmitter/per-receiver calibration matters. It also used
  trilateration, regression/modification coefficients and Kalman filtering.
  <https://doi.org/10.3390/s21155181>
- Loganathan, Ahmad and Goh, *Self-Adaptive Filtering Approach for Improved Indoor Localization of
  a Mobile Node with Zigbee-Based RSSI and Odometry*, Sensors 2019, demonstrates the standard
  path-loss calibration workflow and shows raw RSSI trilateration is much worse than filtered
  measurements/fused estimates; it requires non-collinear anchors for trilateration.
  <https://www.ncbi.nlm.nih.gov/pmc/articles/PMC6864824/>
- Consequences for NodeHerder: (a) distances/positions are estimates with calibration and
  uncertainty; (b) one anchor can only support proximity/range, two cannot resolve a unique 2D
  point; (c) three or more non-collinear, calibrated anchors are the minimum for a map point;
  (d) smoothing/outlier rejection and room hysteresis are required, not optional polish; (e) the
  current hash-derived bearing in `ObservationRadar.vue` is physically meaningless and must go.

## 2. Production-ready approaches reviewed

### ESPresense / ESPresense Companion

Sources: [Approaches](https://espresense.com/approach/),
[Companion configuration](https://espresense.com/companion/configuration),
[Optimization](https://espresense.com/companion/optimization),
[Calibration guide](https://espresense.com/guides/calibration/),
[Anchor beacons](https://espresense.com/guides/anchor-beacons/),
[Trackable devices](https://espresense.com/devices/),
[Enrolling devices](https://espresense.com/guides/enrolling-devices/),
[Companion README](https://github.com/ESPresense/ESPresense-companion).

Observed production design:

- Explicitly separates two products: **mqtt_room** answers "which room?" with one node per room
  and a simple nearest-node result; **Companion** answers "where on the floorplan?" with
  multilateration. Companion documentation recommends 5–8 nodes per floor, perimeter placement,
  avoiding collinearity, and an accurate floor plan. This is a useful honesty rule: do not offer a
  map-position UI when the deployment only has one anchor per room.
- Positioning pipeline: RSSI readings from nodes are smoothed/filtered, converted to node
  distances using per-node reference/absorption/offset settings, then solved (Nelder–Mead, BFGS,
  MLE, nearest-node, Nadaraya–Watson, multi-floor; Gaussian weighting gives closest nodes more
  influence). Companion applies a Kalman filter to position/velocity, a maximum-speed gate to
  reject impossible jumps, probability smoothing (`smoothing_weight`) and motion penalty
  (`motion_sigma`) to avoid room/floor flicker, then selects the best scenario. It has a
  nearest-node fallback with a maximum distance.
- Calibration is a first-class workflow, not hidden constants:
  global `ref_rssi` (RSSI at 1 m), global `absorption`/path-loss exponent (typical 2.5–3.5),
  per-node `rx_offset_rssi` added to readings to normalize mixed boards/antennas, per-device
  `rssi@1m`, and anchor beacons placed at known floorplan coordinates to validate/calibrate.
  Companion can automatically optimize per-node absorption/offset and holds anchored beacons at
  their known positions.
- UI: floorplan map with rooms/floors, node markers at coordinates, device markers with distance
  circles on hover, device/node/configuration pages, calibration pages with residual readouts,
  and a geolocation check view. Config changes hot-reload so moving a node updates the preview.
- Enrollment reality: many devices do not advertise usefully or rotate addresses. ESPresense
  documents IRKs for iOS/Apple Watch, Android companion-app iBeacon transmitter, static-MAC
  beacons, and explicitly says Find-My/SmartTag/AirTag identifiers cannot distinguish individual
  tags — "count, don't identify." That supports keeping rotating traffic separate and honest.

### Bermuda BLE Trilateration

Sources: [README](https://github.com/agittins/bermuda),
[Wiki home](https://github.com/agittins/bermuda/wiki/Home),
[Settings](https://github.com/agittins/bermuda/wiki/Settings),
[Calibration](https://github.com/agittins/bermuda/wiki/Calibration),
[source constants](https://raw.githubusercontent.com/agittins/bermuda/main/custom_components/bermuda/const.py),
[advert implementation](https://raw.githubusercontent.com/agittins/bermuda/main/custom_components/bermuda/bermuda_advert.py).

Observed production design:

- Ships reliable **room/area presence** first, with a 2D floorplan explicitly not finished. Uses
  ESPHome Bluetooth proxies (or Shelly) and Home Assistant areas; scanners without an assigned
  area generate a repair; IRK support for private/random addresses via Home Assistant Private
  BLE Device.
- Distance model uses global `ref_power`, `attenuation`, per-scanner `rssi_offsets`, per-device
  `ref_power`, and bounded-history smoothing. Its smoothing intentionally favours closer
  measurements (noise usually makes a signal appear farther), rejects readings implying motion
  faster than a configurable max velocity, and times out readings after 30 s. Area selection uses
  a closest-scanner contest with freshness/incumbent hysteresis and warns that "not in area" is
  harder to prove than "in area".
- Lessons: separate "room presence" from "2D position"; filter outliers and stale readings;
  expose calibration and source health; don't require a floorplan to have a useful product; state
  limitations plainly.

### ESPHome Bluetooth Proxy / protocol facts

Sources: [Bluetooth Proxy docs](https://esphome.io/components/bluetooth_proxy/),
[ESPHome `bluetooth_proxy.cpp`](https://github.com/esphome/esphome/blob/dev/esphome/components/bluetooth_proxy/bluetooth_proxy.cpp),
[raw advertisement contract/test](https://github.com/esphome/esphome/blob/dev/esphome/components/ble_device_base/ble_hub.h),
[scan-response merger](https://github.com/esphome/esphome/blob/dev/esphome/components/ble_device_base/scan_response_merger.h).

Facts affecting detection:

- `esp32_ble_tracker` defaults to active scanning but passive scanning is sufficient for ongoing
  presence and reduces battery drain. Active vs passive mode is a source/device setting.
- ESP32 Bluedroid can deliver advertisement + scan response concatenated in one raw frame (up to
  62 bytes). Some trackers merge split frames in firmware; older/other paths can deliver them
  separately. NodeHerder must parse both and merge metadata per address, which the current code
  does not do.
- `bluetooth_proxy` holds **one** subscribed API connection for raw advertisements. A new
  subscriber replaces the previous one and disconnects active BLE connections (source comments
  and code explicitly state "newest subscriber wins"), and the protocol sends no replacement
  notification to the previous connection. A proxy shared with Home Assistant or another client
  can therefore look intermittently silent. NodeHerder should give setup guidance and a probable
  cause warning after data stops, not pretend to know the other client's action with certainty.
- Not every BLE device is discoverable: connected wearables may stop advertising, some devices
  only advertise in pairing mode, and Apple/Google Find-My networks rotate identifiers by design.
  Detection failure must distinguish "radio/source not delivering" from "device not advertising".

## 3. UI/UX patterns adopted from production systems

Adopted:

1. **Two honest modes**: room/near-anchor presence with one anchor per room; floorplan map
   position only with >=3 usable anchors and calibrated geometry. A setup card explains which mode
   the deployment can support.
2. **Floorplan-first spatial UI** (ESPresense Companion): rooms/wall context, fixed anchor markers
   at known coordinates, live device markers, selected-device detail, hover/selection showing
   per-anchor readings/distances, pan/zoom/fit, and an accessible list alternative.
3. **Uncertainty is visible**: draw a posterior/uncertainty region (circle/ellipse or shaded area)
   rather than a bare dot; never draw a marker at all when the state is range-only/unknown.
4. **Calibration wizard**: 1 m reference -> second-distance path-loss -> per-anchor offsets ->
   validate at known points -> explicit apply/reset; show residuals and live previews rather than
   asking the operator to edit opaque numbers.
5. **Source diagnostics first**: connected -> subscription accepted -> scanning state -> raw
   advertisements -> decoded -> last seen -> dropped/coalesced, with distinct cause messages.
6. **Device identity honesty**: stable devices/beacons are trackable; rotating unknown advertisers
   are counts/hints, not fake named devices. Keep labels/triage for stable identities.

Rejected:

- Hash/spoke polar "radar" (current `ObservationRadar.vue`): no bearing measurement, misleading
  geometry, and hard-coded uncalibrated distances.
- Family-level identity/triage: a signature is not a device identity; it over-merges unrelated
  phones/beacons and makes "known/ignored" apply to neighbours.
- Hard-coded path-loss constants in browser presentation code: calibration belongs to the
  domain/backend configuration and must inform the solver and uncertainty.
- Frontend-only session heatmap as the positioning story: it never produces a position, resets on
  reload, and duplicates distance logic. A bounded per-device signal/trail history belongs beside
  the map/device detail, not as a substitute for a map.
- Treating RSSI distance as metre precision: UI must use room/range/uncertainty wording.
