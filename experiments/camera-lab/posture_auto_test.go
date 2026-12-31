package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// seatedReading is one upright reading; change adjusts it.
func seatedReading(change func(*postureReading)) postureReading {
	reading := postureReading{
		Valid: true, HasHead: true, HasNeck: true, HasEars: true,
		ShoulderWidth: 0.30, TorsoLength: 0.35, NeckGapW: -0.20, CVADeg: 60,
	}
	if change != nil {
		change(&reading)
	}
	return reading
}

// feed observes readings at 4 per second and returns the last baseline.
func feed(state *autoPostureState, now *time.Time, count int, reading func(i int) postureReading) *postureBaseline {
	var baseline *postureBaseline
	for i := range count {
		*now = now.Add(250 * time.Millisecond)
		baseline = state.observe(positionSitting, "front", reading(i), *now)
	}
	return baseline
}

func constant(reading postureReading) func(int) postureReading {
	return func(int) postureReading { return reading }
}

func withCVA(cva float64) postureReading {
	return seatedReading(func(r *postureReading) { r.CVADeg = cva })
}

func TestAutoPostureSeeding(t *testing.T) {
	tests := []struct {
		name    string
		count   int
		reading func(int) postureReading
		want    bool
	}{
		{"steady upright", 20, constant(seatedReading(nil)), true},
		{"too short", 10, constant(seatedReading(nil)), false},
		{"leaning", 40, constant(seatedReading(func(r *postureReading) { r.TorsoLeanDeg = 20 })), false},
		{"head tilted", 40, constant(seatedReading(func(r *postureReading) { r.HeadTiltDeg = 25 })), false},
		{"moving", 40, func(i int) postureReading { return withCVA(40 + 20*float64(i%2)) }, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			now := time.Now()
			baseline := feed(newAutoPostureState(), &now, test.count, test.reading)
			if got := baseline != nil; got != test.want {
				t.Fatalf("seeded=%v, want %v", got, test.want)
			}
			if baseline != nil && !baseline.Auto {
				t.Fatal("a learned baseline must be marked as such")
			}
		})
	}
}

func TestAutoPostureDrift(t *testing.T) {
	noise := []float64{-3, 0, 3}
	tests := []struct {
		name      string
		reading   func(int) postureReading
		low, high float64 // learned CVA afterwards
	}{
		{"small drift is followed", constant(withCVA(57)), 57, 57.5},
		{"sustained slouch is not", func(i int) postureReading { return withCVA(45 + noise[i%3]) }, 60, 60},
		{"mild noisy slouch stays capped", func(i int) postureReading { return withCVA(52 + noise[i%3]) }, 56, 60},
		{"slow ramp stays capped", func(i int) postureReading { return withCVA(max(40, 60-float64(i)/100)) }, 56, 60},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state, now := newAutoPostureState(), time.Now()
			feed(state, &now, 20, constant(seatedReading(nil)))
			baseline := feed(state, &now, 4000, test.reading)
			if baseline.CVADeg < test.low-0.01 || baseline.CVADeg > test.high+0.01 {
				t.Fatalf("learned CVA %.2f, want %.1f to %.1f", baseline.CVADeg, test.low, test.high)
			}
		})
	}
}

func TestAutoPostureKeepsProportionsWhenMovingAway(t *testing.T) {
	state, now := newAutoPostureState(), time.Now()
	feed(state, &now, 20, constant(seatedReading(nil)))
	baseline := feed(state, &now, 200, constant(seatedReading(func(r *postureReading) {
		r.ShoulderWidth, r.TorsoLength, r.NeckGapW = 0.15, 0.175, -0.10
	})))
	if ratio := baseline.ShoulderWidth / baseline.TorsoLength; math.Abs(ratio-0.30/0.35) > 0.001 {
		t.Fatalf("width ratio %.3f changed with distance", ratio)
	}
	if ratio := baseline.NeckGap / baseline.TorsoLength; math.Abs(ratio+0.20/0.35) > 0.001 {
		t.Fatalf("neck ratio %.3f changed with distance", ratio)
	}
}

func TestAutoPostureRecoversFromSlouchedSeed(t *testing.T) {
	state, now := newAutoPostureState(), time.Now()
	feed(state, &now, 20, constant(withCVA(45)))
	if got := feed(state, &now, 40, constant(withCVA(60))); got.CVADeg > 50 {
		t.Fatalf("a short glance up replaced the baseline: %.1f", got.CVADeg)
	}
	if got := feed(state, &now, 200, constant(withCVA(60))); got.CVADeg != 60 {
		t.Fatalf("sustained upright posture was not learned: %.1f", got.CVADeg)
	}
}

func TestAutoPostureForgets(t *testing.T) {
	state, now := newAutoPostureState(), time.Now()
	state.use("/a#0")
	feed(state, &now, 20, constant(seatedReading(nil)))
	state.use("/a#0")
	if state.baselineFor(positionSitting, "front") == nil {
		t.Fatal("the same picture must keep what was learned")
	}
	state.use("/a#1")
	if state.baselineFor(positionSitting, "front") != nil {
		t.Fatal("a new view must start over")
	}

	refs := newPositionReferences()
	refs.use("/a#0")
	refs.learn(positionSitting, bodyShape{HasThighs: true, Torso: 0.3, ShoulderY: 0.5})
	refs.use("/b#0")
	if _, ok := refs.reference(positionSitting); ok {
		t.Fatal("another stream must start over")
	}
}

func TestLearnedReferencesOnlyInNormalView(t *testing.T) {
	m := &insightManager{autoPosture: newAutoPostureState(), positionRefs: newPositionReferences()}
	session := newPostureSession()
	m.learnFrom(session, "/a", true)
	if session.auto == nil || session.position.refs == nil {
		t.Fatal("the normal view must learn")
	}
	session.lost(time.Now(), time.Now().Add(-time.Hour))
	if session.position.refs == nil {
		t.Fatal("a long absence must keep the references")
	}
	m.learnFrom(session, "/a", false)
	if session.auto != nil || session.position.refs != nil {
		t.Fatal("another view must neither learn nor use")
	}
}

func TestAutoPosturePartsSeenAfterSeeding(t *testing.T) {
	hidden := seatedReading(func(r *postureReading) {
		r.HipsHidden, r.HasEars, r.HasNeck = true, false, false
		r.TorsoLength, r.NeckGapW, r.CVADeg = 0, 0, 0
	})
	state, now := newAutoPostureState(), time.Now()
	feed(state, &now, 20, constant(hidden))
	baseline := feed(state, &now, 400, constant(seatedReading(nil)))
	if math.Abs(baseline.ShoulderWidth/baseline.TorsoLength-0.30/0.35) > 0.001 ||
		math.Abs(baseline.NeckGap/baseline.TorsoLength+0.20/0.35) > 0.001 || baseline.CVADeg != 60 {
		t.Fatalf("parts seen later were distorted: %+v", baseline)
	}
}

// Real readings jitter and a few are far off; learning must still happen, from
// the front and from the side, and not while the person keeps moving.
func TestSessionLearnsPostureFromNoisyPoses(t *testing.T) {
	seated := loggedSitting.legsVisible(0.8)
	sideways := seated.with(func(joint int, at *[4]float64) {
		at[0] = 0.39 + (at[0]-0.39)*0.15
		if joint <= 8 {
			at[0] += 0.02
		}
	})
	tests := []struct {
		name   string
		pose   joints
		sway   float64
		side   bool
		learns bool
	}{
		{"front", seated, 0, false, true},
		{"side", sideways, 0, true, true},
		{"moving", seated, 0.04, false, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := newReplay(t, nil)
			r.session.auto = newAutoPostureState()
			noise := rand.New(rand.NewSource(2))
			for frame := range 150 {
				pose := test.pose.with(func(joint int, at *[4]float64) {
					at[0] += (noise.Float64()*2 - 1) * 0.002
					at[1] += (noise.Float64()*2 - 1) * 0.002
					if joint <= 8 {
						at[0] += test.sway * float64(frame%3-1)
						if frame%25 == 0 {
							at[0] += 0.03 // a misread head
						}
					}
				})
				r.step(pose)
			}
			view := r.session.view.current
			if sideOn(view) != test.side {
				t.Fatalf("view %q", view)
			}
			if got := r.session.auto.baselineFor(r.session.position.current, view) != nil; got != test.learns {
				t.Fatalf("learned=%v, want %v\n%s", got, test.learns, r.session.describe(r.last))
			}
		})
	}
}
