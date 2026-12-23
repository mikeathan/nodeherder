package main

import (
	"fmt"
	"math"
	"strings"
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
	switch {
	case b.HipDeg <= 130, b.ThighDrop < 0.4:
		return positionSitting
	case b.HipDeg >= 150 && b.ThighDrop > 0.6 && (!b.HasKnees || b.KneeDeg >= 145):
		return positionStanding
	}
	return positionUnclear
}

// describePosition combines the position with the posture check. Without a
// calibration in the same position there is nothing valid to compare with: the
// camera angle alone makes an upright person look tilted.
func describePosition(position bodyPosition, posture insightFeature, baseline *postureBaseline) insightFeature {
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
	case baseline == nil:
		plain.Detail = "To check for slouching, sit up straight and press Set upright baseline."
		if name == "" {
			plain.Detail = "Legs or hips are hidden, so sitting and standing look the same."
		}
	case baseline.Position != "" && position != positionUnclear && baseline.Position != position:
		plain.Detail = fmt.Sprintf("Posture is checked while %s, as in your baseline.", baseline.Position)
	default:
		if posture.State == "good" && name != "" {
			posture.Label = name + " upright"
		}
		return posture
	}
	return plain
}
