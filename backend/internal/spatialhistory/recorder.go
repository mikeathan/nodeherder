package spatialhistory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"node-herder/models/devices"
	"node-herder/utils"
)

const (
	sourceIdleClose = 30 * time.Minute
	workerTick      = time.Minute
	pruneEvery      = 24 * time.Hour
)

type job struct {
	device   string
	at       time.Time
	targets  []rawTarget
	active   bool
	disabled bool
}

// queuedWork is one FIFO work item for the recorder worker. Purge requests share
// the frame queue so earlier accepted frames are always handled before a purge.
type queuedWork struct {
	frame job
	purge *purgeRequest
}

type sourceState struct {
	session    string
	lastSeen   time.Time
	chunkStart time.Time
	lastPoint  map[int]Point
	buffer     []Point
	capped     bool
	// disabled keeps a failed-to-flush disabled session's buffer for retry
	// instead of accepting new points or dropping the buffer.
	disabled bool
	// pendingClose marks any session whose close flush failed; new points wait
	// for that flush and start a fresh session instead of merging across a gap.
	pendingClose bool
}

type dayKey struct {
	device string
	day    string
}

// Recorder turns accepted frames into movement-gated session chunks. It never blocks the
// device lane: frames enter a bounded queue and one worker performs all writes.
type Recorder struct {
	repo    Repository
	service *Service
	enabled func(string) bool
	clock   utils.Clock
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	queue   chan queuedWork
	started sync.Once
	stopped sync.Once

	sources  map[string]*sourceState
	daily    map[dayKey]int
	lastPrun time.Time
}

// purgeRequest asks the recorder worker to flush buffers then prune history before a cutoff.
type purgeRequest struct {
	before time.Time
	result chan error
}

// NewRecorder builds a recorder. enabled is the source device's history policy.
func NewRecorder(repo Repository, enabled func(string) bool, clock utils.Clock) *Recorder {
	ctx, cancel := context.WithCancel(context.Background())
	return &Recorder{
		repo: repo, service: NewService(repo), enabled: enabled, clock: clock,
		ctx: ctx, cancel: cancel, queue: make(chan queuedWork, 256),
		sources: make(map[string]*sourceState), daily: make(map[dayKey]int),
	}
}

// Service exposes the read models backed by the same store.
func (r *Recorder) Service() *Service { return r.service }

// Start begins the worker; repeated calls are no-ops.
func (r *Recorder) Start() {
	r.started.Do(func() {
		r.wg.Add(1)
		go r.worker()
	})
}

// Observe queues one accepted frame without blocking. A full queue drops the frame; history is
// best-effort and must never back-pressure device processing.
func (r *Recorder) Observe(frame *devices.SpatialFrame) {
	if frame == nil || frame.Id == "" || r.ctx.Err() != nil {
		return
	}
	disabled := r.enabled == nil || !r.enabled(frame.Id)
	targets := make([]rawTarget, 0, len(frame.Targets))
	active := false
	for _, target := range frame.Targets {
		if target.Active {
			active = true
		}
		if !target.Active || target.X == nil || target.Y == nil {
			continue
		}
		x, okX := toMillimetres(target.X.Value, target.X.Unit)
		y, okY := toMillimetres(target.Y.Value, target.Y.Unit)
		if !okX || !okY {
			continue
		}
		targets = append(targets, rawTarget{slot: target.ID, x: x, y: y, active: true})
	}
	select {
	case r.queue <- queuedWork{frame: job{device: frame.Id, at: frame.At, targets: targets, active: active, disabled: disabled}}:
	default:
	}
}

// Close flushes buffers and closes the store. It is safe to call once; later calls are no-ops.
func (r *Recorder) Close() {
	r.stopped.Do(func() {
		r.cancel()
		r.wg.Wait()
	})
}

// PurgeBefore flushes buffered recordings and deletes stored chunks whose start key is
// before the cutoff. It runs inside the recorder worker, so buffered points cannot be
// written back after the purge acknowledges. It returns context.Canceled if the recorder
// stops before the request completes.
func (r *Recorder) PurgeBefore(before time.Time) error {
	if before.IsZero() {
		return errors.New("spatial history purge cutoff is required")
	}
	request := purgeRequest{before: before, result: make(chan error, 1)}
	// Enqueue the purge in the same FIFO as frames so every frame accepted before
	// this request is handled (and its buffered points flushed/pruned) first.
	select {
	case r.queue <- queuedWork{purge: &request}:
	case <-r.ctx.Done():
		return context.Canceled
	}
	select {
	case err := <-request.result:
		return err
	case <-r.ctx.Done():
		return context.Canceled
	}
}

func (r *Recorder) worker() {
	defer r.wg.Done()
	ticker := time.NewTicker(workerTick)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			_ = r.flushAll()
			_ = r.repo.Close()
			return
		case item := <-r.queue:
			if item.purge != nil {
				r.handlePurge(item.purge)
			} else {
				r.handle(item.frame)
			}
		case <-ticker.C:
			r.tick()
		}
	}
}

func (r *Recorder) handlePurge(request *purgeRequest) {
	// Flush first so pre-cutoff buffered points are stored and then removed by
	// the prune instead of being written after the purge returns. A failed flush
	// must fail the purge rather than acknowledge while old buffered points
	// remain pending.
	if err := r.flushAll(); err != nil {
		request.result <- fmt.Errorf("flush spatial history before purge: %w", err)
		return
	}
	request.result <- r.repo.Prune(request.before)
}

func (r *Recorder) handle(frame job) {
	state := r.sources[frame.device]
	if state != nil {
		state.lastSeen = frame.at
	}
	if frame.disabled {
		if state != nil {
			state.disabled = true
		}
		r.closeSession(frame.device)
		return
	}
	if state != nil && (state.disabled || state.pendingClose) {
		// The prior session failed to save (idle/inactive close or disable).
		// Retry that flush before accepting new points. History is best-effort:
		// while storage keeps failing, this incoming frame is dropped rather
		// than buffering unboundedly; the next frame/tick retries the flush.
		if err := r.flush(frame.device, state); err != nil {
			return
		}
		delete(r.sources, frame.device)
		state = nil
	}
	if len(frame.targets) == 0 {
		// A complete frame with no active flag set is the firmware clearing the slots. An active
		// target with unreadable coordinates must not end the session.
		if !frame.active {
			r.closeSession(frame.device)
		}
		return
	}
	if state == nil || state.session == "" {
		state = &sourceState{
			session: newSessionID(), lastPoint: make(map[int]Point), chunkStart: frame.at,
			lastSeen: frame.at,
		}
		r.sources[frame.device] = state
	}
	for _, target := range mergeTargets(frame.targets) {
		point := Point{At: frame.at.UnixMilli(), Slot: target.slot, X: quantize(target.x), Y: quantize(target.y)}
		last, ok := state.lastPoint[target.slot]
		if ok {
			if distanceMM(last, point) < movementGateMM || frame.at.Sub(time.UnixMilli(last.At)) < minSampleGap {
				continue
			}
		}
		if r.dailyCount(frame.device, frame.at) >= MaxPointsPerDay {
			state.capped = true
			continue
		}
		state.lastPoint[target.slot] = point
		state.buffer = append(state.buffer, point)
		r.daily[dayKey{device: frame.device, day: frame.at.UTC().Format("2006-01-02")}]++
		if len(state.buffer) >= chunkPoints || frame.at.Sub(state.chunkStart) >= chunkInterval {
			r.flush(frame.device, state)
		}
	}
}

func (r *Recorder) dailyCount(device string, at time.Time) int {
	return r.daily[dayKey{device: device, day: at.UTC().Format("2006-01-02")}]
}

func (r *Recorder) flush(device string, state *sourceState) error {
	if len(state.buffer) == 0 {
		return nil
	}
	chunk := Chunk{
		Session: state.session,
		From:    state.buffer[0].At,
		To:      state.buffer[len(state.buffer)-1].At,
		Points:  append([]Point(nil), state.buffer...),
		Capped:  state.capped,
	}
	if err := r.repo.SaveChunk(device, chunk); err != nil {
		// Keep the buffer so the next tick can retry instead of silently losing the session slice.
		utils.LogErrorf("spatial history: save %s: %v", device, err)
		return fmt.Errorf("save %s chunk: %w", device, err)
	}
	state.buffer = nil
	state.chunkStart = time.Now().UTC()
	return nil
}

func (r *Recorder) closeSession(device string) {
	state := r.sources[device]
	if state == nil {
		return
	}
	if err := r.flush(device, state); err != nil {
		// Keep the state and buffer so a later tick/frame retries instead of
		// silently losing the session slice on transient storage failure.
		state.pendingClose = true
		return
	}
	delete(r.sources, device)
}

func (r *Recorder) flushAll() error {
	var errs []error
	for device, state := range r.sources {
		if err := r.flush(device, state); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Recorder) tick() {
	now := r.clock.Now()
	for device, state := range r.sources {
		if state.pendingClose || state.disabled {
			if err := r.flush(device, state); err == nil {
				delete(r.sources, device)
			}
			continue
		}
		// A still target stops producing frames; flush its buffered chunk on time instead of
		// leaving recent points unqueryable until the session eventually closes.
		if len(state.buffer) > 0 && now.Sub(state.chunkStart) >= chunkInterval {
			_ = r.flush(device, state)
		}
		if now.Sub(state.lastSeen) >= sourceIdleClose {
			r.closeSession(device)
		}
	}
	if r.lastPrun.IsZero() || now.Sub(r.lastPrun) >= pruneEvery {
		r.lastPrun = now
		if err := r.repo.Prune(now.Add(-Retention)); err != nil {
			utils.LogErrorf("spatial history: prune: %v", err)
		}
	}
}

func toMillimetres(value float64, unit string) (float64, bool) {
	switch unit {
	case "mm":
		return value, true
	case "cm":
		return value * 10, true
	case "m":
		return value * 1000, true
	default:
		return 0, false
	}
}
