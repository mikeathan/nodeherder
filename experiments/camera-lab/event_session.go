package main

import "time"

// eventSession turns activity into stored events: it opens an event, extends it
// while activity lasts, repeats detection at a slowing rate and splits very long
// activity. It is owned by the run goroutine of its detector.
type eventSession struct {
	detector *motionDetector
	cfg      Config

	eventID        int64 // zero when no event is open
	startedAt      time.Time
	lastMotionAt   time.Time
	box            *[4]float64
	burstRemaining int
	burstUntil     time.Time
	recheckAt      time.Time
	recheckEvery   time.Duration
}

// eventFrame is one picture with what comparing it to earlier ones showed.
type eventFrame struct {
	jpeg          []byte
	width, height int
	moving        bool
	score         float64
	box           *[4]float64
}

// observe handles one sampled frame.
func (s *eventSession) observe(frame eventFrame, now time.Time) error {
	s.closeIfOver(now, s.quietGap())
	if frame.moving {
		s.lastMotionAt = now
		s.box = frame.box
	}
	if s.eventID == 0 {
		if !frame.moving || !s.detector.cooldownElapsed(now) {
			return nil
		}
		return s.open(frame, now)
	}
	return s.examine(frame, now)
}

// quietGap is how long activity may pause within one event.
func (s *eventSession) quietGap() time.Duration {
	return max(time.Duration(s.cfg.MotionCooldownSeconds)*time.Second, 3*time.Second)
}

func (s *eventSession) closeIfOver(now time.Time, quietGap time.Duration) {
	if s.eventID != 0 && !s.detector.eventExists(s.eventID) {
		// Deleted by the user or by cleanup; ongoing motion needs a new event.
		s.eventID = 0
	}
	if s.eventID != 0 && (now.Sub(s.lastMotionAt) > quietGap || now.Sub(s.startedAt) > maxEventDuration) {
		s.finish()
	}
}

func (s *eventSession) open(frame eventFrame, now time.Time) error {
	masked, err := applyPrivacyMasks(frame.jpeg, s.cfg.IgnoreRegions)
	if err != nil {
		return err
	}
	eventID, detectorEnabled := s.detector.recordEvent(masked, frame.score, now, frame.width, frame.height)
	s.begin(eventID, now)
	if detectorEnabled {
		s.detector.schedulePersonDetection(eventID, masked, s.box, false)
		s.startBurst(now)
	}
	return nil
}

func (s *eventSession) begin(eventID int64, now time.Time) {
	s.eventID, s.startedAt = eventID, now
	s.burstRemaining = 0
	s.recheckEvery = max(time.Duration(s.cfg.MotionCooldownSeconds)*time.Second, minRecheckInterval)
	s.recheckAt = now.Add(s.recheckEvery)
}

func (s *eventSession) startBurst(now time.Time) {
	s.burstRemaining = s.cfg.MotionBurstFrames - 1
	s.burstUntil = now.Add(time.Duration(s.cfg.MotionBurstWindowMs) * time.Millisecond)
}

// examine runs detection again on an open event when a burst frame or a repeat
// check is due.
func (s *eventSession) examine(frame eventFrame, now time.Time) error {
	switch {
	case s.burstRemaining > 0 && now.Before(s.burstUntil):
		s.burstRemaining--
		if s.detector.eventDetected(s.eventID) {
			s.burstRemaining = 0
			return nil
		}
		return s.detectAgain(frame.jpeg)
	case frame.moving && !now.Before(s.recheckAt):
		s.recheckEvery = min(2*s.recheckEvery, maxRecheckInterval)
		s.recheckAt = now.Add(s.recheckEvery)
		return s.detectAgain(frame.jpeg)
	}
	return nil
}

func (s *eventSession) detectAgain(frame []byte) error {
	masked, err := applyPrivacyMasks(frame, s.cfg.IgnoreRegions)
	if err != nil {
		return err
	}
	s.detector.schedulePersonDetection(s.eventID, masked, s.box, true)
	return nil
}

func (s *eventSession) finish() {
	if s.eventID == 0 {
		return
	}
	s.detector.finishEvent(s.eventID, s.lastMotionAt)
	s.eventID = 0
	s.burstRemaining = 0
}
