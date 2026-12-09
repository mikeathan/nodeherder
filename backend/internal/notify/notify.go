// Package notify delivers outbound household alerts (spec 105, FEAT-07).
// The Dispatcher owns configuration reads, deduplication and status; a
// Channel owns one provider's wire format (ntfy in v1, ADR-001). Delivery
// is one bounded synchronous attempt — failures surface to the caller as
// bounded sentinel errors and are recorded in Status without provider
// detail (no URLs, topics, or response bodies in errors or logs).
package notify

import (
	"context"
	"errors"
	"net/http"
	"node-herder/models/settings"
	"node-herder/utils"
	"sync"
	"time"
)

// Message is one outbound alert. Priority follows ntfy convention
// (1=min … 5=max, 3=default); out-of-range values degrade to default at
// the channel boundary. Health messages never carry household values.
type Message struct {
	Title    string
	Body     string
	Priority int
}

// Channel delivers one message through one provider. Implementations must
// bound their own HTTP work by the caller's context and must not echo
// provider response bodies or request URLs in returned errors.
type Channel interface {
	Send(ctx context.Context, msg Message) error
}

// Sentinel delivery outcomes. Callers (automation actions, HTTP handlers,
// the health watcher) branch on these with errors.Is; human-facing text
// is mapped at those boundaries.
var (
	// ErrDisabled means notifications are switched off in settings.
	ErrDisabled = errors.New("notifications disabled")
	// ErrNotConfigured means enabled but no topic is set.
	ErrNotConfigured = errors.New("notifications not configured")
	// ErrSendFailed means the provider attempt failed (bounded detail only).
	ErrSendFailed = errors.New("notification send failed")
	// A dedupe-suppressed duplicate is NOT an error: Send reports success
	// (nil) with the suppressed counter incremented, while SendObserved
	// reports sent=false so the test endpoint can stay truthful (spec 105).
)

// SendTimeout bounds one channel attempt end to end.
const SendTimeout = 10 * time.Second

// DedupeWindow suppresses identical title+body repeats inside the window.
const DedupeWindow = 60 * time.Second

// maxDedupeEntries bounds the dedupe map; on overflow it resets (the
// window is short, so a reset can at worst re-send one alert).
const maxDedupeEntries = 1024

// Status is the operator-visible delivery state. LastError is a bounded
// category ("send_failed") or empty — never provider text.
type Status struct {
	Configured      bool       `json:"configured"`
	LastSentAt      *time.Time `json:"lastSentAt,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
	SentCount       uint64     `json:"sentCount"`
	SuppressedCount uint64     `json:"suppressedCount"`
}

// ErrorCategorySendFailed is the only delivery failure category exposed in
// status and health snapshots.
const ErrorCategorySendFailed = "send_failed"

// Dispatcher fans Messages out to the configured channel with dedupe and
// status bookkeeping. It is safe for concurrent use (automation runs and
// the health watcher share one instance).
type Dispatcher struct {
	config  func() *settings.NotifyConfig
	clock   utils.Clock
	channel func(cfg *settings.NotifyConfig) Channel
	// client is shared across sends so connections are reused instead of
	// dialling fresh per alert.
	client *http.Client

	mu         sync.Mutex
	lastByKey  map[string]time.Time
	lastSentAt *time.Time
	lastError  string
	sent       uint64
	suppressed uint64
}

// NewDispatcher builds a Dispatcher reading config through the provider
// (nil clock means the real clock). The channel factory defaults to ntfy.
func NewDispatcher(config func() *settings.NotifyConfig, clock utils.Clock) *Dispatcher {
	if clock == nil {
		clock = utils.NewRealClock()
	}
	d := &Dispatcher{
		config:    config,
		clock:     clock,
		client:    &http.Client{Timeout: SendTimeout},
		lastByKey: make(map[string]time.Time),
	}
	d.channel = func(cfg *settings.NotifyConfig) Channel {
		return &NtfyChannel{ServerURL: cfg.ServerURL, Topic: cfg.Topic, Client: d.client}
	}
	return d
}

// Send delivers one message unless disabled, unconfigured, or a duplicate
// inside the dedupe window (suppressed duplicates return nil error and are
// counted). Transport failures return ErrSendFailed wrapped with bounded
// context only (provider status codes, never bodies or URLs).
func (d *Dispatcher) Send(ctx context.Context, msg Message) error {
	_, err := d.SendObserved(ctx, msg)
	return err
}

// SendObserved is Send plus the outcome: sent=false with a nil error means
// the message was dedupe-suppressed and nothing was transmitted. The
// test-send endpoint uses it so "sent" is never claimed for a duplicate;
// automation actions use Send, where suppression is the intended no-op.
func (d *Dispatcher) SendObserved(ctx context.Context, msg Message) (bool, error) {
	cfg := d.currentConfig()
	if cfg == nil || !cfg.Enabled {
		return false, ErrDisabled
	}
	if cfg.Topic == "" {
		return false, ErrNotConfigured
	}

	now := d.clock.Now()
	key := msg.Title + "\x00" + msg.Body
	// Reserve the dedupe slot BEFORE transmitting, under the lock, so two
	// concurrent identical sends cannot both pass the check; the
	// reservation is released on failure below.
	d.mu.Lock()
	if last, seen := d.lastByKey[key]; seen && now.Sub(last) < DedupeWindow {
		d.suppressed++
		d.mu.Unlock()
		return false, nil
	}
	if len(d.lastByKey) >= maxDedupeEntries {
		d.lastByKey = make(map[string]time.Time)
	}
	d.lastByKey[key] = now
	d.mu.Unlock()

	sendCtx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	if err := d.channel(cfg).Send(sendCtx, msg); err != nil {
		d.mu.Lock()
		if reservedAt, ok := d.lastByKey[key]; ok && reservedAt.Equal(now) {
			delete(d.lastByKey, key)
		}
		d.lastError = ErrorCategorySendFailed
		d.mu.Unlock()
		return false, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	sentAt := d.clock.Now()
	d.lastByKey[key] = sentAt
	d.lastSentAt = &sentAt
	d.lastError = ""
	d.sent++
	return true, nil
}

// Configured reports whether sending is currently possible (enabled with a
// topic), regardless of provider reachability.
func (d *Dispatcher) Configured() bool {
	cfg := d.currentConfig()
	return cfg != nil && cfg.Enabled && cfg.Topic != ""
}

// Status returns a snapshot copy of the delivery counters.
func (d *Dispatcher) Status() Status {
	// Configured reads the settings cache; compute it before taking the
	// dispatcher lock so health polls never nest the two locks.
	configured := d.Configured()
	d.mu.Lock()
	defer d.mu.Unlock()
	var lastSentAt *time.Time
	if d.lastSentAt != nil {
		value := *d.lastSentAt
		lastSentAt = &value
	}
	return Status{
		Configured:      configured,
		LastSentAt:      lastSentAt,
		LastError:       d.lastError,
		SentCount:       d.sent,
		SuppressedCount: d.suppressed,
	}
}

func (d *Dispatcher) currentConfig() *settings.NotifyConfig {
	if d.config == nil {
		return nil
	}
	return d.config()
}
