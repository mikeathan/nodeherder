package main

import (
	"math"
	"slices"
	"sync"
	"time"
)

const (
	// A seed needs this many readings spread over at least autoPostureSeedSpan,
	// all within autoPostureWindow, so that one passing moment is not learned.
	autoPostureSeedSamples = 8
	autoPostureSeedSpan    = 3 * time.Second
	autoPostureWindow      = 10 * time.Second
	autoPostureAdaptAlpha  = 0.005
	// A posture clearly more upright than the learned one replaces it after
	// lasting this long, which recovers from a slouched first impression.
	autoPostureReseedAfter = 30 * time.Second
	autoPostureReseedCVA   = 7.0 // degrees
	autoPostureReseedNeck  = 0.1 // neck gap in torso lengths
	// Looking away for a moment does not restart the wait for a reseed.
	autoPostureReseedGap = 5 * time.Second
)

type postureMemoryKey struct {
	position bodyPosition
	view     bodyView
}

// postureShape holds what the evaluator compares, independent of the person's
// distance: angles in degrees and lengths in torso lengths.
type postureShape struct {
	shoulderTilt, headTilt, torsoLean, earTilt, cva float64
	width, neck, lean                               float64
}

// Small drift is followed only while every measure stays within autoPostureGate
// of the learned value, and never further than autoPostureCap from the seed.
// Both are well below the warning thresholds, so a slouch cannot become normal.
var (
	autoPostureGate = postureShape{shoulderTilt: 5, headTilt: 6, torsoLean: 6, earTilt: 5, cva: 5, width: 0.09, neck: 0.075, lean: 0.075}
	autoPostureCap  = postureShape{shoulderTilt: 3, headTilt: 3, torsoLean: 3, earTilt: 3, cva: 4, width: 0.06, neck: 0.05, lean: 0.05}
)

// fields lists the measures in a fixed order.
func (s *postureShape) fields() [8]*float64 {
	return [8]*float64{&s.shoulderTilt, &s.headTilt, &s.torsoLean, &s.earTilt, &s.cva, &s.width, &s.neck, &s.lean}
}

func shapeOfBaseline(b postureBaseline) postureShape {
	shape := postureShape{shoulderTilt: b.ShoulderTiltDeg, headTilt: b.HeadTiltDeg, torsoLean: b.TorsoLeanDeg, earTilt: b.EarTiltDeg, cva: b.CVADeg}
	if b.TorsoLength > 0 {
		shape.width = b.ShoulderWidth / b.TorsoLength
		shape.neck = b.NeckGap / b.TorsoLength
		shape.lean = b.LeanOffset / b.TorsoLength
	}
	return shape
}

type autoPostureEntry struct {
	recent       []postureReading // the last autoPostureWindow of readings
	seed         postureShape     // anchor that limits drift
	baseline     postureBaseline
	ready        bool
	uprightSince time.Time
	uprightAt    time.Time // the last window that was clearly more upright
}

// autoPostureState learns a neutral posture per position and view from normal
// use, so posture feedback does not depend on the user measuring themselves.
// It lives in insightManager and survives restarts of the analysis goroutine,
// but not of the process. All methods are safe for concurrent use and accept a
// nil receiver, which learns nothing.
type autoPostureState struct {
	mu      sync.Mutex
	scope   string
	entries map[postureMemoryKey]*autoPostureEntry
}

func newAutoPostureState() *autoPostureState {
	return &autoPostureState{entries: map[postureMemoryKey]*autoPostureEntry{}}
}

func (a *autoPostureState) reset() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.entries = map[postureMemoryKey]*autoPostureEntry{}
	a.mu.Unlock()
}

// use forgets everything learned if it was learned from another picture.
func (a *autoPostureState) use(scope string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scope != scope {
		a.scope, a.entries = scope, map[postureMemoryKey]*autoPostureEntry{}
	}
}

// observe adds one reading and returns the learned baseline once it is ready.
func (a *autoPostureState) observe(position bodyPosition, view bodyView, reading postureReading, now time.Time) *postureBaseline {
	if a == nil || !reading.Valid || view == "" || position != positionSitting && position != positionStanding {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key := postureMemoryKey{position, view}
	entry := a.entries[key]
	if entry == nil {
		entry = &autoPostureEntry{}
		a.entries[key] = entry
	}
	reading.At = now
	entry.recent = append(recentReadings(entry.recent, now, autoPostureWindow), reading)
	// The sample count alone would depend on the pose rate.
	full := len(entry.recent) >= autoPostureSeedSamples && now.Sub(entry.recent[0].At) >= autoPostureSeedSpan
	if full {
		candidate := autoBaselineFrom(position, view, entry.recent)
		if plausibleUpright(candidate) && steady(view, entry.recent) {
			entry.learn(candidate, now)
		}
	}
	return entry.learned()
}

// learn takes in the median of a steady, plausible window.
func (e *autoPostureEntry) learn(candidate postureBaseline, now time.Time) {
	if !e.ready {
		e.seedFrom(candidate)
		return
	}
	if now.Sub(e.uprightAt) > autoPostureReseedGap {
		e.uprightSince = time.Time{}
	}
	if !moreUpright(candidate, e.baseline) {
		adaptAutoBaseline(&e.baseline, &e.seed, candidate)
		return
	}
	e.uprightAt = now
	if e.uprightSince.IsZero() {
		e.uprightSince = now
	} else if now.Sub(e.uprightSince) >= autoPostureReseedAfter {
		e.seedFrom(candidate)
	}
}

func (e *autoPostureEntry) seedFrom(baseline postureBaseline) {
	e.baseline, e.seed, e.ready = baseline, shapeOfBaseline(baseline), true
	e.uprightSince = time.Time{}
}

// learned returns a copy of the baseline, or nil while there is none.
func (e *autoPostureEntry) learned() *postureBaseline {
	if e == nil || !e.ready {
		return nil
	}
	return copyPostureBaseline(&e.baseline)
}

func (a *autoPostureState) baselineFor(position bodyPosition, view bodyView) *postureBaseline {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.entries[postureMemoryKey{position, view}].learned()
}

// sideOn reports a view in which the shoulders and ears nearly coincide, so
// that their tilt is mostly noise.
func sideOn(view bodyView) bool { return view == viewLeft || view == viewRight }

// plausibleUpright rejects what would be reported as a fault even without a
// reference. It cannot recognise every slouch. Side on, the head is normally
// well ahead of the shoulders, so only the torso is judged.
func plausibleUpright(b postureBaseline) bool {
	return (sideOn(b.View) || math.Abs(b.ShoulderTiltDeg) < 10) &&
		(!b.HasTorso || math.Abs(b.TorsoLeanDeg) < 12) &&
		(sideOn(b.View) || !b.HasHead || math.Abs(b.HeadTiltDeg) < 18)
}

// steady reports whether the readings describe one held posture. The outer
// tenths are ignored, so that single misread frames do not count as movement.
func steady(view bodyView, readings []postureReading) bool {
	spread := func(pick func(postureReading) (float64, bool)) float64 {
		var values []float64
		for _, reading := range readings {
			if value, ok := pick(reading); ok {
				values = append(values, value)
			}
		}
		if len(values) == 0 {
			return 0
		}
		slices.Sort(values)
		cut := len(values) / 10
		return values[len(values)-1-cut] - values[cut]
	}
	return spread(func(r postureReading) (float64, bool) { return r.ShoulderTiltDeg, !sideOn(view) }) <= 8 &&
		spread(func(r postureReading) (float64, bool) { return r.TorsoLeanDeg, !r.HipsHidden }) <= 8 &&
		spread(func(r postureReading) (float64, bool) { return r.HeadTiltDeg, r.HasHead }) <= 10 &&
		spread(func(r postureReading) (float64, bool) { return r.CVADeg, r.HasEars }) <= 10
}

// moreUpright reports whether the head is clearly less forward than learned.
func moreUpright(candidate, learned postureBaseline) bool {
	if candidate.HasEars && learned.HasEars && candidate.CVADeg-learned.CVADeg >= autoPostureReseedCVA {
		return true
	}
	if !candidate.HasNeck || !learned.HasNeck || !candidate.HasTorso || !learned.HasTorso {
		return false
	}
	// The nose is above the shoulders, so a more negative gap is more upright.
	return shapeOfBaseline(learned).neck-shapeOfBaseline(candidate).neck >= autoPostureReseedNeck
}

// autoBaselineFrom takes medians of the first stable readings for one position
// and view. Fields that were not visible are left out instead of failing.
func autoBaselineFrom(position bodyPosition, view bodyView, samples []postureReading) postureBaseline {
	baseline := postureBaseline{
		Position:     position,
		View:         view,
		Extended:     true,
		Auto:         true,
		NeckGapWidth: true,
	}
	values := func(pick func(postureReading) (float64, bool)) (float64, bool) {
		var list []float64
		for _, sample := range samples {
			if value, ok := pick(sample); ok {
				list = append(list, value)
			}
		}
		if len(list) == 0 {
			return 0, false
		}
		return median(list), true
	}
	value, _ := values(func(r postureReading) (float64, bool) { return r.ShoulderTiltDeg, true })
	baseline.ShoulderTiltDeg = round1(value)
	value, _ = values(func(r postureReading) (float64, bool) { return r.ShoulderMidY, true })
	baseline.ShoulderMidY = round3(value)
	if value, ok := values(func(r postureReading) (float64, bool) { return r.ShoulderWidth, !r.HipsHidden }); ok {
		baseline.ShoulderWidth = round3(value)
	} else {
		value, _ = values(func(r postureReading) (float64, bool) { return r.ShoulderWidth, true })
		baseline.ShoulderWidth = round3(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.TorsoLeanDeg, !r.HipsHidden }); ok {
		baseline.HasTorso = true
		baseline.TorsoLeanDeg = round1(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.TorsoLength, !r.HipsHidden }); ok {
		baseline.HasTorso = true
		baseline.TorsoLength = round3(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.HeadTiltDeg, r.HasHead }); ok {
		baseline.HasHead = true
		baseline.HeadTiltDeg = round1(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.NeckGapW, r.HasNeck }); ok {
		baseline.HasNeck = true
		baseline.NeckGap = round3(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.LeanOffset, r.HasNeck }); ok {
		baseline.HasNeck = true
		baseline.LeanOffset = round3(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.EarTiltDeg, r.HasEars }); ok {
		baseline.HasEars = true
		baseline.EarTiltDeg = round1(value)
	}
	if value, ok := values(func(r postureReading) (float64, bool) { return r.CVADeg, r.HasEars }); ok {
		baseline.HasEars = true
		baseline.CVADeg = round1(value)
	}
	return baseline
}

// adaptAutoBaseline follows small drift (camera, chair, posture) slowly towards
// the median of the recent readings. Values are not rounded: a single step is
// far smaller than any sensible rounding.
func adaptAutoBaseline(baseline *postureBaseline, seed *postureShape, recent postureBaseline) {
	// A part that was not visible while seeding is taken over once it is, and
	// its drift is limited from there.
	if recent.HasTorso && !baseline.HasTorso {
		baseline.HasTorso = true
		baseline.TorsoLeanDeg, baseline.TorsoLength, baseline.ShoulderWidth = recent.TorsoLeanDeg, recent.TorsoLength, recent.ShoulderWidth
		// Lengths measured at another distance must not be mixed with these.
		baseline.HasNeck, baseline.NeckGap, baseline.LeanOffset = recent.HasNeck, recent.NeckGap, recent.LeanOffset
		adopted := shapeOfBaseline(*baseline)
		seed.torsoLean, seed.width, seed.neck, seed.lean = adopted.torsoLean, adopted.width, adopted.neck, adopted.lean
		return
	}
	if recent.HasHead && !baseline.HasHead {
		baseline.HasHead, baseline.HeadTiltDeg = true, recent.HeadTiltDeg
		seed.headTilt = recent.HeadTiltDeg
	}
	if recent.HasEars && !baseline.HasEars {
		baseline.HasEars, baseline.EarTiltDeg, baseline.CVADeg = true, recent.EarTiltDeg, recent.CVADeg
		seed.earTilt, seed.cva = recent.EarTiltDeg, recent.CVADeg
	}
	current, next := shapeOfBaseline(*baseline), shapeOfBaseline(recent)
	// What is not visible now keeps its learned value.
	if !recent.HasTorso {
		next.torsoLean, next.width, next.neck, next.lean = current.torsoLean, current.width, current.neck, current.lean
	}
	if !recent.HasHead {
		next.headTilt = current.headTilt
	}
	if !recent.HasEars {
		next.earTilt, next.cva = current.earTilt, current.cva
	}
	// Lengths in torso lengths need both sides to have seen the part.
	addNeck := recent.HasNeck && !baseline.HasNeck
	if !recent.HasNeck || addNeck {
		next.neck, next.lean = current.neck, current.lean
	}
	if sideOn(recent.View) {
		next.shoulderTilt, next.earTilt = current.shoulderTilt, current.earTilt
	}
	gates, caps, seeds := autoPostureGate.fields(), autoPostureCap.fields(), seed.fields()
	from, to := current.fields(), next.fields()
	for i := range from {
		if math.Abs(*to[i]-*from[i]) > *gates[i] {
			return
		}
	}
	for i := range from {
		value := *from[i] + autoPostureAdaptAlpha*(*to[i]-*from[i])
		*from[i] = min(max(value, *seeds[i]-*caps[i]), *seeds[i]+*caps[i])
	}
	baseline.ShoulderTiltDeg, baseline.HeadTiltDeg, baseline.TorsoLeanDeg = current.shoulderTilt, current.headTilt, current.torsoLean
	baseline.EarTiltDeg, baseline.CVADeg = current.earTilt, current.cva
	if recent.HasTorso && recent.TorsoLength > 0 {
		// The torso length is only the scale; follow the distance at once.
		baseline.TorsoLength = recent.TorsoLength
		baseline.ShoulderWidth = current.width * recent.TorsoLength
		baseline.NeckGap = current.neck * recent.TorsoLength
		baseline.LeanOffset = current.lean * recent.TorsoLength
		if addNeck {
			baseline.HasNeck, baseline.NeckGap, baseline.LeanOffset = true, recent.NeckGap, recent.LeanOffset
			adopted := shapeOfBaseline(*baseline)
			seed.neck, seed.lean = adopted.neck, adopted.lean
		}
	}
}

// positionReferences remembers how sitting and standing look when the legs are
// visible, so a hidden lower body can still be classified without a manual setup.
type positionRefSample struct {
	torso, shoulderY float64
}

type positionReferences struct {
	mu      sync.Mutex
	scope   string
	samples map[bodyPosition][]positionRefSample
}

func newPositionReferences() *positionReferences {
	return &positionReferences{samples: map[bodyPosition][]positionRefSample{}}
}

func (r *positionReferences) reset() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.samples = map[bodyPosition][]positionRefSample{}
	r.mu.Unlock()
}

// use forgets everything learned if it was learned from another picture.
func (r *positionReferences) use(scope string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.scope != scope {
		r.scope, r.samples = scope, map[bodyPosition][]positionRefSample{}
	}
}

func (r *positionReferences) learn(position bodyPosition, shape bodyShape) {
	if r == nil || position != positionSitting && position != positionStanding || !shape.HasThighs || shape.Torso <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	list := append(r.samples[position], positionRefSample{shape.Torso, shape.ShoulderY})
	if len(list) > 80 {
		list = list[len(list)-80:]
	}
	r.samples[position] = list
}

func (r *positionReferences) reference(position bodyPosition) (positionRefSample, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.samples[position]
	if len(list) == 0 {
		return positionRefSample{}, false
	}
	var torsos, shoulders []float64
	for _, sample := range list {
		torsos = append(torsos, sample.torso)
		shoulders = append(shoulders, sample.shoulderY)
	}
	return positionRefSample{median(torsos), median(shoulders)}, true
}

// upperBodyPosition is the rough first guess when the legs are out of frame.
// In a front/back view the torso is shorter relative to the shoulders while
// seated; a side-on view has no usable shoulder width and stays unclear.
func upperBodyPosition(shape bodyShape) bodyPosition {
	if !shape.HasTorso || shape.Torso <= 0 || shape.TorsoFlat {
		return positionUnclear
	}
	across := math.Abs(shape.Across)
	if across < 0.35 || across > 1.2 {
		return positionUnclear
	}
	ratio := 1 / across
	switch {
	case ratio >= 1.15 && ratio <= 1.75:
		if ratio < 1.40 {
			return positionSitting
		}
		return positionStanding
	}
	return positionUnclear
}

func (r *positionReferences) lookalike(shape bodyShape) bodyPosition {
	if r == nil || !shape.HasTorso || shape.Torso <= 0 {
		return positionUnclear
	}
	found := positionUnclear
	for _, position := range []bodyPosition{positionSitting, positionStanding} {
		ref, ok := r.reference(position)
		if !ok || ref.torso <= 0 {
			continue
		}
		if math.Abs(shape.Torso/ref.torso-1) > 0.20 ||
			math.Abs(shape.ShoulderY-ref.shoulderY) > 0.45*ref.torso {
			continue
		}
		if found != positionUnclear && found != position {
			return positionUnclear
		}
		found = position
	}
	return found
}
