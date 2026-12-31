"""Crop and landmark mapping of the pose sidecar. Runs inside the detector image."""

import io
import types
import unittest
from unittest import mock

from PIL import Image

import app


def jpeg(width=640, height=360):
    buffer = io.BytesIO()
    Image.new("RGB", (width, height), (110, 110, 110)).save(buffer, "JPEG")
    return buffer.getvalue()


def person(x1, y1, x2, y2):
    return ([{"label": "person", "bbox": [x1, y1, x2, y2]}], 0.9)


class Landmarker:
    """Returns one landmark list per call, empty when the answer is None."""

    def __init__(self, *answers):
        self.answers = list(answers)
        self.sizes = []

    def detect_for_video(self, image, timestamp_ms):
        self.sizes.append((image.width, image.height))
        point = self.answers.pop(0)
        landmarks = [] if point is None else [[types.SimpleNamespace(x=point[0], y=point[1], z=point[2], visibility=1.0)]]
        return types.SimpleNamespace(pose_landmarks=landmarks)


class PoseCropTest(unittest.TestCase):
    def setUp(self):
        app._pose_crop_state = None

    def detect(self, box, landmarker):
        with mock.patch.object(app, "_person_crop_box", return_value=box), \
                mock.patch.object(app, "get_pose_landmarker", return_value=landmarker):
            return app.detect_pose(jpeg())

    def test_landmarks_are_mapped_back_to_the_picture(self):
        landmarker = Landmarker((0.5, 0.25, 0.2))
        result = self.detect((100, 50, 300, 250), landmarker)
        self.assertEqual(landmarker.sizes, [(200, 200)])
        self.assertEqual(result["landmarks"][0], {"x": 0.3125, "y": 0.2778, "z": 0.0625, "visibility": 1.0})
        self.assertEqual(result["roi"], [0.1562, 0.1389, 0.4688, 0.6944])
        self.assertTrue(result["cropped"])

    def test_empty_crop_is_retried_on_the_full_frame(self):
        landmarker = Landmarker(None, (0.5, 0.5, 0.1))
        result = self.detect((100, 50, 300, 250), landmarker)
        self.assertEqual(landmarker.sizes, [(200, 200), (640, 360)])
        self.assertEqual(result["landmarks"][0]["x"], 0.5)
        self.assertEqual(result["roi"], [0.0, 0.0, 1.0, 1.0])
        self.assertFalse(result["cropped"])

    def test_box_stays_inside_the_picture(self):
        image = Image.new("RGB", (640, 360))
        with mock.patch.object(app, "run_pass", return_value=person(600, 200, 640, 360)):
            x0, y0, x1, y1 = app._person_crop_box(image)
        self.assertTrue(0 <= x0 < x1 <= 640 and 0 <= y0 < y1 <= 360)
        self.assertEqual((x1, y1), (640, 360))

    def test_box_is_held_briefly_when_the_person_is_not_found(self):
        image = Image.new("RGB", (640, 360))
        with mock.patch.object(app.time, "monotonic", side_effect=[10.0, 11.0, 12.0]):
            with mock.patch.object(app, "run_pass", return_value=person(100, 100, 200, 300)):
                first = app._person_crop_box(image)
            with mock.patch.object(app, "run_pass", return_value=([], 0.0)):
                self.assertEqual(app._person_crop_box(image), first)
                self.assertIsNone(app._person_crop_box(image))


if __name__ == "__main__":
    unittest.main()
