FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    HOME=/tmp

WORKDIR /app

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        libgl1 libegl1 libgles2 libglib2.0-0 libxcb1 libsm6 libxext6 libxrender1 \
    && rm -rf /var/lib/apt/lists/*

RUN pip install --no-cache-dir \
    onnxruntime==1.32.0 \
    mediapipe==1.5.0 \
    numpy==2.5.5 \
    pillow==13.0.0

# YOLOX-Nano 0.1.1rc0 ONNX (Apache-2.0), pinned and checksum-verified.
RUN python - <<'PY'
import hashlib
import pathlib
import urllib.request

url = "https://github.com/Megvii-BaseDetection/YOLOX/releases/download/0.1.1rc0/yolox_nano.onnx"
expected = "c789161ed43c8269fcd4e67c67eeeb4e80c622da2eb296a20bc6007bd18a0b7d"
data = urllib.request.urlopen(url, timeout=120).read()
actual = hashlib.sha256(data).hexdigest()
if actual != expected:
    raise SystemExit(f"model checksum mismatch: {actual}")
pathlib.Path("/app/model").mkdir(parents=True, exist_ok=True)
pathlib.Path("/app/model/yolox_nano.onnx").write_bytes(data)

# MediaPipe Pose Landmarker Lite (Apache-2.0), pinned and checksum-verified.
pose_url = "https://storage.googleapis.com/mediapipe-models/pose_landmarker/pose_landmarker_lite/float16/1/pose_landmarker_lite.task"
pose_expected = "59929e1d1ee95287735ddd833b19cf4ac46d29bc7afddbbf6753c459690d574a"
pose_data = urllib.request.urlopen(pose_url, timeout=120).read()
pose_actual = hashlib.sha256(pose_data).hexdigest()
if pose_actual != pose_expected:
    raise SystemExit(f"pose model checksum mismatch: {pose_actual}")
pathlib.Path("/app/model/pose_landmarker_lite.task").write_bytes(pose_data)

# MediaPipe Gesture Recognizer (Apache-2.0), pinned and checksum-verified.
gesture_url = "https://storage.googleapis.com/mediapipe-models/gesture_recognizer/gesture_recognizer/float16/1/gesture_recognizer.task"
gesture_expected = "97952348cf6a6a4915c2ea1496b4b37ebabc50cbbf80571435643c455f2b0482"
gesture_data = urllib.request.urlopen(gesture_url, timeout=120).read()
gesture_actual = hashlib.sha256(gesture_data).hexdigest()
if gesture_actual != gesture_expected:
    raise SystemExit(f"gesture model checksum mismatch: {gesture_actual}")
pathlib.Path("/app/model/gesture_recognizer.task").write_bytes(gesture_data)
PY

COPY app.py /app/app.py

USER 65532:65532
EXPOSE 8095
ENTRYPOINT ["python", "/app/app.py"]
