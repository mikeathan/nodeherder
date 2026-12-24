package main

import "time"

const (
	// labelWait is how long an event waits for the camera to say what moved
	// before the local detector looks. The label came within 0.6 s of motion.
	labelWait = time.Second
	// labelLead accepts labels that came shortly before the event.
	labelLead = 2 * time.Second
	// pictureWait is how long a camera event waits for its first picture.
	pictureWait = 5 * time.Second
)

// eventSession turns activity into stored events: it opens an event, extends it
// while activity lasts, repeats detection at a slowing rate and splits very long
// activity. Activity comes from comparing pictures, from the camera's own
// reports, or both. It is owned by the run goroutine of its detector.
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

	wantedAt time.Time // a camera report waits for its first picture since
	seenAt   time.Time // latest camera report taken into account
	pending  []byte    // picture that waits for the camera's label
	skipped  bool      // the camera's label made local detection unnecessary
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
	trigger := s.takeTrigger(now)
	s.closeIfOver(now, trigger.active)
	if frame.moving {
		s.lastMotionAt = now
	}
	if frame.moving || trigger.active || !s.wantedAt.IsZero() {
		s.box = frame.box
	}
	s.extend(trigger)
	if s.eventID == 0 {
		if !(frame.moving || trigger.active || !s.wantedAt.IsZero()) || !s.detector.cooldownElapsed(now) {
			return nil
		}
		return s.open(frame, now)
	}
	frame.moving = frame.moving || trigger.active
	return s.examine(frame, now)
}

// tick keeps the session going between frames, which are missing while the
// camera looks for movement itself.
func (s *eventSession) tick(now time.Time) {
	trigger := s.takeTrigger(now)
	s.closeIfOver(now, trigger.active)
	s.extend(trigger)
	switch {
	case s.eventID != 0:
		s.updateLabels()
		s.decidePending(now)
	case s.wantedAt.IsZero():
		// Kept until a picture arrives, even if the report ends before.
		if trigger.active && s.detector.cooldownElapsed(now) {
			s.wantedAt = now
		}
	case now.Sub(s.wantedAt) > pictureWait:
		// Keep what the camera saw even when its stream fails.
		s.begin(s.detector.recordWithoutPicture(s.wantedAt, "no picture from the camera"), s.wantedAt)
		s.skipped = true // look as soon as a picture arrives
		s.extend(trigger)
		s.updateLabels()
	}
}

// needsFrames reports whether pictures are needed for an event.
func (s *eventSession) needsFrames() bool { return s.eventID != 0 || !s.wantedAt.IsZero() }

func (s *eventSession) trigger(now time.Time) cameraTrigger {
	return s.detector.signals.Trigger(now, s.detector.view.IsMoving(now))
}

// takeTrigger is trigger, but a report that has come and gone since the last
// look still counts once.
func (s *eventSession) takeTrigger(now time.Time) cameraTrigger {
	trigger := s.trigger(now)
	if trigger.lastAt.After(s.seenAt) {
		s.seenAt = trigger.lastAt
		trigger.active = trigger.active || now.Sub(trigger.lastAt) <= labelLead
	}
	return trigger
}

func (s *eventSession) extend(trigger cameraTrigger) {
	if trigger.lastAt.After(s.lastMotionAt) {
		s.lastMotionAt = trigger.lastAt
	}
}

// quietGap is how long activity may pause within one event.
func (s *eventSession) quietGap() time.Duration {
	return max(time.Duration(s.cfg.MotionCooldownSeconds)*time.Second, 3*time.Second)
}

func (s *eventSession) closeIfOver(now time.Time, active bool) {
	if s.eventID != 0 && !s.detector.eventExists(s.eventID) {
		// Deleted by the user or by cleanup; ongoing motion needs a new event.
		s.eventID = 0
	}
	if s.eventID != 0 && (!active && now.Sub(s.lastMotionAt) > s.quietGap() || now.Sub(s.startedAt) > maxEventDuration) {
		s.finish()
	}
}

func (s *eventSession) open(frame eventFrame, now time.Time) error {
	masked, storable, err := s.prepare(frame.jpeg, now)
	if err != nil {
		return err
	}
	source, startedAt := "motion", now
	if !frame.moving {
		source = "onvif"
		if !s.wantedAt.IsZero() {
			startedAt = s.wantedAt
		}
	}
	picture := masked
	if !storable {
		picture = nil
	}
	eventID, detectorEnabled := s.detector.recordEventWithSource(picture, frame.score, startedAt, frame.width, frame.height, source)
	if !storable {
		s.detector.withholdPicture(eventID)
	}
	if s.detector.view.IsMoving(now) {
		s.detector.change(eventID, func(saved *savedMotionEvent) { saved.event.ViewMoving = true })
	}
	s.begin(eventID, startedAt)
	s.updateLabels()
	if !detectorEnabled {
		return nil
	}
	s.pending = masked
	if source == "motion" && !s.cameraDecides(now) {
		s.detectPending(now)
	} else {
		s.decidePending(now)
	}
	return nil
}

func (s *eventSession) begin(eventID int64, now time.Time) {
	s.eventID, s.startedAt = eventID, now
	if s.lastMotionAt.Before(now) {
		s.lastMotionAt = now
	}
	s.burstRemaining = 0
	s.recheckEvery = max(time.Duration(s.cfg.MotionCooldownSeconds)*time.Second, minRecheckInterval)
	s.recheckAt = now.Add(s.recheckEvery)
	s.wantedAt, s.pending, s.skipped = time.Time{}, nil, false
}

// decidePending settles whether the local detector has to look at the event.
func (s *eventSession) decidePending(now time.Time) {
	if s.pending == nil {
		return
	}
	switch {
	case s.cameraDecides(now):
		s.pending, s.skipped = nil, true
		s.detector.skipDetection(s.eventID)
	case hasObject(s.labels()) || now.Sub(s.startedAt) >= labelWait:
		s.detectPending(now)
	}
}

func (s *eventSession) detectPending(now time.Time) {
	s.detector.schedulePersonDetection(s.eventID, s.pending, s.box, false)
	s.pending = nil
	s.burstRemaining = s.cfg.MotionBurstFrames - 1
	s.burstUntil = now.Add(time.Duration(s.cfg.MotionBurstWindowMs) * time.Millisecond)
}

func (s *eventSession) labels() []nativeLabel {
	return s.detector.signals.LabelsSince(s.startedAt.Add(-labelLead))
}

func (s *eventSession) cameraDecides(now time.Time) bool {
	return s.detector.signals.CameraDecides(s.labels(), now)
}

func (s *eventSession) updateLabels() {
	s.detector.setNativeLabels(s.eventID, s.labels())
}

func hasObject(labels []nativeLabel) bool {
	for _, label := range labels {
		if label.Label.isObject() {
			return true
		}
	}
	return false
}

// examine runs detection again on an open event when a burst frame or a repeat
// check is due.
func (s *eventSession) examine(frame eventFrame, now time.Time) error {
	s.updateLabels()
	if s.pending != nil {
		s.decidePending(now)
		return nil
	}
	decided := s.cameraDecides(now)
	switch {
	case decided:
		s.burstRemaining = 0
		return nil
	case s.skipped:
		// Something arrived that the camera may not settle alone.
		s.skipped = false
		masked, _, err := s.prepare(frame.jpeg, now)
		if err != nil {
			return err
		}
		s.pending = masked
		s.detectPending(now)
	case s.burstRemaining > 0 && now.Before(s.burstUntil):
		s.burstRemaining--
		if s.detector.eventDetected(s.eventID) {
			s.burstRemaining = 0
			return nil
		}
		return s.detectAgain(frame.jpeg, now)
	case frame.moving && !now.Before(s.recheckAt):
		s.recheckEvery = min(2*s.recheckEvery, maxRecheckInterval)
		s.recheckAt = now.Add(s.recheckEvery)
		return s.detectAgain(frame.jpeg, now)
	}
	return nil
}

func (s *eventSession) detectAgain(frame []byte, now time.Time) error {
	masked, _, err := s.prepare(frame, now)
	if err != nil {
		return err
	}
	s.detector.schedulePersonDetection(s.eventID, masked, s.box, true)
	return nil
}

// prepare masks a frame. Masks fit the normal view only: in any other view the
// frame must not be stored, and the event keeps no picture from then on.
func (s *eventSession) prepare(frame []byte, now time.Time) (masked []byte, storable bool, err error) {
	if len(s.cfg.IgnoreRegions) == 0 {
		return frame, true, nil
	}
	if !s.detector.view.IsNormal(now) {
		if s.eventID != 0 {
			s.detector.withholdPicture(s.eventID)
		}
		return frame, false, nil
	}
	masked, err = applyPrivacyMasks(frame, s.cfg.IgnoreRegions)
	return masked, true, err
}

func (s *eventSession) finish() {
	if s.eventID == 0 {
		return
	}
	if s.pending != nil {
		s.detectPending(s.lastMotionAt)
	}
	s.detector.setNativeLabels(s.eventID, s.labels())
	s.detector.finishEvent(s.eventID, s.lastMotionAt)
	s.eventID = 0
	s.burstRemaining = 0
	s.pending = nil
}
