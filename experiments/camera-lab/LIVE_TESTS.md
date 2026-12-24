# Tests with the real camera

Nothing here has been run yet. Everything was built and tested against a simulated camera.
Do the tests in any order; each stands alone. Write results in the last column, without
passwords, addresses or pictures. Task IDs refer to
[spec 147](../../specs/147-camera-lab-onvif-events/tasks.md).

**Before you start:** `go run .` in `experiments/camera-lab`, open the page, press **Start**.
Phone notifications can stay off. Only test 4 moves the camera from the lab.

## 1. Exercises, 10 minutes (T030)

Stand about 2 m away with the whole body in the picture. Count yourself; the page may differ.

| Do | Expect | Result (you / page) |
| --- | --- | --- |
| 10 squats, sideways | at least 9 counted, most of them good | |
| 10 curls, sideways | at least 9 counted | |
| 10 lateral raises, facing the camera | at least 9 counted | |
| 3 squats facing the camera | "Turn sideways to the camera" | |
| 3 half squats, sideways | "Not counted — use the full range" | |
| Squat session running, walk around for a minute | nothing counted | |
| 5 shoulder presses, hands stopping at the shoulders | known weak spot: may count too few | |

If normal squats are called sloppy, or leaning far forward is called good, note it: the 60°
limit is a guess.

## 2. Compare camera and lab, a few days (T013, SC-06)

1. **Camera features** → **Camera signals** → **Compare**. The state should become
   subscribed and stay so beyond 10 minutes.
2. Leave the lab running until the table shows at least 30 persons. Copy the numbers before
   you restart it.

| Feature | Both | Only camera | Only lab | Camera later by |
| --- | --- | --- | --- | --- |
| Movement | | | | |
| Person | | | | |

Mostly "Both" for person means the camera can be trusted for it.

## 3. Camera signals, 15 minutes (T018)

Switch each detection on in the Tapo app first. Watch **Last signal** in the table.

| Do | Expect | Result |
| --- | --- | --- |
| Choose **Use**, walk through the picture | one event with source camera; it ends after you leave | |
| Sit still for 2 minutes | the lab does not report you as gone | |
| Raise a hand while sitting | note whether any signal comes | |
| Cross the intrusion area | intrusion signal | |
| Cover the lens for 10 seconds | tamper signal | |
| Pet or vehicle in the picture, if possible | its own signal, or only movement | |
| Switch detection off in the Tapo app, walk about | the lab detects by itself after three missed movements | |

Switch the detection on again afterwards.

## 4. Moving the camera, 10 minutes (T013, SC-02)

Set `PTZ_ENABLED=true` in `.env` and restart. Make sure nothing blocks the camera.

| Do | Expect | Result |
| --- | --- | --- |
| Press **This is the normal view** | the state says normal view | |
| Hold → for a second, release | it turns and stops at once | |
| Hold →, close the browser tab while holding | it stops within about 2 s | |
| **Save current view**, turn away, **Go to view** | it returns; note whether the state says normal view | |
| With a privacy mask set, capture an event in another view | no picture is stored | |
| Look at the event list after turning | no event caused by the turning itself | |

## 5. Does it save work, 30 minutes (T019, SC-05)

In mode **Off**, then again in **Use** with person trusted: 10 minutes with nobody there,
then the same 5-minute walk. Restart the lab before each part and note **Model runs since
start** at its end.

| Mode | Quiet: model runs | Walk: model runs |
| --- | --- | --- |
| Off | | |
| Use | | |

"Use" should need no more runs than "Off" in either part.

## Afterwards

Set **Camera signals** back to what you want to keep. Results go into the plan's
Implementation record; then the matching tasks can be ticked.
