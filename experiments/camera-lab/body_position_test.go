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
	seated := &postureBaseline{Position: positionSitting}
	tests := []struct {
		name     string
		position bodyPosition
		posture  insightFeature
		baseline *postureBaseline
		want     string
	}{
		{"no judgement without a baseline", positionSitting, slouching, nil, "Sitting"},
		{"slouching against a baseline", positionSitting, slouching, seated, "Sitting, slouching"},
		{"upright against a baseline", positionSitting, good, seated, "Sitting"},
		{"no baseline for this direction", positionStanding, slouching, nil, "Standing"},
		{"lying is not slouching", positionLying, slouching, seated, "Lying down"},
		{"legs hidden", positionUnclear, slouching, nil, "In view"},
	}
	for _, test := range tests {
		if got := describePosition(test.position, test.posture, test.baseline, true); got.Label != test.want {
			t.Errorf("%s: got %q", test.name, got.Label)
		}
	}
}

func TestBaselinePerDirection(t *testing.T) {
	front := postureBaseline{Position: positionSitting, HasFacing: true, FacingDeg: 5}
	side := postureBaseline{Position: positionSitting, HasFacing: true, FacingDeg: 95, TorsoLeanDeg: 60}
	standing := postureBaseline{Position: positionStanding, HasFacing: true}
	saved := addBaseline(addBaseline(addBaseline(nil, front), side), standing)
	if len(saved.Others) != 2 {
		t.Fatalf("expected three baselines, got %+v", saved)
	}
	if got := baselineFor(saved, positionSitting, 80, 0); got == nil || got.TorsoLeanDeg != 60 {
		t.Fatalf("turned chair must use the side baseline: %+v", got)
	}
	if got := baselineFor(saved, positionSitting, -170, 0); got != nil {
		t.Fatalf("nothing fits from behind: %+v", got)
	}
	side.TorsoLeanDeg, side.FacingDeg = 50, 110
	saved = addBaseline(saved, side)
	if len(saved.Others) != 2 || baselineFor(saved, positionSitting, 80, 0).TorsoLeanDeg != 50 {
		t.Fatalf("same direction must be replaced: %+v", saved)
	}
	// As saved by the previous version, from the front.
	old := &postureBaseline{Position: positionSitting, ShoulderWidth: 0.07, TorsoLength: 0.085}
	if baselineFor(old, positionSitting, 0, 0.8) == nil || baselineFor(old, positionSitting, 90, 0.3) != nil {
		t.Fatal("an old front baseline must not judge a side view")
	}
}

func TestFacingTracker(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for _, test := range []struct{ x, z, want float64 }{{0.05, 0, 0}, {0, -0.05, 90}, {-0.05, 0, 180}} {
		landmarks[11] = poseLandmark{X: 0.5 + test.x, Z: test.z}
		landmarks[12] = poseLandmark{X: 0.5 - test.x, Z: -test.z}
		facing := &facingTracker{}
		for range 10 {
			facing.update(landmarks, time.Now())
		}
		if turnBetween(facing.degrees(), test.want) > 1 {
			t.Errorf("got %.0f° want %.0f°", facing.degrees(), test.want)
		}
	}
}

// Shapes logged with a real camera mounted high.
func TestPositionFromLoggedShapes(t *testing.T) {
	parts := bodyShape{HasTorso: true, HasHead: true, HasThighs: true}
	tests := []struct {
		name             string
		hip, knee, drop  float64
		torsoTilt, headT float64
		want             bodyPosition
	}{
		{"standing", 169, 0, 0.48, 34, 37, positionStanding},
		{"standing", 151, 0, 0.49, 35, 41, positionStanding},
		{"standing, back to the camera", 147, 164, 0.48, 17, 42, positionStanding},
		{"standing, back to the camera", 148, 159, 0.59, 7, 30, positionStanding},
		{"sitting", 75, 0, 0.23, 36, 46, positionSitting},
		{"sitting", 104, 0, 0.44, 71, 52, positionSitting},
		{"sitting from the side", 151, 0, 0.11, 52, 33, positionSitting},
		{"getting up", 150, 113, 0.54, 26, 40, positionUnclear},
	}
	for _, test := range tests {
		shape := parts
		shape.HipDeg, shape.KneeDeg, shape.HasKnees = test.hip, test.knee, test.knee > 0
		shape.ThighDrop, shape.TorsoTilt, shape.HeadTilt = test.drop, test.torsoTilt, test.headT
		if got := shape.position(); got != test.want {
			t.Errorf("%s: got %q from %s", test.name, got, shape)
		}
	}
}

func TestPositionTrackerIgnoresSingleFrames(t *testing.T) {
	sitting := bodyShape{HasTorso: true, HasThighs: true, HipDeg: 80, ThighDrop: 0.2}
	standing := bodyShape{HasTorso: true, HasThighs: true, HipDeg: 170, ThighDrop: 0.8}
	lying := bodyShape{HasTorso: true, HasThighs: true, HipDeg: 174, TorsoTilt: 90}
	start := time.Now()
	tracker := &positionTracker{}
	at := func(ms int, shape bodyShape) bodyPosition {
		tracker.update(shape, start.Add(time.Duration(ms)*time.Millisecond))
		return tracker.current
	}
	at(0, lying)
	if got := at(1000, lying); got != positionUnclear {
		t.Fatalf("a bad start became %q", got)
	}
	at(1200, sitting)
	if got := at(2000, sitting); got != positionSitting {
		t.Fatalf("got %q", got)
	}
	at(2200, standing)
	at(2400, sitting)
	if got := at(3000, standing); got != positionSitting {
		t.Fatalf("single frames changed the position to %q", got)
	}
	if got := at(3800, standing); got != positionStanding {
		t.Fatalf("got %q", got)
	}
}

// As logged: a sideways posture was saved with the direction of the front one,
// replaced it, and from then on made sitting normally look like slouching.
func TestSidewaysBaselineDoesNotReplaceFront(t *testing.T) {
	front := postureBaseline{Position: positionSitting, HasFacing: true, FacingDeg: 38, TorsoLeanDeg: 9.7, ShoulderWidth: 0.066, TorsoLength: 0.08}
	side := postureBaseline{Position: positionSitting, HasFacing: true, FacingDeg: 39, TorsoLeanDeg: -60.7, ShoulderWidth: 0.027, TorsoLength: 0.09}
	saved := addBaseline(addBaseline(nil, front), side)
	if got := baselineFor(saved, positionSitting, 35, 0.8); got == nil || got.TorsoLeanDeg != 9.7 {
		t.Fatalf("front view compared with %s", got)
	}
	if got := baselineFor(saved, positionSitting, 45, 0.3); got == nil || got.TorsoLeanDeg != -60.7 {
		t.Fatalf("side view compared with %s", got)
	}
	if got := baselineFor(&side, positionSitting, 35, 0.8); got != nil {
		t.Fatalf("front view compared with %s", got)
	}
}
