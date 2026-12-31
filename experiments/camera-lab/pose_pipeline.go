package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

var errCameraFramesUnavailable = errors.New("camera frames unavailable")

// poseSample is one asynchronous pose inference result shared by every
// subscriber. Err is set for inference/camera failures instead of closing
// subscriber channels, which keeps reconnecting camera streams simple.
type poseSample struct {
	Time     time.Time
	Frame    []byte // the analyzed JPEG; shared, do not modify
	Response poseResponse
	Err      error
}

// poseDemand is the sampling a consumer needs. The gateway runs at the highest
// rate any current subscriber asks for.
type poseDemand struct {
	ActiveFPS float64 // while the person moves
	QuietFPS  float64 // while the person holds still
	Always    bool    // never slow down (exercise sessions)
}

const (
	// poseStillAfter is how long landmarks must hold still before slowing down.
	poseStillAfter = 3 * time.Second
	// poseMoveDistance is the normalized landmark travel that counts as movement.
	poseMoveDistance = 0.015
	// Empty-scene rechecks: slow while motion detection vouches for the room.
	poseEmptyInterval      = time.Second
	poseEmptyQuietInterval = 2 * time.Second
	sceneQuietAfter        = 5 * time.Second
	// A damaged frame fails alone; only a lasting failure concerns subscribers.
	poseRetryInterval = 100 * time.Millisecond
	poseFailureGrace  = 3 * time.Second
)

// poseStats summarizes pose tracking for the log.
type poseStats struct {
	samples, lost, failed int
	inferenceMs           float64
	lastError             string
}

func (s *poseStats) String() string {
	text := fmt.Sprintf("samples=%d lost=%d failed=%d avgInference=%.0fms", s.samples, s.lost, s.failed, s.inferenceMs/float64(max(1, s.samples)))
	if s.lastError != "" {
		text += fmt.Sprintf(" lastError=%q", s.lastError)
	}
	return text
}

// poseGateway owns the single MediaPipe /pose stream so exercise, posture,
// gesture and rest consumers share one camera subscription and one inference
// per sample rather than multiplying CPU usage per feature.
type poseGateway struct {
	cfg         Config
	live        *liveManager
	activity    *sceneActivity
	client      *http.Client
	detectorURL string
	stats       *inferenceStats

	mu      sync.Mutex
	subs    map[chan poseSample]poseDemand
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func newPoseGateway(cfg Config, live *liveManager, activity *sceneActivity) *poseGateway {
	return &poseGateway{
		cfg:         cfg,
		live:        live,
		activity:    activity,
		client:      &http.Client{Timeout: 10 * time.Second},
		detectorURL: strings.TrimRight(cfg.DetectorURL, "/"),
		subs:        map[chan poseSample]poseDemand{},
	}
}

func clampPoseFPS(fps, fallback int) int {
	if fps < 1 {
		fps = fallback
	}
	return min(fps, 10)
}

// posePace decides when the next inference is due from what the last one saw.
type posePace struct {
	misses      int
	previous    []poseLandmark
	lastMovedAt time.Time
}

func (p *posePace) observe(response poseResponse, now time.Time) {
	if !response.PoseDetected || len(response.Landmarks) < 33 {
		p.misses++
		p.previous = nil
		return
	}
	if p.previous == nil || poseMoved(p.previous, response.Landmarks) {
		p.lastMovedAt = now
		p.previous = response.Landmarks
	}
	p.misses = 0
}

// interval returns the delay before the next inference. sceneQuiet means motion
// detection is running and has seen nothing recently.
func (p *posePace) interval(demand poseDemand, now time.Time, sceneQuiet bool) time.Duration {
	perSecond := func(fps float64) time.Duration { return time.Duration(float64(time.Second) / max(fps, 0.1)) }
	active := perSecond(demand.ActiveFPS)
	switch {
	case p.misses >= 2 && demand.Always:
		return max(active, 500*time.Millisecond)
	case p.misses >= 2 && sceneQuiet:
		return poseEmptyQuietInterval
	case p.misses >= 2:
		return max(active, poseEmptyInterval)
	case p.misses == 0 && !demand.Always && now.Sub(p.lastMovedAt) >= poseStillAfter:
		return max(active, perSecond(demand.QuietFPS))
	}
	return active
}

// wakeInterval is the longest wait that new motion allows: the active pace for
// a person, but still the empty-scene limit while nobody has been found.
func (p *posePace) wakeInterval(demand poseDemand) time.Duration {
	active := time.Duration(float64(time.Second) / max(demand.ActiveFPS, 0.1))
	switch {
	case p.misses >= 2 && demand.Always:
		return max(active, 500*time.Millisecond)
	case p.misses >= 2:
		return max(active, poseEmptyInterval)
	}
	return active
}

// poseFrameInterval requests frames only slightly faster than they are analyzed,
// so an idle pipeline neither copies frames nor keeps the camera reader awake.
func poseFrameInterval(sampling time.Duration) time.Duration {
	return min(max(sampling/2, 100*time.Millisecond), time.Second)
}

// poseMoved compares head, shoulders, elbows, wrists and hips. The reference is
// kept until movement is seen, so slow drift adds up and is not missed.
func poseMoved(previous, current []poseLandmark) bool {
	for _, index := range []int{0, 11, 12, 13, 14, 15, 16, 23, 24} {
		a, b := previous[index], current[index]
		if min(a.Visibility, b.Visibility) >= 0.5 && math.Hypot(a.X-b.X, a.Y-b.Y) > poseMoveDistance {
			return true
		}
	}
	return false
}

// demand merges what all subscribers need.
func (g *poseGateway) demand() poseDemand {
	g.mu.Lock()
	defer g.mu.Unlock()
	merged := poseDemand{}
	for _, demand := range g.subs {
		merged.ActiveFPS = max(merged.ActiveFPS, demand.ActiveFPS)
		merged.QuietFPS = max(merged.QuietFPS, demand.QuietFPS)
		merged.Always = merged.Always || demand.Always
	}
	return merged
}

func (g *poseGateway) subscribe(demand poseDemand) (<-chan poseSample, func()) {
	ch := make(chan poseSample, 1)
	g.mu.Lock()
	g.subs[ch] = demand
	if !g.running {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		g.running = true
		g.cancel = cancel
		g.done = done
		path := g.cfg.MotionStreamPath
		go g.run(ctx, done, path)
	}
	g.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			var waitDone chan struct{}
			g.mu.Lock()
			delete(g.subs, ch)
			if len(g.subs) == 0 && g.running {
				g.running = false
				if g.cancel != nil {
					g.cancel()
					g.cancel = nil
				}
				waitDone = g.done
				g.done = nil
			}
			g.mu.Unlock()
			if waitDone != nil {
				select {
				case <-waitDone:
				case <-time.After(2 * time.Second):
				}
			}
		})
	}
	return ch, unsubscribe
}

func (g *poseGateway) run(ctx context.Context, done chan struct{}, path string) {
	defer close(done)
	defer g.clearRun(done)
	frames, unsubscribe := g.live.subscribe(path, poseFrameInterval(0))
	defer unsubscribe()
	wake, releaseWake := g.activity.Wake()
	defer releaseWake()
	timer := time.NewTimer(0)
	defer timer.Stop()
	pace := &posePace{}
	interval := time.Duration(0)
	sampledAt := time.Time{}
	lastFrameAt := time.Now()
	var failingSince time.Time
	stats := &poseStats{}
	report := newReportSchedule(time.Now())
	var latest []byte
	for {
		select {
		case <-ctx.Done():
			return
		case frame := <-frames:
			latest = frame
			lastFrameAt = time.Now()
			continue
		case <-wake:
			// Motion ends a slow recheck early, without exceeding the pace limits.
			// A failing analyzer or a lost picture keeps its backoff.
			demand := g.demand()
			if !failingSince.IsZero() || time.Since(lastFrameAt) > 10*time.Second || demand.ActiveFPS <= 0 {
				continue
			}
			if next := pace.wakeInterval(demand); interval > next {
				interval = next
				latest = nil // do not spend the next look on a frame from before the motion
				g.live.setInterval(path, frames, poseFrameInterval(interval), time.Now())
				timer.Reset(max(0, time.Until(sampledAt.Add(interval))))
			}
			continue
		case <-timer.C:
		}
		now := time.Now()
		if now.Sub(lastFrameAt) > 10*time.Second {
			latest = nil
			interval = time.Second
			g.broadcast(poseSample{Time: now, Err: errCameraFramesUnavailable})
			timer.Reset(interval)
			continue
		}
		if latest == nil {
			timer.Reset(50 * time.Millisecond)
			continue
		}
		frame := latest
		latest = nil
		g.stats.add(inferencePose)
		response, err := requestPose(ctx, g.client, g.detectorURL, frame)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failingSince = time.Time{}
			stats.samples++
			stats.inferenceMs += response.InferenceMs
			if !response.PoseDetected {
				stats.lost++
			}
			pace.observe(response, now)
			interval = pace.interval(g.demand(), now, g.activity.Quiet(now, sceneQuietAfter))
		} else {
			stats.failed++
			stats.lastError = err.Error()
			if failingSince.IsZero() {
				failingSince = now
			}
			interval = poseRetryInterval
			if now.Sub(failingSince) >= poseFailureGrace {
				// Give a failing or restarting analyzer room to recover.
				interval = time.Second
			}
		}
		if err == nil || now.Sub(failingSince) >= poseFailureGrace {
			g.broadcast(poseSample{Time: now, Frame: frame, Response: response, Err: err})
		}
		if report.due(now) {
			log.Printf("pose: health %s", stats)
			*stats = poseStats{}
		}
		sampledAt = now
		g.live.setInterval(path, frames, poseFrameInterval(interval), now)
		// Measure from the sample start so inference time does not lower the rate.
		timer.Reset(max(0, time.Until(now.Add(interval))))
	}
}

func (g *poseGateway) clearRun(done chan struct{}) {
	g.mu.Lock()
	if g.done == done {
		g.running = false
		g.cancel = nil
		g.done = nil
	}
	g.mu.Unlock()
}

func (g *poseGateway) broadcast(sample poseSample) {
	g.mu.Lock()
	subs := make([]chan poseSample, 0, len(g.subs))
	for ch := range g.subs {
		subs = append(subs, ch)
	}
	g.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- sample:
		default:
			// Keep only the freshest sample for slow consumers.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- sample:
			default:
			}
		}
	}
}

func requestPose(ctx context.Context, client *http.Client, detectorURL string, image []byte) (poseResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(detectorURL, "/")+"/pose", bytes.NewReader(image))
	if err != nil {
		return poseResponse{}, err
	}
	req.Header.Set("Content-Type", "image/jpeg")
	resp, err := client.Do(req)
	if err != nil {
		return poseResponse{}, errors.New("pose analyzer unreachable")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return poseResponse{}, errors.New("pose response read failed")
	}
	if resp.StatusCode != http.StatusOK {
		message := fmt.Sprintf("pose analyzer returned HTTP %d", resp.StatusCode)
		var errorBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &errorBody) == nil && errorBody.Error != "" {
			message += ": " + errorBody.Error
		}
		return poseResponse{}, errors.New(redactSecrets(message))
	}
	var parsed poseResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return poseResponse{}, errors.New("pose analyzer returned invalid JSON")
	}
	return parsed, nil
}
