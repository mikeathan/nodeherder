# Person detector model provenance

- Project: YOLOX by Megvii (BaseDetection)
- Repository: https://github.com/Megvii-BaseDetection/YOLOX
- Model: `yolox_nano.onnx` from release `0.1.1rc0`
- Download URL: https://github.com/Megvii-BaseDetection/YOLOX/releases/download/0.1.1rc0/yolox_nano.onnx
- SHA-256: `c789161ed43c8269fcd4e67c67eeeb4e80c622da2eb296a20bc6007bd18a0b7d`
- Licence: Apache-2.0 (https://github.com/Megvii-BaseDetection/YOLOX/blob/main/LICENSE)

The lab runs YOLOX-Nano CPU inference through ONNX Runtime with configurable COCO-80 class filters.

## Pose model

- Project: MediaPipe Pose Landmarker Lite (Float16) via the `mediapipe` Python package
- Model URL: https://storage.googleapis.com/mediapipe-models/pose_landmarker/pose_landmarker_lite/float16/1/pose_landmarker_lite.task
- SHA-256: `59929e1d1ee95287735ddd833b19cf4ac46d29bc7afddbbf6753c459690d574a`
- Licence: Apache-2.0 (MediaPipe model card/package; verify before production bundling)

## Gesture model

- Project: MediaPipe Gesture Recognizer (Float16) via the `mediapipe` Python package
- Model URL: https://storage.googleapis.com/mediapipe-models/gesture_recognizer/gesture_recognizer/float16/1/gesture_recognizer.task
- SHA-256: `97952348cf6a6a4915c2ea1496b4b37ebabc50cbbf80571435643c455f2b0482`
- Licence: Apache-2.0 (MediaPipe model card/package; verify before production bundling)
- Scope: static single-hand gestures (Closed_Fist, Open_Palm, Pointing_Up, Thumb_Down,
  Thumb_Up, Victory, ILoveYou); dynamic/body gestures and wave remain pose-based in Go.

Pose and gesture landmarks are not stored, except that **Log it** writes the joint positions of
that moment to the log; otherwise only exercise session/rep summaries and events with their
optional snapshots are persisted. Static hand gesture recognition is demand-gated to confirmed
hand candidates and disabled when the gesture insight is off. This is a prototype; final
production model/runtime selection remains benchmark-gated under spec 135.
