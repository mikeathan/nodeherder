package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// sessionTest drives the sampler with a controlled clock and a fake detector.
type sessionTest struct {
	*testing.T
	detector *motionDetector
	sampler  *motionSampler
	calls    *atomic.Int32
	now      time.Time
}

func newSessionTest(t *testing.T, cfg Config, signals *cameraSignals, now time.Time) *sessionTest {
	t.Helper()
	calls := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"imageWidth":320,"imageHeight":180,"detections":[]}`))
	}))
	t.Cleanup(server.Close)
	cfg.DetectorURL = server.URL
	detector := newTestMotionDetector(cfg)
	detector.signals = signals
	return &sessionTest{t, detector, newMotionSampler(detector, detector.cfg), calls, now}
}

// frame samples one picture and waits until its detection has finished.
func (s *sessionTest) frame(position int) {
	s.Helper()
	if err := s.sampler.sample(sceneJPEG(s.T, position), s.now); err != nil {
		s.Fatal(err)
	}
	waitFor(s.T, "detection", func() bool { return len(s.detector.detectQueue) == 0 })
}

func (s *sessionTest) after(d time.Duration) { s.now = s.now.Add(d) }

func (s *sessionTest) only() motionEvent {
	s.Helper()
	events := s.detector.Events()
	if len(events) != 1 {
		s.Fatalf("got %d events, want 1", len(events))
	}
	return events[0]
}

func TestCameraReportIsOneEvent(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now)
	s := newSessionTest(t, Config{}, signals, now)
	s.frame(-1)
	if len(s.detector.Events()) != 0 {
		t.Fatal("a quiet camera must not start an event")
	}
	for range 5 {
		s.after(time.Second)
		report(signals, s.now, signalMotion)
		s.frame(-1)
	}
	if event := s.only(); event.Source != "onvif" || event.EndTime != nil {
		t.Fatalf("got %+v", event)
	}
	last := s.now
	s.after(20 * time.Second)
	s.sampler.session.tick(s.now)
	if event := s.only(); event.EndTime == nil || !event.EndTime.Equal(last.UTC()) {
		t.Fatalf("event must end with the last report: %+v", event.EndTime)
	}
	if s.calls.Load() == 0 {
		t.Fatal("motion alone must be checked locally")
	}
}

func TestTrustedLabelNeedsNoLocalDetection(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now, signalMotion, signalPerson)
	trust(t, signals, signalPerson)
	s := newSessionTest(t, Config{}, signals, now)
	for range 40 {
		report(signals, s.now, signalMotion, signalPerson)
		s.frame(-1)
		s.after(time.Second)
	}
	event := s.only()
	if s.calls.Load() != 0 || event.Person.Status != "skipped" || event.Person.Detected {
		t.Fatalf("%d local checks, person %+v", s.calls.Load(), event.Person)
	}
	if len(event.Native) != 1 || event.Native[0].Label != signalPerson || event.Native[0].Rule != "rule" {
		t.Fatalf("got labels %+v", event.Native)
	}
	// The subscription ends while the person is still there.
	signals.Disconnected("lost")
	s.frame(-1)
	if s.calls.Load() != 1 {
		t.Fatalf("%d local checks after the fallback, want 1", s.calls.Load())
	}
}

func TestUntrustedLabelIsCheckedLocally(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now, signalPerson)
	s := newSessionTest(t, Config{}, signals, now)
	s.frame(-1)
	if event := s.only(); s.calls.Load() != 1 || event.Person.Status != "done" || len(event.Native) != 1 {
		t.Fatalf("%d checks, event %+v", s.calls.Load(), event)
	}
}

func TestUntrustedLabelBesideTrustedOneIsChecked(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now, signalPerson)
	trust(t, signals, signalPerson)
	s := newSessionTest(t, Config{}, signals, now)
	s.frame(-1)
	s.after(time.Second)
	report(signals, s.now, signalPerson, signalPet)
	s.frame(-1)
	if s.calls.Load() != 1 {
		t.Fatalf("%d checks, want one for the pet", s.calls.Load())
	}
}

func TestMotionWaitsShortlyForALabel(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now, signalPerson)
	trust(t, signals, signalPerson)
	s := newSessionTest(t, Config{}, signals, now.Add(time.Minute))
	report(signals, s.now, signalMotion)
	s.frame(-1)
	if s.calls.Load() != 0 {
		t.Fatal("detection must wait for the label")
	}
	s.after(600 * time.Millisecond)
	report(signals, s.now, signalPerson)
	s.sampler.session.tick(s.now)
	if event := s.only(); event.Person.Status != "skipped" {
		t.Fatalf("got %+v", event.Person)
	}

	// Without a label the lab looks itself.
	other := newSessionTest(t, Config{}, connectedSignals(modeONVIF, now, signalMotion), now)
	other.frame(-1)
	other.after(labelWait)
	other.sampler.session.tick(other.now)
	waitFor(t, "detection", func() bool { return other.only().Person.Status == "done" })
}

func TestCameraEventSurvivesAMissingPicture(t *testing.T) {
	now := time.Now()
	s := newSessionTest(t, Config{}, connectedSignals(modeONVIF, now, signalPerson), now)
	s.sampler.session.tick(s.now)
	if !s.sampler.session.needsFrames() || len(s.detector.Events()) != 0 {
		t.Fatal("the event must first wait for a picture")
	}
	s.after(pictureWait + time.Second)
	s.sampler.session.tick(s.now)
	if event := s.only(); event.PictureError == "" || !event.Time.Equal(now.UTC()) || len(event.Native) != 1 {
		t.Fatalf("got %+v", event)
	}
	s.frame(-1)
	if s.calls.Load() != 1 {
		t.Fatal("a late picture must still be checked")
	}
}

func TestShadowModeChangesNoEvents(t *testing.T) {
	now := time.Now()
	run := func(signals *cameraSignals) []motionEvent {
		s := newSessionTest(t, Config{}, signals, now)
		for i := range 30 {
			report(signals, s.now, signalMotion, signalPerson, signalLineCross)
			position := -1
			if i > 5 && i < 12 {
				position = 40 * (i % 3)
			}
			s.frame(position)
			s.after(time.Second)
		}
		s.sampler.session.finish()
		return s.detector.Events()
	}
	pixel, shadow := run(newCameraSignals("", modePixel, nil)), run(connectedSignals(modeShadow, now))
	if len(pixel) == 0 || len(pixel) != len(shadow) {
		t.Fatalf("pixel %d events, shadow %d", len(pixel), len(shadow))
	}
	for i := range pixel {
		if pixel[i].Source != shadow[i].Source || !pixel[i].Time.Equal(shadow[i].Time) || !pixel[i].EndTime.Equal(*shadow[i].EndTime) || len(shadow[i].Native) != 0 {
			t.Fatalf("event %d differs: %+v and %+v", i, pixel[i], shadow[i])
		}
	}
}

func TestTurningCameraIsNotAnEvent(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now)
	s := newSessionTest(t, Config{}, signals, now)
	s.detector.view = newCameraView("", func() bool { return true }, func() bool { return false })
	s.detector.view.MoveSent(now, time.Second, nil)
	report(signals, now, signalMotion, signalLineCross, signalTamper)
	s.frame(-1)
	if len(s.detector.Events()) != 0 {
		t.Fatal("the camera's own movement started an event")
	}
	report(signals, now, signalPerson)
	s.frame(-1)
	if !s.only().ViewMoving {
		t.Fatal("the event must say that the view was moving")
	}
}

func TestShortSignalIsOneEvent(t *testing.T) {
	now := time.Now()
	for name, late := range map[string]time.Duration{"picture arrives": time.Second, "no picture": pictureWait + time.Second} {
		signals := connectedSignals(modeONVIF, now)
		s := newSessionTest(t, Config{}, signals, now)
		// Both reports arrive before the lab looks.
		signals.Apply([]cameraSignal{{Kind: signalMotion, Active: true}}, nil, now)
		signals.Apply([]cameraSignal{{Kind: signalMotion}}, nil, now)
		s.sampler.session.tick(s.now)
		s.after(late)
		s.sampler.session.tick(s.now)
		s.frame(-1)
		s.after(20 * time.Second)
		s.sampler.session.tick(s.now)
		s.frame(-1)
		if event := s.only(); event.EndTime == nil || event.EndTime.Before(event.Time) || (event.PictureError != "") != (late > pictureWait) {
			t.Errorf("%s: got %+v", name, event)
		}
	}
}

func TestPicturesNeedTheNormalViewWhenMasked(t *testing.T) {
	now := time.Now()
	turning := func() bool { return true }
	still := func() bool { return false }
	for name, test := range map[string]struct {
		masks  []regionRect
		normal bool
		want   bool
	}{
		"masked, normal view": {[]regionRect{{X2: 0.2, Y2: 0.2}}, true, true},
		"masked, other view":  {[]regionRect{{X2: 0.2, Y2: 0.2}}, false, false},
		"no masks":            {nil, false, true},
	} {
		s := newSessionTest(t, Config{IgnoreRegions: test.masks, StoreEventSnapshots: true}, connectedSignals(modeONVIF, now, signalPerson), now)
		s.detector.view = newCameraView("", turning, still)
		if test.normal {
			if err := s.detector.view.Confirm(viewPosition{}, now); err != nil {
				t.Fatal(err)
			}
		}
		s.frame(-1)
		event := s.only()
		if _, stored := s.detector.Snapshot(event.ID); stored != test.want || stored == (event.PictureError != "") {
			t.Errorf("%s: stored=%v error=%q", name, stored, event.PictureError)
		}
	}
}
