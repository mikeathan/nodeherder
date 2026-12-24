package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// motionFrameTimeout reports a stalled camera when no frame arrives.
	motionFrameTimeout = 10 * time.Second
	// maxEventDuration splits very long activity into separate events.
	maxEventDuration = 5 * time.Minute
	// maxBadFrames in a row are reported as an error.
	maxBadFrames = 5
	// Continuing events are re-examined at a slowing rate, so someone who stays
	// in view costs about one inference per minute.
	minRecheckInterval = 10 * time.Second
	maxRecheckInterval = time.Minute
	// maxGatingInterval is the slowest motion sampling that may gate insights.
	maxGatingInterval = 2 * time.Second
	// nativeActivityValid is how long one look at the camera's reports counts.
	nativeActivityValid = 4 * time.Second
	// deliveryCheckInterval is how often a picture is compared while the camera
	// reports nothing.
	deliveryCheckInterval = 30 * time.Second
	shadowCompareInterval = 10 * time.Second
)

type motionEvent struct {
	SchemaVersion int          `json:"schemaVersion"`
	ID            int64        `json:"id"`
	CameraID      string       `json:"cameraId,omitempty"`
	CameraName    string       `json:"cameraName,omitempty"`
	Type          string       `json:"type,omitempty"`
	Source        string       `json:"source,omitempty"`
	Time          time.Time    `json:"time"`
	EndTime       *time.Time   `json:"endTime,omitempty"`
	Score         float64      `json:"score"`
	Width         int          `json:"width,omitempty"`
	Height        int          `json:"height,omitempty"`
	SnapshotBytes int          `json:"snapshotBytes,omitempty"`
	PictureError  string       `json:"pictureError,omitempty"`
	Person        personResult `json:"person"`
	// Native is what the camera itself reported during the event.
	Native []nativeLabel `json:"native,omitempty"`
	// ViewMoving is set when the camera was turning as the event began.
	ViewMoving bool `json:"viewMoving,omitempty"`
}

type personBox struct {
	Confidence float64    `json:"confidence"`
	BBox       [4]float64 `json:"bbox"`
}

type personResult struct {
	Status      string            `json:"status"`
	Detected    bool              `json:"detected"`
	Confidence  float64           `json:"confidence,omitempty"`
	Boxes       []personBox       `json:"boxes,omitempty"`
	Detections  []objectDetection `json:"detections,omitempty"`
	Model       string            `json:"model,omitempty"`
	InferenceMs float64           `json:"inferenceMs,omitempty"`
	ImageWidth  int               `json:"imageWidth,omitempty"`
	ImageHeight int               `json:"imageHeight,omitempty"`
	TopScore    float64           `json:"topScore,omitempty"`
	Attempts    int               `json:"attempts,omitempty"`
	Passes      int               `json:"passes,omitempty"`
	Threshold   float64           `json:"threshold,omitempty"`
	Error       string            `json:"error,omitempty"`
}

type objectDetection struct {
	Label      string     `json:"label"`
	Confidence float64    `json:"confidence"`
	BBox       [4]float64 `json:"bbox"`
}

type savedMotionEvent struct {
	event    motionEvent
	snapshot []byte
	// noPicture is set once privacy masks did not fit the view.
	noPicture bool
}

type motionStatus struct {
	Running            bool       `json:"running"`
	State              string     `json:"state"`
	Error              string     `json:"error,omitempty"`
	StreamPath         string     `json:"streamPath"`
	IntervalMs         int        `json:"intervalMs"`
	Threshold          float64    `json:"threshold"`
	Revision           uint64     `json:"revision"`
	PixelDelta         int        `json:"pixelDelta"`
	CooldownSeconds    int        `json:"cooldownSeconds"`
	Samples            uint64     `json:"samples"`
	Events             uint64     `json:"events"`
	RetainedEvents     int        `json:"retainedEvents"`
	LastScore          float64    `json:"lastScore"`
	LastSampleAt       *time.Time `json:"lastSampleAt,omitempty"`
	LastEventAt        *time.Time `json:"lastEventAt,omitempty"`
	Goroutines         int        `json:"goroutines"`
	DetectorDropped    uint64     `json:"detectorDropped"`
	DetectorErrors     uint64     `json:"detectorErrors"`
	DetectorError      string     `json:"detectorError,omitempty"` // of the last check only
	DetectorInferences uint64     `json:"detectorInferences"`
	DetectorPersonHits uint64     `json:"detectorPersonHits"`
	DetectorLastMs     float64    `json:"detectorLastMs"`
	EventDataDir       string     `json:"eventDataDir,omitempty"`
	StoreSnapshots     bool       `json:"storeSnapshots"`
	RetentionHours     int        `json:"retentionHours"`
	MaxEvents          int        `json:"maxEvents"`
	MediaQuotaMB       int        `json:"mediaQuotaMB"`
	StorageEvents      int        `json:"storageEvents"`
	StorageMediaMB     float64    `json:"storageMediaMB"`
	DiskFreeMB         float64    `json:"diskFreeMB"`
	LowDisk            bool       `json:"lowDisk"`
}

type motionDetector struct {
	cfg            Config
	live           *liveManager
	activity       *sceneActivity
	shared         *sharedDetector
	signals        *cameraSignals
	view           *cameraView // nil when the camera cannot turn
	detectorURL    string
	detectorClient *http.Client
	detectQueue    chan struct{}
	store          *eventStore
	// storeMu orders writes and deletes of stored events; take it before mu.
	storeMu sync.Mutex

	mu                 sync.Mutex
	running            bool
	cancel             context.CancelFunc
	done               chan struct{}
	state              string
	errText            string
	samples            uint64
	eventCount         uint64
	lastScore          float64
	lastSampleAt       time.Time
	lastEventAt        time.Time
	revision           uint64 // changes whenever the event list changes
	events             []*savedMotionEvent
	byID               map[int64]*savedMotionEvent
	nextID             int64
	detectorDropped    uint64
	detectorErrors     uint64
	detectorError      string
	detectorInferences uint64
	detectorPersonHits uint64
	detectorLastMs     float64
}

func newMotionDetector(cfg Config, live *liveManager, activity *sceneActivity, shared *sharedDetector) *motionDetector {
	if cfg.MotionIntervalMs < 250 {
		cfg.MotionIntervalMs = 250
	}
	if cfg.MotionThreshold <= 0 || cfg.MotionThreshold > 1 {
		cfg.MotionThreshold = 0.03
	}
	if cfg.MotionPixelDelta <= 0 {
		cfg.MotionPixelDelta = 25
	}
	if cfg.MotionCooldownSeconds < 0 {
		cfg.MotionCooldownSeconds = 0
	}
	if cfg.MotionMaxEvents <= 0 {
		cfg.MotionMaxEvents = 200
	}
	if cfg.MotionBurstFrames <= 0 {
		cfg.MotionBurstFrames = 3
	}
	if cfg.MotionBurstFrames > 5 {
		cfg.MotionBurstFrames = 5
	}
	if cfg.MotionBurstWindowMs < 1000 {
		cfg.MotionBurstWindowMs = 3500
	}
	if cfg.MotionWindowFrames <= 0 {
		cfg.MotionWindowFrames = 4
	}
	if cfg.MotionWindowFrames > 10 {
		cfg.MotionWindowFrames = 10
	}
	if cfg.EventPersonThreshold <= 0 || cfg.EventPersonThreshold > 1 {
		cfg.EventPersonThreshold = 0.40
	}
	if len(cfg.DetectorClasses) == 0 {
		cfg.DetectorClasses = defaultDetectorClasses()
	}
	detector := &motionDetector{
		cfg:            cfg,
		live:           live,
		activity:       activity,
		shared:         shared,
		signals:        newCameraSignals("", modePixel, nil),
		detectorURL:    strings.TrimRight(cfg.DetectorURL, "/"),
		detectorClient: &http.Client{Timeout: 8 * time.Second},
		detectQueue:    make(chan struct{}, 1),
		state:          "stopped",
		byID:           map[int64]*savedMotionEvent{},
		events:         []*savedMotionEvent{},
	}
	if cfg.EventDataDir != "" {
		retention := time.Duration(cfg.EventRetentionHours) * time.Hour
		if retention <= 0 {
			retention = 72 * time.Hour
		}
		maxMediaBytes := int64(cfg.EventMaxMediaMB) * 1024 * 1024
		if maxMediaBytes <= 0 {
			maxMediaBytes = 100 * 1024 * 1024
		}
		minFreeBytes := int64(cfg.EventMinFreeMB) * 1024 * 1024
		store, err := newEventStore(cfg.EventDataDir, retention, cfg.MotionMaxEvents, maxMediaBytes, minFreeBytes)
		if err != nil {
			log.Printf("storage: disabled (%s)", redactSecrets(err.Error()))
		} else {
			detector.store = store
			now := time.Now()
			if _, err := store.Cleanup(now); err != nil {
				log.Printf("storage: cleanup failed: %s", err.Error())
			}
			events, err := store.LoadEvents()
			if err != nil {
				log.Printf("storage: load failed: %s", err.Error())
			} else {
				for _, event := range events {
					if event.Person.Status == "queued" || event.Person.Status == "running" {
						event.Person.Status = "error"
						event.Person.Error = "detector result interrupted by restart"
						_ = store.SaveEvent(event)
					}
					saved := &savedMotionEvent{event: event}
					detector.events = append(detector.events, saved)
					detector.byID[event.ID] = saved
					if event.ID > detector.nextID {
						detector.nextID = event.ID
					}
				}
				detector.eventCount = uint64(len(events))
				if len(events) > 0 {
					log.Printf("storage: loaded %d persisted event(s) from %s", len(events), cfg.EventDataDir)
				}
			}
		}
	}
	return detector
}

func (d *motionDetector) Start() error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.running = true
	d.cancel = cancel
	d.done = make(chan struct{})
	d.state = "starting"
	d.errText = ""
	done := d.done
	interval := d.cfg.MotionIntervalMs
	threshold := d.cfg.MotionThreshold
	path := d.cfg.MotionStreamPath
	d.mu.Unlock()

	log.Printf("motion: starting detection path=%s interval=%dms threshold=%.3f detector=%s", path, interval, threshold, d.detectorURL)
	go func() {
		defer close(done)
		d.run(ctx)
	}()
	return nil
}

func (d *motionDetector) Stop() {
	d.mu.Lock()
	if !d.running {
		d.mu.Unlock()
		return
	}
	cancel := d.cancel
	done := d.done
	d.state = "stopping"
	d.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (d *motionDetector) run(ctx context.Context) {
	d.mu.Lock()
	cfg := d.cfg
	d.mu.Unlock()
	loop := &motionLoop{detector: d, cfg: cfg, sampler: newMotionSampler(d, cfg)}
	loop.run(ctx)

	d.mu.Lock()
	d.running = false
	d.cancel = nil
	d.state = "stopped"
	d.errText = ""
	samples := d.samples
	events := d.eventCount
	d.mu.Unlock()
	log.Printf("motion: detection stopped samples=%d events=%d", samples, events)
}

// motionLoop drives detection. It reads camera frames all the time, or only for
// events and an occasional check while the camera looks for movement itself.
// Everything in it belongs to one goroutine.
type motionLoop struct {
	detector *motionDetector
	cfg      Config
	sampler  *motionSampler

	frames      <-chan []byte // nil while no stream is open
	unsubscribe func()
	lastFrameAt time.Time // or when the stream was opened
	badFrames   int
	comparedAt  time.Time
	check       deliveryCheck
}

// deliveryCheck looks now and then whether the picture changed while the camera
// reported nothing, which means that its reports do not arrive.
type deliveryCheck struct {
	grid []uint8
	at   time.Time
}

func (l *motionLoop) run(ctx context.Context) {
	defer l.closeStream()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	l.tick(time.Now())
	for {
		select {
		case <-ctx.Done():
			l.sampler.session.finish()
			return
		case <-ticker.C:
			l.tick(time.Now())
		case <-l.detector.signals.Wake():
			l.tick(time.Now())
		case frame := <-l.frames:
			l.frame(frame, time.Now())
		}
	}
}

func (l *motionLoop) tick(now time.Time) {
	signals, session := l.detector.signals, l.sampler.session
	session.tick(now)
	native := signals.FindsMotion(now)
	if native {
		trigger := signals.Trigger(now, false)
		l.detector.activity.Observe(now, trigger.active, nativeActivityValid)
		l.detector.recordIdle()
	} else {
		l.check = deliveryCheck{}
	}
	if signals.Mode() == modeShadow && now.Sub(l.comparedAt) >= shadowCompareInterval {
		l.comparedAt = now
		signals.Compare(l.detector.Events(), now)
	}
	if !native || session.needsFrames() || now.Sub(l.check.at) >= deliveryCheckInterval {
		l.openStream(now)
	} else {
		l.closeStream()
	}
	if l.frames != nil && now.Sub(l.lastFrameAt) > max(motionFrameTimeout, 3*l.interval()) {
		message := l.detector.live.status(l.cfg.MotionStreamPath).Error
		if message == "" {
			message = "camera frames unavailable"
		}
		l.detector.recordError(errors.New(message))
		l.sampler.resetBaseline()
		l.lastFrameAt = now
	}
}

func (l *motionLoop) interval() time.Duration {
	return time.Duration(l.cfg.MotionIntervalMs) * time.Millisecond
}

func (l *motionLoop) openStream(now time.Time) {
	if l.frames != nil {
		return
	}
	l.frames, l.unsubscribe = l.detector.live.subscribe(l.cfg.MotionStreamPath, l.interval())
	l.lastFrameAt = now
	l.sampler.resetBaseline()
}

func (l *motionLoop) closeStream() {
	if l.frames == nil {
		return
	}
	l.unsubscribe()
	l.frames, l.unsubscribe = nil, nil
}

func (l *motionLoop) frame(frame []byte, now time.Time) {
	l.lastFrameAt = now
	if err := l.sampler.sample(frame, now); err != nil {
		// Single damaged frames are normal; report only a lasting fault.
		if l.badFrames++; l.badFrames >= maxBadFrames {
			l.detector.recordError(err)
		}
		return
	}
	l.badFrames = 0
	if l.detector.signals.FindsMotion(now) && now.Sub(l.check.at) >= deliveryCheckInterval {
		l.checkDelivery(now)
	}
}

func (l *motionLoop) checkDelivery(now time.Time) {
	grid := l.sampler.history[len(l.sampler.history)-1]
	previous := l.check
	l.check = deliveryCheck{grid, now}
	if previous.grid == nil {
		return
	}
	diff := l.sampler.comparer.compare(previous.grid, grid, l.cfg.MotionPixelDelta)
	if diff.triggers(l.cfg.MotionThreshold, l.cfg.MotionMinBlobCells) && !diff.SceneChange &&
		l.detector.signals.LastActive().Before(previous.at) {
		l.detector.signals.Missed(now)
	}
}

// motionSampler compares frames and feeds the result to the event session. It is
// owned by the run goroutine.
type motionSampler struct {
	detector *motionDetector
	cfg      Config
	comparer *gridComparer
	history  [][]uint8 // oldest first, at most MotionWindowFrames
	session  *eventSession
}

func newMotionSampler(d *motionDetector, cfg Config) *motionSampler {
	return &motionSampler{
		detector: d,
		cfg:      cfg,
		comparer: newGridComparer(cfg.IgnoreRegions),
		session:  &eventSession{detector: d, cfg: cfg},
	}
}

func (s *motionSampler) resetBaseline() { s.history = s.history[:0] }

func (s *motionSampler) sample(frame []byte, now time.Time) error {
	grid, width, height, err := gridFromJPEG(frame)
	if err != nil {
		return err
	}
	diff := s.compareWithHistory(grid)
	if diff.SceneChange {
		s.detector.view.SceneChanged(now)
	}
	s.detector.recordSample(diff.Score, now)
	native := s.detector.signals.FindsMotion(now)
	interval := time.Duration(s.cfg.MotionIntervalMs) * time.Millisecond
	if interval <= maxGatingInterval && !native {
		stirring := diff.Stirring || diff.SceneChange || s.session.trigger(now).active
		s.detector.activity.Observe(now, stirring, 3*interval+time.Second)
	}
	return s.session.observe(eventFrame{
		jpeg:   frame,
		width:  width,
		height: height,
		moving: !native && !s.detector.view.IsMoving(now) && diff.triggers(s.cfg.MotionThreshold, s.cfg.MotionMinBlobCells),
		score:  diff.Score,
		box:    diff.Box,
	}, now)
}

// compareWithHistory uses both the previous sample and the oldest one in the
// window; the latter catches slow motion such as sitting down.
func (s *motionSampler) compareWithHistory(grid []uint8) motionDiff {
	var diff motionDiff
	if count := len(s.history); count > 0 {
		diff = s.comparer.compare(s.history[count-1], grid, s.cfg.MotionPixelDelta)
		if count >= s.cfg.MotionWindowFrames && count > 1 && !diff.SceneChange {
			if window := s.comparer.compare(s.history[0], grid, s.cfg.MotionPixelDelta); window.Score > diff.Score {
				window.Stirring = window.Stirring || diff.Stirring
				diff = window
			}
		}
	}
	if diff.SceneChange {
		s.resetBaseline()
	}
	if len(s.history) >= s.cfg.MotionWindowFrames {
		copy(s.history, s.history[1:])
		s.history = s.history[:len(s.history)-1]
	}
	s.history = append(s.history, grid)
	return diff
}

func (d *motionDetector) cooldownElapsed(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastEventAt.IsZero() || now.Sub(d.lastEventAt) >= time.Duration(d.cfg.MotionCooldownSeconds)*time.Second
}

func (d *motionDetector) eventExists(eventID int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.byID[eventID]
	return ok
}

// finishEvent stores when the motion ended. Events deleted meanwhile are ignored.
func (d *motionDetector) finishEvent(eventID int64, endedAt time.Time) {
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if !ok {
		d.mu.Unlock()
		return
	}
	ended := endedAt.UTC()
	saved.event.EndTime = &ended
	d.revision++
	d.mu.Unlock()
	d.persist(eventID, nil)
}

// persist stores the current state of an event and, if given, its new picture.
// It writes nothing for an event deleted meanwhile, and an older copy of the
// event cannot replace a newer one.
func (d *motionDetector) persist(eventID int64, picture []byte) {
	if d.store == nil {
		return
	}
	d.storeMu.Lock()
	defer d.storeMu.Unlock()
	if !d.eventExists(eventID) {
		return
	}
	var pictureErr error
	if len(picture) > 0 {
		if pictureErr = d.store.SaveSnapshot(eventID, picture); pictureErr != nil {
			log.Printf("storage: save picture id=%d failed: %s", eventID, pictureErr)
		}
	}
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if !ok {
		d.mu.Unlock()
		return // whoever deletes it is waiting for storeMu to remove the files
	}
	if len(picture) > 0 {
		d.revision++
		switch {
		case pictureErr == nil:
			saved.event.SnapshotBytes, saved.event.PictureError = len(picture), ""
		case errors.Is(pictureErr, errLowDisk):
			saved.event.PictureError = errLowDisk.Error()
		default:
			saved.event.PictureError = "saving failed"
		}
	}
	event := saved.event
	d.mu.Unlock()
	if err := d.store.SaveEvent(event); err != nil {
		log.Printf("storage: save event id=%d failed: %s", eventID, err)
	}
}

func (d *motionDetector) hasPicture(eventID int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	saved, ok := d.byID[eventID]
	return ok && saved.event.SnapshotBytes > 0
}

func (d *motionDetector) recordSample(score float64, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.samples++
	d.lastScore = score
	d.lastSampleAt = now
	d.state = "running"
	d.errText = ""
}

// recordIdle clears an old error while no frames are needed.
func (d *motionDetector) recordIdle() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == "starting" {
		d.state = "running"
	}
}

// change updates one event and stores it.
func (d *motionDetector) change(eventID int64, update func(*savedMotionEvent)) {
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if ok {
		update(saved)
		d.revision++
	}
	d.mu.Unlock()
	if ok {
		d.persist(eventID, nil)
	}
}

// recordWithoutPicture stores an event that only the camera saw.
func (d *motionDetector) recordWithoutPicture(at time.Time, reason string) int64 {
	eventID, _ := d.recordEventWithSource(nil, 0, at, 0, 0, "onvif")
	d.change(eventID, func(saved *savedMotionEvent) {
		saved.event.PictureError = reason
		if saved.event.Person.Status == "queued" {
			saved.event.Person = personResult{Status: "error", Error: reason}
		}
	})
	return eventID
}

// withholdPicture keeps pictures of an event from being stored, because the
// privacy masks do not fit what the camera shows.
func (d *motionDetector) withholdPicture(eventID int64) {
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	known := !ok || saved.noPicture
	d.mu.Unlock()
	if known {
		return
	}
	d.change(eventID, func(saved *savedMotionEvent) {
		saved.noPicture = true
		if saved.event.SnapshotBytes == 0 {
			saved.event.PictureError = "the camera was not at its normal view"
		}
	})
}

// skipDetection records that the camera's label replaced local detection.
func (d *motionDetector) skipDetection(eventID int64) {
	d.change(eventID, func(saved *savedMotionEvent) {
		if saved.event.Person.Status == "queued" {
			saved.event.Person.Status = "skipped"
		}
	})
}

// setNativeLabels attaches what the camera reported. Only a new label is worth
// a write; later times are stored when the event ends.
func (d *motionDetector) setNativeLabels(eventID int64, labels []nativeLabel) {
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if !ok || len(labels) == 0 {
		d.mu.Unlock()
		return
	}
	merged := mergeNativeLabels(saved.event.Native, labels)
	isNew := len(merged) != len(saved.event.Native)
	saved.event.Native = merged
	if isNew {
		d.revision++
	}
	d.mu.Unlock()
	if isNew {
		log.Printf("motion: event id=%d camera reports %s", eventID, merged[len(merged)-1].Label)
		d.persist(eventID, nil)
	}
}

// mergeNativeLabels returns a new list, since readers may hold the old one.
func mergeNativeLabels(known, latest []nativeLabel) []nativeLabel {
	merged := slices.Clone(known)
	for _, label := range latest {
		at := slices.IndexFunc(merged, func(other nativeLabel) bool { return other.Label == label.Label })
		if at < 0 {
			merged = append(merged, label)
		} else if label.LastAt.After(merged[at].LastAt) {
			merged[at].LastAt = label.LastAt
		}
	}
	return merged
}

func (d *motionDetector) recordError(err error) {
	message := redactSecrets(err.Error())
	d.mu.Lock()
	changed := d.errText != message
	d.state = "error"
	d.errText = message
	d.mu.Unlock()
	if changed {
		log.Printf("motion: sample error: %s", message)
	}
}

func (d *motionDetector) recordEvent(frame []byte, score float64, now time.Time, width, height int) (int64, bool) {
	return d.recordEventWithSource(frame, score, now, width, height, "motion")
}

func (d *motionDetector) recordEventWithSource(frame []byte, score float64, now time.Time, width, height int, source string) (int64, bool) {
	d.mu.Lock()
	d.nextID++
	person := personResult{Status: "disabled"}
	if d.detectorURL != "" {
		person.Status = "queued"
	}
	eventType := "motion"
	if source == "manual" {
		eventType = "snapshot"
	}
	// Capturing by hand is an explicit request for the picture.
	storeSnapshots := d.cfg.StoreEventSnapshots || source == "manual"
	event := motionEvent{
		SchemaVersion: eventSchemaVersion,
		ID:            d.nextID,
		CameraID:      d.cfg.CameraID,
		CameraName:    d.cfg.CameraName,
		Type:          eventType,
		Source:        source,
		Time:          now.UTC(),
		Score:         score,
		Width:         width,
		Height:        height,
		Person:        person,
	}
	saved := &savedMotionEvent{event: event}
	if d.store == nil && storeSnapshots {
		saved.event.SnapshotBytes = len(frame)
		saved.snapshot = append([]byte(nil), frame...)
	}
	d.events = append(d.events, saved)
	d.byID[event.ID] = saved
	if d.store == nil {
		for len(d.events) > d.cfg.MotionMaxEvents {
			old := d.events[0]
			d.events = d.events[1:]
			delete(d.byID, old.event.ID)
		}
	}
	d.eventCount++
	d.revision++
	if source != "manual" {
		// A manual capture must not suppress motion events during the cooldown.
		d.lastEventAt = now
	}
	eventID := event.ID
	detectorEnabled := d.detectorURL != ""
	d.mu.Unlock()

	log.Printf("motion: event id=%d score=%.3f size=%dx%d", eventID, score, width, height)
	var picture []byte
	if storeSnapshots {
		picture = frame
	}
	d.persist(eventID, picture)
	d.CleanupStorage()
	return eventID, detectorEnabled
}

func (d *motionDetector) DeleteEvent(id int64) bool {
	d.storeMu.Lock()
	defer d.storeMu.Unlock()
	d.mu.Lock()
	_, exists := d.byID[id]
	delete(d.byID, id)
	if exists {
		d.revision++
		kept := d.events[:0]
		for _, saved := range d.events {
			if saved.event.ID != id {
				kept = append(kept, saved)
			}
		}
		d.events = kept
	}
	store := d.store
	d.mu.Unlock()
	if store != nil {
		if err := store.DeleteEvent(id); err != nil {
			log.Printf("storage: delete event id=%d failed: %s", id, err.Error())
		}
	}
	return exists
}

func (d *motionDetector) ClearEvents() int {
	d.storeMu.Lock()
	defer d.storeMu.Unlock()
	d.mu.Lock()
	count := len(d.events)
	d.revision++
	d.events = []*savedMotionEvent{}
	d.byID = map[int64]*savedMotionEvent{}
	store := d.store
	d.mu.Unlock()
	if store != nil {
		if err := store.DeleteAll(); err != nil {
			log.Printf("storage: clear events failed: %s", err.Error())
		}
	}
	return count
}

func (d *motionDetector) UpdateSettings(cfg Config) {
	wasRunning := d.Status().Running
	if wasRunning {
		d.Stop()
	}
	d.mu.Lock()
	d.cfg = cfg
	d.detectorURL = strings.TrimRight(cfg.DetectorURL, "/")
	d.mu.Unlock()
	if d.store != nil {
		retention := time.Duration(cfg.EventRetentionHours) * time.Hour
		if retention <= 0 {
			retention = 72 * time.Hour
		}
		maxMediaBytes := int64(cfg.EventMaxMediaMB) * 1024 * 1024
		if maxMediaBytes <= 0 {
			maxMediaBytes = 100 * 1024 * 1024
		}
		minFreeBytes := int64(cfg.EventMinFreeMB) * 1024 * 1024
		d.store.UpdateLimits(retention, cfg.MotionMaxEvents, maxMediaBytes, minFreeBytes)
		d.CleanupStorage()
	}
	if wasRunning {
		if err := d.Start(); err != nil {
			log.Printf("motion: restart after settings failed: %s", err.Error())
		}
	}
}

// SetStoreSnapshots applies to new events without interrupting detection.
func (d *motionDetector) SetStoreSnapshots(enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cfg.StoreEventSnapshots = enabled
}

func (d *motionDetector) CleanupStorage() {
	if d.store == nil {
		return
	}
	d.storeMu.Lock()
	defer d.storeMu.Unlock()
	removed, err := d.store.Cleanup(time.Now())
	if err != nil {
		log.Printf("storage: cleanup failed: %s", err.Error())
		return
	}
	if len(removed) > 0 {
		d.removeEvents(removed)
	}
}

func (d *motionDetector) removeEvents(ids []int64) {
	if len(ids) == 0 {
		return
	}
	remove := map[int64]bool{}
	for _, id := range ids {
		remove[id] = true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.revision++
	for _, id := range ids {
		delete(d.byID, id)
	}
	kept := d.events[:0]
	for _, saved := range d.events {
		if !remove[saved.event.ID] {
			kept = append(kept, saved)
		}
	}
	d.events = kept
}

func (d *motionDetector) schedulePersonDetection(eventID int64, image []byte, bbox *[4]float64, followUp bool) {
	select {
	case d.detectQueue <- struct{}{}:
		go func() {
			defer func() { <-d.detectQueue }()
			d.runPersonDetection(eventID, image, bbox, followUp)
		}()
	default:
		d.mu.Lock()
		d.detectorDropped++
		changed := false
		if saved, ok := d.byID[eventID]; ok && !saved.event.Person.Detected && !followUp {
			saved.event.Person = personResult{Status: "dropped", Error: "detector busy"}
			d.revision++
			changed = true
		}
		d.mu.Unlock()
		if changed {
			d.persist(eventID, nil)
		}
		log.Printf("detector: event id=%d dropped (detector busy) followUp=%v", eventID, followUp)
	}
}

func (d *motionDetector) eventDetected(eventID int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	saved, ok := d.byID[eventID]
	return ok && saved.event.Person.Detected
}

func (d *motionDetector) runPersonDetection(eventID int64, image []byte, bbox *[4]float64, followUp bool) {
	d.mu.Lock()
	threshold := d.cfg.EventPersonThreshold
	classes := append([]string(nil), d.cfg.DetectorClasses...)
	detectorURL := d.detectorURL
	masked := len(d.cfg.IgnoreRegions) > 0
	d.mu.Unlock()
	d.shared.stats.add(inferenceEvent)
	result := callPersonDetectorWithROI(d.detectorClient, detectorURL, image, bbox, threshold, classes)
	if !masked {
		// Masked frames hide areas that presence and live boxes still cover.
		d.shared.Store(time.Now(), result, threshold, classes)
	}
	raw := result
	logPrefix := fmt.Sprintf("detector: event id=%d", eventID)
	if bbox != nil {
		log.Printf("%s roi=[%.2f,%.2f,%.2f,%.2f] followUp=%v", logPrefix, bbox[0], bbox[1], bbox[2], bbox[3], followUp)
	}
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if !ok {
		d.mu.Unlock()
		return
	}
	previous := saved.event.Person
	merged, betterView := mergeDetections(previous, result)
	attempts, topScore := merged.Attempts, merged.TopScore
	var picture []byte
	// Keep an existing picture in step with the boxes drawn on it.
	storeSnapshots := !saved.noPicture && (d.cfg.StoreEventSnapshots || saved.event.SnapshotBytes > 0)
	if result.Status == "done" {
		d.detectorInferences++
		d.detectorLastMs = result.InferenceMs
		d.detectorError = ""
	} else {
		d.detectorErrors++
		d.detectorError = result.Error
	}
	if merged.Detected && !previous.Detected {
		d.detectorPersonHits++
	}
	if betterView {
		saved.event.Width = result.ImageWidth
		saved.event.Height = result.ImageHeight
		if storeSnapshots {
			picture = image
			if d.store == nil {
				saved.event.SnapshotBytes = len(image)
				saved.snapshot = append([]byte(nil), image...)
			}
		}
	}
	saved.event.Person = merged
	d.revision++
	best := saved.event.Person
	d.mu.Unlock()
	d.persist(eventID, picture)
	if raw.Status == "done" {
		log.Printf("%s attempt=%d detailed detected=%v confidence=%.2f top=%.2f boxes=%d detections=%s passes=%d threshold=%.2f inference=%.1fms best=%.2f bestDetected=%v model=%s",
			logPrefix, attempts, raw.Detected, raw.Confidence, topScore, len(raw.Boxes), summarizeDetections(raw.Detections), raw.Passes, raw.Threshold, raw.InferenceMs, best.Confidence, best.Detected, raw.Model)
	} else {
		log.Printf("%s attempt=%d %s error=%s", logPrefix, attempts, raw.Status, raw.Error)
	}
}

func (d *motionDetector) Status() motionStatus {
	// Read storage first: disk checks must not hold up frame processing.
	var stats eventStoreStats
	if d.store != nil {
		stats = d.store.Stats()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	status := motionStatus{
		Running:            d.running,
		State:              d.state,
		Error:              d.errText,
		StreamPath:         d.cfg.MotionStreamPath,
		IntervalMs:         d.cfg.MotionIntervalMs,
		Threshold:          d.cfg.MotionThreshold,
		Revision:           d.revision,
		PixelDelta:         d.cfg.MotionPixelDelta,
		CooldownSeconds:    d.cfg.MotionCooldownSeconds,
		Samples:            d.samples,
		Events:             d.eventCount,
		RetainedEvents:     len(d.events),
		LastScore:          d.lastScore,
		Goroutines:         runtime.NumGoroutine(),
		DetectorDropped:    d.detectorDropped,
		DetectorErrors:     d.detectorErrors,
		DetectorError:      d.detectorError,
		DetectorInferences: d.detectorInferences,
		DetectorPersonHits: d.detectorPersonHits,
		DetectorLastMs:     d.detectorLastMs,
		EventDataDir:       d.cfg.EventDataDir,
		StoreSnapshots:     d.cfg.StoreEventSnapshots,
		RetentionHours:     d.cfg.EventRetentionHours,
		MaxEvents:          d.cfg.MotionMaxEvents,
		MediaQuotaMB:       d.cfg.EventMaxMediaMB,
	}
	if d.store != nil {
		status.StorageEvents = stats.Events
		status.StorageMediaMB = stats.MediaMB
		status.DiskFreeMB = stats.DiskFreeMB
		status.LowDisk = stats.LowDisk
		status.RetentionHours = stats.RetentionH
		status.MaxEvents = stats.MaxEvents
		status.MediaQuotaMB = stats.MediaQuotaMB
	}
	if !d.lastSampleAt.IsZero() {
		last := d.lastSampleAt
		status.LastSampleAt = &last
	}
	if !d.lastEventAt.IsZero() {
		last := d.lastEventAt
		status.LastEventAt = &last
	}
	return status
}

func (d *motionDetector) Events() []motionEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := make([]motionEvent, 0, len(d.events))
	for i := len(d.events) - 1; i >= 0; i-- {
		result = append(result, d.events[i].event)
	}
	return result
}

func (d *motionDetector) Snapshot(id int64) ([]byte, bool) {
	d.mu.Lock()
	event, ok := d.byID[id]
	store := d.store
	if !ok {
		d.mu.Unlock()
		return nil, false
	}
	if event.snapshot != nil {
		data := append([]byte(nil), event.snapshot...)
		d.mu.Unlock()
		return data, true
	}
	d.mu.Unlock()
	if store == nil {
		return nil, false
	}
	data, err := store.LoadSnapshot(id)
	if err != nil {
		return nil, false
	}
	return data, true
}
