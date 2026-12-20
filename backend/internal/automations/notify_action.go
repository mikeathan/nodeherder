package automations

import (
	"context"
	"errors"
	"fmt"
	"node-herder/internal/mqtt"
	"node-herder/internal/services"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Notification is the automations-side view of one outbound alert
// (consumer-defined boundary, spec 105): the notify package's Message is
// the hub-wiring adapter's concern, keeping this package free of delivery
// implementation details.
type Notification struct {
	Title    string
	Body     string
	Priority int
}

// NotificationSender delivers one Notification. The hub injects it into
// the engine (WithNotifier); bound actions call it synchronously inside
// trigger execution so delivery failures join normal action failures.
type NotificationSender func(ctx context.Context, n Notification) error

// Notify length bounds, enforced at Configure (publish) so an invalid
// action can never be saved into a recipe.
const (
	// MaxNotifyTitleRunes bounds the ntfy Title header.
	MaxNotifyTitleRunes = 120
	// MaxNotifyMessageRunes bounds the message body.
	MaxNotifyMessageRunes = 1000
	// defaultNotifyTitle applies when an action leaves the title empty.
	defaultNotifyTitle = "NodeHerder automation"
	// defaultNotifyPriority is ntfy "default" (3) for unset priorities.
	defaultNotifyPriority = 3
)

// NotifyAction sends one outbound notification (spec 105). It has no
// target device: Id stays empty, Configure performs no registrar lookup,
// and delivery happens only if the engine bound a NotificationSender at
// publish time (unbound execution is a loud error, never a silent drop).
type NotifyAction struct {
	MqttBaseAction
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`

	// sender is bound by the engine after Configure, before publish.
	// It is never marshalled: clones unmarshal unbound and rebind.
	mu     sync.RWMutex
	sender NotificationSender
}

// NewNotifyAction builds an empty notify action.
func NewNotifyAction() *NotifyAction {
	return &NotifyAction{
		MqttBaseAction: MqttBaseAction{Type: NotifyActionType},
		Priority:       defaultNotifyPriority,
	}
}

// BindNotifier attaches the hub's delivery func. Called by the engine on
// the published generation only; safe to call again on re-publish.
func (a *NotifyAction) BindNotifier(sender NotificationSender) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sender = sender
}

// Configure validates the user-authored text. It deliberately performs no
// device lookup: notifications are hub-level, not device commands.
func (a *NotifyAction) Configure(registrar services.DeviceRegistrar, client mqtt.MqttClient) error {
	a.mu.RLock()
	title, message, priority := a.Title, a.Message, a.Priority
	a.mu.RUnlock()

	if strings.TrimSpace(message) == "" {
		return fmt.Errorf("notify action message is required")
	}
	if utf8.RuneCountInString(message) > MaxNotifyMessageRunes {
		return fmt.Errorf("notify action message must be at most %d characters", MaxNotifyMessageRunes)
	}
	if utf8.RuneCountInString(title) > MaxNotifyTitleRunes {
		return fmt.Errorf("notify action title must be at most %d characters", MaxNotifyTitleRunes)
	}
	if priority < 0 || priority > 5 {
		return fmt.Errorf("notify action priority must be between 1 and 5")
	}
	// Strict placeholder grammar is validated at publish; instance/signal existence is
	// checked by the engine against the capability catalog before this generation publishes.
	if _, err := parseNotifyTemplate(title); err != nil {
		return fmt.Errorf("notify action title: %w", err)
	}
	if _, err := parseNotifyTemplate(message); err != nil {
		return fmt.Errorf("notify action message: %w", err)
	}
	return nil
}

// Execute sends the notification through the bound sender with a bounded
// context. An unbound action (engine without a notifier, e.g. tests or a
// hub built before wiring) fails loudly so the run reports it instead of
// pretending the household was told.
func (a *NotifyAction) Execute(ctx AutomationContext) error {
	a.mu.RLock()
	sender, title, body, priority := a.sender, a.Title, a.Message, a.Priority
	a.mu.RUnlock()

	if sender == nil {
		return errors.New("notifications are not configured")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = defaultNotifyTitle
	}
	if priority == 0 {
		priority = defaultNotifyPriority
	}
	renderedTitle, err := renderNotifyTemplate(title, ctx)
	if err != nil {
		return fmt.Errorf("notify action title: %w", err)
	}
	renderedBody, err := renderNotifyTemplate(body, ctx)
	if err != nil {
		return fmt.Errorf("notify action message: %w", err)
	}
	if utf8.RuneCountInString(renderedTitle) > MaxNotifyTitleRunes {
		return fmt.Errorf("notify action title exceeds %d characters after substitution", MaxNotifyTitleRunes)
	}
	if utf8.RuneCountInString(renderedBody) > MaxNotifyMessageRunes {
		return fmt.Errorf("notify action message exceeds %d characters after substitution", MaxNotifyMessageRunes)
	}
	title, body = renderedTitle, renderedBody
	sendCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sender(sendCtx, Notification{Title: title, Body: body, Priority: priority}); err != nil {
		return fmt.Errorf("notify action: %w", err)
	}
	return nil
}

// bindNotifier attaches the sender to every notify action in the
// automation. Called by publishAutomation after Configure succeeds, on
// the exact generation being published (clones rebind here too).
func bindNotifier(automation Automation, sender NotificationSender) {
	if sender == nil {
		return
	}
	for _, trigger := range automation.GetTriggers() {
		for _, action := range trigger.GetActions() {
			if bindable, ok := action.(interface {
				BindNotifier(NotificationSender)
			}); ok {
				bindable.BindNotifier(sender)
			}
		}
	}
}
