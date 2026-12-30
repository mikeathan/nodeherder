package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// maxOtherBaselines allows sitting and standing in each of the four views.
const maxOtherBaselines = 7

// String names the baseline in the logs.
func (b *postureBaseline) String() string {
	if b == nil {
		return "nothing saved"
	}
	kind := "saved"
	if b.Auto {
		kind = "auto"
	}
	return fmt.Sprintf("%s %s %s shoulderY=%.2f torsoLength=%.3f shoulder=%.0f° torso=%.0f° head=%.0f°",
		kind, b.Position, b.View, b.ShoulderMidY, b.TorsoLength, b.ShoulderTiltDeg, b.TorsoLeanDeg, b.HeadTiltDeg)
}

// usable lists the saved postures. Those of earlier versions have no view and are
// left out: their position was guessed and could be wrong.
func (b *postureBaseline) usable() []*postureBaseline {
	if b == nil {
		return nil
	}
	var list []*postureBaseline
	if b.View != "" && b.Position != positionUnclear {
		list = append(list, b)
	}
	for i := range b.Others {
		if other := &b.Others[i]; other.View != "" && other.Position != positionUnclear {
			list = append(list, other)
		}
	}
	return list
}

// baselineFor returns the posture saved for exactly this position and view. An
// unclear position matches nothing.
func baselineFor(saved *postureBaseline, position bodyPosition, view bodyView) *postureBaseline {
	for _, baseline := range saved.usable() {
		if baseline.Position == position && baseline.View == view {
			return baseline
		}
	}
	return nil
}

// addBaseline replaces the posture of the same position and view.
func addBaseline(saved *postureBaseline, added postureBaseline) *postureBaseline {
	added.Others = nil
	for _, old := range saved.usable() {
		if (old.Position != added.Position || old.View != added.View) && len(added.Others) < maxOtherBaselines {
			kept := *old
			kept.Others = nil
			added.Others = append(added.Others, kept)
		}
	}
	return &added
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

type calibrationSample struct {
	reading postureReading
	view    bodyView
}

// baselineFrom takes medians, which single bad frames do not shift, and refuses
// recordings in which the person moved or turned.
func baselineFrom(position bodyPosition, samples []calibrationSample) (postureBaseline, error) {
	views := map[bodyView]int{}
	view := viewFront
	for _, sample := range samples {
		views[sample.view]++
		if views[sample.view] > views[view] {
			view = sample.view
		}
	}
	pick := func(use func(postureReading) (float64, bool)) (float64, bool) {
		var values []float64
		for _, sample := range samples {
			if value, ok := use(sample.reading); ok && sample.view == view {
				values = append(values, value)
			}
		}
		return median(values), len(values) > 0
	}
	torso := func(r postureReading) (float64, bool) { return r.TorsoLeanDeg, !r.HipsHidden }
	lean, seen := pick(torso)
	if len(samples) < 2 || !seen {
		return postureBaseline{}, errors.New("your shoulders and hips were not visible")
	}
	if float64(views[view]) < 0.7*float64(len(samples)) {
		return postureBaseline{}, errors.New("you were turning")
	}
	spread, _ := pick(func(r postureReading) (float64, bool) { return math.Abs(r.TorsoLeanDeg - lean), !r.HipsHidden })
	if spread > 6 {
		return postureBaseline{}, errors.New("you were moving")
	}
	baseline := postureBaseline{Position: position, View: view, Extended: true, HasTorso: true, NeckGapWidth: true, TorsoLeanDeg: round1(lean)}
	always := func(value func(postureReading) float64) float64 {
		result, _ := pick(func(r postureReading) (float64, bool) { return value(r), true })
		return result
	}
	baseline.ShoulderTiltDeg = round1(always(func(r postureReading) float64 { return r.ShoulderTiltDeg }))
	baseline.ShoulderMidY = round3(always(func(r postureReading) float64 { return r.ShoulderMidY }))
	baseline.ShoulderWidth = round3(always(func(r postureReading) float64 { return r.ShoulderWidth }))
	length, _ := pick(func(r postureReading) (float64, bool) { return r.TorsoLength, !r.HipsHidden })
	baseline.TorsoLength = round3(length)
	if width, ok := pick(func(r postureReading) (float64, bool) { return r.ShoulderWidth, !r.HipsHidden }); ok && width > 0 {
		baseline.ShoulderWidth = round3(width)
	}
	baseline.HeadTiltDeg, baseline.HasHead = pick(func(r postureReading) (float64, bool) { return r.HeadTiltDeg, r.HasHead })
	baseline.NeckGap, baseline.HasNeck = pick(func(r postureReading) (float64, bool) { return r.NeckGapW, r.HasNeck })
	if !baseline.HasNeck {
		baseline.NeckGap, baseline.HasNeck = pick(func(r postureReading) (float64, bool) { return r.NeckGap, r.HasNeck })
		baseline.NeckGapWidth = baseline.HasNeck
	}
	baseline.LeanOffset, _ = pick(func(r postureReading) (float64, bool) { return r.LeanOffset, r.HasNeck })
	baseline.EarTiltDeg, baseline.HasEars = pick(func(r postureReading) (float64, bool) { return r.EarTiltDeg, r.HasEars })
	baseline.CVADeg, _ = pick(func(r postureReading) (float64, bool) { return r.CVADeg, r.HasEars })
	return baseline, nil
}

// calibrationMessageTime is how long the page shows the outcome.
const calibrationMessageTime = 30 * time.Second

const (
	calibrationCountdown = "countdown"
	calibrationRecording = "recording"
	calibrationSaved     = "saved"
	calibrationFailed    = "failed"
)

// postureCalibration records one posture after a countdown. The user names the
// position; guessing it would let a wrong guess spoil the saved posture.
// insightManager.mu guards it, and replacing it cancels the recording: later
// steps compare the pointer.
type postureCalibration struct {
	state    string
	position bodyPosition
	message  string
	next     time.Time // when the current step ends
	samples  []calibrationSample
	timer    *time.Timer // runs the next step while busy
	// declared is handed to the position tracker once after saving.
	declared bodyPosition
}

type calibrationStatus struct {
	State       string       `json:"state"`
	Position    bodyPosition `json:"position,omitempty"`
	SecondsLeft int          `json:"secondsLeft,omitempty"`
	Message     string       `json:"message,omitempty"`
}

func (c *postureCalibration) busy() bool {
	return c.state == calibrationCountdown || c.state == calibrationRecording
}

func (c *postureCalibration) status(now time.Time) *calibrationStatus {
	if c.state == "" || !c.busy() && now.Sub(c.next) > calibrationMessageTime {
		return nil
	}
	status := &calibrationStatus{State: c.state, Position: c.position, Message: c.message}
	if c.busy() {
		status.SecondsLeft = max(1, int(math.Ceil(c.next.Sub(now).Seconds())))
	}
	return status
}

// startCalibration runs the countdown and the recording in the background and
// then hands the posture to save. save must check wanted where it stores the
// posture, because a reset may come first.
func (m *insightManager) startCalibration(position bodyPosition, save func(baseline postureBaseline, wanted func() bool) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return errors.New("start the vision stack first")
	}
	if m.calibration.busy() {
		return errors.New("already recording a posture")
	}
	calibration := &postureCalibration{state: calibrationCountdown, position: position, next: time.Now().Add(m.calibrationWait)}
	m.calibration = calibration
	m.notifyLocked()
	calibration.timer = time.AfterFunc(m.calibrationWait, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.calibration != calibration {
			return
		}
		calibration.state = calibrationRecording
		calibration.next = time.Now().Add(m.calibrationTime)
		calibration.timer = time.AfterFunc(m.calibrationTime, func() { m.finishCalibration(calibration, save) })
		m.notifyLocked()
	})
	return nil
}

func (m *insightManager) recordCalibration(reading postureReading, view bodyView) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calibration.state == calibrationRecording && reading.Valid {
		m.calibration.samples = append(m.calibration.samples, calibrationSample{reading, view})
	}
}

func (m *insightManager) finishCalibration(calibration *postureCalibration, save func(postureBaseline, func() bool) error) {
	wanted := func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.calibration == calibration
	}
	m.mu.Lock()
	position, samples := calibration.position, slices.Clone(calibration.samples)
	m.mu.Unlock()
	baseline, err := baselineFrom(position, samples)
	if err == nil {
		err = save(baseline, wanted)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calibration != calibration {
		return
	}
	if err != nil {
		m.calibration = &postureCalibration{state: calibrationFailed, position: position, next: time.Now(), message: "Not saved: " + err.Error() + ". Try again."}
		log.Printf("insights: %s posture not saved: %v (samples=%d)", position, err, len(samples))
	} else {
		m.calibration = &postureCalibration{state: calibrationSaved, position: position, declared: position, next: time.Now(),
			message: fmt.Sprintf("Saved your %s posture (%s).", position, baseline.View.words())}
		log.Printf("insights: saved posture %s (samples=%d)", &baseline, len(samples))
	}
	m.notifyLocked()
}

// takeDeclared returns the position the user has just recorded, once.
func (m *insightManager) takeDeclared() bodyPosition {
	m.mu.Lock()
	defer m.mu.Unlock()
	declared := m.calibration.declared
	m.calibration.declared = positionUnclear
	return declared
}

// cancelCalibration drops a running recording and what a finished one left over.
func (m *insightManager) cancelCalibration() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calibration.timer != nil {
		m.calibration.timer.Stop()
	}
	m.calibration = &postureCalibration{}
	m.notifyLocked()
}

func (a *App) handleInsightsCalibrate(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	if !a.configSnapshot().InsightPostureEnabled {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "turn on Posture first"})
		return
	}
	position := bodyPosition(strings.TrimSpace(r.URL.Query().Get("position")))
	if position != positionSitting && position != positionStanding {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "position must be sitting or standing"})
		return
	}
	if !a.view.IsNormal(time.Now()) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "turn the camera to its normal view first"})
		return
	}
	err := a.insights.startCalibration(position, func(baseline postureBaseline, wanted func() bool) error {
		now := time.Now().UTC()
		baseline.CalibratedAt = &now
		_, err := a.updatePostureBaseline(func(saved *postureBaseline) *postureBaseline {
			if !wanted() {
				return saved
			}
			return addBaseline(saved, baseline)
		})
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, a.insights.Status())
}

// handleInsightsCalibrateReset forgets all saved postures.
func (a *App) handleInsightsCalibrateReset(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	a.insights.cancelCalibration()
	a.insights.autoPosture.reset()
	a.insights.positionRefs.reset()
	if _, err := a.setPostureBaseline(nil); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("insights: saved postures cleared")
	writeJSON(w, http.StatusOK, a.insights.Status())
}
