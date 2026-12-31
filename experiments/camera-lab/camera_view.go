package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"sync"
	"time"
)

// Where the camera looks compared with the normal view, for which privacy
// masks, zones and the posture calibration were made.
const (
	viewNormal  = "normal"
	viewAway    = "away"
	viewMoving  = "moving"
	viewUnknown = "unknown"
)

const (
	viewSettle        = 3 * time.Second
	viewTolerance     = 0.02 // of the ONVIF range -1..1
	trackingFreshness = 5 * time.Second
)

type viewPosition struct {
	Pan  float64 `json:"pan"`
	Tilt float64 `json:"tilt"`
}

func (p viewPosition) near(other viewPosition) bool {
	return math.Abs(p.Pan-other.Pan) <= viewTolerance && math.Abs(p.Tilt-other.Tilt) <= viewTolerance
}

// cameraView knows whether the camera shows its normal view. It guards nothing
// while the camera cannot be moved by the lab or by itself.
type cameraView struct {
	path     string // empty keeps the normal view in memory only
	guarded  func() bool
	tracking func() bool

	mu          sync.Mutex
	normal      *viewPosition
	last        *viewPosition
	readAt      time.Time
	movingUntil time.Time
	// expectMove is set after a move until the position changes. A camera that
	// never reports a new position must not look as if it had stayed in place.
	expectMove bool
	target     *viewPosition // where the camera was sent, when known
	revision   int           // counts confirmations of the normal view
}

// Revision changes whenever a normal view is confirmed, so that what was learned
// from the earlier picture can be dropped. It is 0 for a nil view.
func (v *cameraView) Revision() int {
	if v == nil {
		return 0
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.revision
}

func newCameraView(path string, guarded, tracking func() bool) *cameraView {
	v := &cameraView{path: path, guarded: guarded, tracking: tracking}
	if path == "" {
		return v
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return v
	}
	var normal viewPosition
	if err == nil {
		err = json.Unmarshal(data, &normal)
	}
	if err != nil {
		log.Printf("view: saved normal view ignored: %s", err)
		return v
	}
	v.normal = &normal
	return v
}

// State returns where the camera looks.
func (v *cameraView) State(now time.Time) string {
	if v == nil || !v.guarded() {
		return viewNormal
	}
	tracking := v.tracking()
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case now.Before(v.movingUntil):
		return viewMoving
	case v.last == nil || v.normal == nil || v.expectMove:
		return viewUnknown
	case tracking && now.Sub(v.readAt) > trackingFreshness:
		return viewUnknown
	case v.last.near(*v.normal):
		return viewNormal
	}
	return viewAway
}

// IsNormal reports whether masks, zones and calibration fit the picture.
func (v *cameraView) IsNormal(now time.Time) bool { return v.State(now) == viewNormal }

// Guarded reports whether the view is being checked at all.
func (v *cameraView) Guarded() bool { return v != nil && v.guarded() }

// IsMoving reports whether the picture changes because the camera turns.
func (v *cameraView) IsMoving(now time.Time) bool { return v.State(now) == viewMoving }

// MoveSent must be called before a move is sent, so that no picture of the
// new view is taken for the normal one. target may be nil.
func (v *cameraView) MoveSent(now time.Time, lasting time.Duration, target *viewPosition) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.movingUntil = now.Add(lasting + viewSettle)
	v.expectMove, v.target = true, target
}

// Stopping records that a move is being ended.
func (v *cameraView) Stopping(now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.movingUntil = now.Add(viewSettle)
}

// SceneChanged records that the whole picture changed, which may be a move that
// the lab did not start.
func (v *cameraView) SceneChanged(now time.Time) {
	if v == nil || !v.guarded() {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.movingUntil = now.Add(viewSettle)
}

// Read records the position reported by the camera.
func (v *cameraView) Read(position viewPosition, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.last != nil && !v.last.near(position) {
		v.movingUntil = now.Add(viewSettle)
		v.expectMove = false
	}
	if v.target != nil && v.target.near(position) {
		v.expectMove = false // it may have been there already
	}
	v.last, v.readAt = &position, now
}

// Position returns the last reported position.
func (v *cameraView) Position() *viewPosition {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.last == nil {
		return nil
	}
	position := *v.last
	return &position
}

// HasNormal reports whether the user has confirmed a normal view.
func (v *cameraView) HasNormal() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.normal != nil
}

// Confirm makes the given position the normal view.
func (v *cameraView) Confirm(position viewPosition, now time.Time) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if now.Before(v.movingUntil) {
		return errors.New("wait until the camera stands still")
	}
	if v.path != "" {
		data, err := json.Marshal(position)
		if err != nil {
			return err
		}
		if err := writeFileAtomic(v.path, append(data, '\n')); err != nil {
			return fmt.Errorf("save normal view: %w", err)
		}
	}
	v.normal, v.last, v.readAt = &position, &position, now
	v.expectMove, v.target = false, nil
	v.revision++
	return nil
}
