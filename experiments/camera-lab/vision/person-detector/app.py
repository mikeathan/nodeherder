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
POSE_MIN_CONFIDENCE = float(os.environ.get("POSE_MIN_CONFIDENCE", "0.5"))
_pose_landmarker = None
_pose_lock = threading.RLock()
_pose_last_timestamp_ms = 0
GESTURE_MODEL_PATH = os.environ.get("GESTURE_MODEL_PATH", "/app/model/gesture_recognizer.task")
GESTURE_MODEL_NAME = "mediapipe-gesture-recognizer"
GESTURE_LICENSE = "Apache-2.0"
GESTURE_MIN_CONFIDENCE = float(os.environ.get("GESTURE_MIN_CONFIDENCE", "0.5"))
GESTURE_NUM_HANDS = max(1, int(os.environ.get("GESTURE_NUM_HANDS", "1")))
_gesture_recognizer = None
_gesture_lock = threading.RLock()
_gesture_last_timestamp_ms = 0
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
options.intra_op_num_threads = max(1, int(os.environ.get("ORT_INTRA_OP_THREADS", "2")))
options.inter_op_num_threads = 1
session = ort.InferenceSession(MODEL_PATH, sess_options=options, providers=["CPUExecutionProvider"])
INPUT_NAME = session.get_inputs()[0].name
INPUT_SHAPE = session.get_inputs()[0].shape
OUTPUT_SHAPE = session.get_outputs()[0].shape


def _input_size():
    if len(INPUT_SHAPE) == 4 and isinstance(INPUT_SHAPE[2], int) and isinstance(INPUT_SHAPE[3], int):
        return INPUT_SHAPE[3], INPUT_SHAPE[2]
    return 416, 416


INPUT_W, INPUT_H = _input_size()


def preprocess(image):
    image = ImageOps.exif_transpose(image).convert("RGB")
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

    grids = []
    strides = []
    for stride in (8, 16, 32):
        hsize = INPUT_H // stride
        wsize = INPUT_W // stride
        xv, yv = np.meshgrid(np.arange(wsize, dtype=np.float32), np.arange(hsize, dtype=np.float32))
        grid = np.stack((xv, yv), 2).reshape(-1, 2)
        grids.append(grid)
        strides.append(np.full((grid.shape[0], 1), stride, dtype=np.float32))
    grids = np.concatenate(grids, 0)
    strides = np.concatenate(strides, 0)
    if len(predictions) != len(grids):
        raise ValueError(f"output rows {len(predictions)} do not match grid {len(grids)}")

    predictions = predictions.copy()
    predictions[:, :2] = (predictions[:, :2] + grids) * strides
    predictions[:, 2:4] = np.exp(np.clip(predictions[:, 2:4], -10.0, 10.0)) * strides
    objectness = predictions[:, 4:5]
    class_scores = objectness * predictions[:, 5:]
    person_scores = class_scores[:, PERSON_CLASS]
    top_person_score = float(np.max(person_scores)) if person_scores.size else 0.0

    all_boxes = np.empty_like(predictions[:, :4])
    boxes_cxcywh = predictions[:, :4]
    all_boxes[:, 0] = (boxes_cxcywh[:, 0] - boxes_cxcywh[:, 2] / 2.0) / ratio + offset_x
    all_boxes[:, 1] = (boxes_cxcywh[:, 1] - boxes_cxcywh[:, 3] / 2.0) / ratio + offset_y
    all_boxes[:, 2] = (boxes_cxcywh[:, 0] + boxes_cxcywh[:, 2] / 2.0) / ratio + offset_x
    all_boxes[:, 3] = (boxes_cxcywh[:, 1] + boxes_cxcywh[:, 3] / 2.0) / ratio + offset_y
    all_boxes[:, [0, 2]] = np.clip(all_boxes[:, [0, 2]], 0, original_width)
    all_boxes[:, [1, 3]] = np.clip(all_boxes[:, [1, 3]], 0, original_height)

    detections = []
    for class_name in class_names:
        class_index = COCO_INDEX[class_name]
        scores = class_scores[:, class_index]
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


def detect(image_bytes, roi=None, threshold=None, classes=None):
    started = time.perf_counter()
    active_threshold = THRESHOLD if threshold is None else threshold
    active_classes = classes or DEFAULT_CLASSES
    image = Image.open(io.BytesIO(image_bytes))
    image.load()
    if image.width <= 0 or image.height <= 0 or image.width > MAX_DIMENSION or image.height > MAX_DIMENSION:
        raise ValueError("invalid image dimensions")
    image = ImageOps.exif_transpose(image).convert("RGB")
    original_width, original_height = image.size

    detections, top_score = run_pass(image, active_threshold, active_classes)
    passes = 1
    if not detections and roi:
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
                detections = cropped_detections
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


def detect_pose(image_bytes):
    started = time.perf_counter()
    image = Image.open(io.BytesIO(image_bytes))
    image.load()
    if image.width <= 0 or image.height <= 0 or image.width > MAX_DIMENSION or image.height > MAX_DIMENSION:
        raise ValueError("invalid image dimensions")
    image = ImageOps.exif_transpose(image).convert("RGB")
    width, height = image.size
    rgb = np.asarray(image, dtype=np.uint8)
    import mediapipe as mp
    mp_image = mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb)
    global _pose_last_timestamp_ms
    with _pose_lock:
        landmarker = get_pose_landmarker()
        timestamp_ms = max(int(time.monotonic() * 1000), _pose_last_timestamp_ms + 1)
        _pose_last_timestamp_ms = timestamp_ms
        result = landmarker.detect_for_video(mp_image, timestamp_ms)
    landmarks = []
    if result.pose_landmarks:
        for lm in result.pose_landmarks[0]:
            landmarks.append({
                "x": round(float(lm.x), 4),
                "y": round(float(lm.y), 4),
                "z": round(float(lm.z), 4),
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
    }


def get_gesture_recognizer():
    global _gesture_recognizer
    with _gesture_lock:
        if _gesture_recognizer is None:
            from mediapipe.tasks import python as mp_python
            from mediapipe.tasks.python import vision
            options = vision.GestureRecognizerOptions(
                base_options=mp_python.BaseOptions(model_asset_path=GESTURE_MODEL_PATH),
                running_mode=vision.RunningMode.VIDEO,
                num_hands=GESTURE_NUM_HANDS,
                min_hand_detection_confidence=GESTURE_MIN_CONFIDENCE,
                min_hand_presence_confidence=GESTURE_MIN_CONFIDENCE,
                min_tracking_confidence=0.5,
            )
            _gesture_recognizer = vision.GestureRecognizer.create_from_options(options)
        return _gesture_recognizer


def detect_gesture(image_bytes):
    started = time.perf_counter()
    image = Image.open(io.BytesIO(image_bytes))
    image.load()
    if image.width <= 0 or image.height <= 0 or image.width > MAX_DIMENSION or image.height > MAX_DIMENSION:
        raise ValueError("invalid image dimensions")
    image = ImageOps.exif_transpose(image).convert("RGB")
    width, height = image.size
    rgb = np.asarray(image, dtype=np.uint8)
    import mediapipe as mp
    mp_image = mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb)
    global _gesture_last_timestamp_ms
    with _gesture_lock:
        recognizer = get_gesture_recognizer()
        timestamp_ms = max(int(time.monotonic() * 1000), _gesture_last_timestamp_ms + 1)
        _gesture_last_timestamp_ms = timestamp_ms
        result = recognizer.recognize_for_video(mp_image, timestamp_ms)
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


class Handler(BaseHTTPRequestHandler):
    server_version = "camera-lab-person-detector"

    def log_message(self, fmt, *args):
        print("%s %s" % (self.address_string(), fmt % args), file=sys.stderr, flush=True)

    def _send_json(self, status, payload):
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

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
            self._send_json(415, {"error": "expected image/jpeg"})
            return None
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            length = 0
        if length <= 0:
            self._send_json(411, {"error": "missing Content-Length"})
            return None
        if length > MAX_BODY_BYTES:
            self._send_json(413, {"error": "image too large"})
            return None
        return self.rfile.read(length)

    def do_POST(self):
        if self.path == "/gesture":
            body = self._read_image_body()
            if body is None:
                return
            try:
                with INFERENCE_SEMAPHORE:
                    result = detect_gesture(body)
            except Exception as error:
                message = str(error)[:200]
                print(json.dumps({"event": "gesture_error", "error": message}), file=sys.stderr, flush=True)
                self._send_json(400, {"error": message})
                return
            print(json.dumps({
                "event": "gesture",
                "inferenceMs": result["inferenceMs"],
                "gestureDetected": result["gestureDetected"],
                "hands": len(result["hands"]),
                "image": [result["imageWidth"], result["imageHeight"]],
                "bytes": len(body),
            }), file=sys.stderr, flush=True)
            self._send_json(200, result)
            return
        if self.path == "/pose":
            body = self._read_image_body()
            if body is None:
                return
            try:
                with INFERENCE_SEMAPHORE:
                    result = detect_pose(body)
            except Exception as error:
                message = str(error)[:200]
                print(json.dumps({"event": "pose_error", "error": message}), file=sys.stderr, flush=True)
                self._send_json(400, {"error": message})
                return
            print(json.dumps({
                "event": "pose",
                "inferenceMs": result["inferenceMs"],
                "poseDetected": result["poseDetected"],
                "landmarks": len(result["landmarks"]),
                "image": [result["imageWidth"], result["imageHeight"]],
                "bytes": len(body),
            }), file=sys.stderr, flush=True)
            self._send_json(200, result)
            return
        if self.path != "/detect":
            self._send_json(404, {"error": "not found"})
            return
        body = self._read_image_body()
        if body is None:
            return
        try:
            roi = parse_roi(self.headers.get("X-Motion-BBox"))
            threshold = parse_threshold(self.headers.get("X-Person-Threshold"))
            classes = parse_classes(self.headers.get("X-Detect-Classes"))
            with INFERENCE_SEMAPHORE:
                result = detect(body, roi, threshold, classes)
        except Exception as error:
            message = str(error)[:200]
            print(json.dumps({"event": "detect_error", "error": message}), file=sys.stderr, flush=True)
            self._send_json(400, {"error": message})
            return
        label_counts = {}
        for detection in result["detections"]:
            label_counts[detection["label"]] = label_counts.get(detection["label"], 0) + 1
        print(json.dumps({
            "event": "detect",
            "inferenceMs": result["inferenceMs"],
            "persons": len(result["persons"]),
            "detections": label_counts,
            "maxConfidence": max((p["confidence"] for p in result["detections"]), default=0),
            "topPersonScore": result["topPersonScore"],
            "passes": result["passes"],
            "threshold": result["threshold"],
            "classes": result["classes"],
            "roi": bool(roi),
            "image": [result["imageWidth"], result["imageHeight"]],
            "bytes": len(body),
        }), file=sys.stderr, flush=True)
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
