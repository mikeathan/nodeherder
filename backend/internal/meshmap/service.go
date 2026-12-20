package meshmap

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"node-herder/utils"
)

const (
	// DefaultRequestTimeout bounds how long an in-flight map request waits for
	// the Zigbee2MQTT bridge response before failing with timeout.
	DefaultRequestTimeout = 60 * time.Second
)

var (
	// ErrRequestInProgress reports a refresh attempt while one is pending.
	ErrRequestInProgress = errors.New("zigbee network map request already in progress")
	// ErrMQTTUnavailable reports that the request could not be published.
	ErrMQTTUnavailable = errors.New("mqtt unavailable")
	// ErrServiceClosed reports use of a service whose timer was stopped.
	ErrServiceClosed = errors.New("zigbee network map service closed")
)

// Options configures the map service with transport-independent dependencies.
type Options struct {
	// Clock owns current time and the one request timeout timer. Nil uses the
	// real clock.
	Clock utils.Clock
	// Timeout bounds an in-flight request. Non-positive values use
	// DefaultRequestTimeout.
	Timeout time.Duration
	// Send publishes one raw network-map request with the given transaction.
	// It must be non-nil for requests to be possible; returning a wrapped
	// ErrMQTTUnavailable reports an unavailable transport.
	Send func(transaction string) error
	// Broadcast receives every accepted state change. It is called while the
	// service lock is held, so it must not call back into Service or block.
	Broadcast func(State)
	// NewTransaction optionally supplies request transaction IDs for tests.
	// Nil uses UUID v4 strings.
	NewTransaction func() string
}

type pendingRequest struct {
	id         string
	generation uint64
}

// Service owns the latest in-memory map snapshot and the single in-flight
// request state machine. All methods are safe for concurrent use.
type Service struct {
	mu           sync.Mutex
	clock        utils.Clock
	timeout      time.Duration
	send         func(string) error
	broadcast    func(State)
	newRequestID func() string

	current     *Map
	updatedAt   *time.Time
	requestedAt *time.Time
	status      Status
	errorCode   string
	pending     *pendingRequest
	timer       utils.Timer
	generation  uint64
	closed      bool
}

// NewService builds a service with the supplied clock, request sender and
// broadcast callback. The service owns no goroutines; any timeout callback is
// owned by the injected clock and stopped by Close, response or replacement.
func NewService(options Options) *Service {
	clock := options.Clock
	if clock == nil {
		clock = utils.NewRealClock()
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	newID := options.NewTransaction
	if newID == nil {
		newID = func() string { return uuid.New().String() }
	}
	return &Service{
		clock:        clock,
		timeout:      timeout,
		send:         options.Send,
		broadcast:    options.Broadcast,
		newRequestID: newID,
		status:       StatusIdle,
	}
}

// copyStateLocked returns a public state copy with copied map slices so callers
// cannot mutate the owned snapshot.
func (s *Service) copyStateLocked() State {
	state := State{
		Status:    s.status,
		Error:     s.errorCode,
		UpdatedAt: copyTime(s.updatedAt),
	}
	if s.status == StatusRequesting {
		state.RequestedAt = copyTime(s.requestedAt)
	}
	if s.current != nil {
		state.Map = &Map{
			Nodes: cloneSlice(s.current.Nodes),
			Links: cloneSlice(s.current.Links),
		}
	}
	return state
}

// cloneSlice preserves nil versus non-nil and keeps empty slices serialized as
// JSON arrays rather than null.
func cloneSlice[T any](source []T) []T {
	if source == nil {
		return nil
	}
	cloned := make([]T, len(source))
	copy(cloned, source)
	return cloned
}

func copyTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

// notifyLocked broadcasts a copied state. The caller holds s.mu.
func (s *Service) notifyLocked() {
	if s.broadcast != nil {
		s.broadcast(s.copyStateLocked())
	}
}

// State returns the current copied public state. It triggers no I/O.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyStateLocked()
}

// Request publishes one raw Zigbee2MQTT network-map request. It returns
// ErrRequestInProgress while one is pending, ErrServiceClosed after Close, or
// the sender's error (for example ErrMQTTUnavailable) without changing state.
// On success the state becomes requesting and is broadcast.
func (s *Service) Request() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.copyStateLocked(), ErrServiceClosed
	}
	if s.pending != nil {
		return s.copyStateLocked(), ErrRequestInProgress
	}
	if s.send == nil {
		return s.copyStateLocked(), ErrMQTTUnavailable
	}
	transaction := s.newRequestID()
	if err := s.send(transaction); err != nil {
		return s.copyStateLocked(), err
	}
	s.generation++
	generation := s.generation
	now := s.clock.Now()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.pending = &pendingRequest{id: transaction, generation: generation}
	s.status = StatusRequesting
	s.errorCode = ""
	s.requestedAt = &now
	s.timer = s.clock.AfterFunc(s.timeout, func() {
		s.timeoutRequest(generation, transaction)
	})
	state := s.copyStateLocked()
	s.notifyLocked()
	return state, nil
}

// timeoutRequest expires only the still-matching pending request.
func (s *Service) timeoutRequest(generation uint64, transaction string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.pending == nil || s.pending.generation != generation || s.pending.id != transaction {
		return
	}
	s.pending = nil
	s.timer = nil
	s.requestedAt = nil
	s.status = StatusFailed
	s.errorCode = ErrorTimeout
	s.notifyLocked()
}

// HandleResponse validates one Zigbee2MQTT response. Responses without a
// pending request or with a non-empty mismatched transaction are ignored so a
// late response cannot complete a newer request. Any malformed or rejected
// response fails the pending request while preserving the previous map. It
// returns a sanitized error category for logging; nil means accepted/ignored.
func (s *Service) HandleResponse(payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.pending == nil {
		return nil
	}
	envelope, err := decodeEnvelope(payload)
	if err != nil {
		s.failPendingLocked(err)
		return err
	}
	if envelope.Transaction != "" && envelope.Transaction != s.pending.id {
		return nil
	}
	if envelope.Status != "ok" {
		err = ErrBridgeRejected
		s.failPendingLocked(err)
		return err
	}
	mapValue, err := parseRawMap(envelope.Data)
	if err != nil {
		s.failPendingLocked(err)
		return err
	}
	s.finishPendingLocked()
	now := s.clock.Now()
	s.current = mapValue
	s.updatedAt = &now
	s.status = StatusReady
	s.errorCode = ""
	s.notifyLocked()
	return nil
}

func (s *Service) finishPendingLocked() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.pending = nil
	s.requestedAt = nil
}

func (s *Service) failPendingLocked(cause error) {
	s.finishPendingLocked()
	s.status = StatusFailed
	s.errorCode = responseErrorCategory(cause)
	s.notifyLocked()
}

// Close stops the pending timeout timer and prevents future requests or
// responses from changing state. It is safe to call more than once.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.pending = nil
	s.requestedAt = nil
	return nil
}
