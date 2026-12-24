# Research: facial features and exercise positions

Date: 2026-12-24 | Status: investigation; exercise items 1 to 3 are
implemented as US-08 of [spec 147](spec.md), except the part noted at E4. Nothing else is approved
Related: [spec 147](spec.md), [spec 135](../135-ai-vision-integration/spec.md),
[ADR-005 privacy](../135-ai-vision-integration/adr-005-privacy-biometrics-automation.md)

**Short answer**

- **Faces:** worth one small step, using the pose landmarks the lab already has. A face
  model is useful only close to the camera or on a sharper stream. Skip emotions. Face
  recognition stays out, as ADR-005 says.
- **Exercises:** worth improving, and the most useful work is fixing what exists, not adding
  exercises. The squat counter missed every repetition in the position its own
  instructions recommended.

## 1. Facial features

### Size decides everything

The C250 sees 88° horizontally ([TP-Link](https://www.tapo.com/en/product/tapo-c250-security-camera/specs/)).
Calculated for a 15 cm wide face and 6.3 cm between the eyes, in the picture centre:

| Distance | Analysis stream 640x360 | `/stream2` 1280x720 | `/stream1` 3840x2160 |
| --- | --- | --- | --- |
| 1 m | face 50 px, eyes 21 px apart | 99 / 42 | 298 / 125 |
| 2 m | 25 / 10 | 50 / 21 | 149 / 63 |
| 3 m | 17 / 7 | 33 / 14 | 99 / 42 |
| 4 m | 12 / 5 | 25 / 10 | 75 / 31 |

What the sources say is needed:

| Purpose | Need | Reaches, 640 / 720p / 4K |
| --- | --- | --- |
| Is there a face | about 10x10 px ([YuNet, MIT](https://github.com/opencv/opencv_zoo/tree/main/models/face_detection_yunet)) | 5 m / 10 m / beyond a room |
| Eyes open or closed, blinks | about 20 px between the eyes; below that one of two tested detectors confused open and closed ([Soukupová and Čech 2016](https://cmp.felk.cvut.cz/ftp/articles/cech/Soukupova-CVWW-2016.pdf)) | 1 m / 2 m / 6 m |
| 478 face points and 52 expression values (MediaPipe Face Landmarker) | a face crop of 192x192 px without upscaling, per its [model card](https://storage.googleapis.com/mediapipe-assets/Model%20Card%20MediaPipe%20Face%20Mesh%20V2.pdf) | 0.3 m / 0.5 m / 1.5 m for full quality |

MediaPipe's [short-range face detector](https://storage.googleapis.com/mediapipe-assets/MediaPipe%20BlazeFace%20Model%20Card%20(Short%20Range).pdf)
also lists faces beyond 2 m, and any surveillance or identification, as out of scope, and
expects a face to fill at least 20% of the picture. It would have to run on a crop around
the head. These are paper limits: noise, night infrared, blur and a camera looking down
make them worse. Nothing was measured on the lab camera.

### What could be useful

| Idea | Useful? | Why |
| --- | --- | --- |
| Head direction: towards the desk, screen or door, looking down | **Yes, first** | Nose, eyes and ears are already among the 33 pose points. No new model, no extra inference. Coarse (left, right, down), not a gaze angle |
| "Looking down for a long time" as a posture hint | **Yes** | Extends the posture card; the ear and nose measures exist in `insights.go` |
| Face visible, as evidence that someone faces the camera | Maybe | Could help tell front from back. The pose points already give this, so measure whether it adds anything |
| Eyes closed for long: dozing in a chair | Maybe later | Needs about 1 m, or a 720p crop within 2 m. The existing rest detection covers part of it without a face |
| Yawns, tiredness | No for now | Same size limit, and talking looks similar |
| Emotions | **No** | A [large review](https://pmc.ncbi.nlm.nih.gov/articles/PMC6640856/) found that facial movements do not reliably show what someone feels |
| Who it is | **Not here** | Biometric data. ADR-005 requires its own spec, consent, encrypted storage and review |

### Recommendation

1. Add a coarse head direction from the existing pose points, shown as a detail on the
   posture card. Withhold it when the points are not clearly visible.
2. Only if that proves useful: test YuNet plus Face Landmarker on a head crop from
   `/stream2`, on demand, for a person sitting within 2 m. Measure CPU time, face size and
   errors before building any feature. Decoding `/stream1` (H.265, 4K) all the time does not
   fit the low-power goal.
3. Keep only the derived state ("looking down"), never face pictures or face points.

## 2. Exercise positions

### What the code measures today

`exercise.go` compares one joint angle with fixed limits: 10 counted exercises and 3 holds, at
8 pictures per second. Two things limit it:

- the angle is taken **in the flat picture** (`angleAt` uses x and y only), so it depends on
  where the camera stands;
- the sidecar drops the 3D points that the same model run already produces
  (`pose_world_landmarks`).

### Measured: the same perfect movement from different sides

A calculated person did 5 clean repetitions of 3 s each, 3 m from the camera, through the
**real** angle and counting code (`evaluateExercise`, `repTracker`). All points were exact and
visible, so every error comes from geometry. The throwaway test was not kept. Camera height
1.0 m / 2.2 m:

| Exercise | Facing camera | 30° | 45° | 60° | Side |
| --- | --- | --- | --- | --- | --- |
| Squat, counted | **0 / 0** | **0 / 0** | 5 / 5 | 5 / 5 | 5 / 5 |
| Squat, "good" | 0 / 0 | 0 / 0 | **0 / 0** | 5 / 5 | 5 / 5 |
| Deadlift, counted | 0 / 5 | 1 / 0 | 5 / 1 | 5 / 5 | 5 / 5 |
| Bicep curl, counted | 5 / 5 | 5 / 5 | 5 / 5 | 5 / 5 | 5 / 5 |
| Bicep curl, "good" | 5 / 5 | 5 / 0 | 5 / 0 | 5 / 0 | 5 / 5 |
| Lateral raise, counted | 5 / 5 | 5 / 5 | 5 / 5 | 5 / 5 | 0 / 5 |
| Shoulder press, counted | 1 / 0 | 5 / 0 | 5 / 0 | 5 / 0 | 5 / 5 |

The squat really bent the knee to 85°; seen from the front the code measured 166°. The
shoulder press depends on how low the elbows start, because its "back at start" limit (80°)
is close to the start position; treat that row as a warning, not a rate.

Real people and real landmarks behave differently: a
[2026 study](https://mhealth.jmir.org/2026/1/e82412) with 22 people per exercise found diagonal and
front views at about 1.8 to 2 m best for squats **with its own counting method**. It agrees
that camera position changes the result, not which position suits this lab's method.

### Problems found

E1, E3, E5 and E6 are fixed (US-08). E4 is open: counting an incomplete return could also
count small bounces, and there are no recordings to tune it with. E2 and E7 are open.

| # | Problem | Effect |
| --- | --- | --- |
| E1 | The squat instructions say "Face the camera or turn 30–45°" | Exactly the views where it counts nothing or calls everything too shallow |
| E2 | Flat-picture angles | Correct depth is judged wrong from most views |
| E3 | A repetition's time starts at the lowest point (`repStart` is set on reaching the peak) | A 3 s repetition is stored as 1.0 to 2.6 s; "too fast" judges only half of the movement |
| E4 | If the person never quite reaches the "back at start" limit, repetitions merge | One "repetition" of 14 s instead of 5 |
| E5 | A movement that does not reach the first limit gives no feedback | A shallow squat is silently ignored |
| E6 | Workout history follows the event retention, 72 h by default | Progress over weeks cannot be shown, which is the main reason to keep using it |
| E7 | Fixed limits for everyone | Ignores height, mobility and injuries |

### How to improve it, in order

1. **Say the right position** (E1) and check it: the lab already estimates front or side
   (`viewTracker`). Before starting, show "turn sideways" when the view does not suit the
   exercise. Small, and fixes the worst failure.
2. **Time the whole repetition and explain misses** (E3, E4, E5): start when the movement
   leaves the start position; count a return relative to the person's own range; say "almost,
   go lower".
3. **Keep workouts longer than events** (E6): own retention, for example one year. A session is a small
   text file without pictures. Then show repetitions, depth and hold time per week.
4. **A calibration repetition** (E7): two slow repetitions set the person's own start and end.
   Also absorbs part of the camera-angle error.
5. **Try the 3D points** (E2): return `pose_world_landmarks` and compare both methods on the
   same recordings. No extra model run. Do not assume it wins: studies report that the
   accuracy of these 3D angles also depends on the camera angle, with typical errors of roughly 5 to 10°.
6. **Use camera presets** from spec 147: a saved "exercise" view, pointed at the mat.

### Keeping it useful

- Few exercises that work beat many that sometimes do. Suggested first set: squat, bicep
  curl, lateral raise, plank, wall sit. Mark the others "experimental".
- Add sets with a rest timer and a weekly goal. These need no better detection.
- Keep it on demand. It must not run a model when nobody exercises.
- Judge range and tempo, not injury risk. It is not medical advice.

### What is needed before building

Short test recordings by a volunteer, kept out of the repository: 5 exercises, front, 45° and
side, 10 repetitions each with the true count written down. Target: at least 9 of 10 counted in the recommended
view, and no repetition counted while walking or sitting down. Items 1 to 3 do not need to
wait for it.

## Open decisions

- Is a coarse head direction wanted at all? It also shows where someone looks at home.
