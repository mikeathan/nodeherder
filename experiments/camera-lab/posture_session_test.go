package main

import (
	"math/rand"
	"testing"
	"time"
)

// joints as printed by "Log it": x, y, depth, visibility.
type joints map[int][4]float64

var (
	// Logged while standing; the ankles are misread, giving a knee angle of 110°.
	loggedStanding = joints{0: {0.377, 0.454, -0.233, 1.00}, 7: {0.398, 0.441, -0.138, 0.99}, 8: {0.367, 0.444, -0.129, 0.99},
		11: {0.431, 0.534, -0.081, 1.00}, 12: {0.345, 0.534, -0.085, 1.00}, 13: {0.453, 0.644, -0.058, 0.96}, 14: {0.329, 0.639, -0.087, 0.94},
		15: {0.425, 0.704, -0.124, 0.86}, 16: {0.359, 0.685, -0.173, 0.87}, 23: {0.407, 0.755, -0.004, 1.00}, 24: {0.362, 0.757, 0.004, 1.00},
		25: {0.419, 0.885, -0.011, 0.92}, 26: {0.366, 0.872, -0.002, 0.87}, 27: {0.430, 0.988, 0.121, 0.79}, 28: {0.379, 0.978, 0.124, 0.69}}
	// Logged while sitting; the knees are at the edge of the picture.
	loggedSitting = joints{0: {0.380, 0.672, -0.202, 1.00}, 7: {0.401, 0.656, -0.145, 1.00}, 8: {0.371, 0.658, -0.121, 1.00},
		11: {0.432, 0.730, -0.103, 1.00}, 12: {0.356, 0.719, -0.080, 1.00}, 13: {0.452, 0.820, -0.089, 0.99}, 14: {0.337, 0.808, -0.080, 0.93},
		15: {0.421, 0.870, -0.131, 0.96}, 16: {0.336, 0.823, -0.148, 0.80}, 23: {0.401, 0.900, -0.004, 0.99}, 24: {0.358, 0.889, 0.005, 0.99},
		25: {0.398, 0.986, -0.062, 0.29}, 26: {0.357, 0.983, -0.054, 0.34}, 27: {0.388, 1.108, 0.028, 0.03}, 28: {0.355, 1.098, 0.002, 0.04}}
)

func (j joints) with(change func(joint int, at *[4]float64)) joints {
	changed := joints{}
	for joint, at := range j {
		change(joint, &at)
		changed[joint] = at
	}
	return changed
}

func (j joints) legsVisible(visibility float64) joints {
	return j.with(func(joint int, at *[4]float64) {
		if joint >= 25 {
			at[3] = visibility
		}
	})
}

// replay feeds a session with noisy copies of logged poses, six per second.
type replay struct {
	t       *testing.T
	session *postureSession
	saved   *postureBaseline
	now     time.Time
	noise   *rand.Rand
	last    postureUpdate
}

func newReplay(t *testing.T, saved *postureBaseline) *replay {
	return &replay{t: t, session: newPostureSession(), saved: saved, now: time.Now(), noise: rand.New(rand.NewSource(1))}
}

func (r *replay) landmarks(pose joints) []poseLandmark {
	landmarks := make([]poseLandmark, 33)
	for joint, at := range pose {
		jitter := func(size float64) float64 { return (r.noise.Float64()*2 - 1) * size }
		landmarks[joint] = poseLandmark{X: at[0] + jitter(0.002), Y: at[1] + jitter(0.003), Z: at[2] + jitter(0.01), Visibility: at[3]}
	}
	return landmarks
}

func (r *replay) step(pose joints) insightFeature {
	r.now = r.now.Add(time.Second / 6)
	r.last = r.session.update(r.landmarks(pose), 640, 360, r.saved, positionUnclear, r.now)
	return r.last.feature
}

// play requires the label and verdict to appear within the time and to stay.
func (r *replay) play(name string, pose joints, seconds, within float64, label, verdict string) {
	r.t.Helper()
	for frame := 1; frame <= int(seconds*6); frame++ {
		feature := r.step(pose)
		if float64(frame)/6 > within && (feature.Label != label || verdict != "" && feature.Verdict != verdict) {
			r.t.Fatalf("%s: %q / %q after %.1f s, want %q / %q\n%s", name, feature.Label, feature.Verdict, float64(frame)/6, label, verdict, r.session.describe(r.last))
		}
	}
}

func saveFrom(t *testing.T, saved *postureBaseline, position bodyPosition, pose joints) *postureBaseline {
	t.Helper()
	r := newReplay(t, nil)
	var samples []calibrationSample
	for range 18 {
		r.step(pose)
		samples = append(samples, calibrationSample{r.last.reading, r.session.view.current})
	}
	baseline, err := baselineFrom(position, samples)
	if err != nil {
		t.Fatal(err)
	}
	return addBaseline(saved, baseline)
}

const notKnown = "Upright or slouching: not known yet"

func TestSessionWithoutSavedPostures(t *testing.T) {
	seatedKnees := loggedSitting.legsVisible(0.8)
	r := newReplay(t, nil)
	r.play("standing with misread ankles", loggedStanding, 5, 1.5, "Standing", notKnown)
	r.play("sitting down", seatedKnees, 5, 1.7, "Sitting", notKnown)
	r.play("knees out of the picture", loggedSitting, 60, 0, "Sitting", notKnown)
	r.play("getting up", loggedStanding, 5, 1.7, "Standing", notKnown)
	r.play("getting up without visible legs", loggedStanding.legsVisible(0.2), 30, 0, "Standing", notKnown)
	r.play("sitting down without visible legs", loggedSitting, 5, 1.7, "Sitting", notKnown)
	r.play("standing up without visible legs", loggedStanding.legsVisible(0.2), 5, 1.7, "Standing", notKnown)

	hidden := newReplay(t, nil)
	hidden.play("nothing to go by", loggedSitting, 5, 0, "In view", "")
}

func TestSessionWithSavedPostures(t *testing.T) {
	saved := saveFrom(t, saveFrom(t, nil, positionSitting, loggedSitting), positionStanding, loggedStanding)
	r := newReplay(t, saved)
	r.play("starting while seated, legs hidden", loggedSitting, 30, 1.5, "Sitting", "Upright")
	leaning := loggedSitting.with(func(joint int, at *[4]float64) {
		if joint <= 16 { // head, shoulders and arms
			at[0] += 0.03
		}
	})
	r.play("leaning over", leaning, 10, 6.5, "Sitting", "Slouching")
	r.play("sitting straight again", loggedSitting, 20, 4, "Sitting", "Upright")
	r.play("standing up", loggedStanding, 20, 2.2, "Standing", "Upright")
	r.play("sitting down", loggedSitting, 20, 2.2, "Sitting", "Upright")
}

func TestSessionIgnoresBadFramesAndDistance(t *testing.T) {
	r := newReplay(t, nil)
	r.play("standing", loggedStanding, 5, 1.5, "Standing", "")
	for i := range 60 {
		pose := loggedStanding
		switch i % 4 {
		case 1:
			pose = loggedStanding.legsVisible(0.2)
		case 2:
			pose = loggedSitting.legsVisible(0.8)
		}
		if got := r.step(pose); got.Label != "Standing" {
			t.Fatalf("a wrong frame in four changed the position to %q", got.Label)
		}
	}
	nearer := loggedStanding.legsVisible(0.1).with(func(_ int, at *[4]float64) {
		at[0], at[1] = 0.39+(at[0]-0.39)*1.4, 0.5+(at[1]-0.5)*1.4
	})
	r.play("walking nearer", nearer, 10, 0, "Standing", "")
	r = newReplay(t, nil)
	r.play("sitting", loggedSitting.legsVisible(0.8), 5, 1.5, "Sitting", "")
	farther := loggedSitting.with(func(_ int, at *[4]float64) {
		at[0], at[1] = 0.39+(at[0]-0.39)*0.75, 0.4+(at[1]-0.4)*0.75
	})
	r.play("rolling the chair back", farther, 10, 0, "Sitting", "")
}

func TestSessionFollowsDeclaredPosition(t *testing.T) {
	r := newReplay(t, nil)
	r.play("nothing to go by", loggedSitting, 2, 0, "In view", "")
	r.now = r.now.Add(time.Second / 6)
	r.session.update(r.landmarks(loggedSitting), 640, 360, nil, positionSitting, r.now)
	r.play("after the user said so", loggedSitting, 25, 0, "Sitting", "")
	if len(r.session.trace) != traceLength {
		t.Fatalf("trace has %d lines", len(r.session.trace))
	}
}

func TestSessionLegsOverruleWronglySavedPosture(t *testing.T) {
	saved := saveFrom(t, nil, positionStanding, loggedSitting)
	r := newReplay(t, saved)
	r.play("seated posture saved as standing", loggedSitting, 3, 1.5, "Standing", "")
	r.play("legs come into view", loggedSitting.legsVisible(0.8), 10, 1.7, "Sitting", "")
}

// The torso lengths closest to each other in the logs: 0.116 and 0.101.
func TestSessionSmallestLoggedChangeWithoutLegs(t *testing.T) {
	resize := func(pose joints, scale float64) joints {
		x, y := (pose[11][0]+pose[12][0])/2, (pose[11][1]+pose[12][1])/2
		return pose.with(func(_ int, at *[4]float64) { at[0], at[1] = x+(at[0]-x)*scale, y+(at[1]-y)*scale })
	}
	standing, sitting := resize(loggedStanding, 0.93), resize(loggedSitting, 1.055)
	r := newReplay(t, nil)
	r.play("standing", standing, 5, 1.5, "Standing", "")
	r.play("legs hidden", standing.legsVisible(0.2), 5, 0, "Standing", "")
	r.play("sitting down", sitting, 20, 2.5, "Sitting", "")
	r.play("getting up", standing.legsVisible(0.2), 20, 2.5, "Standing", "")
}

// Every settings change restarts the checks; with hidden legs the position could
// not be found again.
func TestPositionSurvivesRestartOfChecks(t *testing.T) {
	r := newReplay(t, nil)
	r.play("sitting down", loggedSitting.legsVisible(0.8), 5, 1.7, "Sitting", notKnown)
	manager := newApp(Config{}).insights
	manager.rememberPosition(rememberedPosition{r.session.position, r.session.view, "/x", r.now})
	restart := func(path string, after time.Duration) *replay {
		next := newReplay(t, nil)
		next.now = r.now.Add(after)
		next.session.position, next.session.view = manager.recallPosition(path, next.now)
		return next
	}
	restart("/x", 5*time.Second).play("knees out of the picture", loggedSitting, 10, 0, "Sitting", notKnown)
	restart("/x", time.Minute).play("too long ago", loggedSitting, 5, 0, "In view", "")
	restart("/other", time.Second).play("other camera stream", loggedSitting, 5, 0, "In view", "")
}
