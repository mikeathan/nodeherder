package main

import (
	"math"
	"sync"
	"time"
)

const (
	autoPostureSeedSamples = 8
	autoPostureAdaptAlpha  = 0.005
)

type postureMemoryKey struct {
	position bodyPosition
	view     bodyView
}

type autoPostureEntry struct {
	samples  []postureReading
	baseline postureBaseline
	ready    bool
}

// autoPostureState learns a neutral posture per position and view from normal
// use, so posture feedback does not depend on the user measuring themselves.
// It lives in insightManager and survives restarts of the analysis goroutine.
type autoPostureState struct {
	mu      sync.Mutex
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
	if !entry.ready {
		entry.samples = append(entry.samples, reading)
		if len(entry.samples) < autoPostureSeedSamples {
			return nil
		}
		entry.baseline = autoBaselineFrom(position, view, entry.samples)
		entry.ready = true
		entry.samples = nil
	}
	adaptAutoBaseline(&entry.baseline, reading)
	baseline := copyPostureBaseline(&entry.baseline)
	baseline.Auto = true
	return baseline
}

func (a *autoPostureState) baselineFor(position bodyPosition, view bodyView) *postureBaseline {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.entries[postureMemoryKey{position, view}]
	if entry == nil || !entry.ready {
		return nil
	}
	baseline := copyPostureBaseline(&entry.baseline)
	baseline.Auto = true
	return baseline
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

// adaptAutoBaseline follows small drift (camera, chair, posture) slowly. It
// does not follow a sustained slouch, so the learned reference stays upright.
func adaptAutoBaseline(baseline *postureBaseline, reading postureReading) {
	if math.Abs(reading.ShoulderTiltDeg-baseline.ShoulderTiltDeg) > 5 {
		return
	}
	if reading.HasHead && math.Abs(reading.HeadTiltDeg-baseline.HeadTiltDeg) > 6 {
		return
	}
	if !reading.HipsHidden && baseline.HasTorso && math.Abs(reading.TorsoLeanDeg-baseline.TorsoLeanDeg) > 6 {
		return
	}
	blend := func(current, next float64) float64 {
		return current + autoPostureAdaptAlpha*(next-current)
	}
	baseline.ShoulderTiltDeg = round1(blend(baseline.ShoulderTiltDeg, reading.ShoulderTiltDeg))
	baseline.ShoulderMidY = round3(blend(baseline.ShoulderMidY, reading.ShoulderMidY))
	baseline.ShoulderWidth = round3(blend(baseline.ShoulderWidth, reading.ShoulderWidth))
	if reading.HasHead {
		if !baseline.HasHead {
			baseline.HasHead = true
			baseline.HeadTiltDeg = reading.HeadTiltDeg
		} else {
			baseline.HeadTiltDeg = round1(blend(baseline.HeadTiltDeg, reading.HeadTiltDeg))
		}
	}
	if reading.HasNeck {
		if !baseline.HasNeck {
			baseline.HasNeck, baseline.NeckGapWidth = true, true
			baseline.NeckGap, baseline.LeanOffset = reading.NeckGapW, reading.LeanOffset
		} else if !baseline.NeckGapWidth {
			baseline.NeckGapWidth = true
			baseline.NeckGap, baseline.LeanOffset = reading.NeckGapW, reading.LeanOffset
		} else {
			baseline.NeckGap = round3(blend(baseline.NeckGap, reading.NeckGapW))
			baseline.LeanOffset = round3(blend(baseline.LeanOffset, reading.LeanOffset))
		}
	}
	if reading.HasEars {
		if !baseline.HasEars {
			baseline.HasEars = true
			baseline.EarTiltDeg, baseline.CVADeg = reading.EarTiltDeg, reading.CVADeg
		} else {
			baseline.EarTiltDeg = round1(blend(baseline.EarTiltDeg, reading.EarTiltDeg))
			baseline.CVADeg = round1(blend(baseline.CVADeg, reading.CVADeg))
		}
	}
	if !reading.HipsHidden {
		if !baseline.HasTorso {
			baseline.HasTorso = true
			baseline.TorsoLeanDeg, baseline.TorsoLength = reading.TorsoLeanDeg, reading.TorsoLength
		} else {
			baseline.TorsoLeanDeg = round1(blend(baseline.TorsoLeanDeg, reading.TorsoLeanDeg))
			baseline.TorsoLength = round3(blend(baseline.TorsoLength, reading.TorsoLength))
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
