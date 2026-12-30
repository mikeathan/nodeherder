import io
import json
import os
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import numpy as np
import onnxruntime as ort
from PIL import Image, ImageOps

MODEL_PATH = os.environ.get("MODEL_PATH", "/app/model/yolox_nano.onnx")
HOST = os.environ.get("HOST", "0.0.0.0")
PORT = int(os.environ.get("PORT", "8095"))
THRESHOLD = float(os.environ.get("PERSON_THRESHOLD", "0.45"))
IOU_THRESHOLD = float(os.environ.get("NMS_IOU_THRESHOLD", "0.45"))
MAX_BODY_BYTES = 5 * 1024 * 1024
MAX_DIMENSION = 8192
MAX_PERSONS = 10
PERSON_CLASS = 0  # COCO person class in YOLOX-80
MODEL_NAME = os.environ.get("MODEL_NAME", "yolox-nano-416")
MODEL_LICENSE = "Apache-2.0"
POSE_MODEL_PATH = os.environ.get("POSE_MODEL_PATH", "/app/model/pose_landmarker_lite.task")
POSE_MODEL_NAME = "mediapipe-pose-landmarker-lite"
POSE_LICENSE = "Apache-2.0"
POSE_MIN_CONFIDENCE = float(os.environ.get("POSE_MIN_CONFIDENCE", "0.4"))
# A far/small person gives noisy landmarks. Find the person first and run pose
# on a padded crop, then map the landmarks back to the full picture.
POSE_CROP = os.environ.get("POSE_CROP", "1").strip().lower() not in ("0", "false", "no", "off")
POSE_PERSON_THRESHOLD = float(os.environ.get("POSE_PERSON_THRESHOLD", "0.25"))
POSE_CROP_MARGIN = float(os.environ.get("POSE_CROP_MARGIN", "0.18"))
POSE_ROI_HOLD_SECONDS = float(os.environ.get("POSE_ROI_HOLD_SECONDS", "1.5"))
_pose_landmarker = None
_pose_lock = threading.RLock()
_pose_last_timestamp_ms = 0
_pose_crop_state = None
GESTURE_MODEL_PATH = os.environ.get("GESTURE_MODEL_PATH", "/app/model/gesture_recognizer.task")
GESTURE_MODEL_NAME = "mediapipe-gesture-recognizer"
GESTURE_LICENSE = "Apache-2.0"
GESTURE_MIN_CONFIDENCE = float(os.environ.get("GESTURE_MIN_CONFIDENCE", "0.45"))
GESTURE_NUM_HANDS = max(1, int(os.environ.get("GESTURE_NUM_HANDS", "1")))
_gesture_recognizer = None
_gesture_lock = threading.RLock()
INFERENCE_SEMAPHORE = threading.BoundedSemaphore(max(1, int(os.environ.get("MAX_CONCURRENT_INFERENCE", "2"))))

COCO_CLASSES = [
    "person", "bicycle", "car", "motorcycle", "airplane", "bus", "train", "truck", "boat", "traffic light",
    "fire hydrant", "stop sign", "parking meter", "bench", "bird", "cat", "dog", "horse", "sheep", "cow",
    "elephant", "bear", "zebra", "giraffe", "backpack", "umbrella", "handbag", "tie", "suitcase", "frisbee",
    "skis", "snowboard", "sports ball", "kite", "baseball bat", "baseball glove", "skateboard", "surfboard",
    "tennis racket", "bottle", "wine glass", "cup", "fork", "knife", "spoon", "bowl", "banana", "apple",
    "sandwich", "orange", "broccoli", "carrot", "hot dog", "pizza", "donut", "cake", "chair", "couch",
    "potted plant", "bed", "dining table", "toilet", "tv", "laptop", "mouse", "remote", "keyboard",
    "cell phone", "microwave", "oven", "toaster", "sink", "refrigerator", "book", "clock", "vase",
    "scissors", "teddy bear", "hair drier", "toothbrush",
]
COCO_INDEX = {name: index for index, name in enumerate(COCO_CLASSES)}
DEFAULT_CLASSES = [
    value.strip().lower()
    for value in os.environ.get("DETECTOR_CLASSES", "person,cat,dog").split(",")
    if value.strip().lower() in COCO_INDEX
] or ["person"]

options = ort.SessionOptions()
options.intra_op_num_threads = max(1, int(os.environ.get("ORT_INTRA_OP_THREADS", "1")))
options.inter_op_num_threads = 1
# Worker threads otherwise busy-wait after each run, burning CPU between frames.
options.add_session_config_entry("session.intra_op.allow_spinning", "0")
options.add_session_config_entry("session.inter_op.allow_spinning", "0")
session = ort.InferenceSession(MODEL_PATH, sess_options=options, providers=["CPUExecutionProvider"])
INPUT_NAME = session.get_inputs()[0].name
INPUT_SHAPE = session.get_inputs()[0].shape
OUTPUT_SHAPE = session.get_outputs()[0].shape


def _input_size():
    if len(INPUT_SHAPE) == 4 and isinstance(INPUT_SHAPE[2], int) and isinstance(INPUT_SHAPE[3], int):
        return INPUT_SHAPE[3], INPUT_SHAPE[2]
    return 416, 416


INPUT_W, INPUT_H = _input_size()


def _prediction_grid():
    """Return the cell origin and stride of every YOLOX output row."""
    grids, strides = [], []
    for stride in (8, 16, 32):
        xv, yv = np.meshgrid(
            np.arange(INPUT_W // stride, dtype=np.float32),
            np.arange(INPUT_H // stride, dtype=np.float32),
        )
        grids.append(np.stack((xv, yv), 2).reshape(-1, 2))
        strides.append(np.full((xv.size, 1), stride, dtype=np.float32))
    return np.concatenate(grids, 0), np.concatenate(strides, 0)


GRIDS, STRIDES = _prediction_grid()


def load_image(image_bytes):
    image = Image.open(io.BytesIO(image_bytes))
    # Check the header before decoding so an oversized image costs nothing.
    if image.width <= 0 or image.height <= 0 or image.width > MAX_DIMENSION or image.height > MAX_DIMENSION:
        raise ValueError("invalid image dimensions")
    return ImageOps.exif_transpose(image).convert("RGB")


def preprocess(image):
    original_width, original_height = image.size
    ratio = min(INPUT_W / original_width, INPUT_H / original_height)
    resized_width = max(1, int(round(original_width * ratio)))
    resized_height = max(1, int(round(original_height * ratio)))
    resized = np.asarray(image.resize((resized_width, resized_height), Image.Resampling.BILINEAR), dtype=np.uint8)
    # YOLOX official preprocessing uses BGR (OpenCV), top-left letterbox padding with 114.
    bgr = resized[:, :, ::-1]
    padded = np.full((INPUT_H, INPUT_W, 3), 114, dtype=np.uint8)
    padded[:resized_height, :resized_width] = bgr
    tensor = padded.astype(np.float32).transpose(2, 0, 1)[None, ...]
    return tensor, ratio, original_width, original_height


def _iou(box, boxes):
    x1 = np.maximum(box[0], boxes[:, 0])
    y1 = np.maximum(box[1], boxes[:, 1])
    x2 = np.minimum(box[2], boxes[:, 2])
    y2 = np.minimum(box[3], boxes[:, 3])
    inter = np.maximum(0.0, x2 - x1) * np.maximum(0.0, y2 - y1)
    area = max(0.0, box[2] - box[0]) * max(0.0, box[3] - box[1])
    areas = np.maximum(0.0, boxes[:, 2] - boxes[:, 0]) * np.maximum(0.0, boxes[:, 3] - boxes[:, 1])
    return inter / np.maximum(1e-9, area + areas - inter)


def decode_predictions(output, ratio, original_width, original_height, threshold, class_names, offset_x=0.0, offset_y=0.0):
    predictions = np.asarray(output, dtype=np.float32)
    if predictions.ndim == 3:
        predictions = predictions[0]
    if predictions.ndim != 2:
        raise ValueError(f"unexpected output shape {predictions.shape}")
    if predictions.shape[1] != 85 and predictions.shape[0] == 85:
        predictions = predictions.T
    if predictions.shape[1] != 85:
        raise ValueError(f"unexpected output shape {predictions.shape}")

    if len(predictions) != len(GRIDS):
        raise ValueError(f"output rows {len(predictions)} do not match grid {len(GRIDS)}")

    objectness = predictions[:, 4]
    person_scores = objectness * predictions[:, 5 + PERSON_CLASS]
    top_person_score = float(np.max(person_scores)) if person_scores.size else 0.0

    # Decode only rows that can be reported; usually a handful out of 3549.
    columns = [5 + COCO_INDEX[name] for name in class_names]
    class_scores = objectness[:, None] * predictions[:, columns]
    rows = np.flatnonzero((class_scores >= threshold).any(axis=1))
    if rows.size == 0:
        return [], top_person_score
    class_scores = class_scores[rows]
    centers = (predictions[rows, :2] + GRIDS[rows]) * STRIDES[rows]
    half_sizes = np.exp(np.clip(predictions[rows, 2:4], -10.0, 10.0)) * STRIDES[rows] / 2.0
    all_boxes = np.concatenate((centers - half_sizes, centers + half_sizes), axis=1) / ratio
    all_boxes += np.array([offset_x, offset_y, offset_x, offset_y], dtype=np.float32)
    all_boxes[:, [0, 2]] = np.clip(all_boxes[:, [0, 2]], 0, original_width)
    all_boxes[:, [1, 3]] = np.clip(all_boxes[:, [1, 3]], 0, original_height)

    detections = []
    for column, class_name in enumerate(class_names):
        scores = class_scores[:, column]
        keep = scores >= threshold
        if not np.any(keep):
            continue
        boxes = all_boxes[keep]
        scores = scores[keep]
        order = scores.argsort()[::-1]
        selected = []
        while order.size > 0 and len(selected) < MAX_PERSONS:
            index = int(order[0])
            selected.append(index)
            if order.size == 1:
                break
            remaining = order[1:]
            overlaps = _iou(boxes[index], boxes[remaining])
            order = remaining[overlaps <= IOU_THRESHOLD]
        for index in selected:
            detections.append({
                "label": class_name,
                "confidence": round(float(scores[index]), 4),
                "bbox": [round(float(value), 1) for value in boxes[index]],
            })
    detections.sort(key=lambda item: item["confidence"], reverse=True)
    return detections, top_person_score


def parse_classes(header_value):
    if not header_value:
        return list(DEFAULT_CLASSES)
    classes = []
    for part in header_value.split(","):
        name = part.strip().lower()
        if not name:
            continue
        if name not in COCO_INDEX:
            raise ValueError(f"unknown detector class: {name}")
        if name not in classes:
            classes.append(name)
    if not classes:
        raise ValueError("no detector classes requested")
    if len(classes) > 20:
        raise ValueError("too many detector classes")
    return classes


def parse_threshold(header_value):
    if not header_value:
        return None
    try:
        value = float(header_value.strip())
    except ValueError:
        return None
    if not (0.01 <= value <= 0.99):
        return None
    return value


def parse_roi(header_value):
    if not header_value:
        return None
    parts = header_value.split(",")
    if len(parts) != 4:
        return None
    try:
        x1, y1, x2, y2 = [float(part.strip()) for part in parts]
    except ValueError:
        return None
    if not (0.0 <= x1 < x2 <= 1.0 and 0.0 <= y1 < y2 <= 1.0):
        return None
    return [x1, y1, x2, y2]


def compute_crop(size, roi):
    if not roi:
        return None
    width, height = size
    x1, y1, x2, y2 = roi
    if x2 - x1 < 0.02 or y2 - y1 < 0.02:
        return None
    box_w, box_h = x2 - x1, y2 - y1
    pad_x = max(box_w * 0.35, 0.08)
    pad_y = max(box_h * 0.35, 0.08)
    x1, y1, x2, y2 = x1 - pad_x, y1 - pad_y, x2 + pad_x, y2 + pad_y
    # Keep at least a ~2x zoomed region when the ROI is small.
    min_w, min_h = 0.45, 0.50
    if x2 - x1 < min_w:
        center = (x1 + x2) / 2.0
        x1, x2 = center - min_w / 2.0, center + min_w / 2.0
    if y2 - y1 < min_h:
        center = (y1 + y2) / 2.0
        y1, y2 = center - min_h / 2.0, center + min_h / 2.0
    x1, x2 = max(0.0, x1), min(1.0, x2)
    y1, y2 = max(0.0, y1), min(1.0, y2)
    pixel_box = (int(round(x1 * width)), int(round(y1 * height)), int(round(x2 * width)), int(round(y2 * height)))
    if pixel_box[2] - pixel_box[0] < 8 or pixel_box[3] - pixel_box[1] < 8:
        return None
    return pixel_box


def run_pass(image, threshold, classes):
    width, height = image.size
    tensor, ratio, _, _ = preprocess(image)
    output = session.run(None, {INPUT_NAME: tensor})[0]
    return decode_predictions(output, ratio, width, height, threshold, classes)


def overlaps_roi(detections, roi, width, height):
    """Report whether a detection covers part of the normalized motion region."""
    x1, y1, x2, y2 = roi[0] * width, roi[1] * height, roi[2] * width, roi[3] * height
    return any(
        box[0] < x2 and box[2] > x1 and box[1] < y2 and box[3] > y1
        for box in (detection["bbox"] for detection in detections)
    )


def merge_detections(detections, extra):
    """Add extra detections unless the same object is already present."""
    merged = list(detections)
    for candidate in extra:
        same = [item["bbox"] for item in merged if item["label"] == candidate["label"]]
        if not same or np.max(_iou(candidate["bbox"], np.asarray(same, dtype=np.float32))) <= IOU_THRESHOLD:
            merged.append(candidate)
    merged.sort(key=lambda item: item["confidence"], reverse=True)
    return merged


def detect(image_bytes, roi=None, threshold=None, classes=None):
    started = time.perf_counter()
    active_threshold = THRESHOLD if threshold is None else threshold
    active_classes = classes or DEFAULT_CLASSES
    image = load_image(image_bytes)
    original_width, original_height = image.size

    detections, top_score = run_pass(image, active_threshold, active_classes)
    passes = 1
    # Zoom into the motion when nothing found explains it: someone on the sofa
    # must not hide a cat that is too small for the full-frame pass.
    if roi and not overlaps_roi(detections, roi, original_width, original_height):
        crop_box = compute_crop(image.size, roi)
        if crop_box:
            crop = image.crop(crop_box)
            cropped_detections, cropped_top = run_pass(crop, active_threshold, active_classes)
            top_score = max(top_score, cropped_top)
            if cropped_detections:
                offset_x, offset_y = crop_box[0], crop_box[1]
                for detection in cropped_detections:
                    x1, y1, x2, y2 = detection["bbox"]
                    detection["bbox"] = [
                        round(max(0.0, x1 + offset_x), 1),
                        round(max(0.0, y1 + offset_y), 1),
                        round(min(float(original_width), x2 + offset_x), 1),
                        round(min(float(original_height), y2 + offset_y), 1),
                    ]
                detections = merge_detections(detections, cropped_detections)
            passes = 2

    persons = [
        {"confidence": detection["confidence"], "bbox": detection["bbox"]}
        for detection in detections
        if detection["label"] == "person"
    ]
    inference_ms = (time.perf_counter() - started) * 1000.0
    return {
        "model": MODEL_NAME,
        "license": MODEL_LICENSE,
        "inferenceMs": round(inference_ms, 1),
        "imageWidth": original_width,
        "imageHeight": original_height,
        "threshold": round(float(active_threshold), 4),
        "classes": active_classes,
        "topPersonScore": round(float(top_score), 4),
        "passes": passes,
        "persons": persons,
        "detections": detections,
    }


def get_pose_landmarker():
    global _pose_landmarker
    with _pose_lock:
        if _pose_landmarker is None:
            import mediapipe as mp
            from mediapipe.tasks import python as mp_python
            from mediapipe.tasks.python import vision
            options = vision.PoseLandmarkerOptions(
                base_options=mp_python.BaseOptions(model_asset_path=POSE_MODEL_PATH),
                running_mode=vision.RunningMode.VIDEO,
                num_poses=1,
                min_pose_detection_confidence=POSE_MIN_CONFIDENCE,
                min_pose_presence_confidence=POSE_MIN_CONFIDENCE,
                min_tracking_confidence=0.5,
            )
            _pose_landmarker = vision.PoseLandmarker.create_from_options(options)
        return _pose_landmarker


def _next_pose_timestamp():
    global _pose_last_timestamp_ms
    timestamp_ms = max(int(time.monotonic() * 1000), _pose_last_timestamp_ms + 1)
    _pose_last_timestamp_ms = timestamp_ms
    return timestamp_ms


def _person_crop_box(image):
    """Return a padded crop around the largest person, kept briefly if detection blinks."""
    global _pose_crop_state
    width, height = image.size
    now = time.monotonic()
    detections, _ = run_pass(image, POSE_PERSON_THRESHOLD, ["person"])
    persons = [item for item in detections if item.get("label") == "person"]
    if not persons:
        if _pose_crop_state and now - _pose_crop_state["at"] <= POSE_ROI_HOLD_SECONDS:
            return _pose_crop_state["box"]
        _pose_crop_state = None
        return None
    best = max(persons, key=lambda item: (item["bbox"][2] - item["bbox"][0]) * (item["bbox"][3] - item["bbox"][1]))
    x1, y1, x2, y2 = best["bbox"]
    margin = max(0.0, min(POSE_CROP_MARGIN, 1.0))
    cx, cy = (x1 + x2) / 2.0, (y1 + y2) / 2.0
    box_w = max(16.0, (x2 - x1) * (1.0 + 2.0 * margin))
    box_h = max(16.0, (y2 - y1) * (1.0 + 2.0 * margin))
    box_w = max(box_w, min(float(width), max(128.0, 0.20 * width)))
    box_h = max(box_h, min(float(height), max(128.0, 0.25 * height)))
    box_w, box_h = min(box_w, float(width)), min(box_h, float(height))
    if _pose_crop_state:
        previous = _pose_crop_state
        if abs(cx - previous["cx"]) <= max(previous["w"], box_w) * 0.7 and abs(cy - previous["cy"]) <= max(previous["h"], box_h) * 0.7:
            cx = 0.6 * cx + 0.4 * previous["cx"]
            cy = 0.6 * cy + 0.4 * previous["cy"]
            box_w = 0.6 * box_w + 0.4 * previous["w"]
            box_h = 0.6 * box_h + 0.4 * previous["h"]
    x0, y0 = cx - box_w / 2.0, cy - box_h / 2.0
    if x0 < 0:
        x0 = 0.0
    if y0 < 0:
        y0 = 0.0
    if x0 + box_w > width:
        x0 = max(0.0, width - box_w)
    if y0 + box_h > height:
        y0 = max(0.0, height - box_h)
    box = (int(round(x0)), int(round(y0)), int(round(x0 + box_w)), int(round(y0 + box_h)))
    if box[2] - box[0] < 16 or box[3] - box[1] < 16:
        return None
    if box_w >= 0.94 * width and box_h >= 0.94 * height:
        _pose_crop_state = None
        return None
    _pose_crop_state = {"box": box, "cx": cx, "cy": cy, "w": box_w, "h": box_h, "at": now}
    return box


def detect_pose(image_bytes):
    global _pose_crop_state
    started = time.perf_counter()
    image = load_image(image_bytes)
    width, height = image.size
    import mediapipe as mp
    landmarks = []
    roi = [0.0, 0.0, 1.0, 1.0]
    with _pose_lock:
        box = _person_crop_box(image) if POSE_CROP else None
        crop = image.crop(box) if box else image
        rgb = np.asarray(crop, dtype=np.uint8)
        landmarker = get_pose_landmarker()
        result = landmarker.detect_for_video(
            mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb),
            _next_pose_timestamp(),
        )
        if not result.pose_landmarks and box is not None:
            # The crop was wrong or the person is partly outside it. Retry the full frame.
            box = None
            _pose_crop_state = None
            full_rgb = np.asarray(image, dtype=np.uint8)
            result = landmarker.detect_for_video(
                mp.Image(image_format=mp.ImageFormat.SRGB, data=full_rgb),
                _next_pose_timestamp(),
            )
        if result.pose_landmarks:
            if box:
                x0, y0, x1, y1 = box
                crop_w, crop_h = max(1, x1 - x0), max(1, y1 - y0)
                roi = [round(x0 / width, 4), round(y0 / height, 4), round(x1 / width, 4), round(y1 / height, 4)]
            for lm in result.pose_landmarks[0]:
                if box:
                    x = (lm.x * crop_w + x0) / width
                    y = (lm.y * crop_h + y0) / height
                    z = lm.z * crop_w / width
                else:
                    x, y, z = lm.x, lm.y, lm.z
                landmarks.append({
                    "x": round(float(x), 4),
                    "y": round(float(y), 4),
                    "z": round(float(z), 4),
                    "visibility": round(float(getattr(lm, "visibility", 0.0)), 4),
                })
    inference_ms = (time.perf_counter() - started) * 1000.0
    return {
        "model": POSE_MODEL_NAME,
        "license": POSE_LICENSE,
        "inferenceMs": round(inference_ms, 1),
        "imageWidth": width,
        "imageHeight": height,
        "poseDetected": bool(landmarks),
        "landmarks": landmarks,
        "roi": roi,
        "cropped": bool(landmarks) and box is not None,
    }


def get_gesture_recognizer():
    global _gesture_recognizer
    with _gesture_lock:
        if _gesture_recognizer is None:
            from mediapipe.tasks import python as mp_python
            from mediapipe.tasks.python import vision
            options = vision.GestureRecognizerOptions(
                base_options=mp_python.BaseOptions(model_asset_path=GESTURE_MODEL_PATH),
                # The crop moves with the hand, which would break VIDEO tracking.
                running_mode=vision.RunningMode.IMAGE,
                num_hands=GESTURE_NUM_HANDS,
                min_hand_detection_confidence=GESTURE_MIN_CONFIDENCE,
                min_hand_presence_confidence=GESTURE_MIN_CONFIDENCE,
            )
            _gesture_recognizer = vision.GestureRecognizer.create_from_options(options)
        return _gesture_recognizer


def crop_to_region(image, region):
    """Crop to a normalized region; None or a tiny region keeps the image."""
    if not region:
        return image
    width, height = image.size
    box = (int(region[0] * width), int(region[1] * height), int(region[2] * width), int(region[3] * height))
    if box[2] - box[0] < 16 or box[3] - box[1] < 16:
        return image
    return image.crop(box)


def detect_gesture(image_bytes, region=None):
    started = time.perf_counter()
    image = load_image(image_bytes)
    width, height = image.size
    rgb = np.asarray(crop_to_region(image, region), dtype=np.uint8)
    import mediapipe as mp
    mp_image = mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb)
    with _gesture_lock:
        result = get_gesture_recognizer().recognize(mp_image)
    hands = []
    for index, categories in enumerate(result.gestures or []):
        if not categories:
            continue
        top = categories[0]
        score = float(getattr(top, "score", 0.0))
        name = str(getattr(top, "category_name", "") or "")
        handedness = ""
        handedness_score = 0.0
        if index < len(result.handedness or []) and result.handedness[index]:
            hand = result.handedness[index][0]
            handedness = str(getattr(hand, "category_name", "") or "")
            handedness_score = float(getattr(hand, "score", 0.0))
        hands.append({
            "gesture": name,
            "score": round(score, 4),
            "handedness": handedness,
            "handednessScore": round(handedness_score, 4),
        })
    recognized = [
        hand for hand in hands
        if hand["gesture"] not in ("", "None", "Unknown") and hand["score"] >= GESTURE_MIN_CONFIDENCE
    ]
    inference_ms = (time.perf_counter() - started) * 1000.0
    return {
        "model": GESTURE_MODEL_NAME,
        "license": GESTURE_LICENSE,
        "inferenceMs": round(inference_ms, 1),
        "imageWidth": width,
        "imageHeight": height,
        "gestureDetected": bool(recognized),
        "hands": hands,
        "gestures": recognized,
    }


class RequestStats:
    """Log one summary per interval instead of a line per frame."""

    def __init__(self, interval_seconds=300):
        self._interval = interval_seconds
        self._lock = threading.Lock()
        self._counts = {}
        self._since = time.monotonic()

    def add(self, name, inference_ms):
        with self._lock:
            count, total = self._counts.get(name, (0, 0.0))
            self._counts[name] = (count + 1, total + inference_ms)
            now = time.monotonic()
            if now - self._since < self._interval:
                return
            summary = {
                key: {"count": count, "avgMs": round(total / count, 1)}
                for key, (count, total) in self._counts.items()
            }
            seconds = round(now - self._since)
            self._counts, self._since = {}, now
        log_event("summary", seconds=seconds, **summary)


STATS = RequestStats()


def log_event(event, **fields):
    print(json.dumps({"event": event, **fields}), file=sys.stderr, flush=True)


class Handler(BaseHTTPRequestHandler):
    server_version = "camera-lab-person-detector"
    # Keep connections open: the lab sends several frames a second.
    protocol_version = "HTTP/1.1"
    timeout = 120
    disable_nagle_algorithm = True
    wbufsize = -1

    def log_request(self, code="-", size="-"):
        """Successful requests are summarized by STATS."""

    def _send_json(self, status, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        if self.close_connection:
            self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(body)

    def _reject(self, status, payload):
        # The unread body would be parsed as the next request on this connection.
        self.close_connection = True
        self._send_json(status, payload)

    def do_GET(self):
        if self.path != "/healthz":
            self._send_json(404, {"error": "not found"})
            return
        self._send_json(200, {
            "ok": True,
            "model": MODEL_NAME,
            "license": MODEL_LICENSE,
            "provider": "CPUExecutionProvider",
            "input": [INPUT_H, INPUT_W],
            "outputShape": OUTPUT_SHAPE,
            "threshold": THRESHOLD,
            "roiCrop": True,
            "defaultClasses": DEFAULT_CLASSES,
            "availableClasses": COCO_CLASSES,
            "poseModel": POSE_MODEL_NAME,
            "gestureModel": GESTURE_MODEL_NAME,
        })

    def _read_image_body(self):
        content_type = self.headers.get("Content-Type", "").split(";")[0].strip().lower()
        if content_type != "image/jpeg":
            self._reject(415, {"error": "expected image/jpeg"})
            return None
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            length = 0
        if length <= 0:
            self._reject(411, {"error": "missing Content-Length"})
            return None
        if length > MAX_BODY_BYTES:
            self._reject(413, {"error": "image too large"})
            return None
        return self.rfile.read(length)

    def _infer(self, body):
        if self.path == "/pose":
            return detect_pose(body)
        if self.path == "/gesture":
            return detect_gesture(body, parse_roi(self.headers.get("X-Hand-ROI")))
        return detect(
            body,
            parse_roi(self.headers.get("X-Motion-BBox")),
            parse_threshold(self.headers.get("X-Person-Threshold")),
            parse_classes(self.headers.get("X-Detect-Classes")),
        )

    def do_POST(self):
        if self.path not in ("/detect", "/pose", "/gesture"):
            self._reject(404, {"error": "not found"})
            return
        body = self._read_image_body()
        if body is None:
            return
        name = self.path[1:]
        try:
            with INFERENCE_SEMAPHORE:
                result = self._infer(body)
        except Exception as error:
            message = str(error)[:200]
            log_event(f"{name}_error", error=message)
            self._send_json(400, {"error": message})
            return
        STATS.add(name, result["inferenceMs"])
        self._send_json(200, result)


def main():
    started = time.perf_counter()
    warmup = np.zeros((1, 3, INPUT_H, INPUT_W), dtype=np.float32)
    session.run(None, {INPUT_NAME: warmup})
    # Warm PIL decode/resize and the full detect path so the first real frame is fast.
    buf = io.BytesIO()
    Image.new("RGB", (640, 360), (114, 114, 114)).save(buf, "JPEG")
    detect(buf.getvalue())
    warmup_ms = (time.perf_counter() - started) * 1000.0
    print(json.dumps({
        "event": "startup",
        "model": MODEL_NAME,
        "license": MODEL_LICENSE,
        "input": [INPUT_H, INPUT_W],
        "outputShape": OUTPUT_SHAPE,
        "threshold": THRESHOLD,
        "warmupMs": round(warmup_ms, 1),
    }), file=sys.stderr, flush=True)
    server = ThreadingHTTPServer((HOST, PORT), Handler)
    server.daemon_threads = True
    server.serve_forever()


if __name__ == "__main__":
    main()
