package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type bodyPosition string

const (
	positionUnclear  bodyPosition = ""
	positionSitting  bodyPosition = "sitting"
	positionStanding bodyPosition = "standing"
	positionLying    bodyPosition = "lying"
)

// minJointVisibility is required of joints that decide the position; the model
// also guesses hidden joints, with a low visibility.
const minJointVisibility = 0.5

// bodyShape describes how the body is folded. Joint angles use the estimated
// depth, so they hold from the front, the side and above, unlike picture angles.
type bodyShape struct {
	HipDeg    float64 // shoulder-hip-knee; 180 is stretched
	KneeDeg   float64 // hip-knee-ankle; 180 is stretched
	TorsoTilt float64 // from the vertical of the picture, including depth
	HeadTilt  float64 // same, from the shoulders to the ears
	ThighDrop float64 // how far the knees are below the hips, in torso lengths
	HasTorso  bool
	HasHead   bool
	HasThighs bool
	HasKnees  bool
}

func (b bodyShape) String() string {
	return fmt.Sprintf("hip=%.0f° knee=%.0f° torsoTilt=%.0f° headTilt=%.0f° thighDrop=%.2f sees=%s",
		b.HipDeg, b.KneeDeg, b.TorsoTilt, b.HeadTilt, b.ThighDrop, b.visibleParts())
}

func (b bodyShape) visibleParts() string {
	var parts []string
	for _, part := range []struct {
		seen bool
		name string
	}{{b.HasHead, "head"}, {b.HasTorso, "torso"}, {b.HasThighs, "thighs"}, {b.HasKnees, "knees"}} {
		if part.seen {
			parts = append(parts, part.name)
		}
	}
	return strings.Join(parts, "+")
}

type point3 struct{ x, y, z float64 }

func (p point3) minus(q point3) point3 { return point3{p.x - q.x, p.y - q.y, p.z - q.z} }
func (p point3) length() float64       { return math.Sqrt(p.x*p.x + p.y*p.y + p.z*p.z) }

func angleBetween(a, b point3) float64 {
	size := a.length() * b.length()
	if size < 1e-9 {
		return 0
	}
	cos := (a.x*b.x + a.y*b.y + a.z*b.z) / size
	return math.Acos(max(-1, min(1, cos))) * 180 / math.Pi
}

func measureBody(landmarks []poseLandmark, width, height int) bodyShape {
	var shape bodyShape
	if len(landmarks) < 33 || width <= 0 || height <= 0 {
		return shape
	}
	at := func(i int) point3 {
		// MediaPipe gives depth on the same scale as x.
		lm := landmarks[i]
		return point3{lm.X * float64(width), lm.Y * float64(height), lm.Z * float64(width)}
	}
	middle := func(i, j int) point3 {
		a, b := at(i), at(j)
		return point3{(a.x + b.x) / 2, (a.y + b.y) / 2, (a.z + b.z) / 2}
	}
	seen := func(indices ...int) bool { return landmarkConfidence(landmarks, indices...) >= minJointVisibility }
	up := point3{0, -1, 0}
	shoulders, hips := middle(11, 12), middle(23, 24)
	if !seen(11, 12) {
		return shape
	}
	if seen(7, 8) {
		shape.HasHead = true
		shape.HeadTilt = angleBetween(middle(7, 8).minus(shoulders), up)
	}
	if !seen(23, 24) {
		return shape
	}
	torso := shoulders.minus(hips)
	shape.HasTorso = true
	shape.TorsoTilt = angleBetween(torso, up)

	// Average the legs that are visible; from the side one hides the other.
	var hipSum, kneeSum, dropSum float64
	thighs, knees := 0, 0
	for side := range 2 {
		hip, knee, ankle := 23+side, 25+side, 27+side
		if !seen(knee) {
			continue
		}
		thigh := at(knee).minus(at(hip))
		hipSum += angleBetween(torso, thigh)
		dropSum += thigh.y
		thighs++
		if seen(ankle) {
			kneeSum += angleBetween(at(hip).minus(at(knee)), at(ankle).minus(at(knee)))
			knees++
		}
	}
	if thighs > 0 {
		shape.HasThighs = true
		shape.HipDeg = hipSum / float64(thighs)
		shape.ThighDrop = dropSum / float64(thighs) / max(1, torso.length())
	}
	if knees > 0 {
		shape.HasKnees = true
		shape.KneeDeg = kneeSum / float64(knees)
	}
	return shape
}

// position returns positionUnclear between clear cases, so that callers can
// keep the last answer instead of flipping.
func (b bodyShape) position() bodyPosition {
	if !b.HasTorso {
		return positionUnclear
	}
	// Leaning back in a chair tilts the torso as well, but bends the hips.
	stretched := !b.HasThighs || b.HipDeg >= 140
	headDown := !b.HasHead || b.HeadTilt >= 50
	if b.TorsoTilt >= 55 && stretched && headDown {
		return positionLying
	}
	if !b.HasThighs {
		return positionUnclear
	}
	// Seen from a high camera the thighs look short: standing people measured a
	// drop of 0.47-0.59 with hips at 135-175°, seated people 0.2-0.44 at 55-105°.
	switch {
	case b.HipDeg <= 125, b.ThighDrop < 0.36:
		return positionSitting
	case b.HipDeg >= 130 && b.ThighDrop > 0.42 && (!b.HasKnees || b.KneeDeg >= 135):
		return positionStanding
	}
	return positionUnclear
}

const goodPostureDetail = "Good posture — matches the one you saved."

// positionTracker changes position only after several frames agree; single
// frames, above all the first ones, can be badly wrong.
type positionTracker struct {
	current bodyPosition
	next    bodyPosition
	since   time.Time
	seenAt  time.Time
}

const (
	positionAgree = 700 * time.Millisecond
	// lyingAgree is longer: someone leaning back briefly looks stretched out.
	lyingAgree = 3 * time.Second
	// positionMemory bridges legs that are briefly hidden.
	positionMemory = 5 * time.Second
)

// update reports whether the position changed.
func (p *positionTracker) update(shape bodyShape, now time.Time) bool {
	seen := shape.position()
	if seen == positionUnclear {
		p.next = positionUnclear
		if !shape.HasThighs && p.current != positionUnclear && now.Sub(p.seenAt) > positionMemory {
			p.current = positionUnclear
			return true
		}
		return false
	}
	if seen == p.current {
		p.next, p.seenAt = positionUnclear, now
		return false
	}
	if seen != p.next {
		p.next, p.since = seen, now
	}
	agree := positionAgree
	if seen == positionLying {
		agree = lyingAgree
	}
	if now.Sub(p.since) < agree {
		return false
	}
	p.current, p.next, p.seenAt = seen, positionUnclear, now
	return true
}

// describePosition combines the position with the posture check. baseline is the
// one for this position and direction. Without it there is nothing valid to
// compare with: the camera angle alone makes an upright person look tilted.
func describePosition(position bodyPosition, posture insightFeature, baseline *postureBaseline, calibrated bool) insightFeature {
	name := map[bodyPosition]string{
		positionSitting: "Sitting", positionStanding: "Standing", positionLying: "Lying down",
	}[position]
	if posture.State == "unknown" {
		return posture
	}
	plain := posture
	plain.Issues = nil
	plain.State, plain.Label = string(position), name
	if name == "" {
		plain.State, plain.Label = "visible", "In view"
	}
	switch {
	case position == positionLying:
		plain.Detail = "Posture is not checked while lying down."
	case baseline == nil && name == "":
		plain.Detail = "Checking whether you are sitting or standing — keep your hips and knees in view."
	case baseline == nil && calibrated:
		plain.Detail = "Not saved for this direction yet. Straighten your back and press the Save button below."
	case baseline == nil:
		plain.Detail = "To check for slouching, straighten your back and press the Save button below."
	case posture.State == "slouching":
		if name != "" {
			posture.Label = name + ", slouching"
		}
		return posture
	default:
		// The label stays the same, so saving a posture does not seem to change it.
		plain.State, plain.Detail = "good", goodPostureDetail
	}
	return plain
}

const (
	// baselineReach is how far someone may turn before a baseline stops fitting.
	baselineReach     = 45.0
	maxOtherBaselines = 7
	steadyTime        = 1500 * time.Millisecond
)

// facingTracker averages the direction the chest points to; a single depth
// estimate is too noisy.
type facingTracker struct {
	x, z    float64
	anchor  float64
	movedAt time.Time
}

func (f *facingTracker) update(landmarks []poseLandmark, now time.Time) {
	// The left shoulder appears on the right when the chest faces the camera.
	x, z := landmarks[11].X-landmarks[12].X, landmarks[12].Z-landmarks[11].Z
	size := math.Hypot(x, z)
	if size < 1e-6 {
		return
	}
	const weight = 0.2
	f.x += weight * (x/size - f.x)
	f.z += weight * (z/size - f.z)
	if f.movedAt.IsZero() || turnBetween(f.anchor, f.degrees()) > 35 {
		f.anchor, f.movedAt = f.degrees(), now
	}
}

// steady reports that nobody is turning, so that the direction can be saved.
func (f *facingTracker) steady(now time.Time) bool { return now.Sub(f.movedAt) >= steadyTime }

// degrees is 0 facing the camera, 90 or -90 from the side and 180 from behind.
func (f *facingTracker) degrees() float64 { return math.Atan2(f.z, f.x) * 180 / math.Pi }

func turnBetween(a, b float64) float64 {
	diff := math.Mod(math.Abs(a-b), 360)
	return min(diff, 360-diff)
}

// String names the baseline in the logs.
func (b *postureBaseline) String() string {
	if b == nil {
		return "nothing saved"
	}
	return fmt.Sprintf("%s facing=%.0f° shoulder=%.0f° torso=%.0f° head=%.0f° view=%.2f",
		b.Position, b.FacingDeg, b.ShoulderTiltDeg, b.TorsoLeanDeg, b.HeadTiltDeg, viewRatio(b.ShoulderWidth, b.TorsoLength))
}

// viewRatio is the shoulder width in torso lengths: about 0.6-0.8 from the front
// and 0.2-0.35 from the side. It is 0 when unknown.
func viewRatio(shoulderWidth, torsoLength float64) float64 {
	if torsoLength <= 0 {
		return 0
	}
	return shoulderWidth / torsoLength
}

// sameView tells a front from a side view by what is visible. The direction
// alone is not enough: its depth estimate gave 40-50° for both. Ratios between
// the limits count as either, so that slouching does not switch the view.
func sameView(a, b float64) bool {
	const side, front = 0.4, 0.5
	if a == 0 || b == 0 {
		return true
	}
	return !(a < side && b >= front || b < side && a >= front)
}

// fits reports whether the baseline describes this position, direction and view.
func (b *postureBaseline) fits(position bodyPosition, facing, view float64) bool {
	if b.Position != "" && position != positionUnclear && b.Position != position {
		return false
	}
	if !sameView(viewRatio(b.ShoulderWidth, b.TorsoLength), view) {
		return false
	}
	// Those saved before directions existed only tell front from side.
	return !b.HasFacing || turnBetween(b.FacingDeg, facing) <= baselineReach
}

// baselineFor returns the closest fitting baseline, or nil.
func baselineFor(saved *postureBaseline, position bodyPosition, facing, view float64) *postureBaseline {
	if saved == nil {
		return nil
	}
	var best *postureBaseline
	bestTurn := math.Inf(1)
	consider := func(candidate *postureBaseline) {
		if !candidate.fits(position, facing, view) {
			return
		}
		turn := baselineReach
		if candidate.HasFacing {
			turn = turnBetween(candidate.FacingDeg, facing)
		}
		if turn < bestTurn {
			best, bestTurn = candidate, turn
		}
	}
	consider(saved)
	for i := range saved.Others {
		consider(&saved.Others[i])
	}
	return best
}

// addBaseline makes added the current baseline and keeps earlier ones that
// cover another position or direction.
func addBaseline(saved *postureBaseline, added postureBaseline) *postureBaseline {
	added.Others = nil
	if saved != nil {
		earlier := append([]postureBaseline{*saved}, saved.Others...)
		for _, old := range earlier {
			old.Others = nil
			replaced := !old.HasFacing || old.fits(added.Position, added.FacingDeg, viewRatio(added.ShoulderWidth, added.TorsoLength))
			if !replaced && len(added.Others) < maxOtherBaselines {
				added.Others = append(added.Others, old)
			}
		}
	}
	return &added
}
