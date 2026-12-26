package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// How camera signals are used.
const (
	modePixel  = "pixel"  // not at all; the lab compares pictures itself
	modeShadow = "shadow" // received and compared, but nothing depends on them
	modeONVIF  = "onvif"  // they start events and may replace local work
)

const (
	// signalHold ends a signal the camera never ended. Active signals repeat
	// about once a second; the longest pause seen was 4.2 s.
	signalHold = 10 * time.Second
	// A camera that misses this many visible movements within the window is
	// treated as silent, and must send something after the pause to be used again.
	maxSilentMisses  = 3
	silentMissWindow = 30 * time.Minute
	silentPause      = 15 * time.Minute
	// maxUnknownItems bounds what a camera can make the lab remember.
	maxUnknownItems = 50
	maxEpisodes     = 64
)

// cameraSignal is one state report from the camera.
type cameraSignal struct {
	Kind        signalKind
	Active      bool
	Topic, Rule string
}

// signalEpisode is one period in which the camera reported a kind.
type signalEpisode struct {
	kind       signalKind
	start, end time.Time
}

type signalKey struct {
	kind        signalKind
	topic, rule string
}

type signalState struct {
	active          bool
	startedAt, last time.Time // of the current or latest active period
}

// nativeLabel is what the camera said about an event. It is kept apart from the
// local detector's result, which has boxes and confidences.
type nativeLabel struct {
	Label   signalKind `json:"label"`
	Topic   string     `json:"topic,omitempty"`
	Rule    string     `json:"rule,omitempty"`
	FirstAt time.Time  `json:"firstAt"`
	LastAt  time.Time  `json:"lastAt"`
}

// signalSettings is stored in its own file. What was received and trusted
// belongs to one camera, named by Camera, and is forgotten for another one.
type signalSettings struct {
	Mode     string                   `json:"mode,omitempty"`
	Local    []signalKind             `json:"local,omitempty"`
	Tracking bool                     `json:"tracking,omitempty"`
	Camera   string                   `json:"camera,omitempty"`
	Received map[signalKind]time.Time `json:"received,omitempty"`
	Trusted  []signalKind             `json:"trusted,omitempty"`
}

// cameraSignals holds what the camera reports and decides which jobs it may do.
// Transports write to it; events, presence and the page read from it.
type cameraSignals struct {
	path    string // empty keeps settings in memory only
	classes func() []string

	mu         sync.Mutex
	settings   signalSettings
	modeChosen bool // on the page, which outranks the start configuration
	advertised []string
	states     map[signalKey]*signalState
	episodes   []signalEpisode
	unknown    map[string]int
	agreement  *signalAgreement

	subscribed bool
	proven     bool // something arrived on the current subscription
	linkError  string
	leaseUntil time.Time
	lastAt     time.Time
	misses     []time.Time
	pauseUntil time.Time

	wake chan struct{}
}

func newCameraSignals(path, mode string, classes func() []string) *cameraSignals {
	if !validMode(mode) {
		mode = modePixel
	}
	s := &cameraSignals{
		path:      path,
		classes:   classes,
		settings:  signalSettings{Mode: mode, Received: map[signalKind]time.Time{}},
		states:    map[signalKey]*signalState{},
		unknown:   map[string]int{},
		agreement: newSignalAgreement(),
		wake:      make(chan struct{}, 1),
	}
	if err := s.load(); err != nil {
		log.Printf("signals: settings ignored: %s", err)
	}
	return s
}

func validMode(mode string) bool {
	return mode == modePixel || mode == modeShadow || mode == modeONVIF
}

func (s *cameraSignals) load() error {
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	stored := s.settings
	stored.Mode = ""
	if err := json.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("parse %s: %w", filepath.Base(s.path), err)
	}
	if stored.Mode == "" {
		stored.Mode = s.settings.Mode
	} else {
		s.modeChosen = true
	}
	if !validMode(stored.Mode) {
		return fmt.Errorf("unknown mode %q", stored.Mode)
	}
	if stored.Received == nil {
		stored.Received = map[signalKind]time.Time{}
	}
	s.settings = stored
	return nil
}

func (s *cameraSignals) saveLocked() error {
	if s.path == "" {
		return nil
	}
	stored := s.settings
	if !s.modeChosen {
		stored.Mode = "" // follow the start configuration
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, append(data, '\n'))
}

// Mode returns how camera signals are used now.
func (s *cameraSignals) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.Mode
}

// Wake is signalled when new reports arrived.
func (s *cameraSignals) Wake() <-chan struct{} { return s.wake }

// SetCamera names the connected camera. Another camera, address or firmware may
// report other things, so what was learned is dropped.
func (s *cameraSignals) SetCamera(identity string, advertised []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.advertised = advertised
	if s.settings.Camera == identity {
		return
	}
	if s.settings.Camera != "" {
		log.Printf("signals: another camera or firmware, learning its signals again")
	}
	s.settings.Camera = identity
	s.settings.Received = map[signalKind]time.Time{}
	s.settings.Trusted = nil
	s.agreement = newSignalAgreement()
	if err := s.saveLocked(); err != nil {
		log.Printf("signals: save failed: %s", err)
	}
}

// Subscribed records a new subscription. It proves nothing until a report arrives.
func (s *cameraSignals) Subscribed(until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscribed, s.proven = true, false
	s.linkError, s.leaseUntil = "", until
}

// Renewed extends the current subscription.
func (s *cameraSignals) Renewed(until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leaseUntil = until
}

// Disconnected ends the current subscription; reason is shown to the user.
func (s *cameraSignals) Disconnected(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscribed, s.proven = false, false
	s.linkError, s.leaseUntil = redactSecrets(reason), time.Time{}
}

// Apply records one batch of reports. The camera's own clock is not reliable, so
// only the time of receipt counts.
func (s *cameraSignals) Apply(batch []cameraSignal, unknown []string, now time.Time) {
	s.mu.Lock()
	for _, name := range unknown {
		if _, known := s.unknown[name]; known || len(s.unknown) < maxUnknownItems {
			s.unknown[name]++
		}
	}
	learned := false
	for _, signal := range batch {
		s.expireLocked(now)
		key := signalKey{signal.Kind, signal.Topic, signal.Rule}
		state := s.states[key]
		if state == nil {
			if len(s.states) >= maxUnknownItems {
				continue
			}
			state = &signalState{}
			s.states[key] = state
		}
		if !signal.Active {
			s.endLocked(key, state)
			continue
		}
		if !state.active {
			state.active, state.startedAt = true, now
		}
		state.last = now
		if _, seen := s.settings.Received[signal.Kind]; !seen {
			s.settings.Received[signal.Kind] = now.UTC()
			learned = true
			log.Printf("signals: the camera reports %s", signal.Kind)
		}
	}
	if len(batch) > 0 {
		s.lastAt = now
		if !now.Before(s.pauseUntil) {
			s.proven = true
		}
	}
	if learned {
		if err := s.saveLocked(); err != nil {
			log.Printf("signals: save failed: %s", err)
		}
	}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *cameraSignals) endLocked(key signalKey, state *signalState) {
	if !state.active {
		return
	}
	state.active = false
	s.episodes = append(s.episodes, signalEpisode{key.kind, state.startedAt, state.last})
	if len(s.episodes) > maxEpisodes {
		s.episodes = slices.Delete(s.episodes, 0, len(s.episodes)-maxEpisodes)
	}
}

// expireLocked ends signals whose "ended" report never came.
func (s *cameraSignals) expireLocked(now time.Time) {
	for key, state := range s.states {
		if state.active && now.Sub(state.last) > signalHold {
			s.endLocked(key, state)
		}
	}
}

// Active reports whether the camera reports the kind right now.
func (s *cameraSignals) Active(kind signalKind, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked(kind, now)
}

func (s *cameraSignals) activeLocked(kind signalKind, now time.Time) bool {
	for key, state := range s.states {
		if key.kind == kind && state.active && now.Sub(state.last) <= signalHold {
			return true
		}
	}
	return false
}

// cameraTrigger is what the camera reports now, as far as it may start events.
type cameraTrigger struct {
	active bool
	// lastAt is the latest report of something active, even if it has ended: a
	// short signal can come and go between two looks.
	lastAt time.Time
}

// Trigger returns whether the camera reports something that should be an event.
// While the camera turns, only what names a subject counts; the rest may be
// caused by the turn.
func (s *cameraSignals) Trigger(now time.Time, turning bool) cameraTrigger {
	s.mu.Lock()
	defer s.mu.Unlock()
	var trigger cameraTrigger
	if s.settings.Mode != modeONVIF || !s.subscribed || !s.proven {
		return trigger
	}
	for key, state := range s.states {
		if slices.Contains(s.settings.Local, key.kind) || turning && !key.kind.isObject() || key.kind == signalMotion && s.settings.Tracking {
			continue
		}
		trigger.active = trigger.active || state.active && now.Sub(state.last) <= signalHold
		if state.last.After(trigger.lastAt) {
			trigger.lastAt = state.last
		}
	}
	return trigger
}

// LastActive returns when the camera last reported any kind as active.
func (s *cameraSignals) LastActive() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var last time.Time
	for _, state := range s.states {
		if state.last.After(last) {
			last = state.last
		}
	}
	return last
}

// LabelsSince lists what else than motion the camera reported since a time. It
// is empty unless camera signals are in use.
func (s *cameraSignals) LabelsSince(since time.Time) []nativeLabel {
	s.mu.Lock()
	defer s.mu.Unlock()
	var labels []nativeLabel
	if s.settings.Mode != modeONVIF {
		return labels
	}
	for _, kind := range signalKinds {
		for key, state := range s.states {
			if key.kind != kind || kind == signalMotion || state.last.Before(since) {
				continue
			}
			first := state.startedAt
			if first.Before(since) {
				first = since
			}
			at := slices.IndexFunc(labels, func(label nativeLabel) bool { return label.Label == kind })
			if at < 0 {
				labels = append(labels, nativeLabel{kind, key.topic, key.rule, first.UTC(), state.last.UTC()})
			} else if state.last.After(labels[at].LastAt) {
				labels[at].LastAt = state.last.UTC()
			}
		}
	}
	return labels
}

// FindsMotion reports whether the camera, not the lab, looks for movement now.
func (s *cameraSignals) FindsMotion(now time.Time) bool {
	return s.Route(signalMotion, now).Source == sourceCamera
}

// Missed records that the picture changed while the camera stayed silent. Too
// many misses stop the lab from relying on the camera.
func (s *cameraSignals) Missed(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.misses = append(slices.DeleteFunc(s.misses, func(at time.Time) bool { return now.Sub(at) > silentMissWindow }), now)
	if len(s.misses) >= maxSilentMisses {
		s.proven = false
		s.misses = nil
		s.pauseUntil = now.Add(silentPause)
		log.Printf("signals: the camera missed %d movements, detecting locally again", maxSilentMisses)
	}
}

// Route decides who does a job now.
func (s *cameraSignals) Route(kind signalKind, now time.Time) featureRoute {
	var classes []string
	if s.classes != nil {
		classes = s.classes()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.routeLocked(kind, classes, now)
}

func (s *cameraSignals) routeLocked(kind signalKind, classes []string, now time.Time) featureRoute {
	_, received := s.settings.Received[kind]
	return routeFeature(kind, routeInput{
		Mode:        s.settings.Mode,
		Delivering:  s.subscribed && s.proven,
		NotReady:    s.notReadyLocked(now),
		Received:    received,
		Trusted:     slices.Contains(s.settings.Trusted, kind),
		ForcedLocal: slices.Contains(s.settings.Local, kind),
		Tracking:    s.settings.Tracking,
		Classes:     classes,
	})
}

func (s *cameraSignals) notReadyLocked(now time.Time) string {
	switch {
	case !s.subscribed && s.linkError != "":
		return s.linkError
	case !s.subscribed:
		return "connecting to the camera"
	case now.Before(s.pauseUntil):
		return "the camera missed movements"
	case !s.proven:
		return "waiting for the first camera signal"
	}
	return ""
}

// CameraDecides reports whether the labels settle what was seen, so that local
// detection adds nothing the user asked for.
func (s *cameraSignals) CameraDecides(labels []nativeLabel, now time.Time) bool {
	objects := 0
	for _, label := range labels {
		if !label.Label.isObject() {
			continue
		}
		if s.Route(label.Label, now).Source != sourceCamera {
			return false
		}
		objects++
	}
	return objects > 0
}

// Tracking reports whether the user said that the camera turns by itself.
func (s *cameraSignals) Tracking() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.Tracking
}

// Compare updates the agreement counts in shadow mode.
func (s *cameraSignals) Compare(events []motionEvent, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.Mode != modeShadow || !s.subscribed {
		return
	}
	s.expireLocked(now)
	episodes := slices.Clone(s.episodes)
	for key, state := range s.states {
		if state.active { // still going on, so it covers events until now
			episodes = append(episodes, signalEpisode{key.kind, state.startedAt, now})
		}
	}
	s.agreement.update(events, episodes, now)
}

type featureStatus struct {
	Kind signalKind `json:"kind"`
	featureRoute
	State      string     `json:"state"` // unavailable, advertised or observed
	Active     bool       `json:"active"`
	LastAt     *time.Time `json:"lastAt,omitempty"`
	Trusted    bool       `json:"trusted"`
	Local      bool       `json:"local"` // forced by the user
	CanBeLocal bool       `json:"canBeLocal"`
	CanTrust   bool       `json:"canTrust"`
}

type cameraSignalsStatus struct {
	Mode       string                        `json:"mode"`
	State      string                        `json:"state"` // disabled, connecting, waiting, active or fallback
	Reason     string                        `json:"reason,omitempty"`
	LastAt     *time.Time                    `json:"lastAt,omitempty"`
	LeaseUntil *time.Time                    `json:"leaseUntil,omitempty"`
	Misses     int                           `json:"misses"`
	Tracking   bool                          `json:"tracking"`
	Features   []featureStatus               `json:"features"`
	Agreement  map[signalKind]agreementCount `json:"agreement"`
	Unknown    map[string]int                `json:"unknown,omitempty"`
}

// Status describes the connection and who does each job.
func (s *cameraSignals) Status(now time.Time) cameraSignalsStatus {
	var classes []string
	if s.classes != nil {
		classes = s.classes()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status := cameraSignalsStatus{
		Mode:       s.settings.Mode,
		State:      "active",
		LastAt:     timestampPtr(s.lastAt),
		LeaseUntil: timestampPtr(s.leaseUntil),
		Misses:     len(s.misses),
		Tracking:   s.settings.Tracking,
		Agreement:  s.agreement.snapshot(),
		Unknown:    map[string]int{},
	}
	for name, count := range s.unknown {
		status.Unknown[name] = count
	}
	switch reason := s.notReadyLocked(now); {
	case s.settings.Mode == modePixel:
		status.State = "disabled"
	case reason == "":
	case !s.subscribed && s.linkError == "":
		status.State, status.Reason = "connecting", reason
	case s.subscribed && !now.Before(s.pauseUntil):
		status.State, status.Reason = "waiting", reason
	default:
		status.State, status.Reason = "fallback", reason
	}
	for _, kind := range signalKinds {
		feature := featureStatus{
			Kind:         kind,
			featureRoute: s.routeLocked(kind, classes, now),
			State:        "unavailable",
			Active:       s.activeLocked(kind, now),
			Trusted:      slices.Contains(s.settings.Trusted, kind),
			Local:        slices.Contains(s.settings.Local, kind),
			CanBeLocal:   kind.canBeLocal(),
		}
		if advertises(s.advertised, kind) {
			feature.State = "advertised"
		}
		// A received signal always wins: some cameras omit working rules from
		// their own lists.
		if at, received := s.settings.Received[kind]; received {
			feature.State = "observed"
			feature.LastAt = timestampPtr(at)
			feature.CanTrust = lookedForLocally(kind, classes)
		}
		for key, state := range s.states {
			if key.kind == kind && !state.last.IsZero() && (feature.LastAt == nil || state.last.After(*feature.LastAt)) {
				feature.LastAt = timestampPtr(state.last)
			}
		}
		status.Features = append(status.Features, feature)
	}
	return status
}

func advertises(topics []string, kind signalKind) bool {
	names := map[signalKind]string{
		signalMotion: "/motion", signalPerson: "/people", signalLineCross: "/linecross",
		signalIntrusion: "/intrusion", signalTamper: "/tamper",
	}
	name, known := names[kind]
	return known && slices.ContainsFunc(topics, func(topic string) bool { return strings.HasSuffix(strings.ToLower(topic), name) })
}

// signalChange is a partial update; absent fields keep their value.
type signalChange struct {
	Mode     *string       `json:"mode"`
	Local    *[]signalKind `json:"local"`
	Trusted  *[]signalKind `json:"trusted"`
	Tracking *bool         `json:"tracking"`
}

// Update validates and stores a change. It reports whether the mode changed.
func (s *cameraSignals) Update(change signalChange) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.settings
	if change.Mode != nil {
		if !validMode(*change.Mode) {
			return false, errors.New("mode must be pixel, shadow or onvif")
		}
		next.Mode = *change.Mode
	}
	if change.Local != nil {
		for _, kind := range *change.Local {
			if !kind.canBeLocal() {
				return false, fmt.Errorf("%q cannot be detected locally", kind)
			}
		}
		next.Local = uniqueKinds(*change.Local)
	}
	if change.Trusted != nil {
		for _, kind := range *change.Trusted {
			if _, received := next.Received[kind]; !received || !kind.isObject() {
				return false, fmt.Errorf("%q has not been received from this camera", kind)
			}
		}
		next.Trusted = uniqueKinds(*change.Trusted)
	}
	if change.Tracking != nil {
		next.Tracking = *change.Tracking
	}
	previous, wasChosen := s.settings, s.modeChosen
	s.settings, s.modeChosen = next, wasChosen || change.Mode != nil
	if err := s.saveLocked(); err != nil {
		s.settings, s.modeChosen = previous, wasChosen
		return false, fmt.Errorf("save camera signal settings: %w", err)
	}
	return previous.Mode != next.Mode, nil
}

func uniqueKinds(kinds []signalKind) []signalKind {
	var unique []signalKind
	for _, kind := range signalKinds {
		if slices.Contains(kinds, kind) {
			unique = append(unique, kind)
		}
	}
	return unique
}

func (a *App) handleCameraSignals(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !requireMutation(w, r) {
			return
		}
		var change signalChange
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&change); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid camera signal settings"})
			return
		}
		modeChanged, err := a.signals.Update(change)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if modeChanged {
			log.Printf("signals: mode=%s", a.signals.Mode())
			a.onvifEvents.Restart()
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.signals.Status(time.Now()))
}
