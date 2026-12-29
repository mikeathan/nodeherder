// Package firmware coordinates per-device Zigbee2MQTT OTA update checks
// (spec 156). It owns only transient pending-check state and timers; firmware
// summaries and persistence stay on the device record.
package firmware

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/models/devices"
	"node-herder/utils"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// DefaultRequestTimeout bounds one in-flight update check.
	DefaultRequestTimeout = 60 * time.Second
	// DefaultMinInterval is the minimum time between accepted checks per device.
	DefaultMinInterval = 10 * time.Second
	// DefaultMaxConcurrent bounds in-flight checks across the hub.
	DefaultMaxConcurrent = 4
	// maxCheckResponseBytes bounds one Zigbee2MQTT check response payload.
	maxCheckResponseBytes = 64 * 1024
	// maxAttemptTracking bounds the per-device rate-limit map.
	maxAttemptTracking = 1024
)

var (
	// ErrInvalidDeviceID reports an empty or whitespace-only device id.
	ErrInvalidDeviceID = errors.New("device id is required")
	// ErrDeviceNotFound reports no stored device with the requested id.
	ErrDeviceNotFound = errors.New("device not found")
	// ErrNotZigbeeDevice reports a device not managed through Zigbee2MQTT.
	ErrNotZigbeeDevice = errors.New("device is not a Zigbee2MQTT device")
	// ErrNotSupported reports missing bridge metadata or unsupported OTA.
	ErrNotSupported = errors.New("device does not support OTA updates")
	// ErrDeviceOffline reports a device that is not currently online.
	ErrDeviceOffline = errors.New("device is offline")
	// ErrDeviceUpdating reports a device already updating firmware.
	ErrDeviceUpdating = errors.New("device is already updating firmware")
	// ErrCheckInProgress reports an existing pending check for the device.
	ErrCheckInProgress = errors.New("firmware check already in progress")
	// ErrRateLimited reports a check inside the per-device minimum interval.
	ErrRateLimited = errors.New("firmware check rate limited")
	// ErrBusy reports reaching the hub-wide in-flight check limit.
	ErrBusy = errors.New("too many firmware checks in progress")
	// ErrMQTTUnavailable reports failure to publish the check request.
	ErrMQTTUnavailable = errors.New("mqtt unavailable")
	// ErrServiceClosed reports use of a service after shutdown.
	ErrServiceClosed = errors.New("firmware service closed")
)

// Options configures the check coordinator with transport-independent ports.
// Callbacks run outside the service lock and must not block indefinitely.
type Options struct {
	// Clock owns timestamps and timeout timers. Nil uses the real clock.
	Clock utils.Clock
	// Timeout bounds an in-flight check. Non-positive uses DefaultRequestTimeout.
	Timeout time.Duration
	// MinInterval enforces spacing between accepted checks per device.
	// Non-positive uses DefaultMinInterval.
	MinInterval time.Duration
	// MaxConcurrent bounds pending checks across all devices.
	// Non-positive uses DefaultMaxConcurrent.
	MaxConcurrent int
	// Lookup resolves a stored device by id. Nil makes every request fail
	// with ErrDeviceNotFound.
	Lookup func(deviceID string) (*devices.Device, error)
	// Send publishes one check request for the device id and transaction.
	// Returning an error rolls back the reservation and maps to ErrMQTTUnavailable.
	Send func(deviceID string, transaction string) error
	// OnChecking receives a transient checking summary for broadcast; it must
	// never be persisted.
	OnChecking func(deviceID string, summary *devices.FirmwareSummary)
	// OnComplete receives a sanitized completed or failed check outcome.
	OnComplete func(deviceID string, check devices.FirmwareCheck)
	// NewTransaction optionally supplies transaction ids for tests.
	NewTransaction func() string
}

type pendingCheck struct {
	deviceID     string
	friendlyName string
	transaction  string
	timer        utils.Timer
}

// Service validates and tracks per-device manual OTA checks. All methods are
// safe for concurrent use.
type Service struct {
	mu            sync.Mutex
	clock         utils.Clock
	timeout       time.Duration
	minInterval   time.Duration
	maxConcurrent int
	lookup        func(string) (*devices.Device, error)
	send          func(string, string) error
	onChecking    func(string, *devices.FirmwareSummary)
	onComplete    func(string, devices.FirmwareCheck)
	newID         func() string

	pending     map[string]*pendingCheck
	lastAttempt map[string]time.Time
	closed      bool
}

// NewService builds a check coordinator with production defaults for unset
// options. It starts no goroutines; timers exist only while checks are pending.
func NewService(options Options) *Service {
	clock := options.Clock
	if clock == nil {
		clock = utils.NewRealClock()
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	minInterval := options.MinInterval
	if minInterval <= 0 {
		minInterval = DefaultMinInterval
	}
	maxConcurrent := options.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = DefaultMaxConcurrent
	}
	newID := options.NewTransaction
	if newID == nil {
		newID = func() string { return uuid.New().String() }
	}
	return &Service{
		clock:         clock,
		timeout:       timeout,
		minInterval:   minInterval,
		maxConcurrent: maxConcurrent,
		lookup:        options.Lookup,
		send:          options.Send,
		onChecking:    options.OnChecking,
		onComplete:    options.OnComplete,
		newID:         newID,
		pending:       map[string]*pendingCheck{},
		lastAttempt:   map[string]time.Time{},
	}
}

// Request validates one device and publishes a single OTA check request.
// Errors identify eligibility, concurrency, rate-limit or transport failures;
// rejected requests publish nothing and leave pending state unchanged.
func (s *Service) Request(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return ErrInvalidDeviceID
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrServiceClosed
	}

	device, err := s.lookupDevice(deviceID)
	if err != nil {
		return err
	}
	if err := s.validateEligibility(device); err != nil {
		return err
	}
	if s.send == nil {
		return ErrMQTTUnavailable
	}

	now := s.clock.Now()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrServiceClosed
	}
	if _, exists := s.pending[deviceID]; exists {
		s.mu.Unlock()
		return ErrCheckInProgress
	}
	if len(s.pending) >= s.maxConcurrent {
		s.mu.Unlock()
		return ErrBusy
	}
	if last, exists := s.lastAttempt[deviceID]; exists && now.Sub(last) < s.minInterval {
		s.mu.Unlock()
		return ErrRateLimited
	}
	transaction := s.newID()
	entry := &pendingCheck{deviceID: deviceID, friendlyName: device.GetFriendlyName(), transaction: transaction}
	s.pending[deviceID] = entry
	s.mu.Unlock()

	// Never call Send under the lock: a fake transport may synchronously
	// deliver the response, which resolves the reservation re-entrantly.
	if err := s.send(deviceID, transaction); err != nil {
		s.mu.Lock()
		if s.pending[deviceID] == entry {
			delete(s.pending, deviceID)
		}
		s.mu.Unlock()
		return fmt.Errorf("%w: %v", ErrMQTTUnavailable, err)
	}

	s.mu.Lock()
	if s.closed {
		if s.pending[deviceID] == entry {
			delete(s.pending, deviceID)
		}
		s.mu.Unlock()
		return ErrServiceClosed
	}
	current := s.pending[deviceID] == entry
	if current {
		entry.timer = s.clock.AfterFunc(s.timeout, func() { s.handleTimeout(deviceID, transaction) })
	}
	// The request was accepted when Send succeeded, even if a synchronous
	// response already completed the pending entry, so rate limiting still
	// applies to the next request for this device.
	s.lastAttempt[deviceID] = now
	s.pruneAttemptsLocked(now)
	s.mu.Unlock()

	if current && s.onChecking != nil {
		s.onChecking(deviceID, device.GetFirmware().Checking())
	}
	return nil
}

func (s *Service) lookupDevice(deviceID string) (*devices.Device, error) {
	if s.lookup == nil {
		return nil, ErrDeviceNotFound
	}
	device, err := s.lookup(deviceID)
	if err != nil || device == nil {
		return nil, ErrDeviceNotFound
	}
	return device, nil
}

func (s *Service) validateEligibility(device *devices.Device) error {
	if device.ConnectionType != "mqtt" || device.Provider != "" {
		return ErrNotZigbeeDevice
	}
	summary := device.GetFirmware()
	if summary == nil || !summary.OTASupported {
		return ErrNotSupported
	}
	if summary.State == devices.FirmwareStateUpdating {
		return ErrDeviceUpdating
	}
	if device.GetAvailability() != devices.OnlineAvailability {
		return ErrDeviceOffline
	}
	return nil
}

func (s *Service) pruneAttemptsLocked(now time.Time) {
	if len(s.lastAttempt) < maxAttemptTracking {
		return
	}
	for id, at := range s.lastAttempt {
		if now.Sub(at) >= s.minInterval {
			delete(s.lastAttempt, id)
		}
	}
	for id := range s.lastAttempt {
		if len(s.lastAttempt) < maxAttemptTracking {
			return
		}
		delete(s.lastAttempt, id)
	}
}

// HandleResponse validates and correlates one Zigbee2MQTT check response.
// Responses without a matching pending transaction (or naming another device)
// are ignored. Correlated failures still complete the pending check with a
// sanitized category. It returns a bounded error for logging/ignored cases and
// nil when accepted or safely ignored.
func (s *Service) HandleResponse(payload []byte) error {
	response, ok := parseCheckResponse(payload)
	if !ok {
		return errors.New("firmware check response: invalid or uncorrelatable payload")
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	var entry *pendingCheck
	for _, candidate := range s.pending {
		if candidate.transaction == response.transaction {
			entry = candidate
			break
		}
	}
	if entry == nil {
		s.mu.Unlock()
		return nil
	}
	if response.deviceID != "" && response.deviceID != entry.deviceID && response.deviceID != entry.friendlyName {
		s.mu.Unlock()
		return nil
	}
	delete(s.pending, entry.deviceID)
	if entry.timer != nil {
		entry.timer.Stop()
		entry.timer = nil
	}
	s.mu.Unlock()

	check := response.check(s.clock.Now())
	if s.onComplete != nil {
		s.onComplete(entry.deviceID, check)
	}
	return nil
}

func (s *Service) handleTimeout(deviceID string, transaction string) {
	s.mu.Lock()
	entry := s.pending[deviceID]
	if s.closed || entry == nil || entry.transaction != transaction {
		s.mu.Unlock()
		return
	}
	delete(s.pending, deviceID)
	entry.timer = nil
	s.mu.Unlock()

	check := devices.SanitizeFirmwareCheck(devices.FirmwareCheck{
		Status:    devices.FirmwareCheckStatusFailed,
		CheckedAt: s.clock.Now().UTC().Format(time.RFC3339),
		Error:     devices.FirmwareCheckErrorTimeout,
	})
	if s.onComplete != nil {
		s.onComplete(deviceID, check)
	}
}

// Close stops every pending timeout timer and rejects further requests.
// Safe to call more than once; late timer or MQTT callbacks become no-ops.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	for _, entry := range s.pending {
		if entry.timer != nil {
			entry.timer.Stop()
		}
	}
	s.pending = map[string]*pendingCheck{}
	s.lastAttempt = map[string]time.Time{}
	return nil
}

type checkResponse struct {
	transaction     string
	deviceID        string
	failureCategory string
	updateAvailable bool
	downgrade       bool
	source          string
	releaseNotes    string
}

// check builds the sanitized completed/failed check after correlation.
// checkedAt is supplied by the caller's clock so tests stay deterministic.
func (r checkResponse) check(now time.Time) devices.FirmwareCheck {
	checkedAt := now.UTC().Format(time.RFC3339)
	if r.failureCategory != "" {
		return devices.SanitizeFirmwareCheck(devices.FirmwareCheck{
			Status:    devices.FirmwareCheckStatusFailed,
			CheckedAt: checkedAt,
			Error:     r.failureCategory,
		})
	}
	available := r.updateAvailable
	return devices.SanitizeFirmwareCheck(devices.FirmwareCheck{
		Status:          devices.FirmwareCheckStatusIdle,
		CheckedAt:       checkedAt,
		UpdateAvailable: &available,
		Downgrade:       r.downgrade,
		Source:          r.source,
		ReleaseNotes:    r.releaseNotes,
	})
}

// parseCheckResponse decodes the bounded Zigbee2MQTT envelope. It returns false
// when the payload is not valid JSON or has no usable transaction, in which
// case no pending check can be correlated. A valid envelope with a bad status
// or data becomes a failed check response rather than being dropped.
func parseCheckResponse(payload []byte) (checkResponse, bool) {
	if len(payload) == 0 || len(payload) > maxCheckResponseBytes {
		return checkResponse{}, false
	}
	var envelope struct {
		Status      string          `json:"status"`
		Transaction string          `json:"transaction"`
		Data        json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return checkResponse{}, false
	}
	transaction := strings.TrimSpace(envelope.Transaction)
	if transaction == "" || utf8.RuneCountInString(transaction) > 128 || hasControl(transaction) {
		return checkResponse{}, false
	}
	response := checkResponse{transaction: transaction}
	switch envelope.Status {
	case "ok":
	case "error":
		response.failureCategory = devices.FirmwareCheckErrorDeviceError
		return response, true
	default:
		response.failureCategory = devices.FirmwareCheckErrorInvalidResponse
		return response, true
	}
	if len(envelope.Data) == 0 {
		response.failureCategory = devices.FirmwareCheckErrorInvalidResponse
		return response, true
	}
	var data struct {
		ID              string `json:"id"`
		UpdateAvailable *bool  `json:"update_available"`
		Downgrade       bool   `json:"downgrade"`
		Source          string `json:"source"`
		ReleaseNotes    string `json:"release_notes"`
	}
	if err := json.Unmarshal(envelope.Data, &data); err != nil || data.UpdateAvailable == nil {
		response.failureCategory = devices.FirmwareCheckErrorInvalidResponse
		return response, true
	}
	deviceID := strings.TrimSpace(data.ID)
	if utf8.RuneCountInString(deviceID) > 256 || hasControl(deviceID) {
		response.failureCategory = devices.FirmwareCheckErrorInvalidResponse
		return response, true
	}
	response.deviceID = deviceID
	response.updateAvailable = *data.UpdateAvailable
	response.downgrade = data.Downgrade
	response.source = data.Source
	response.releaseNotes = data.ReleaseNotes
	return response, true
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
