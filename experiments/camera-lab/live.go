package main

import (
	"context"
	"log"
	"sync"
	"time"
)

// liveManager owns one shared RTSP JPEG session per stream path and fans frames
// out to viewers and analyzers. Sessions stop when the last subscriber leaves.
type liveManager struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]*liveSession
	closed   time.Duration // total open time of sessions that have ended
}

type liveSession struct {
	path     string
	subs     map[chan []byte]*liveSubscriber
	cancel   context.CancelFunc
	closer   interface{ Close() error }
	openedAt time.Time
	state    string
	lastErr  string
	frames   uint64
	fps      float64

	fpsWindowStart  time.Time
	fpsWindowFrames int
	lastFrameAt     time.Time
}

// liveSubscriber receives at most one frame per interval; zero means every frame.
type liveSubscriber struct {
	interval time.Duration
	nextAt   time.Time
}

type liveStatus struct {
	Path        string     `json:"path"`
	State       string     `json:"state"`
	Viewers     int        `json:"viewers"`
	Frames      uint64     `json:"frames"`
	FPS         float64    `json:"fps"`
	LastFrameAt *time.Time `json:"lastFrameAt,omitempty"`
	Error       string     `json:"error,omitempty"`
}

func newLiveManager(cfg Config) *liveManager {
	return &liveManager{cfg: cfg, sessions: map[string]*liveSession{}}
}

func (m *liveManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, session := range m.sessions {
		session.cancel()
		if session.closer != nil {
			_ = session.closer.Close()
		}
		m.closed += time.Since(session.openedAt)
	}
	m.sessions = map[string]*liveSession{}
}

// subscribe delivers the newest frame at most once per interval (zero delivers
// every frame). Frames are shared between subscribers and must not be modified.
func (m *liveManager) subscribe(path string, interval time.Duration) (<-chan []byte, func()) {
	m.mu.Lock()
	session := m.sessions[path]
	if session == nil {
		ctx, cancel := context.WithCancel(context.Background())
		session = &liveSession{
			path:     path,
			subs:     map[chan []byte]*liveSubscriber{},
			cancel:   cancel,
			state:    "connecting",
			openedAt: time.Now(),
		}
		m.sessions[path] = session
		go m.run(ctx, session)
	}
	ch := make(chan []byte, 1)
	session.subs[ch] = &liveSubscriber{interval: interval}
	m.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			m.mu.Lock()
			delete(session.subs, ch)
			if len(session.subs) == 0 {
				session.cancel()
				if session.closer != nil {
					_ = session.closer.Close()
				}
				if m.sessions[path] == session {
					m.closed += time.Since(session.openedAt)
					delete(m.sessions, path)
				}
			}
			m.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// openTime returns how long camera streams have been open in total, counting
// parallel streams separately.
func (m *liveManager) openTime(now time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := m.closed
	for _, session := range m.sessions {
		total += now.Sub(session.openedAt)
	}
	return total
}

// setInterval changes how often a subscriber receives frames.
func (m *liveManager) setInterval(path string, ch <-chan []byte, interval time.Duration, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session := m.sessions[path]
	if session == nil {
		return
	}
	for candidate, sub := range session.subs {
		if (<-chan []byte)(candidate) == ch {
			sub.interval = interval
			if next := now.Add(interval); sub.nextAt.After(next) {
				sub.nextAt = next
			}
		}
	}
}

func (m *liveManager) run(ctx context.Context, session *liveSession) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		m.setState(session, "connecting", "")
		stream, err := openRTSPJPEGStreamContext(ctx, m.cfg, session.path)
		if err != nil {
			m.setState(session, "error", err.Error())
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		m.mu.Lock()
		session.closer = stream
		m.mu.Unlock()
		if ctx.Err() != nil {
			_ = stream.Close()
			return
		}
		m.setState(session, "live", "")
		report := newReportSchedule(time.Now())

		for {
			stream.SetPause(readPause(m.fastestInterval(session)))
			frame, err := stream.NextFrame()
			if err != nil {
				m.setState(session, "error", err.Error())
				break
			}
			// Reset only once frames flow, so a camera that accepts and then
			// drops sessions is still retried with increasing delays.
			backoff = time.Second
			now := time.Now()
			m.publish(session, frame, now)
			if report.due(now) {
				log.Printf("stream: health path=%s %s", session.path, stream.health)
			}
		}
		_ = stream.Close()
		m.mu.Lock()
		if session.closer == stream {
			session.closer = nil
		}
		m.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

func (m *liveManager) setState(session *liveSession, state, errText string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session.state = state
	session.lastErr = errText
}

// fastestInterval returns the shortest interval any subscriber asked for.
func (m *liveManager) fastestInterval(session *liveSession) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	fastest := time.Second
	for _, sub := range session.subs {
		fastest = min(fastest, sub.interval)
	}
	return fastest
}

// readPause is how long packets may collect in the kernel between reads. Longer
// pauses mean fewer wakeups, but a camera with little memory may drop or
// overwrite data it cannot send, so the pause stays below one frame.
func readPause(interval time.Duration) time.Duration {
	return min(interval/4, 40*time.Millisecond)
}

// reportSchedule spaces summary log lines: one soon after the start, then one
// every five minutes.
type reportSchedule struct{ next time.Time }

func newReportSchedule(now time.Time) *reportSchedule {
	return &reportSchedule{next: now.Add(time.Minute)}
}

func (r *reportSchedule) due(now time.Time) bool {
	if now.Before(r.next) {
		return false
	}
	r.next = now.Add(5 * time.Minute)
	return true
}

// publish copies the frame once if any subscriber is due and shares that copy.
func (m *liveManager) publish(session *liveSession, frame []byte, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session.frames++
	session.lastFrameAt = now
	session.fpsWindowFrames++
	if session.fpsWindowStart.IsZero() {
		session.fpsWindowStart = now
	} else if elapsed := now.Sub(session.fpsWindowStart); elapsed >= time.Second {
		session.fps = float64(session.fpsWindowFrames) / elapsed.Seconds()
		session.fpsWindowStart = now
		session.fpsWindowFrames = 0
	}
	var shared []byte
	for ch, sub := range session.subs {
		if now.Before(sub.nextAt) {
			continue
		}
		// Schedule from the previous slot so a 1 s interval does not drift to
		// 1 s plus one frame; resynchronize after a stall.
		sub.nextAt = sub.nextAt.Add(sub.interval)
		if sub.nextAt.Before(now) {
			sub.nextAt = now.Add(sub.interval)
		}
		if shared == nil {
			shared = append([]byte(nil), frame...)
		}
		frame := shared
		// Newest frame wins; slow viewers skip intermediate frames.
		select {
		case ch <- frame:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- frame:
			default:
			}
		}
	}
}

func (m *liveManager) status(path string) liveStatus {
	if path == "" {
		return liveStatus{State: "idle"}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	session := m.sessions[path]
	if session == nil {
		return liveStatus{Path: path, State: "idle"}
	}
	status := liveStatus{
		Path:    path,
		State:   session.state,
		Viewers: len(session.subs),
		Frames:  session.frames,
		FPS:     session.fps,
		Error:   session.lastErr,
	}
	if !session.lastFrameAt.IsZero() {
		last := session.lastFrameAt
		status.LastFrameAt = &last
	}
	return status
}

func sleepContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next > 10*time.Second {
		return 10 * time.Second
	}
	return next
}
