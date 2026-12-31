package main

import (
	"fmt"
	"slices"
	"time"
)

// positionMemory is how long the last position is kept while nobody is seen.
const positionMemory = 30 * time.Second

// postureSession turns the poses of one person into the posture card.
type postureSession struct {
	position       positionTracker
	view           viewTracker
	evaluator      *postureEvaluator
	hold           featureHold
	slouchingSince time.Time
	shown          string
	trace          []string
	tracedAt       time.Time
	// auto learns a baseline from normal use; nil in unit tests/direct callers.
	auto     *autoPostureState
	autoFrom time.Time
}

func newPostureSession() *postureSession {
	return &postureSession{evaluator: newPostureEvaluator(nil)}
}

// postureUpdate is the result of one pose with the measurements behind it.
type postureUpdate struct {
	feature  insightFeature
	changed  bool
	shape    bodyShape
	reading  postureReading
	baseline *postureBaseline
}

// traceLength is how many seconds of measurements "Log it" can show.
const traceLength = 20

// update processes one pose. declared is a position the user has just confirmed.
func (s *postureSession) update(landmarks []poseLandmark, width, height int, saved *postureBaseline, declared bodyPosition, now time.Time) postureUpdate {
	result := postureUpdate{
		shape:   measureBody(landmarks, width, height),
		reading: measurePosture(landmarks, width, height),
	}
	positionChanged := s.position.update(result.shape, saved, width, height, now)
	if declared != positionUnclear && declared != s.position.current {
		s.position.declare(declared, result.shape)
		positionChanged = true
	}
	viewChanged := s.view.update(result.shape, now)
	if positionChanged || viewChanged {
		// Angles averaged while getting up or turning mean nothing.
		s.evaluator.Reset()
		s.slouchingSince = time.Time{}
		s.shown = ""
		s.autoFrom = now
	}
	// What is already learned applies at once; learning waits until the new
	// position or view has settled.
	autoBaseline := s.auto.baselineFor(s.position.current, s.view.current)
	if now.Sub(s.autoFrom) >= 700*time.Millisecond {
		if learned := s.auto.observe(s.position.current, s.view.current, result.reading, now); learned != nil {
			autoBaseline = learned
		}
	}
	result.baseline = baselineFor(saved, s.position.current, s.view.current)
	if result.baseline == nil {
		result.baseline = autoBaseline
	}
	s.evaluator.baseline = result.baseline
	posture := s.evaluator.Update(result.reading, now)
	switch {
	case posture.State != "slouching":
		s.slouchingSince = time.Time{}
	case s.slouchingSince.IsZero():
		s.slouchingSince = now
	}
	if posture.State == "slouching" && s.shown != "slouching" && now.Sub(s.slouchingSince) < slouchConfirm {
		posture.State, posture.Issues, posture.Detail = "good", nil, goodPostureDetail
	}
	confirm := positionConfirm
	if positionChanged {
		confirm = 0 // the tracker has confirmed it already
	}
	described := describePosition(s.position.current, s.view.current, posture, result.baseline)
	if result.baseline == nil && s.auto != nil && s.view.current != "" &&
		(s.position.current == positionSitting || s.position.current == positionStanding) {
		described.Detail = "Learning your normal posture for this position…"
		described.Verdict = ""
	}
	result.feature, result.changed = s.hold.apply(described, now, confirm)
	s.shown = result.feature.State
	if now.Sub(s.tracedAt) >= time.Second {
		s.tracedAt = now
		// A new slice each time: the previous one may be read by "Log it".
		older := s.trace[max(0, len(s.trace)-traceLength+1):]
		s.trace = append(slices.Clone(older), fmt.Sprintf("%s %s", now.Local().Format("15:04:05"), s.describe(result)))
	}
	return result
}

// describe is the log line for one pose.
func (s *postureSession) describe(result postureUpdate) string {
	return fmt.Sprintf("%s/%s view=%s evidence=%.2f %s %s off by %s compared with %s", result.feature.Label, result.feature.Verdict,
		s.view.current, s.position.upright, result.shape, result.reading, s.evaluator.deviation, result.baseline)
}

// lost handles a pose that has been missing for a while. The position is kept
// for a short absence.
func (s *postureSession) lost(now, lastPoseAt time.Time) insightFeature {
	s.evaluator.Reset()
	if now.Sub(lastPoseAt) > positionMemory {
		s.position, s.view = positionTracker{refs: s.position.refs}, viewTracker{}
	}
	feature, _ := s.hold.apply(poseLostFeature(now, "Pose lost — keep your upper body visible in frame."), now, positionConfirm)
	return feature
}
