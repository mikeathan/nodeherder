# Camera Lab

Standalone prototype for validating the camera before camera/vision work is integrated
into NodeHerder. Nothing here is wired into the hub or main backend/frontend source.

The lab app is a small Go HTTP server (`127.0.0.1:8787` by default) plus one optional
Docker stack (`vision/`) containing go2rtc for browser H.264 playback and an ONNX CPU
person detector.

## What it does

- Probes TCP ports and RTSP `stream1`/`stream2` with `DESCRIBE` (codecs, auth).
- Probes ONVIF device information, profiles, snapshot/stream URIs and Events
  capabilities/topics.
- **Snapshot preview** (`/api/snapshot`): uses ONVIF `GetSnapshotUri` when available,
  otherwise pulls one JPEG frame from the camera's JPEG RTSP profile (Tapo C250:
  `profile_3` / `/stream8`).
- **MJPEG live preview** (`/api/stream.mjpeg`): one shared RTSP JPEG session, broadcast
  to viewers, reconnects with backoff, stops when the last viewer leaves.
- **Motion events**: event-gated detector sampling `/stream8` (default 1 fps),
  comparing downscaled grayscale grids, persisting bounded event metadata + snapshots
  under `data/` with retention/quota, and reporting CPU/RSS stats.
- **Camera features** (off by default): receives the camera's own motion, person, pet and
  other signals over ONVIF, compares them with the lab's, or uses them instead. Turns the
  camera and saves views. See [Using the camera's own features](#using-the-cameras-own-features).
- **Object/person detection**: on a motion event, the lab app POSTs that frame to the
  local ONNX Runtime + YOLOX-Nano sidecar (CPU only, Apache-2.0, COCO-80 classes).
  `DETECTOR_CLASSES` defaults to `person,cat,dog` and is editable in Settings; events
  show person confidence/boxes plus other objects (e.g. `cat 91%`), labels/boxes in
  overlays, and inference time. No continuous neural inference unless the toggleable
  live-overlay option is enabled.
- **Vision stack** (`vision/`): one Docker Compose stack with:
  - `go2rtc` — H.264/MSE preview from `/stream2`, loopback `127.0.0.1:1984`
  - `person-detector` — ONNX Runtime CPU + YOLOX-Nano, loopback `127.0.0.1:8095`
- Stores the camera login encrypted, scrubs it from API/log output, and protects the web
  page with one lab password.

## Prerequisites

- Go 1.26.1+ for the lab app; Go 1.21 or newer downloads that version automatically.
- Docker + Docker Compose for the optional vision stack.
- A camera reachable on the LAN with a local **Camera Account** (Tapo: **Advanced
  Settings → Camera Account**) and ONVIF/third-party compatibility enabled if available.

## Quick start

From `experiments/camera-lab`:

```sh
go run .
```

The first start asks for the camera address, the camera username and password, and a lab
password for the web page (press Enter to have a strong one generated). It checks the
login with the camera before saving. Open <http://127.0.0.1:8787/>, sign in with the
lab password, then press **Start**. Later starts ask nothing.

Run `go run . setup` to change any of these; Enter keeps the current value. A `.env` file
is optional and only needed to override defaults (see `.env.example`).

### Vision stack

Start/stop the whole stack from the UI (**Start** / **Stop**) or CLI:

```sh
go run . stack up
go run . stack status
go run . stack logs
go run . stack down
```

The first `up` builds the person-detector image (downloads pinned ONNX Runtime/NumPy/
Pillow and the checksum-verified `yolox_nano.onnx` model). Later starts are fast.

- The UI is one main page with two primary actions: **Start** (starts go2rtc,
  person detector **and motion detection automatically**) and **Start live view**.
  **Stop** stops all of them.
- Lifecycle: graceful shutdown stops motion/overlay/live sessions and the Docker stack
  (`STOP_STACK_ON_EXIT=true`); app startup resumes motion automatically, waiting up to
  5 minutes for the stack. For unattended use set `STOP_STACK_ON_EXIT=false`: otherwise a
  clean reboot takes the stack down and detection waits for **Start**; camera/detector errors use reconnect backoff.
- Events include `schemaVersion`, `cameraId`/`cameraName`, `type` and `source`
  (`motion`/`manual`); legacy event files load with defaults.
- Event storage has periodic cleanup (`EVENT_CLEANUP_INTERVAL_MIN`), low-disk guard
  (`EVENT_MIN_FREE_MB`: below it new pictures are refused, history is kept, `0` turns it off), and storage/disk stats in the motion status.
- Motion detection **always runs locally**, even when the camera's ONVIF signals are also
  used: camera motion/person signals start or extend events alongside the lab's own pixel
  detector. Local motion compares current frames against both the previous sample and a
  ~`MOTION_WINDOW_FRAMES`-second-old reference to catch slow motion (e.g. sitting down).
  Each grid cell is a brightness average, whole-frame brightness changes are cancelled,
  and frames where nearly everything changes (IR switch) are ignored. One compact moving
  area of `MOTION_MIN_BLOB_CELLS` also triggers, so a cat is not missed.
- Continuous motion is one event with an end time (split every 5 minutes) instead of one
  event per cooldown. Detection repeats at 10–60 s intervals while it lasts, and each
  object keeps its best result.
- Motion-triggered events run a bounded multi-frame burst (`MOTION_BURST_FRAMES`,
  default 3 over ~3.5 s; stops once a person is detected); if nothing found
  overlaps the motion, the sidecar also looks at a motion-ROI crop (up to ~2× zoom) to help with
  seated/small/partially occluded people. Results show person confidence, boxes,
  inference time, attempts and top raw person score (`no person · top 38%` helps tune
  thresholds). Motion-triggered events use `EVENT_PERSON_THRESHOLD` (default `0.40`)
  while live overlays use `OVERLAY_PERSON_THRESHOLD` (default `0.45`). The Logs panel
  has a **Copy** button.
- **Recent events** persist metadata under `data/events/` (`0600`, gitignored) bounded
  by `EVENT_RETENTION_HOURS`/`MOTION_MAX_EVENTS`/`EVENT_MAX_MEDIA_MB`; snapshot JPEGs
  are **off by default** and written to `data/snapshots/` only when
  **Save pictures of motion** is ticked above the event list
  (`STORE_EVENT_SNAPSHOTS=true`). Existing stored snapshots are not deleted
  automatically when toggled off; use Delete/Clear all events to remove them.
  UI has **List** and **Cards** views (remembered), object/source/time filters, a
  **Preview/Details** modal, snapshot **Download** when stored, per-event **Delete**,
  **Delete filtered**, **Clear all events**, and **Capture event** (manual trigger);
  events reload after restart.
- **Exercise**: on-demand sessions with MediaPipe
  Pose Landmarker Lite over MJPEG frames, skeleton overlay, live angle/confidence/
  inference/rep status, feedback (`Good rep!`, `Too shallow`, `Too fast — rep not
  counted`, `Not counted — use the full range`, pose/confidence guidance), and persisted session summaries (reps, good
  reps, duration, min/max angle, confidence, inference, per-rep quality) under
  `data/exercises/`. Pose angles are median-filtered, tracking gaps restart the filter, and
  the more visible side is used when one side is occluded; reps shorter than 600 ms
  are rejected. A rep is timed from leaving the start position until back in it (before
  2026-12-24 only from the lowest point, so older durations are shorter).
  **Stand sideways for squats, lunges and deadlifts**: angles are measured in the flat
  picture, which hides the depth from the front. The page says when to turn.
  Sessions are kept for up to a year, at most 1000, independent of events, with a summary
  per week. Good-rep depth thresholds are per-exercise lab defaults (`goodPeak`
  in `/api/exercise/types`); torso-lean form checks flag `sloppy` reps with the
  affected flag. Not clinical form scoring.
  Supported movement families:
  **squat, lunge, bicep curl, shoulder press, lateral raise, push-up, jumping jack,
  deadlift/RDL, row, triceps extension**, plus **timed holds** (plank, wall sit, hollow
  hold) with valid-hold/longest-hold tracking. A plank must be held up on the arms and
  a hollow hold lifted at both ends; lying flat does not count. Each exercise has its own joint-angle or
  hold rules and view/coverage instructions shown in the UI. Landmarks are ephemeral;
  only summaries are stored. Exercise sessions use the shared pose pipeline and stop
  when the session ends; stop stack stops the session. 2D pose measurements are
  approximate and camera-placement dependent; weight/equipment and exact exercise
  recognition are not inferred. `/api/exercise/types` lists definitions/instructions.
- **Vision insights** (enabled once via checkboxes, no per-use mode switching): while
  the vision stack is running, enabled insights run automatically from one shared
  pipeline and update the live cards in the UI. Damaged frames and single lost poses are
  skipped; posture and rest change on the page after 1 s, gestures at once
  (pushed over `GET /api/insights/stream`). Posture collects evidence over about a second (as
  ML Kit's pose classifier does) from the hips and thighs, and keeps the position while the
  legs are out of view. **Posture is learned automatically** per position and view (front,
  back, facing left or right) from normal use, so no measuring is required; **Save sitting**
  and **Save standing** remain as an optional manual override. Slouching shows after a
  sustained deviation, so reaching for something does not count. Pose runs on a padded crop
  around the detected person, which helps with far/small subjects that move.
  The pose sidecar finds the person, crops a padded box around them, runs pose
  on that crop and maps the landmarks back; posture and gestures use the automatic
  person crop/tracking.
  - **Presence**: person detection once a second while something moves (every
    4–5 s in a still scene) with 2-sample confirmation, 30 s absence hysteresis and
    configured-zone label (`Present` / `Absent` / `Checking…`). In **Use** mode a camera
    person signal you trust also counts as evidence, even when pets/zones need the local
    detector.
    A **Pets** card does the same for cats and dogs when the detector looks for them; it
    reuses the same inference.
  - **Posture & ergonomics**: MediaPipe upper-body measurements over a short rolling
    window; reports at most one highest-priority correction hint at a time. Uses
    posture-guard-style calibrated deltas: shoulder tilt/drop/narrowing (hunching),
    torso lean, lateral lean, neck gap, forward-head CVA and head tilt. Works best
    around 1–2 m with the torso filling a good part of the frame. **Posture is learned
    automatically** from normal sitting/standing per position and view (front, back,
    facing left or right), so no measuring is needed; pose runs on a padded crop of the
    detected person for better accuracy at a distance. **Save sitting** and **Save
    standing** remain as an optional manual override (5 s countdown, 3 s recording of
    medians); moving or turning while recording is refused. Without a manual or learned
    reference only the position is shown. Learning needs a few seconds of a held, roughly
    upright posture and follows only small drift; a clearly more upright posture held for
    30 s replaces it. It cannot recognise every slouch, so a slouched first impression
    stays until you sit up, press **Reset** or save a posture. Replacing only works towards
    upright, so looking up or leaning back for 30 s can make your normal posture read as
    slouching; **Reset** fixes that. Learned references are kept
    in memory only and start over for another stream or a newly confirmed normal view.
  - **Gesture**: one merged Gesture card combines body-level pose gestures (hand
    raised, both hands up, wave, one arm out, both arms out) with static hand signs
    from the MediaPipe Gesture Recognizer (fist, open palm, pointing up, thumbs
    up/down, victory, I love you). Raise/extend classification uses torso-relative
    geometry (not a measured hand position); wave motion is measured relative to the
    torso. The static hand model runs automatically whenever a visible hand is held
    above the hips or folded up toward the elbow (not only overhead), looks at a
    tight crop around the chosen hand, is lazy-loaded, and defaults to one hand to
    keep CPU low. Signs are confirmed by a short score-weighted vote to absorb
    recognizer flicker. Body-level dynamic gestures take display priority over
    static hand signs where both apply. Currently recognition/status only, no
    device actions mapped.
  - **Rest / inactivity**: `Resting` when lying still, `Still` after 60 s without
    much movement (for example at a desk), otherwise `Active`; lying comes from the position
    check of Posture. Descriptive only, not medical sleep detection.
  - Pose-based insights and exercise sessions share one `/pose` inference stream.
    Live MJPEG view shows an ephemeral skeleton overlay colored by posture/gesture when
    pose features are enabled. `/api/insights/status` returns live states, findings and
    ephemeral landmarks; `POST /api/insights/settings` saves the four feature toggles;
    `POST /api/insights/calibrate?position=sitting|standing` records a good posture;
    `POST /api/insights/calibrate/reset` (**Reset**) forgets all of them.
    Ignore masks/privacy settings still apply to stored snapshots, not live previews.
- **Settings** (collapsible): motion sensitivity presets and runtime motion/person/retention settings persisted
  to `settings.json` and applied without restarting the app. The page has no editor for
  **privacy masks** (`ignoreRegions`) and named **zones** (`zones`), but those in `settings.json`
  still work: masks are excluded from motion and blacked out in saved event snapshots and
  snapshot downloads, not in live previews, Presence or the live boxes; Presence names the zone
  a person is in.
- **Live view** has a mode selector:
  - **With boxes and skeleton** (MJPEG 640x360) with toggleable **Show live boxes** (boxes + confidence labels
    refreshed once per second via `/api/live/overlay`)
  - **High quality video** (H.264) via go2rtc with substream/mainstream source selector (requires stack)
  - **Save snapshot** downloads the current snapshot JPEG
- **System** (top of the page): lab CPU, memory, GPU, uptime and container usage, with
  a ten-minute CPU trend. It refreshes every 15 s while the page is visible and reads the
  Docker socket directly, using the `docker` command only if that finds no lab container.
  `/api/metrics` exposes the raw values.
- **Diagnostics** (collapsible): probe results (TCP/RTSP/ONVIF), snapshot preview and
  profile details.
- Event API: `GET /api/events` (pass the returned `revision` to omit an unchanged list), `GET /api/events/snapshot?id=`,
  `POST /api/events/delete?id=`, `POST /api/events/clear` (mutations require
  `X-Camera-Lab: 1`).
- **Logs** is a slide-out panel from the top bar, showing recent lab app events (motion
  triggers, detector calls/errors, stack actions) and Docker stack logs, with credentials
  scrubbed; auto-refreshes every 4 s. `/api/logs` and `/api/stack/logs` expose the data.
- `restreamer` is accepted as a CLI alias for `stack`.

## Configuration

`experiments/camera-lab/.env` is loaded if present (ignored by git); existing environment
variables take precedence.

| Variable | Default | Purpose |
| --- | --- | --- |
| `CAMERA_HOST` | from setup | Camera IP/hostname; overrides the address given to setup |
| `CAMERA_ID` | `camera-<host-with-dashes>` | Stable camera identifier stored on events |
| `CAMERA_NAME` | camera host | Friendly camera name stored on events |
| `CAMERA_RTSP_PORT` | `554` | RTSP port |
| `CAMERA_RTSP_PATHS` | `/stream1,/stream2` | RTSP paths to probe |
| `CAMERA_ONVIF_PORTS` | `2020,443` | ONVIF ports to try |
| `LISTEN_ADDR` | `127.0.0.1:8787` | Lab HTTP listen address |
| `RESTREAMER_URL` | `http://127.0.0.1:1984` | go2rtc loopback API URL |
| `DETECTOR_URL` | `http://127.0.0.1:8095` | Person detector loopback URL |
| `RESTREAMER_PORT` | `1984` | Host loopback port for go2rtc |
| `DETECTOR_PORT` | `8095` | Host loopback port for detector |
| `PERSON_THRESHOLD` | `0.45` | Sidecar default when a request names no threshold |
| `DETECTOR_CLASSES` | `person,cat,dog` | COCO-80 class allowlist requested per detection (editable in Settings) |
| `EXERCISE_FPS` | `8` | Pose sampling rate during an exercise session (1–10) |
| `INSIGHT_FPS` | `6` | Pose rate for gestures while the person moves (1–10); posture/rest alone use at most 4 fps |
| `EXERCISE_MAX_SECONDS` | `600` | Maximum exercise session duration |
| `EXERCISE_RETENTION_DAYS` | `365` | How long session summaries are kept, at most 1000; `0` keeps them until that limit |
| `INSIGHT_PRESENCE_ENABLED` | `false` | Enable presence insight on stack start (also editable in UI) |
| `INSIGHT_POSTURE_ENABLED` | `false` | Enable posture/ergonomics insight on stack start |
| `INSIGHT_GESTURE_ENABLED` | `false` | Enable coarse gesture insight on stack start |
| `INSIGHT_REST_ENABLED` | `false` | Enable rest/inactivity insight on stack start |
| `POSE_MIN_CONFIDENCE` | `0.4` | MediaPipe pose detection/presence threshold |
| `POSE_CROP` | `1` | Crop around the detected person before pose inference |
| `POSE_PERSON_THRESHOLD` | `0.25` | Person confidence for the pose crop |
| `POSE_CROP_MARGIN` | `0.18` | Padding around the person box for pose |
| `POSE_ROI_HOLD_SECONDS` | `1.5` | How long the last crop is kept when the person is briefly not found |
| `GESTURE_MIN_CONFIDENCE` | `0.45` | MediaPipe static hand gesture detection/score threshold |
| `GESTURE_NUM_HANDS` | `1` | Static hand recognizer max hands (1 keeps CPU low) |
| `MAX_CONCURRENT_INFERENCE` | `2` | Bounded sidecar inference concurrency |
| `EVENT_PERSON_THRESHOLD` | `0.40` | Lower threshold for motion-triggered events |
| `OVERLAY_PERSON_THRESHOLD` | `0.45` | Threshold for live overlay detection |
| `ORT_INTRA_OP_THREADS` | `1` | ONNX Runtime CPU threads |
| `CAMERA_CREDENTIALS_FILE` | `.credentials.enc` | Encrypted credential file path |
| `CAMERA_LAB_KEY_FILE` | user config folder, `camera-lab/key` | Key that opens the credential file |
| `MOTION_STREAM_PATH` | `/stream8` | RTSP JPEG path sampled for motion |
| `MOTION_INTERVAL_MS` | `1000` | Sampling interval (min 250 ms) |
| `MOTION_THRESHOLD` | `0.03` | Changed grid fraction to trigger |
| `MOTION_PIXEL_DELTA` | `25` | Grayscale delta per cell (0–255) |
| `MOTION_MIN_BLOB_CELLS` | `8` | Smallest connected moving area that triggers, in 64×36 grid cells (0 = off) |
| `MOTION_COOLDOWN_SECONDS` | `10` | Minimum time between triggers |
| `MOTION_MAX_EVENTS` | `200` | Maximum retained events |
| `EVENT_DATA_DIR` | `data` | Persisted event metadata + snapshot directory |
| `EVENT_RETENTION_HOURS` | `72` | Delete persisted events older than this |
| `EVENT_MAX_MEDIA_MB` | `100` | Delete oldest snapshots when media exceeds quota |
| `STORE_EVENT_SNAPSHOTS` | `false` | Persist event snapshot JPEGs under `data/snapshots/` (also enabled in Settings) |
| `EVENT_MIN_FREE_MB` | `500` | Below this, new pictures are refused; `0` turns it off |
| `EVENT_CLEANUP_INTERVAL_MIN` | `10` | Periodic retention/quota sweep interval |
| `STOP_STACK_ON_EXIT` | `true` | Stop Docker stack on graceful app shutdown |
| `LAB_SETTINGS_FILE` | `settings.json` | Persisted UI settings/zones file (gitignored) |
| `ONVIF_EVENT_SOURCE` | `pixel` | Camera signals at first start: `pixel` (off), `shadow` (compare) or `onvif` (use). A choice on the page outranks it |
| `ONVIF_CALLBACK_ADDR` | automatic | Local `IP:port` where the camera delivers signals; all interfaces is refused |
| `CAMERA_SIGNALS_FILE` | `camera-signals.json` | Signals received, trusted and set to local (gitignored) |
| `PTZ_ENABLED` | `false` | Allow turning the camera from the page |
| `CAMERA_VIEW_FILE` | `camera-view.json` | Position of the normal view (gitignored) |
| `TLS_CERT_FILE` / `TLS_KEY_FILE` | unset | Serve lab UI over HTTPS when both set |
| `MOTION_BURST_FRAMES` | `3` | Frames per event sent for person detection (1–5; stops early once found) |
| `MOTION_BURST_WINDOW_MS` | `3500` | Follow-up window for burst frames |
| `MOTION_WINDOW_FRAMES` | `4` | Also compare against a frame ~N samples old to catch slow motion |

### Using the camera's own features

Open **Camera features** on the page. Switch the detections on in the Tapo app first; phone
notifications can stay off.

1. **Compare** for a few days. Nothing changes; the table counts what both, only the camera
   or only the lab saw.
2. **Use**: the camera signals start/extend events, while the lab's own local motion detector
   now keeps running alongside them (local events fall back automatically if camera signals
   are missing).
3. **Trust the camera** per label, once the comparison looks good. The lab then skips its own
   local object check for that label. Such an event has no box, and does not say whether a cat
   or dog was there too.

The table shows who does each job and why. It depends only on what the camera has really
sent, so another camera is learned from zero. What a camera lacks, the lab does. If signals
stop, or the camera misses three visible movements within 30 minutes, the lab detects locally
again and retries later.

- Silence is never read as "nobody there": a person sitting still may produce no signal.
- The camera does not know the lab's privacy masks. To ignore an area, also set an activity
  zone in the Tapo app.
- The signal listener is a separate port, open only in Compare and Use. It accepts requests
  from the camera's address with a random token, and nothing else. The traffic is not
  encrypted, so someone on your network could forge signals. They can create or hide lab
  events, but they do not operate any device.

**Moving the camera** needs `PTZ_ENABLED=true`. Hold an arrow to turn; it stops on release, or by itself
within 2 s when the page is gone. Masks, zones and posture belong to one view, so
confirm **This is the normal view** first. In any other view, and until the camera reports
its position, the lab stores no pictures while masks are set, names no zones and does not
compare posture. The live picture is never masked. If the camera follows people by itself, tick that
box; the lab then checks the position every 2 s, and a picture taken in between may still show
the new view.

This code has only run against a simulated camera so far; the open checks are in
[LIVE_TESTS.md](LIVE_TESTS.md). The signal format, renewal and
unsubscribing were tried by hand on the C250; turning the camera was not.

### How the login is protected

- The camera login is encrypted with AES-256-GCM in `.credentials.enc`. Its random key is
  kept outside the project, in the user config folder. Both files are readable only by
  your user, and setup replaces the key each time it saves.
- The lab password is never stored, only a salted PBKDF2 hash. Wrong passwords are slowed
  to about one attempt per second. Signing in lasts 30 days on that browser; changing the
  lab password and restarting the app signs everyone out.
- Limit: the app must start unattended, so anyone who can already read files **as your
  user** (or root) can read both files. Use a camera account that has no other use.
- Not running in a terminal (for example as a service)? Run `go run . setup` once first,
  as the same user.

## Access from another machine

Recommended: keep `LISTEN_ADDR=127.0.0.1:8787` and tunnel:

```sh
ssh -L 8787:127.0.0.1:8787 user@camera-host
```

For LAN bind set `LISTEN_ADDR=0.0.0.0:8787` and open `http://<host-ip>:8787/`. The lab
password is always required. Plain HTTP is not encrypted
on the wire; use a trusted network, TLS proxy, SSH tunnel, or set `TLS_CERT_FILE` and
`TLS_KEY_FILE` to serve the lab UI over HTTPS directly.

## Security notes

- `.env` and `.credentials.enc` are ignored by git.
- Camera credentials are stored encrypted, scrubbed from JSON/error responses and logs,
  and passed to go2rtc only as Docker secrets under `/run/secrets` via
  `CREDENTIALS_DIRECTORY` — not container environment variables.
- The person-detector container receives **no camera credentials** and has no Docker
  secrets. It only exposes `/detect`, `/pose`, `/gesture` and `/healthz` on loopback `127.0.0.1:8095` and
  accepts bounded JPEG bodies (max 5 MB). It runs read-only with a 512 MB memory limit.
- The lab proxy only allows `/restreamer/stream.html`, its two JS assets and
  `/restreamer/api/ws`; go2rtc config/API endpoints remain blocked through the lab app.
  `vision/go2rtc.yaml` also turns them off in go2rtc itself, because `/api/streams` shows
  the camera password to any local program.
- `/api/stack/status` returns source names/model metadata only, never producer URLs.
- Mutating actions (stack/motion start/stop) require a same-origin `X-Camera-Lab: 1`
  header and are behind the lab sign-in.
- The person-detector model is YOLOX-Nano from release `0.1.1rc0` (Apache-2.0), pinned by
  URL and SHA-256 in `vision/person-detector/Dockerfile`; see
  `vision/person-detector/NOTICE.md`. MediaPipe Pose Landmarker Lite (Apache-2.0) and
  MediaPipe Gesture Recognizer (Apache-2.0, static single-hand signs, 8.4 MB fp16)
  are pinned/checksum-verified the same way; verify model terms before production
  bundling.
- The sidecar uses a threaded HTTP server with a bounded inference semaphore
  (`MAX_CONCURRENT_INFERENCE`, default 2); pose and gesture models are lazy-loaded
  (~1 s on first use). The shared pose pipeline uses MediaPipe VIDEO tracking mode,
  runs at the rate its current consumers need, slows down when the person holds still
  and rechecks an empty, motionless room every 5 s; gesture inference runs only for a
  raised hand, on a crop around it (IMAGE mode).
  For always-on deployments, lowering `INSIGHT_FPS` (e.g. to 4) cuts active CPU
  further. Dashboard metrics poll every 15 s while the page is visible.
- Runtime settings/zones persist in `settings.json` (`0600`, gitignored).
- Camera signals are off by default. When on, they arrive on their own listener; see
  [Using the camera's own features](#using-the-cameras-own-features).

## Camera findings (Tapo C250, firmware 1.2.3 Build 260518 Rel.23495n)

- TCP `443`, `554`, `2020` open; ONVIF at
  `http://192.168.50.169:2020/onvif/device_service`.
- ONVIF profiles: `profile_1` mainStream (3840x2160), `profile_2` minorStream
  (1280x720), `profile_3` jpegStream (640x360).
- RTSP `/stream1` reports H.265/PCMA; `/stream2` H.264/PCMA; `/stream8` JPEG/PCMA.
- ONVIF `GetSnapshotUri` returns a SOAP fault; snapshots fall back to `/stream8`.
- RTSP Basic auth; special characters (e.g. `#`) in credentials must be URL-encoded in
  RTSP URLs.

## Troubleshooting

- **After updating this code**: run `go run . stack down && go run . stack up` once, so the
  new detector image is built and go2rtc reads its new config.
- **Asked to run setup**: credentials are missing, damaged or in the old passphrase format.
  Run `go run . setup`; a camera login still in `.env` is imported and then removed there.
- **Forgot the lab password**: run `go run . setup`, keep the camera values with Enter, and
  type a new one.
- **Stack won't start**: run `go run . stack logs`; make sure Docker is running and you
  started from `experiments/camera-lab`. First start can take a while to build the
  detector image and download the pinned model.
- **Person column shows `error` / `detector busy`**: detector service is stopped, busy
  or returned an error; check the service status at the top of the page and `go run . stack logs`. Detection is
  bounded to one concurrent call and drops extras.
- **Wrong posture, rest or gesture**: while it is wrong, choose what you were doing under
  **Wrong? I was** and press **Log it**; this logs the joint positions and the last 20 s of measurements, no picture. Then open **Logs**. `insights:` lines show each change with
  its measurements. `pose: health` and `insights: hand signs` count lost poses and hands
  that were not found, and `stream: health` counts damaged frames (one minute after the
  start, then every 5 minutes).
- **Snapshot black / 502**: ONVIF snapshot may be unsupported; check JPEG profile.
- **Camera password changed**: `go run . setup`, then `go run . stack down && go run . stack up`.

## Design references (ideas and thresholds only; independently implemented)

- [ML Kit pose classification](https://developers.google.com/ml-kit/vision/pose-detection/classifying-poses) — evidence smoothed over time, picture coordinates instead of depth (idea only)
- [PostureFix](https://github.com/adnanakil/PostureFix) (MIT) — timed posture recording with medians (idea only)
- [posture-guard](https://github.com/MatheusDSantossi/posture-guard) (MIT) — calibrated
  multi-feature posture deltas, sensitivity/temporal alert pattern.
- [Kinetix](https://github.com/shahriar-ahmed-seam/kinetix) (MIT) — better-side pose
  selection, hysteresis/ROM rep counting, per-rep form flags and quality tiers.
- [MediaPipe Gesture Recognizer](https://ai.google.dev/edge/mediapipe/solutions/vision/gesture_recognizer)
  (Apache-2.0) — static hand-gesture model and task API.
- [fall-detection](https://github.com/mifolotech/fall-detection) (MIT) — torso angle +
  core-body aspect-ratio lying cue and moving-average/confirmation pattern.

## Development

```sh
cd experiments/camera-lab
gofmt -w .
go test ./...
# Pose sidecar (needs the built detector image):
docker run --rm --network none -v "$PWD/vision/person-detector:/src:ro" -w /src --entrypoint python nodeherder-camera-lab-person-detector:local-3 -B -m unittest app_test
go vet ./...
go build -o /tmp/camera-lab .   # avoid leaving a binary in the repo
```

This code lives on the `experiments/camera-lab` branch and is intentionally outside main
NodeHerder source. Production integration needs the spec/plan/tasks workflow.
