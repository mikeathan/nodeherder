package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	Response poseResponse
	Err      error
}

// poseGateway owns the single MediaPipe /pose stream so exercise, posture,
// gesture and rest consumers share one camera subscription and one inference
// per sample rather than multiplying CPU usage per feature.
type poseGateway struct {
	cfg         Config
	live        *liveManager
	client      *http.Client
	detectorURL string
	fps         int

	mu      sync.Mutex
	subs    map[chan poseSample]struct{}
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func newPoseGateway(cfg Config, live *liveManager) *poseGateway {
	fps := cfg.ExerciseFPS
	if cfg.InsightFPS > fps {
		fps = cfg.InsightFPS
	}
	if fps < 1 {
		fps = 6
	}
	if fps > 10 {
		fps = 10
	}
	return &poseGateway{
		cfg:         cfg,
		live:        live,
		client:      &http.Client{Timeout: 10 * time.Second},
		detectorURL: strings.TrimRight(cfg.DetectorURL, "/"),
		fps:         fps,
		subs:        map[chan poseSample]struct{}{},
	}
}

func (g *poseGateway) subscribe() (<-chan poseSample, func()) {
	ch := make(chan poseSample, 1)
	g.mu.Lock()
	g.subs[ch] = struct{}{}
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
	frames, unsubscribe := g.live.subscribe(path)
	defer unsubscribe()
	activeInterval := time.Second / time.Duration(g.fps)
	idleInterval := time.Second
	interval := activeInterval
	timer := time.NewTimer(interval)
	defer timer.Stop()
	resetTimer := func(duration time.Duration) {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(duration)
	}
	idleMisses := 0
	started := time.Now()
	var latest []byte
	var lastFrameAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-frames:
			if !ok {
				g.broadcast(poseSample{Time: time.Now(), Err: errors.New("camera stream unavailable")})
				return
			}
			latest = frame
			lastFrameAt = time.Now()
		case <-timer.C:
			now := time.Now()
			if (lastFrameAt.IsZero() && now.Sub(started) > 10*time.Second) ||
				(!lastFrameAt.IsZero() && now.Sub(lastFrameAt) > 10*time.Second) {
				latest = nil
				interval = idleInterval
				g.broadcast(poseSample{Time: now, Err: errCameraFramesUnavailable})
				resetTimer(interval)
				continue
			}
			if latest == nil {
				resetTimer(interval)
				continue
			}
			frame := latest
			latest = nil
			response, err := requestPose(ctx, g.client, g.detectorURL, frame)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				if response.PoseDetected {
					idleMisses = 0
					interval = activeInterval
				} else {
					idleMisses++
					// Once the room is empty, back off pose inference to 1 fps
					// and speed back up immediately when a pose returns.
					if idleMisses >= 2 {
						interval = idleInterval
					}
				}
			}
			g.broadcast(poseSample{Time: now, Response: response, Err: err})
			resetTimer(interval)
		}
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
