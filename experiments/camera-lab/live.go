package main

import (
	"context"
	"sync"
	"time"
)

// liveManager owns one shared RTSP JPEG session per stream path and fans
// frames out to all HTTP viewers. Sessions stop when the last viewer leaves.
type liveManager struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]*liveSession
}

type liveSession struct {
	path    string
	subs    map[chan []byte]struct{}
	cancel  context.CancelFunc
	closer  interface{ Close() error }
	state   string
	lastErr string
	frames  uint64
	fps     float64

	fpsWindowStart  time.Time
	fpsWindowFrames int
	lastFrameAt     time.Time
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
	}
	m.sessions = map[string]*liveSession{}
}

func (m *liveManager) subscribe(path string) (<-chan []byte, func()) {
	m.mu.Lock()
	session := m.sessions[path]
	if session == nil {
		ctx, cancel := context.WithCancel(context.Background())
		session = &liveSession{
			path:   path,
			subs:   map[chan []byte]struct{}{},
			cancel: cancel,
			state:  "connecting",
		}
		m.sessions[path] = session
		go m.run(ctx, session)
	}
	ch := make(chan []byte, 1)
	session.subs[ch] = struct{}{}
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
					delete(m.sessions, path)
				}
			}
			m.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

func (m *liveManager) run(ctx context.Context, session *liveSession) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		m.setState(session, "connecting", "")
		stream, err := openRTSPJPEGStream(m.cfg, session.path)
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
		backoff = time.Second

		for {
			frame, err := stream.NextFrame()
			if err != nil {
				m.setState(session, "error", err.Error())
				break
			}
			m.publish(session, frame)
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

func (m *liveManager) publish(session *liveSession, frame []byte) {
	now := time.Now()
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
	for ch := range session.subs {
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
