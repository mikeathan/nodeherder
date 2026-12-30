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
	// Shoulder height and torso length in pixels, as seen in the picture.
	ShoulderY float64
	Torso     float64
	// Across is how far the left shoulder is right of the right one, in torso
	// lengths: about 0.7 facing the camera, -0.6 from behind, near 0 sideways.
	Across float64
	// Nose is how far the nose is right of the ears, in torso lengths.
	Nose      float64
	HasTorso  bool
	TorsoFlat bool // wider than tall in the picture
	HeadFlat  bool // the head is beside the shoulders in the picture, not above
	HasHead   bool
	HasThighs bool
	HasKnees  bool
}

func (b bodyShape) String() string {
	return fmt.Sprintf("hip=%.0f° knee=%.0f° torsoTilt=%.0f° headTilt=%.0f° thighDrop=%.2f shoulderY=%.0f torso=%.0f across=%.2f sees=%s",
		b.HipDeg, b.KneeDeg, b.TorsoTilt, b.HeadTilt, b.ThighDrop, b.ShoulderY, b.Torso, b.Across, b.visibleParts())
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
	shape.ShoulderY = shoulders.y
	shape.Torso = max(1, math.Hypot(torso.x, torso.y))
	if shape.HasHead {
		head := middle(7, 8).minus(shoulders)
		shape.HeadFlat = math.Abs(head.x) >= 1.73*math.Abs(head.y) // 60°
	}
	shape.TorsoFlat = math.Abs(torso.x) > math.Abs(torso.y)
	shape.Across = (at(11).x - at(12).x) / shape.Torso
	if shape.HasHead && seen(0) {
		shape.Nose = (at(0).x - middle(7, 8).x) / shape.Torso
	}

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

// position judges a single frame from the legs. It returns positionUnclear when
// they are hidden or in between; positionTracker combines frames.
//
// The knee angle is deliberately not used: at the edge of the picture the ankle
// depth is noise, and people standing straight were measured at 110°.
func (b bodyShape) position() bodyPosition {
	if !b.HasTorso {
		return positionUnclear
	}
	// A high camera tilts everyone by up to 60° in depth, also the head of someone
	// reclining sideways. A flat torso therefore needs a head that is flat too.
	headDown := !b.HasHead || b.HeadTilt >= 50
	if b.TorsoFlat {
		headDown = !b.HasHead || b.HeadFlat
	}
	if !b.HasThighs {
		if b.TorsoFlat && headDown {
			return positionLying
		}
		return positionUnclear
	}
	switch {
	case b.TorsoTilt >= 55 && b.HipDeg >= 140 && b.ThighDrop < 0.36 && headDown:
		return positionLying
	case b.ThighDrop < 0.36, b.HipDeg <= 120:
		return positionSitting
	case b.HipDeg >= 128 && b.ThighDrop >= 0.4:
		return positionStanding
	}
	return positionUnclear
}

const (
	// positionSettle and lyingSettle are the time constants of the evidence. A
	// change takes about 1 s, lying down about 3 s.
	positionSettle = 700 * time.Millisecond
	lyingSettle    = 2200 * time.Millisecond
	// maxEvidenceStep limits how much a single frame counts after a gap.
	maxEvidenceStep = 500 * time.Millisecond
	positionEnter   = 0.45
	lyingEnter      = 0.75
)

// positionTracker collects evidence over time, like the smoothing of ML Kit's
// pose classifier: contradicting frames weigh against each other and unclear
// ones add nothing. The position is kept while the legs are hidden, which is
// normal for someone sitting near the lower edge of the picture.
type positionTracker struct {
	current bodyPosition
	upright float64 // -1 sitting to 1 standing
	lying   float64 // 0 to 1
	at      time.Time
	// How the current position looks, to notice a change without legs.
	shoulderY float64
	torso     float64
	// refs learns sitting/standing shapes from frames where legs are visible.
	refs *positionReferences
}

func smoothing(elapsed, settle time.Duration) float64 {
	return 1 - math.Exp(-float64(elapsed)/float64(settle))
}

// update reports whether the position changed.
func (p *positionTracker) update(shape bodyShape, saved *postureBaseline, width, height int, now time.Time) bool {
	elapsed := maxEvidenceStep
	if !p.at.IsZero() {
		elapsed = max(0, min(maxEvidenceStep, now.Sub(p.at)))
	}
	p.at = now
	if !shape.HasTorso {
		return false
	}
	// Visible legs count most: a posture saved under the wrong name must not
	// overrule them.
	seen := shape.position()
	if seen == positionSitting || seen == positionStanding {
		p.refs.learn(seen, shape)
	} else if seen == positionUnclear {
		seen = saved.lookalike(shape, width, height)
		if seen == positionUnclear && !shape.HasThighs {
			seen = p.refs.lookalike(shape)
		}
		if seen == positionUnclear && !shape.HasThighs && p.current == positionUnclear && p.refs != nil {
			// First look with hidden legs: upper-body proportions still give a
			// rough sitting/standing guess until the person changes or legs show.
			seen = upperBodyPosition(shape)
		}
	}
	if seen == positionUnclear && !shape.HasThighs {
		seen = p.changeWithoutLegs(shape)
	}
	if seen == positionUnclear {
		p.remember(shape, smoothing(elapsed, 10*time.Second))
		return false
	}
	target := map[bodyPosition]float64{positionSitting: -1, positionStanding: 1}[seen]
	if seen == positionLying {
		p.lying += smoothing(elapsed, lyingSettle) * (1 - p.lying)
	} else {
		p.lying -= smoothing(elapsed, lyingSettle) * p.lying
		p.upright += smoothing(elapsed, positionSettle) * (target - p.upright)
	}
	next := p.current
	switch {
	case p.lying >= lyingEnter:
		next, p.upright = positionLying, 0
	case p.upright >= positionEnter:
		next = positionStanding
	case p.upright <= -positionEnter:
		next = positionSitting
	}
	if next == p.current {
		if seen == p.current {
			p.remember(shape, smoothing(elapsed, 2*time.Second))
		}
		return false
	}
	p.current = next
	p.remember(shape, 1)
	return true
}

// declare sets the position the user has just confirmed.
func (p *positionTracker) declare(position bodyPosition, shape bodyShape) {
	p.current, p.lying, p.upright = position, 0, 1
	if position == positionSitting {
		p.upright = -1
	}
	p.remember(shape, 1)
}

func (p *positionTracker) remember(shape bodyShape, weight float64) {
	if p.torso == 0 {
		weight = 1
	}
	p.shoulderY += weight * (shape.ShoulderY - p.shoulderY)
	p.torso += weight * (shape.Torso - p.torso)
}

// changeWithoutLegs notices getting up or sitting down by the upper body alone.
// Seen from above, a standing torso looks longer. Shoulder height and length must
// both change: walking nearer or rolling the chair back moves them in opposite
// directions. Logged torsos were 0.116-0.154 standing and 0.079-0.101 sitting.
func (p *positionTracker) changeWithoutLegs(shape bodyShape) bodyPosition {
	if p.torso == 0 {
		return positionUnclear
	}
	longer := shape.Torso / p.torso
	switch {
	case p.current == positionSitting && longer >= 1.12 && p.shoulderY-shape.ShoulderY >= 0.5*p.torso:
		return positionStanding
	case p.current == positionStanding && longer <= 0.9 && shape.ShoulderY-p.shoulderY >= 0.5*p.torso:
		return positionSitting
	}
	return positionUnclear
}

// lookalike returns the position of the saved postures that look like this one,
// or positionUnclear when none or both positions do. It works when the legs are
// hidden.
func (b *postureBaseline) lookalike(shape bodyShape, width, height int) bodyPosition {
	found := positionUnclear
	for _, saved := range b.usable() {
		torso := saved.TorsoLength * float64(width)
		if torso <= 0 || math.Abs(shape.Torso/torso-1) > 0.15 ||
			math.Abs(shape.ShoulderY-saved.ShoulderMidY*float64(height)) > 0.35*torso {
			continue
		}
		if found != positionUnclear && found != saved.Position {
			return positionUnclear
		}
		found = saved.Position
	}
	return found
}

// bodyView is the side of the person that the camera sees.
type bodyView string

const (
	viewFront bodyView = "front"
	viewBack  bodyView = "back"
	viewLeft  bodyView = "facing left"
	viewRight bodyView = "facing right"
)

// words names the view for the page.
func (v bodyView) words() string {
	switch v {
	case viewFront:
		return "facing the camera"
	case viewBack:
		return "back to the camera"
	}
	return string(v)
}

// viewTracker uses the picture only. The estimated depth put the same front view
// anywhere between 2° and 57°, and a side view at 40° as well.
type viewTracker struct {
	current bodyView
	across  float64
	nose    float64
	at      time.Time
}

// update reports whether the view changed.
func (v *viewTracker) update(shape bodyShape, now time.Time) bool {
	if !shape.HasTorso {
		return false
	}
	weight := 1.0
	if !v.at.IsZero() {
		weight = smoothing(max(0, min(maxEvidenceStep, now.Sub(v.at))), 500*time.Millisecond)
	}
	v.at = now
	v.across += weight * (shape.Across - v.across)
	v.nose += weight * (shape.Nose - v.nose)

	// Different limits for entering and leaving keep it from flipping.
	sideways := v.current == viewLeft || v.current == viewRight
	limit := 0.4
	if sideways {
		limit = 0.5
	}
	next := v.current
	switch {
	case v.across >= limit:
		next = viewFront
	case v.across <= -limit:
		next = viewBack
	case v.nose < -0.05 || !sideways && v.nose < 0:
		next = viewLeft
	case v.nose > 0.05 || !sideways:
		next = viewRight
	}
	changed := next != v.current
	v.current = next
	return changed
}

// needsSavedPosture is shown when nothing is saved for this position and view.
const needsSavedPosture = "Slouching check is off"

// describePosition combines the position with the posture check. The label names
// only the position and stays put; the verdict says upright or slouching.
// baseline is the one saved for this position and view. Without it there is
// nothing valid to compare with: the camera angle alone makes an upright person
// look tilted.
func describePosition(position bodyPosition, view bodyView, posture insightFeature, baseline *postureBaseline) insightFeature {
	if posture.State == "unknown" {
		return posture
	}
	names := map[bodyPosition]string{positionSitting: "Sitting", positionStanding: "Standing", positionLying: "Lying down"}
	feature := posture
	feature.Label = names[position]
	if position == positionSitting || position == positionStanding {
		if baseline != nil {
			feature.Verdict = "Upright"
			if posture.State == "slouching" {
				feature.Verdict = "Slouching"
			} else if baseline.Auto {
				feature.Detail = "Posture looks upright for this position."
			}
			return feature
		}
		feature.Verdict = needsSavedPosture
		posture := "Sit"
		if position == positionStanding {
			posture = "Stand"
		}
		feature.Detail = fmt.Sprintf("%s up straight and press Save %s. Needed once per direction; now %s.", posture, position, view.words())
	} else if position == positionLying {
		feature.Detail = "Posture is not checked while lying down."
	} else {
		feature.Label = "In view"
		feature.Detail = "Sitting or standing? Show your hips and knees once, or use a Save button below."
	}
	feature.Issues = nil
	feature.State = string(position)
	if position == positionUnclear {
		feature.State = "visible"
	}
	return feature
}
