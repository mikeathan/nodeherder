package main

import (
	"testing"
	"time"
)

// bodyPose builds landmarks from pixel positions (x, y, depth) in 640x360.
func bodyPose(ears, shoulders, hips, knees, ankles [3]float64) []poseLandmark {
	landmarks := make([]poseLandmark, 33)
	set := func(left int, at [3]float64) {
		for side := range 2 {
			landmarks[left+side] = poseLandmark{X: at[0] / 640, Y: at[1] / 360, Z: at[2] / 640, Visibility: 0.95}
		}
	}
	set(7, ears)
	set(11, shoulders)
	set(23, hips)
	set(25, knees)
	set(27, ankles)
	return landmarks
}

func TestBodyPosition(t *testing.T) {
	tests := []struct {
		name string
		pose []poseLandmark
		want bodyPosition
	}{
		{"standing", bodyPose([3]float64{300, 80}, [3]float64{300, 100}, [3]float64{300, 160}, [3]float64{300, 210}, [3]float64{300, 260}), positionStanding},
		// Proportions logged from a high camera, where the thighs look short.
		{"standing, seen from above", bodyPose([3]float64{300, 80}, [3]float64{300, 100}, [3]float64{300, 180, 20}, [3]float64{300, 226, 40}, [3]float64{300, 272, 60}), positionStanding},
		{"sitting from the side", bodyPose([3]float64{300, 80}, [3]float64{300, 100}, [3]float64{300, 160}, [3]float64{350, 162}, [3]float64{350, 210}), positionSitting},
		{"sitting, facing the camera", bodyPose([3]float64{300, 80}, [3]float64{300, 100}, [3]float64{300, 160}, [3]float64{300, 185, -45}, [3]float64{300, 230, -40}), positionSitting},
		// Torso and head as logged by a user leaning back in a chair.
		{"leaning back in a chair", bodyPose([3]float64{230, 203}, [3]float64{240, 220}, [3]float64{297, 243}, [3]float64{340, 215}, [3]float64{360, 260}), positionSitting},
		{"lying across the picture", bodyPose([3]float64{180, 238}, [3]float64{200, 240}, [3]float64{262, 243}, [3]float64{312, 244}, [3]float64{360, 245}), positionLying},
		{"lying away from the camera", bodyPose([3]float64{300, 190, 75}, [3]float64{300, 200, 55}, [3]float64{300, 220}, [3]float64{300, 236, -45}, [3]float64{300, 252, -90}), positionLying},
	}
	for _, test := range tests {
		shape := measureBody(test.pose, 640, 360)
		if got := shape.position(); got != test.want {
			t.Errorf("%s: got %q from %s", test.name, got, shape)
		}
	}
	desk := bodyPose([3]float64{300, 80}, [3]float64{300, 100}, [3]float64{300, 160}, [3]float64{300, 210}, [3]float64{300, 260})
	for i := 23; i <= 28; i++ {
		desk[i].Visibility = 0.1
	}
	if got := measureBody(desk, 640, 360).position(); got != positionUnclear {
		t.Errorf("hidden legs must not be guessed: %q", got)
	}
}

func TestDescribePosition(t *testing.T) {
	good := insightFeature{State: "good", Label: "Upright"}
	slouching := insightFeature{State: "slouching", Label: "Slouching", Issues: []string{"x"}}
	seated := &postureBaseline{Position: positionSitting, View: viewFront}
	tests := []struct {
		name           string
		position       bodyPosition
		posture        insightFeature
		baseline       *postureBaseline
		label, verdict string
	}{
		{"no judgement without a baseline", positionSitting, slouching, nil, "Sitting", "Upright or slouching: not known yet"},
		{"slouching", positionSitting, slouching, seated, "Sitting", "Slouching"},
		{"upright", positionSitting, good, seated, "Sitting", "Upright"},
		{"lying is not slouching", positionLying, slouching, nil, "Lying down", ""},
		{"unclear", positionUnclear, slouching, nil, "In view", ""},
	}
	for _, test := range tests {
		if got := describePosition(test.position, viewFront, test.posture, test.baseline); got.Label != test.label || got.Verdict != test.verdict {
			t.Errorf("%s: got %q / %q", test.name, got.Label, got.Verdict)
		}
	}
}

// Shapes logged by a camera mounted high above a desk. "told" marks those whose
// position the user reported; the others are inferred from the course of the log.
func TestPositionFromLoggedShapes(t *testing.T) {
	tests := []struct {
		name                         string
		hip, drop, torsoTilt, headUp float64
		want                         bodyPosition
	}{
		{"standing, told, ankle misread (knee 110°)", 141, 0.46, 34, 45, positionStanding},
		{"standing, ankle misread (knee 113°)", 150, 0.54, 26, 40, positionStanding},
		{"standing", 135, 0.41, 41, 43, positionStanding},
		{"standing", 150, 0.54, 37, 48, positionStanding},
		{"standing", 166, 0.43, 43, 43, positionStanding},
		{"standing", 169, 0.48, 34, 37, positionStanding},
		{"standing", 174, 0.53, 27, 34, positionStanding},
		{"standing", 172, 0.65, 16, 30, positionStanding},
		{"standing from behind, told", 147, 0.48, 17, 42, positionStanding},
		{"standing from behind", 148, 0.59, 7, 30, positionStanding},
		{"sitting", 55, 0.20, 55, 46, positionSitting},
		{"sitting", 75, 0.30, 35, 44, positionSitting},
		{"sitting", 85, 0.26, 19, 45, positionSitting},
		{"sitting", 95, 0.41, 42, 53, positionSitting},
		{"sitting", 104, 0.44, 71, 52, positionSitting},
		{"sitting sideways", 151, 0.11, 52, 33, positionSitting},
		{"sitting sideways", 86, -0.19, 17, 30, positionSitting},
		{"sitting from behind", 173, 0.28, 32, 37, positionSitting},
		{"between two seated moments, perhaps slouching", 137, 0.37, 49, 66, positionUnclear},
	}
	for _, test := range tests {
		shape := bodyShape{HasTorso: true, HasHead: true, HasThighs: true,
			HipDeg: test.hip, ThighDrop: test.drop, TorsoTilt: test.torsoTilt, HeadTilt: test.headUp}
		if got := shape.position(); got != test.want {
			t.Errorf("%s: got %q from %s", test.name, got, shape)
		}
	}
}

// Logged while sitting sideways, leaning back: the torso is flat in the picture,
// but the head is up.
func TestRecliningSidewaysIsNotLying(t *testing.T) {
	first := bodyShape{HasTorso: true, HasHead: true, HasThighs: true, TorsoFlat: true, HipDeg: 104, ThighDrop: 0.44, TorsoTilt: 71, HeadTilt: 52, Torso: 60}
	second := first
	second.HipDeg, second.ThighDrop, second.TorsoTilt, second.HeadTilt = 174, 0, 90, 55
	hidden := first
	hidden.HasThighs = false
	tracker := &positionTracker{}
	now := time.Now()
	for i, shape := range []bodyShape{first, second, hidden} {
		for range 60 {
			now = now.Add(time.Second / 6)
			tracker.update(shape, nil, 640, 360, now)
		}
		if tracker.current != positionSitting {
			t.Errorf("shape %d: got %q", i, tracker.current)
		}
	}
}

func TestViewTracker(t *testing.T) {
	start := time.Now()
	view := &viewTracker{}
	run := func(from, seconds float64, across, nose float64) bodyView {
		for at := from; at < from+seconds; at += 0.2 {
			view.update(bodyShape{HasTorso: true, Across: across, Nose: nose}, start.Add(time.Duration(at*float64(time.Second))))
		}
		return view.current
	}
	if got := run(0, 2, 0.75, 0.05); got != viewFront {
		t.Fatalf("got %q", got)
	}
	if got := run(2, 0.2, -0.1, -0.2); got != viewFront {
		t.Fatalf("one frame turned the view to %q", got)
	}
	if got := run(3, 3, 0.2, -0.2); got != viewLeft {
		t.Fatalf("got %q", got)
	}
	if got := run(6, 3, 0.45, -0.2); got != viewLeft {
		t.Fatalf("the view flips near the limit: %q", got)
	}
	if got := run(9, 3, -0.62, 0); got != viewBack {
		t.Fatalf("got %q", got)
	}
}
