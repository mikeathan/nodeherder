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
- **Object/person detection**: on a motion event, the lab app POSTs that frame to the
  local ONNX Runtime + YOLOX-Nano sidecar (CPU only, Apache-2.0, COCO-80 classes).
  `DETECTOR_CLASSES` defaults to `person,cat,dog` and is editable in Settings; events
  show person confidence/boxes plus other objects (e.g. `cat 91%`), labels/boxes in
  overlays, and inference time. No continuous neural inference unless the toggleable
  live-overlay option is enabled.
- **Vision stack** (`vision/`): one Docker Compose stack with:
  - `go2rtc` — H.264/MSE preview from `/stream2`, loopback `127.0.0.1:1984`
  - `person-detector` — ONNX Runtime CPU + YOLOX-Nano, loopback `127.0.0.1:8095`
- Reads credentials from an encrypted file, scrubs API/log output, and protects the web
  UI with HTTP Basic Auth.

## Prerequisites

- Go 1.22+ for the lab app.
- Docker + Docker Compose for the optional vision stack.
- A camera reachable on the LAN with a local **Camera Account** (Tapo: **Advanced
  Settings → Camera Account**) and ONVIF/third-party compatibility enabled if available.

## Quick start

From `experiments/camera-lab`:

```sh
cp .env.example .env
$EDITOR .env          # set CAMERA_HOST etc.; keep secrets out of .env
go run . encrypt      # store camera + web credentials encrypted
go run .
```

Open <http://127.0.0.1:8787/>, sign in with the web login chosen during `encrypt`, and
click **Run probe**.

On first use, `go run . encrypt` can import existing `CAMERA_USER`/`CAMERA_PASSWORD`
values from `.env`; after it writes `.credentials.enc`, remove those two lines from
`.env` and your shell environment.

### Vision stack

Start/stop the whole stack from the UI (**Start stack** / **Stop stack**) or CLI:

```sh
go run . stack up
go run . stack status
go run . stack logs
go run . stack down
```

The first `up` builds the person-detector image (downloads pinned ONNX Runtime/NumPy/
Pillow and the checksum-verified `yolox_nano.onnx` model). Later starts are fast.

- The UI is one main page with two primary actions: **Start stack** (starts go2rtc,
  person detector **and motion detection automatically**) and **Start live view**.
  **Stop stack** stops all of them.
- Lifecycle: graceful shutdown stops motion/overlay/live sessions and the Docker stack
  (`STOP_STACK_ON_EXIT=true`); app startup resumes motion automatically if the stack is
  already running; camera/detector errors use reconnect backoff.
- Events include `schemaVersion`, `cameraId`/`cameraName`, `type` and `source`
  (`motion`/`manual`); legacy event files load with defaults.
- Event storage has periodic cleanup (`EVENT_CLEANUP_INTERVAL_MIN`), low-disk guard
  (`EVENT_MIN_FREE_MB`), and storage/disk stats in the motion status.
- Motion detection compares current frames against both the previous sample and a
  ~`MOTION_WINDOW_FRAMES`-second-old reference to catch slow motion (e.g. sitting down).
- Motion-triggered events run a bounded multi-frame burst (`MOTION_BURST_FRAMES`,
  default 3 over ~3.5 s; stops once a person is detected); if full-frame inference
  misses, the sidecar retries on a motion-ROI crop (up to ~2× zoom) to help with
  seated/small/partially occluded people. Results show person confidence, boxes,
  inference time, attempts and top raw person score (`no person · top 38%` helps tune
  thresholds). Motion-triggered events use `EVENT_PERSON_THRESHOLD` (default `0.40`)
  while live overlays use the sidecar default `PERSON_THRESHOLD` (`0.45`). The Logs panel
  has a **Copy** button.
- **Recent events** persist metadata under `data/events/` (`0600`, gitignored) bounded
  by `EVENT_RETENTION_HOURS`/`MOTION_MAX_EVENTS`/`EVENT_MAX_MEDIA_MB`; snapshot JPEGs
  are **off by default** and written to `data/snapshots/` only when
  **Store event snapshot images on disk** is enabled in Settings
  (`STORE_EVENT_SNAPSHOTS=true`). Existing stored snapshots are not deleted
  automatically when toggled off; use Delete/Clear all events to remove them.
  UI has **List** and **Cards** views (remembered), person/source/time filters, a
  **Preview/Details** modal, snapshot **Download** when stored, per-event **Delete**,
  **Delete filtered**, **Clear all events**, and **Capture event** (manual trigger);
  events reload after restart.
- **Exercise lab (pose monitoring)** (collapsible): on-demand sessions with MediaPipe
  Pose Landmarker Lite over MJPEG frames, skeleton overlay, live angle/confidence/
  inference/rep status, feedback (`Good rep!`, `Too shallow`, `Too fast — rep not
  counted`, pose/confidence guidance), and persisted session summaries (reps, good
  reps, duration, min/max angle, confidence, inference, per-rep quality) under
  `data/exercises/`. Pose angles are median-filtered, implausible jumps ignored, and
  the more visible side is used when one side is occluded; reps shorter than 600 ms
  are rejected. Good-rep depth thresholds are per-exercise lab defaults (`goodPeak`
  in `/api/exercise/types`); torso-lean form checks flag `sloppy` reps with the
  affected flag. Not clinical form scoring.
  Supported movement families:
  **squat, lunge, bicep curl, shoulder press, lateral raise, push-up, jumping jack,
  deadlift/RDL, row, triceps extension**, plus **timed holds** (plank, wall sit, hollow
  hold) with valid-hold/longest-hold tracking. Each exercise has its own joint-angle or
  hold rules and view/coverage instructions shown in the UI. Landmarks are ephemeral;
  only summaries are stored. Exercise sessions use the shared pose pipeline and stop
  when the session ends; stop stack stops the session. 2D pose measurements are
  approximate and camera-placement dependent; weight/equipment and exact exercise
  recognition are not inferred. `/api/exercise/types` lists definitions/instructions.
- **Vision insights** (enabled once via checkboxes, no per-use mode switching): while
  the vision stack is running, enabled insights run automatically from one shared
  pipeline and update live cards/findings in the UI.
  - **Presence**: low-rate person detection with 2-sample confirmation, 30 s absence
    hysteresis and configured-zone label (`Present` / `Absent` / `Checking…`).
  - **Posture & ergonomics**: MediaPipe upper-body measurements over a short rolling
    window; reports at most one highest-priority correction hint at a time. Uses
    posture-guard-style calibrated deltas: shoulder tilt/drop/narrowing (hunching),
    torso lean, lateral lean, neck gap, forward-head CVA and head tilt. Works best
    around 1–2 m with the torso filling a good part of the frame. Use **Set upright
    baseline** while standing upright to cancel camera tilt/overhead perspective; the
    baseline averages ~3 s and persists in `settings.json`. Without calibration,
    thresholds are deliberately forgiving (10°/12°/18°); after calibration deviations
    are compared against the baseline with tighter thresholds.
  - **Gesture**: one merged Gesture card combines body-level pose gestures (hand
    raised, both hands up, wave, one arm out, both arms out) with static hand signs
    from the MediaPipe Gesture Recognizer (fist, open palm, pointing up, thumbs
    up/down, victory, I love you). Raise/extend classification uses shoulder-width
    geometry; wave motion is measured relative to the shoulders. The static hand
    model runs only when gesture insight is enabled and pose indicates a hand above
    the hips, is lazy-loaded, and defaults to one hand to keep CPU low. Body-level
    dynamic gestures take display priority over static hand signs. Currently
    recognition/status only, no device actions mapped.
  - **Rest / inactivity**: lying-still or 60 s+ inactivity detection (`Resting` /
    `Active`); lying detection combines torso orientation with core-body bounding-box
    aspect ratio for bodies lying along the camera axis. Descriptive only, not medical
    sleep detection.
  - Pose-based insights and exercise sessions share one `/pose` inference stream.
    Live MJPEG view shows an ephemeral skeleton overlay colored by posture/gesture when
    pose features are enabled. `/api/insights/status` returns live states, findings and
    ephemeral landmarks; `POST /api/insights/settings` saves the four feature toggles;
    `POST /api/insights/calibrate` captures the current upright posture as baseline.
    Ignore masks/privacy settings still apply to stored snapshots, not live previews.
- **Settings & zones** (collapsible): runtime motion/person/retention settings persisted
  to `settings.json` and applied without restarting the app, plus a snapshot-based
  rectangle editor for **ignore/privacy masks** (excluded from motion and blacked out in
  saved event snapshots and snapshot downloads; live MJPEG/H.264/exercise previews remain
  unredacted) and named **zones** (saved; zone events are a later phase).
- **Live view** has a mode selector:
  - **MJPEG 640x360** with toggleable **Show live boxes** (boxes + confidence labels
    refreshed once per second via `/api/live/overlay`)
  - **H.264 (MSE)** via go2rtc with substream/mainstream source selector (requires stack)
  - **Save snapshot** downloads the current snapshot JPEG
- **Runtime overview** at the top of the main page: fast-reading cards for lab CPU
  (with usage bar), memory (lab RSS + container usage/limits), GPU (CPU-only status)
  and running services/uptime; detailed container CPU/memory table sits beside Vision
  stack. `/api/metrics` exposes the raw values.
- **Diagnostics** (collapsible): probe results (TCP/RTSP/ONVIF), snapshot preview and
  profile details.
- Event API: `GET /api/events`, `GET /api/events/snapshot?id=`,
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
| `CAMERA_HOST` | `192.168.50.169` | Camera IP/hostname |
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
| `PERSON_THRESHOLD` | `0.45` | Sidecar default threshold (live overlay) |
| `DETECTOR_CLASSES` | `person,cat,dog` | COCO-80 class allowlist requested per detection (editable in Settings) |
| `EXERCISE_FPS` | `4` | Minimum shared pose sampling rate when exercise or pose insights are active (1–10) |
| `INSIGHT_FPS` | `6` | Pose sampling target for posture/gesture/rest; shared pipeline uses the higher of `EXERCISE_FPS`/`INSIGHT_FPS` (1–10) |
| `EXERCISE_MAX_SECONDS` | `600` | Maximum exercise session duration |
| `INSIGHT_PRESENCE_ENABLED` | `false` | Enable presence insight on stack start (also editable in UI) |
| `INSIGHT_POSTURE_ENABLED` | `false` | Enable posture/ergonomics insight on stack start |
| `INSIGHT_GESTURE_ENABLED` | `false` | Enable coarse gesture insight on stack start |
| `INSIGHT_REST_ENABLED` | `false` | Enable rest/inactivity insight on stack start |
| `POSE_MIN_CONFIDENCE` | `0.5` | MediaPipe pose detection/presence threshold |
| `GESTURE_MIN_CONFIDENCE` | `0.5` | MediaPipe static hand gesture detection/score threshold |
| `GESTURE_NUM_HANDS` | `1` | Static hand recognizer max hands (1 keeps CPU low) |
| `MAX_CONCURRENT_INFERENCE` | `2` | Bounded sidecar inference concurrency |
| `EVENT_PERSON_THRESHOLD` | `0.40` | Lower threshold for motion-triggered events |
| `OVERLAY_PERSON_THRESHOLD` | `0.45` | Threshold for live overlay detection |
| `ORT_INTRA_OP_THREADS` | `2` | ONNX Runtime CPU threads |
| `CAMERA_CREDENTIALS_FILE` | `.credentials.enc` | Encrypted credential file path |
| `CAMERA_LAB_PASSPHRASE_FILE` | unset | Root-readable passphrase file |
| `CAMERA_LAB_PASSPHRASE` | unset | Passphrase in env (less preferred) |
| `CAMERA_ALLOW_PLAINTEXT` | unset | `1` allows temporary plaintext env creds |
| `MOTION_STREAM_PATH` | `/stream8` | RTSP JPEG path sampled for motion |
| `MOTION_INTERVAL_MS` | `1000` | Sampling interval (min 250 ms) |
| `MOTION_THRESHOLD` | `0.03` | Changed grid fraction to trigger |
| `MOTION_PIXEL_DELTA` | `25` | Grayscale delta per cell (0–255) |
| `MOTION_COOLDOWN_SECONDS` | `10` | Minimum time between triggers |
| `MOTION_MAX_EVENTS` | `200` | Maximum retained events |
| `EVENT_DATA_DIR` | `data` | Persisted event metadata + snapshot directory |
| `EVENT_RETENTION_HOURS` | `72` | Delete persisted events older than this |
| `EVENT_MAX_MEDIA_MB` | `100` | Delete oldest snapshots when media exceeds quota |
| `STORE_EVENT_SNAPSHOTS` | `false` | Persist event snapshot JPEGs under `data/snapshots/` (also enabled in Settings) |
| `EVENT_MIN_FREE_MB` | `500` | Low-disk guard: free oldest events below this |
| `EVENT_CLEANUP_INTERVAL_MIN` | `10` | Periodic retention/quota sweep interval |
| `STOP_STACK_ON_EXIT` | `true` | Stop Docker stack on graceful app shutdown |
| `LAB_SETTINGS_FILE` | `settings.json` | Persisted UI settings/zones file (gitignored) |
| `TLS_CERT_FILE` / `TLS_KEY_FILE` | unset | Serve lab UI over HTTPS when both set |
| `MOTION_BURST_FRAMES` | `3` | Frames per event sent for person detection (1–5; stops early once found) |
| `MOTION_BURST_WINDOW_MS` | `3500` | Follow-up window for burst frames |
| `MOTION_WINDOW_FRAMES` | `4` | Also compare against a frame ~N samples old to catch slow motion |

### Encrypted credentials and web login

`go run . encrypt` prompts for camera user/password, an encryption passphrase twice, and
web login user/password twice. It writes `.credentials.enc` (`0600`) using AES-256-GCM
with PBKDF2-HMAC-SHA256 (210,000 iterations, random salt/nonce). On startup the app
prompts for the passphrase or reads `CAMERA_LAB_PASSPHRASE_FILE` /
`CAMERA_LAB_PASSPHRASE`.

Plaintext `CAMERA_USER`/`CAMERA_PASSWORD` are refused by default; `CAMERA_ALLOW_PLAINTEXT=1`
is a temporary override that has no web login and is restricted to loopback listening.

## Access from another machine

Recommended: keep `LISTEN_ADDR=127.0.0.1:8787` and tunnel:

```sh
ssh -L 8787:127.0.0.1:8787 user@camera-host
```

For LAN bind set `LISTEN_ADDR=0.0.0.0:8787` and open `http://<host-ip>:8787/`. The app
refuses non-loopback binds without web login. Basic Auth over plain HTTP is not encrypted
on the wire; use a trusted network, TLS proxy, SSH tunnel, or set `TLS_CERT_FILE` and
`TLS_KEY_FILE` to serve the lab UI over HTTPS directly.

## Security notes

- `.env` and `.credentials.enc` are ignored by git; encrypted file is `0600`.
- Camera credentials are stored encrypted, scrubbed from JSON/error responses and logs,
  and passed to go2rtc only as Docker secrets under `/run/secrets` via
  `CREDENTIALS_DIRECTORY` — not container environment variables.
- The person-detector container receives **no camera credentials** and has no Docker
  secrets. It only exposes `/detect` and `/healthz` on loopback `127.0.0.1:8095` and
  accepts bounded JPEG bodies (max 5 MB). It runs read-only with a 512 MB memory limit.
- The lab proxy only allows `/restreamer/stream.html`, its two JS assets and
  `/restreamer/api/ws`; go2rtc config/API endpoints remain blocked through the lab app.
- `/api/stack/status` returns source names/model metadata only, never producer URLs.
- Mutating actions (stack/motion start/stop) require a same-origin `X-Camera-Lab: 1`
  header and are behind Basic Auth.
- The person-detector model is YOLOX-Nano from release `0.1.1rc0` (Apache-2.0), pinned by
  URL and SHA-256 in `vision/person-detector/Dockerfile`; see
  `vision/person-detector/NOTICE.md`. MediaPipe Pose Landmarker Lite (Apache-2.0) and
  MediaPipe Gesture Recognizer (Apache-2.0, static single-hand signs, 8.4 MB fp16)
  are pinned/checksum-verified the same way; verify model terms before production
  bundling.
- The sidecar uses a threaded HTTP server with a bounded inference semaphore
  (`MAX_CONCURRENT_INFERENCE`, default 2); pose and gesture models are lazy-loaded
  (~1 s on first use). The shared pose pipeline uses MediaPipe VIDEO tracking mode,
  runs at `max(EXERCISE_FPS, INSIGHT_FPS)` while a pose is present and backs off to
  1 fps after two empty-room `poseDetected=false` samples; gesture inference is
  demand-gated further to hand-above-hips candidates and uses VIDEO tracking too.
  For always-on deployments, lowering `INSIGHT_FPS` (e.g. to 4) cuts active CPU
  further. Dashboard metrics poll every 10 s (Frigate-style 15 s cadence region).
- Runtime settings/zones persist in `settings.json` (`0600`, gitignored).
- ONVIF Events are probe-reported only; native ONVIF event subscription is not wired yet
  (Tapo C250 topic support is unverified). Manual **Capture event** is available for
  testing; schema has `source` to distinguish `motion`/`manual` and future `onvif`.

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

- **App refuses plaintext credentials**: run `go run . encrypt`, remove
  `CAMERA_USER`/`CAMERA_PASSWORD` from `.env`, then start normally.
- **Stack won't start**: run `go run . stack logs`; make sure Docker is running and you
  started from `experiments/camera-lab`. First start can take a while to build the
  detector image and download the pinned model.
- **Person column shows `error` / `detector busy`**: detector service is stopped, busy
  or returned an error; check **Refresh status** and `go run . stack logs`. Detection is
  bounded to one concurrent call and drops extras.
- **Snapshot black / 502**: ONVIF snapshot may be unsupported; check JPEG profile.
- **Wrong credentials for stack**: `go run . stack down && go run . stack up`.

## Design references (ideas and thresholds only; independently implemented)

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
go vet ./...
go build -o /tmp/camera-lab .   # avoid leaving a binary in the repo
```

This code lives on the `experiments/camera-lab` branch and is intentionally outside main
NodeHerder source. Production integration needs the spec/plan/tasks workflow.
